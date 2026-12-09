package deploy

import (
	"fmt"

	"github.com/klzn-labs/kalzone/internal/deployctl/record"
	"github.com/klzn-labs/kalzone/internal/deployctl/router"
	"github.com/klzn-labs/kalzone/internal/deployctl/runtime"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
	"github.com/klzn-labs/kalzone/internal/deployctl/state"
)

type Strategy string

const (
	Canary    Strategy = "canary"
	BlueGreen Strategy = "bluegreen"
)

func ParseStrategy(raw string) (Strategy, error) {
	switch Strategy(raw) {
	case Canary, BlueGreen:
		return Strategy(raw), nil
	}
	return "", fmt.Errorf("unknown strategy %q (want canary or bluegreen)", raw)
}

type Request struct {
	Service     service.Service
	Image       string
	Version     string
	ConfigFile  string
	SecretsFile string
	Strategy    Strategy
}

type plan struct {
	Request
	candidate string
	stable    string
	previous  string
	steps     []int
}

func newPlan(req Request, current state.State) plan {
	p := plan{Request: req, stable: current.Colour, previous: current.Version, candidate: other(current.Colour)}
	p.steps = []int{100}
	if req.Strategy == Canary && p.stable != "" {
		p.steps = withFullShift(req.Service.Rollout.Steps)
	}
	return p
}

func other(colour string) string {
	if colour == "blue" {
		return "green"
	}
	return "blue"
}

func withFullShift(steps []int) []int {
	if len(steps) > 0 && steps[len(steps)-1] >= 100 {
		return steps
	}
	return append(append([]int{}, steps...), 100)
}

func (p plan) weights(percent int) []router.Weight {
	candidate := router.Weight{Colour: p.candidate, Percent: percent}
	if p.stable == "" {
		return []router.Weight{candidate}
	}
	return []router.Weight{{Colour: p.stable, Percent: 100 - percent}, candidate}
}

func (p plan) restored() []router.Weight {
	if p.stable == "" {
		return nil
	}
	return []router.Weight{{Colour: p.stable, Percent: 100}}
}

func (p plan) target(colour string) string {
	return router.ColourService(p.Service.Name, colour) + "@file"
}

func (p plan) release() runtime.Release {
	return runtime.Release{
		Service:     p.Service,
		Colour:      p.candidate,
		Image:       p.Image,
		Version:     p.Version,
		ConfigFile:  p.ConfigFile,
		SecretsFile: p.SecretsFile,
	}
}

func (p plan) event() record.Event {
	return record.Event{Service: p.Service.Name, Version: p.Version, Previous: p.previous, Colour: p.candidate, Strategy: string(p.Strategy)}
}

func (p plan) next() state.State {
	return state.State{Colour: p.candidate, Image: p.Image, Version: p.Version}
}
