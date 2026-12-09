package deploy

import (
	"context"
	"testing"

	"github.com/klzn-labs/kalzone/internal/deployctl/service"
)

func TestEachFailureNamesItsStep(t *testing.T) {
	cases := map[string]struct {
		world *world
		want  Step
	}{
		"start": {&world{current: blueLive(), failAtPct: -1, failStart: true}, StepStart},
		"smoke": {&world{current: blueLive(), failAtPct: -1, failSmoke: true}, StepSmoke},
		"ready": {&world{current: blueLive(), failAtPct: -1, failReady: true}, StepReady},
		"gate":  {&world{current: blueLive(), failAtPct: 25}, StepGate},
		"state": {&world{failAtPct: -1, failLoad: true}, StepOther},
	}
	for name, c := range cases {
		err := c.world.deployer().Run(context.Background(), request(Canary))
		if got := StepOf(err); got != c.want {
			t.Errorf("%s: step = %v, want %v (err %v)", name, got, c.want, err)
		}
	}
}

func TestAWorkerThatDoesNotStartFailsTheStartStep(t *testing.T) {
	w := &world{current: blueLive(), failAtPct: -1, failStart: true}
	worker := request(BlueGreen)
	worker.Service.Kind = service.Worker

	if got := StepOf(w.deployer().Run(context.Background(), worker)); got != StepStart {
		t.Fatalf("step = %v", got)
	}
}

func TestNoErrorHasNoStep(t *testing.T) {
	if got := StepOf(nil); got != StepNone {
		t.Fatalf("step = %v", got)
	}
}

func TestAWorkerIsCheckedForReadinessToo(t *testing.T) {
	w := &world{current: blueLive(), failAtPct: -1, failReady: true}
	worker := request(BlueGreen)
	worker.Service.Kind = service.Worker

	err := w.deployer().Run(context.Background(), worker)

	if StepOf(err) != StepReady || len(w.readied) != 1 {
		t.Fatalf("step = %v, readied = %v", StepOf(err), w.readied)
	}
	assertStopped(t, w, "green")
}
