package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/analysis"
	"github.com/klzn-labs/kalzone/internal/deployctl/record"
	"github.com/klzn-labs/kalzone/internal/deployctl/router"
	"github.com/klzn-labs/kalzone/internal/deployctl/runtime"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
	"github.com/klzn-labs/kalzone/internal/deployctl/state"
)

type world struct {
	current   state.State
	saved     []state.State
	started   []runtime.Release
	stopped   []string
	routes    [][]router.Weight
	watched   []string
	outcomes  []string
	failAtPct int
	failStart bool
	failSmoke bool
	failReady bool
	readied   []string
	failLoad  bool
	cancel    context.CancelFunc
	pruned    []string
	failures  []string
	previous  string
}

func (w *world) Prune(_ context.Context, image string) {
	w.pruned = append(w.pruned, image)
}

func (w *world) Load(string) (state.State, error) {
	if w.failLoad {
		return state.State{}, errors.New("state file unreadable")
	}
	return w.current, nil
}

func (w *world) Save(_ string, next state.State) error {
	w.saved = append(w.saved, next)
	return nil
}

func (w *world) Start(_ context.Context, r runtime.Release) error {
	w.started = append(w.started, r)
	if w.failStart {
		return errors.New("container unhealthy")
	}
	return nil
}

func (w *world) Stop(ctx context.Context, _, colour string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	w.stopped = append(w.stopped, colour)
	return nil
}

func (w *world) Route(_ service.Service, weights []router.Weight) error {
	w.routes = append(w.routes, weights)
	return nil
}

func (w *world) Ready(_ context.Context, _ service.Service, colour string) error {
	w.readied = append(w.readied, colour)
	if w.failReady {
		return errors.New("ready backend-green: status 503")
	}
	return nil
}

func (w *world) Check(context.Context, service.Service, string) error {
	if w.failSmoke {
		return errors.New("smoke backend-green: status 502")
	}
	return nil
}

func (w *world) Measure(context.Context, string, time.Duration) (analysis.Sample, error) {
	return analysis.Sample{Requests: 100}, nil
}

func (w *world) Watch(ctx context.Context, target string, _ analysis.Sample, _ analysis.Policy) error {
	w.watched = append(w.watched, target)
	if w.cancel != nil && len(w.watched) == 2 {
		w.cancel()
		return ctx.Err()
	}
	if last := w.routes[len(w.routes)-1]; candidatePercent(last) == w.failAtPct {
		return errors.New("error ratio 50.00% above 1.00%")
	}
	return nil
}

func candidatePercent(weights []router.Weight) int {
	return weights[len(weights)-1].Percent
}

func (w *world) Started(context.Context, record.Event) record.Marker {
	w.outcomes = append(w.outcomes, "started")
	return record.Marker{AnnotationID: 7}
}

func (w *world) Succeeded(_ context.Context, m record.Marker, e record.Event) {
	w.outcomes = append(w.outcomes, fmt.Sprintf("succeeded %d %s", m.AnnotationID, e.Colour))
}

func (w *world) RolledBack(_ context.Context, m record.Marker, e record.Event, f record.Failure) {
	w.outcomes = append(w.outcomes, fmt.Sprintf("rolled back %d %s: %v", m.AnnotationID, e.Colour, f.Cause))
	w.failures = append(w.failures, f.Step)
	w.previous = e.Previous
}

func (w *world) deployer() Deployer {
	return Deployer{Images: w, Store: w, Runtime: w, Ready: w, Router: w, Smoke: w, Meter: w, Gate: w, Recorder: w, Log: log.New(io.Discard, "", 0)}
}
