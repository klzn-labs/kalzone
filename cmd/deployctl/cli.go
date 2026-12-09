package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
	"github.com/klzn-labs/kalzone/internal/deployctl/deploy"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
)

const currentImage = "current"

type options struct {
	service  string
	image    string
	version  string
	strategy string
	root     string
	runURL   string
}

const usage = "usage: deployctl deploy -service NAME -image IMAGE|current [-version V] [-strategy canary|bluegreen]\n" +
	"       deployctl remove -service NAME"

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "deploy":
		return runDeploy(ctx, args[1:])
	case "remove":
		return runRemove(ctx, args[1:])
	}
	return errors.New(usage)
}

func runRemove(ctx context.Context, args []string) error {
	opts, err := parseRemove(args)
	if err != nil {
		return err
	}
	env, err := godotenv.Read(filepath.Join(opts.root, "stack", ".env"))
	if err != nil {
		return fmt.Errorf("read stack env: %w", err)
	}
	return newRemover(opts, env).Run(ctx, opts.service)
}

func parseRemove(args []string) (options, error) {
	var opts options
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	fs.StringVar(&opts.service, "service", "", "workload to remove, like api-dev")
	fs.StringVar(&opts.root, "root", "/opt/kalzone", "kalzone root directory on the host")
	if err := fs.Parse(args); err != nil {
		return options{}, err
	}
	if !validName(opts.service) {
		return options{}, errors.New("-service must be a workload name like api-dev")
	}
	return opts, nil
}

func validName(name string) bool {
	return name != "" && filepath.Base(name) == name && !strings.HasPrefix(name, ".")
}

func runDeploy(ctx context.Context, args []string) error {
	opts, err := parseDeploy(args)
	if err != nil {
		return err
	}
	env, err := godotenv.Read(filepath.Join(opts.root, "stack", ".env"))
	if err != nil {
		return fmt.Errorf("read stack env: %w", err)
	}
	req, err := buildRequest(opts, env)
	if err != nil {
		return err
	}
	return newDeployer(opts, env).Run(ctx, req)
}

func parseDeploy(args []string) (options, error) {
	var opts options
	fs := flag.NewFlagSet("deploy", flag.ContinueOnError)
	fs.StringVar(&opts.service, "service", "", "service name, matches stack/deploy/<name>.yml")
	fs.StringVar(&opts.image, "image", "", "image reference, or \"current\" to redeploy the live image with new config")
	fs.StringVar(&opts.version, "version", "", "version label, defaults to the image tag")
	fs.StringVar(&opts.strategy, "strategy", string(deploy.Canary), "canary or bluegreen")
	fs.StringVar(&opts.root, "root", "/opt/kalzone", "kalzone root directory on the host")
	fs.StringVar(&opts.runURL, "run-url", "", "link attached to the Grafana annotations")
	if err := fs.Parse(args); err != nil {
		return options{}, err
	}
	if opts.service == "" || opts.image == "" {
		return options{}, errors.New("-service and -image are required")
	}
	return opts, nil
}

func buildRequest(opts options, env map[string]string) (deploy.Request, error) {
	strategy, err := deploy.ParseStrategy(opts.strategy)
	if err != nil {
		return deploy.Request{}, err
	}
	svc, err := service.Load(filepath.Join(opts.root, "stack", "deploy"), opts.service, env)
	if err != nil {
		return deploy.Request{}, err
	}
	image, version, err := resolveImage(opts)
	if err != nil {
		return deploy.Request{}, err
	}
	req := deploy.Request{Service: svc, Image: image, Strategy: strategy}
	return withFiles(req, opts, version)
}

func withFiles(req deploy.Request, opts options, version string) (deploy.Request, error) {
	req.ConfigFile = filepath.Join(opts.root, "config", opts.service+".env")
	req.SecretsFile = filepath.Join(opts.root, "secrets", opts.service+".env")
	configHash, err := fileHash(req.ConfigFile)
	if err != nil {
		return deploy.Request{}, err
	}
	req.Version = version + "+cfg." + configHash
	return req, nil
}
