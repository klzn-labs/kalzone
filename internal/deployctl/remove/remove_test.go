package remove

import (
	"context"
	"errors"
	"io"
	"log"
	"reflect"
	"testing"
)

type host struct {
	steps       []string
	images      map[string]string
	inUse       map[string]bool
	failRoute   bool
	failMetrics bool
}

func (h *host) Remove(name string) error {
	if h.failRoute {
		return errors.New("read-only file system")
	}
	h.steps = append(h.steps, "route "+name)
	return nil
}

func (h *host) Delete(name string) error {
	h.steps = append(h.steps, "state "+name)
	return nil
}

func (h *host) Forget(_ context.Context, name string) error {
	if h.failMetrics {
		return errors.New("pushgateway down")
	}
	h.steps = append(h.steps, "metrics "+name)
	return nil
}

type containers struct{ h *host }

func (c containers) ImageOf(_ context.Context, container string) (string, error) {
	return c.h.images[container], nil
}

func (c containers) Remove(_ context.Context, container string) error {
	c.h.steps = append(c.h.steps, "container "+container)
	return nil
}

func (c containers) RemoveImage(_ context.Context, id string) (bool, error) {
	if c.h.inUse[id] {
		return false, nil
	}
	c.h.steps = append(c.h.steps, "image "+id)
	return true, nil
}

func remover(h *host) Remover {
	return Remover{Routes: h, Containers: containers{h}, States: h, Metrics: h, Log: log.New(io.Discard, "", 0)}
}

func TestRunStopsTrafficFirstThenRemovesEverythingOnce(t *testing.T) {
	h := &host{images: map[string]string{"api-dev-blue": "sha256:1", "api-dev-green": "sha256:1"}}

	if err := remover(h).Run(context.Background(), "api-dev"); err != nil {
		t.Fatal(err)
	}

	want := []string{"route api-dev", "container api-dev-blue", "container api-dev-green", "image sha256:1", "state api-dev", "metrics api-dev"}
	if !reflect.DeepEqual(h.steps, want) {
		t.Fatalf("steps = %v", h.steps)
	}
}

func TestRunKeepsImagesOtherContainersUse(t *testing.T) {
	h := &host{images: map[string]string{"worker-prod-green": "sha256:shared"}, inUse: map[string]bool{"sha256:shared": true}}

	if err := remover(h).Run(context.Background(), "worker-prod"); err != nil {
		t.Fatal(err)
	}

	for _, step := range h.steps {
		if step == "image sha256:shared" {
			t.Fatal("removed an image another container uses")
		}
	}
}

func TestRunOnAnAlreadyRemovedWorkloadSucceeds(t *testing.T) {
	h := &host{images: map[string]string{}}
	if err := remover(h).Run(context.Background(), "hello-dev"); err != nil {
		t.Fatal(err)
	}
}

func TestRunStopsWhenTheRouteCannotBeRemoved(t *testing.T) {
	h := &host{failRoute: true}
	if err := remover(h).Run(context.Background(), "api-dev"); err == nil {
		t.Fatal("expected an error")
	}
	if len(h.steps) != 0 {
		t.Fatalf("went on after the route failed: %v", h.steps)
	}
}

func TestRunSucceedsWhenOnlyTheMetricsAreLeft(t *testing.T) {
	h := &host{failMetrics: true}
	if err := remover(h).Run(context.Background(), "api-dev"); err != nil {
		t.Fatal(err)
	}
}
