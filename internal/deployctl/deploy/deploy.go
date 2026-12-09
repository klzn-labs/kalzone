package deploy

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/analysis"
	"github.com/klzn-labs/kalzone/internal/deployctl/record"
	"github.com/klzn-labs/kalzone/internal/deployctl/router"
	"github.com/klzn-labs/kalzone/internal/deployctl/runtime"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
	"github.com/klzn-labs/kalzone/internal/deployctl/state"
)

type Store interface {
	Load(service string) (state.State, error)
	Save(service string, next state.State) error
}

type Runtime interface {
	Start(ctx context.Context, r runtime.Release) error
	Stop(ctx context.Context, service, colour string) error
}

type Router interface {
	Route(svc service.Service, weights []router.Weight) error
}

type Readier interface {
	Ready(ctx context.Context, svc service.Service, colour string) error
}

type Smoker interface {
	Check(ctx context.Context, svc service.Service, colour string) error
}

type Watcher interface {
	Watch(ctx context.Context, target string, baseline analysis.Sample, policy analysis.Policy) error
}

type Recorder interface {
	Started(ctx context.Context, e record.Event) record.Marker
	Succeeded(ctx context.Context, m record.Marker, e record.Event)
	RolledBack(ctx context.Context, m record.Marker, e record.Event, f record.Failure)
}

type Pruner interface {
	Prune(ctx context.Context, image string)
}

type Deployer struct {
	Images   Pruner
	Store    Store
	Runtime  Runtime
	Ready    Readier
	Router   Router
	Smoke    Smoker
	Meter    analysis.Measurer
	Gate     Watcher
	Recorder Recorder
	Log      *log.Logger
}

func (d Deployer) Run(ctx context.Context, req Request) error {
	current, err := d.Store.Load(req.Service.Name)
	if err != nil {
		return inStep(StepOther, fmt.Errorf("load state: %w", err))
	}
	p := newPlan(req, current)
	d.Log.Printf("deploying %s %s to %s via %s (stable: %q)", p.Service.Name, p.Version, p.candidate, p.Strategy, p.stable)
	marker := d.Recorder.Started(ctx, p.event())
	if err := d.promote(ctx, p); err != nil {
		return d.rollBack(context.WithoutCancel(ctx), p, marker, err)
	}
	return d.finish(context.WithoutCancel(ctx), p, marker)
}

func (d Deployer) promote(ctx context.Context, p plan) error {
	if p.Service.IsWorker() {
		return d.start(ctx, p)
	}
	if err := d.prepare(ctx, p); err != nil {
		return err
	}
	baseline, err := d.baseline(ctx, p)
	if err != nil {
		return err
	}
	for _, percent := range p.steps {
		if err := d.shift(ctx, p, percent, baseline); err != nil {
			return err
		}
	}
	return nil
}

func (d Deployer) prepare(ctx context.Context, p plan) error {
	if err := d.start(ctx, p); err != nil {
		return err
	}
	if err := d.Router.Route(p.Service, p.weights(0)); err != nil {
		return inStep(StepOther, err)
	}
	return inStep(StepSmoke, d.Smoke.Check(ctx, p.Service, p.candidate))
}

func (d Deployer) start(ctx context.Context, p plan) error {
	if err := d.Runtime.Start(ctx, p.release()); err != nil {
		return inStep(StepStart, err)
	}
	return inStep(StepReady, d.Ready.Ready(ctx, p.Service, p.candidate))
}

func (d Deployer) baseline(ctx context.Context, p plan) (analysis.Sample, error) {
	if p.stable == "" {
		return analysis.Sample{}, nil
	}
	sample, err := d.Meter.Measure(ctx, p.target(p.stable), p.Service.Rollout.Bake)
	return sample, inStep(StepOther, err)
}

func (d Deployer) shift(ctx context.Context, p plan, percent int, baseline analysis.Sample) error {
	d.Log.Printf("%s: shifting %d%% to %s", p.Service.Name, percent, p.candidate)
	if err := d.Router.Route(p.Service, p.weights(percent)); err != nil {
		return inStep(StepOther, err)
	}
	return inStep(StepGate, d.Gate.Watch(ctx, p.target(p.candidate), baseline, p.Service.Policy()))
}

func (d Deployer) rollBack(ctx context.Context, p plan, marker record.Marker, cause error) error {
	d.Log.Printf("%s: rolling back %s: %v", p.Service.Name, p.candidate, cause)
	routeErr := d.restoreRoutes(p)
	stopErr := d.Runtime.Stop(ctx, p.Service.Name, p.candidate)
	d.Recorder.RolledBack(ctx, marker, p.event(), record.Failure{Step: StepOf(cause).String(), Cause: cause})
	return inStep(StepOf(cause), errors.Join(fmt.Errorf("%w: %w", ErrRolledBack, cause), routeErr, stopErr))
}

func (d Deployer) restoreRoutes(p plan) error {
	if p.Service.IsWorker() {
		return nil
	}
	return d.Router.Route(p.Service, p.restored())
}

func (d Deployer) finish(ctx context.Context, p plan, marker record.Marker) error {
	next := p.next()
	next.UpdatedAt = time.Now().UTC()
	if err := d.Store.Save(p.Service.Name, next); err != nil {
		return inStep(StepOther, fmt.Errorf("save state: %w", err))
	}
	d.Recorder.Succeeded(ctx, marker, p.event())
	d.Log.Printf("%s: %s is live on %s", p.Service.Name, p.Version, p.candidate)
	if err := d.stopStable(ctx, p); err != nil {
		return err
	}
	d.prune(ctx, p)
	return nil
}

func (d Deployer) stopStable(ctx context.Context, p plan) error {
	if p.stable == "" {
		return nil
	}
	return d.Runtime.Stop(ctx, p.Service.Name, p.stable)
}

func (d Deployer) prune(ctx context.Context, p plan) {
	if d.Images != nil {
		d.Images.Prune(ctx, p.Image)
	}
}

var ErrRolledBack = errors.New("deploy rolled back")
