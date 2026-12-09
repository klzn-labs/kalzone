package service

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/analysis"
	"gopkg.in/yaml.v3"
)

type Rollout struct {
	Steps []int         `yaml:"steps"`
	Bake  time.Duration `yaml:"bake"`
	Poll  time.Duration `yaml:"poll"`
}

type Service struct {
	Name       string          `yaml:"name"`
	Port       int             `yaml:"port"`
	HealthPath string          `yaml:"health_path"`
	MemLimit   string          `yaml:"mem_limit"`
	Entrypoint string          `yaml:"entrypoint"`
	Rule       string          `yaml:"rule"`
	TLS        bool            `yaml:"tls"`
	Rollout    Rollout         `yaml:"rollout"`
	Limits     analysis.Limits `yaml:"limits"`
	Kind       string          `yaml:"kind"`
	Command    string          `yaml:"command"`
}

const Worker = "worker"

func (s Service) IsWorker() bool {
	return s.Kind == Worker
}

func Load(dir, name string, env map[string]string) (Service, error) {
	raw, err := os.ReadFile(filepath.Join(dir, name+".yml"))
	if err != nil {
		return Service{}, fmt.Errorf("read service %s: %w", name, err)
	}
	var svc Service
	if err := yaml.Unmarshal(raw, &svc); err != nil {
		return Service{}, fmt.Errorf("parse service %s: %w", name, err)
	}
	svc.Rule = os.Expand(svc.Rule, func(key string) string { return env[key] })
	return svc, svc.validate(name)
}

func (s Service) validate(name string) error {
	if s.Name != name {
		return fmt.Errorf("service file %s declares name %q", name, s.Name)
	}
	switch s.Kind {
	case "":
		return s.validateRollout()
	case Worker:
		return s.validateWorker()
	}
	return fmt.Errorf("service %s has unknown kind %q", s.Name, s.Kind)
}

func (s Service) validateWorker() error {
	if s.Command == "" {
		return fmt.Errorf("worker %s needs a command", s.Name)
	}
	return nil
}

func (s Service) validateRollout() error {
	if s.Rollout.Bake <= 0 || s.Rollout.Poll <= 0 {
		return fmt.Errorf("service %s needs positive rollout.bake and rollout.poll", s.Name)
	}
	if len(s.Rollout.Steps) == 0 {
		return fmt.Errorf("service %s needs rollout.steps", s.Name)
	}
	return nil
}

func (s Service) Policy() analysis.Policy {
	return analysis.Policy{Limits: s.Limits, Bake: s.Rollout.Bake, Poll: s.Rollout.Poll}
}
