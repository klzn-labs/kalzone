package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/analysis"
	"github.com/klzn-labs/kalzone/internal/deployctl/clock"
	"github.com/klzn-labs/kalzone/internal/deployctl/deploy"
	"github.com/klzn-labs/kalzone/internal/deployctl/grafana"
	"github.com/klzn-labs/kalzone/internal/deployctl/pushgw"
	"github.com/klzn-labs/kalzone/internal/deployctl/ready"
	"github.com/klzn-labs/kalzone/internal/deployctl/record"
	"github.com/klzn-labs/kalzone/internal/deployctl/remove"
	"github.com/klzn-labs/kalzone/internal/deployctl/retention"
	"github.com/klzn-labs/kalzone/internal/deployctl/router"
	"github.com/klzn-labs/kalzone/internal/deployctl/runtime"
	"github.com/klzn-labs/kalzone/internal/deployctl/smoke"
	"github.com/klzn-labs/kalzone/internal/deployctl/state"
	"github.com/klzn-labs/kalzone/internal/deployctl/traffic"
)

func newDeployer(opts options, env map[string]string) deploy.Deployer {
	logger := log.New(os.Stdout, "", log.LstdFlags)
	client := &http.Client{Timeout: 10 * time.Second}
	meter := analysis.Meter{Prom: analysis.Prometheus{URL: setting(env, "PROMETHEUS_URL", "http://127.0.0.1:9090"), Client: client}}
	return deploy.Deployer{
		Images:   retention.Retention{Images: newRuntime(opts, env), Keep: retention.DefaultKeep, Log: logger},
		Store:    state.Store{Dir: filepath.Join(opts.root, "state")},
		Runtime:  newRuntime(opts, env),
		Ready:    newReady(opts, env, client),
		Router:   newRouter(opts, env, client, logger),
		Smoke:    newSmoke(env, client),
		Meter:    meter,
		Gate:     analysis.Gate{Meter: meter, Clock: clock.Real{}, Log: logger},
		Recorder: newRecorder(opts, env, client, logger),
		Log:      logger,
	}
}

func newRemover(opts options, env map[string]string) remove.Remover {
	client := &http.Client{Timeout: 10 * time.Second}
	return remove.Remover{
		Routes:     router.Router{Dir: filepath.Join(opts.root, "dynamic")},
		Containers: newRuntime(opts, env),
		States:     state.Store{Dir: filepath.Join(opts.root, "state")},
		Metrics:    newPusher(env, client),
		Log:        log.New(os.Stdout, "", log.LstdFlags),
	}
}

func newRouter(opts options, env map[string]string, client *http.Client, logger *log.Logger) traffic.Reporting {
	return traffic.Reporting{
		Router: router.Router{Dir: filepath.Join(opts.root, "dynamic")},
		Push:   newPusher(env, client),
		Log:    logger,
	}
}

func newPusher(env map[string]string, client *http.Client) pushgw.Client {
	return pushgw.Client{URL: setting(env, "PUSHGATEWAY_URL", "http://127.0.0.1:9091"), HTTP: client}
}

func newRuntime(opts options, env map[string]string) runtime.Compose {
	stack := setting(env, "STACK_NAME", "kalzone")
	return runtime.Compose{
		Project:    stack,
		Network:    stack,
		File:       filepath.Join(opts.root, "stack", "compose.app.yml"),
		WorkerFile: filepath.Join(opts.root, "stack", "compose.worker.yml"),
		Out:        os.Stdout,
	}
}

func newReady(opts options, env map[string]string, client *http.Client) ready.Prober {
	return ready.Prober{Addresses: newRuntime(opts, env), Client: client, Clock: clock.Real{}, Timeout: 60 * time.Second, Interval: 2 * time.Second}
}

func newSmoke(env map[string]string, client *http.Client) smoke.Checker {
	return smoke.Checker{
		URL:      setting(env, "SMOKE_URL", "http://127.0.0.1:8083"),
		Client:   client,
		Clock:    clock.Real{},
		Timeout:  30 * time.Second,
		Interval: 2 * time.Second,
	}
}

func newRecorder(opts options, env map[string]string, client *http.Client, logger *log.Logger) record.Recorder {
	return record.Recorder{
		Grafana: grafana.Client{
			URL:      setting(env, "GRAFANA_URL", "http://127.0.0.1:3000"),
			User:     env["GRAFANA_ADMIN_USER"],
			Password: env["GRAFANA_ADMIN_PASSWORD"],
			HTTP:     client,
		},
		Push:    newPusher(env, client),
		History: state.Store{Dir: filepath.Join(opts.root, "state")},
		Now:     time.Now,
		RunURL:  opts.runURL,
		Log:     logger,
	}
}

func setting(env map[string]string, key, fallback string) string {
	if value := env[key]; value != "" {
		return value
	}
	return fallback
}
