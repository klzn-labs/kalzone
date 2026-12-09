package router

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/klzn-labs/kalzone/internal/deployctl/atomicfile"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
	"gopkg.in/yaml.v3"
)

var Colours = []string{"blue", "green"}

const smokeEntrypoint = "internal"

type Weight struct {
	Colour  string
	Percent int
}

type Router struct {
	Dir string
}

func (r Router) Route(svc service.Service, weights []Weight) error {
	raw, err := yaml.Marshal(Render(svc, weights))
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(r.Dir, svc.Name+".yml"), raw)
}

func (r Router) Remove(name string) error {
	err := os.Remove(filepath.Join(r.Dir, name+".yml"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func Render(svc service.Service, weights []Weight) Dynamic {
	cfg := httpConfig{Routers: map[string]route{}, Services: map[string]serviceDef{}}
	for _, colour := range Colours {
		addColour(cfg, svc, colour)
	}
	refs := weightedRefs(svc.Name, weights)
	if len(refs) > 0 {
		cfg.Routers[svc.Name] = mainRoute(svc)
		cfg.Services[svc.Name] = serviceDef{Weighted: &weighted{Services: refs}}
	}
	return Dynamic{HTTP: cfg}
}

func ColourService(service, colour string) string {
	return fmt.Sprintf("%s-%s", service, colour)
}

func addColour(cfg httpConfig, svc service.Service, colour string) {
	name := ColourService(svc.Name, colour)
	cfg.Services[name] = serviceDef{LoadBalancer: &loadBalancer{
		Servers: []server{{URL: fmt.Sprintf("http://%s:%d", name, svc.Port)}},
	}}
	cfg.Routers[name+"-smoke"] = route{
		EntryPoints: []string{smokeEntrypoint},
		Rule:        fmt.Sprintf("Header(`X-Plateful-Service`, `%s`) && Header(`X-Plateful-Color`, `%s`)", svc.Name, colour),
		Service:     name,
	}
}

func weightedRefs(service string, weights []Weight) []weightedRef {
	refs := []weightedRef{}
	for _, w := range weights {
		if w.Percent > 0 {
			refs = append(refs, weightedRef{Name: ColourService(service, w.Colour), Weight: w.Percent})
		}
	}
	return refs
}

func mainRoute(svc service.Service) route {
	main := route{EntryPoints: []string{svc.Entrypoint}, Rule: svc.Rule, Service: svc.Name}
	if svc.TLS {
		main.TLS = &tlsConfig{CertResolver: "le"}
	}
	return main
}
