package deploy

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/router"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
	"github.com/klzn-labs/kalzone/internal/deployctl/state"
)

var backend = service.Service{
	Name:    "backend",
	Rollout: service.Rollout{Steps: []int{5, 25, 50}, Bake: time.Minute, Poll: time.Second},
}

func request(strategy Strategy) Request {
	return Request{Service: backend, Image: "img:new", Version: "new+cfg.1", Strategy: strategy}
}

func blueLive() state.State {
	return state.State{Colour: "blue", Image: "img:old", Version: "old"}
}

func split(blue, green int) []router.Weight {
	return []router.Weight{{Colour: "blue", Percent: blue}, {Colour: "green", Percent: green}}
}

func TestCanaryShiftsStepByStep(t *testing.T) {
	w := &world{current: blueLive(), failAtPct: -1}
	if err := w.deployer().Run(context.Background(), request(Canary)); err != nil {
		t.Fatal(err)
	}
	want := [][]router.Weight{split(100, 0), split(95, 5), split(75, 25), split(50, 50), split(0, 100)}
	if !reflect.DeepEqual(w.routes, want) {
		t.Fatalf("routes = %v", w.routes)
	}
	if len(w.watched) != 4 || w.watched[0] != "backend-green@file" {
		t.Fatalf("watched = %v", w.watched)
	}
	assertStopped(t, w, "blue")
	if len(w.saved) != 1 || w.saved[0].Colour != "green" || w.saved[0].Image != "img:new" {
		t.Fatalf("saved = %+v", w.saved)
	}
	assertOutcomes(t, w, "started", "succeeded 7 green")
}

func TestCanaryRollsBackOnFailedStep(t *testing.T) {
	w := &world{current: blueLive(), failAtPct: 25}
	err := w.deployer().Run(context.Background(), request(Canary))
	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v, want ErrRolledBack", err)
	}
	last := w.routes[len(w.routes)-1]
	if !reflect.DeepEqual(last, []router.Weight{{Colour: "blue", Percent: 100}}) {
		t.Fatalf("last route = %v", last)
	}
	assertStopped(t, w, "green")
	if len(w.saved) != 0 {
		t.Fatalf("state saved on rollback: %+v", w.saved)
	}
	assertOutcomes(t, w, "started", "rolled back 7 green: error ratio 50.00% above 1.00%")
	if !reflect.DeepEqual(w.failures, []string{"gate"}) || w.previous != "old" {
		t.Fatalf("failures = %v, previous = %q", w.failures, w.previous)
	}
}

func TestFirstDeployGoesStraightToFullTraffic(t *testing.T) {
	w := &world{failAtPct: -1}
	if err := w.deployer().Run(context.Background(), request(Canary)); err != nil {
		t.Fatal(err)
	}
	want := [][]router.Weight{{{Colour: "blue", Percent: 0}}, {{Colour: "blue", Percent: 100}}}
	if !reflect.DeepEqual(w.routes, want) {
		t.Fatalf("routes = %v", w.routes)
	}
	assertStopped(t, w)
	if w.saved[0].Colour != "blue" {
		t.Fatalf("saved = %+v", w.saved)
	}
}

func TestFailedFirstDeployRemovesTheRoute(t *testing.T) {
	w := &world{failAtPct: 100}
	if err := w.deployer().Run(context.Background(), request(Canary)); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v", err)
	}
	if last := w.routes[len(w.routes)-1]; last != nil {
		t.Fatalf("last route = %v, want none", last)
	}
	assertStopped(t, w, "blue")
}

func TestBlueGreenSwitchesAtOnce(t *testing.T) {
	w := &world{current: state.State{Colour: "green"}, failAtPct: -1}
	if err := w.deployer().Run(context.Background(), request(BlueGreen)); err != nil {
		t.Fatal(err)
	}
	want := [][]router.Weight{
		{{Colour: "green", Percent: 100}, {Colour: "blue", Percent: 0}},
		{{Colour: "green", Percent: 0}, {Colour: "blue", Percent: 100}},
	}
	if !reflect.DeepEqual(w.routes, want) {
		t.Fatalf("routes = %v", w.routes)
	}
	assertStopped(t, w, "green")
}

func TestCancelledDeployStillRollsBack(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	w := &world{current: blueLive(), failAtPct: -1, cancel: cancel}
	err := w.deployer().Run(ctx, request(Canary))
	if !errors.Is(err, ErrRolledBack) || !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	assertStopped(t, w, "green")
	if last := w.routes[len(w.routes)-1]; !reflect.DeepEqual(last, []router.Weight{{Colour: "blue", Percent: 100}}) {
		t.Fatalf("last route = %v", last)
	}
}

var worker = service.Service{Name: "worker", Kind: service.Worker, Command: "./worker"}

func workerRequest() Request {
	return Request{Service: worker, Image: "img:new", Version: "new", Strategy: BlueGreen}
}

func TestWorkerSwapsColoursWithoutRouting(t *testing.T) {
	w := &world{current: blueLive(), failAtPct: -1}
	if err := w.deployer().Run(context.Background(), workerRequest()); err != nil {
		t.Fatal(err)
	}
	if len(w.routes) != 0 || len(w.watched) != 0 {
		t.Fatalf("routes = %v, watched = %v", w.routes, w.watched)
	}
	if len(w.started) != 1 || w.started[0].Colour != "green" {
		t.Fatalf("started = %+v", w.started)
	}
	assertStopped(t, w, "blue")
	assertOutcomes(t, w, "started", "succeeded 7 green")
}

func TestUnhealthyWorkerKeepsTheStableColour(t *testing.T) {
	w := &world{current: blueLive(), failAtPct: -1, failStart: true}
	if err := w.deployer().Run(context.Background(), workerRequest()); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v", err)
	}
	if len(w.routes) != 0 || len(w.saved) != 0 {
		t.Fatalf("routes = %v, saved = %+v", w.routes, w.saved)
	}
	assertStopped(t, w, "green")
}

func TestParseStrategy(t *testing.T) {
	for _, raw := range []string{"canary", "bluegreen"} {
		if got, err := ParseStrategy(raw); err != nil || string(got) != raw {
			t.Fatalf("ParseStrategy(%q) = %v, %v", raw, got, err)
		}
	}
	if _, err := ParseStrategy("yolo"); err == nil {
		t.Fatal("expected error")
	}
}

func TestStepsAlwaysEndAtFullTraffic(t *testing.T) {
	cases := map[string]struct{ in, want []int }{
		"appends":  {[]int{10, 50}, []int{10, 50, 100}},
		"keeps":    {[]int{10, 100}, []int{10, 100}},
		"no alias": {[]int{10}, []int{10, 100}},
	}
	for name, tc := range cases {
		got := withFullShift(tc.in)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func assertStopped(t *testing.T, w *world, colours ...string) {
	t.Helper()
	if len(colours) == 0 && len(w.stopped) == 0 {
		return
	}
	if !reflect.DeepEqual(w.stopped, colours) {
		t.Fatalf("stopped = %v, want %v", w.stopped, colours)
	}
}

func assertOutcomes(t *testing.T, w *world, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(w.outcomes, want) {
		t.Fatalf("outcomes = %q, want %q", w.outcomes, want)
	}
}

func TestASuccessfulDeployPrunesOldImagesAfterStoppingTheStableColour(t *testing.T) {
	w := &world{current: blueLive(), failAtPct: -1}
	if err := w.deployer().Run(context.Background(), request(BlueGreen)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(w.pruned, []string{"img:new"}) {
		t.Fatalf("pruned = %v", w.pruned)
	}
	if !reflect.DeepEqual(w.stopped, []string{"blue"}) {
		t.Fatalf("stopped = %v", w.stopped)
	}
}

func TestARolledBackDeployPrunesNothing(t *testing.T) {
	w := &world{current: blueLive(), failAtPct: 5}
	if err := w.deployer().Run(context.Background(), request(Canary)); err == nil {
		t.Fatal("expected a rollback")
	}
	if len(w.pruned) != 0 {
		t.Fatalf("pruned = %v", w.pruned)
	}
}
