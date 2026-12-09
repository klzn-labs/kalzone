package remove

import (
	"context"
	"fmt"
	"log"

	"github.com/klzn-labs/kalzone/internal/deployctl/router"
	"github.com/klzn-labs/kalzone/internal/deployctl/runtime"
)

type Routes interface {
	Remove(name string) error
}

type Containers interface {
	ImageOf(ctx context.Context, container string) (string, error)
	Remove(ctx context.Context, container string) error
	RemoveImage(ctx context.Context, id string) (bool, error)
}

type States interface {
	Delete(name string) error
}

type Metrics interface {
	Forget(ctx context.Context, name string) error
}

type Remover struct {
	Routes     Routes
	Containers Containers
	States     States
	Metrics    Metrics
	Log        *log.Logger
}

func (r Remover) Run(ctx context.Context, name string) error {
	r.Log.Printf("%s: removing", name)
	if err := r.Routes.Remove(name); err != nil {
		return fmt.Errorf("remove route: %w", err)
	}
	images, err := r.removeContainers(ctx, name)
	if err != nil {
		return err
	}
	r.removeImages(ctx, images)
	if err := r.States.Delete(name); err != nil {
		return fmt.Errorf("remove state: %w", err)
	}
	if err := r.Metrics.Forget(ctx, name); err != nil {
		r.Log.Printf("%s: metrics kept: %v", name, err)
	}
	r.Log.Printf("%s: removed", name)
	return nil
}

func (r Remover) removeContainers(ctx context.Context, name string) ([]string, error) {
	images := []string{}
	for _, colour := range router.Colours {
		container := router.ColourService(name, colour)
		image, err := r.Containers.ImageOf(ctx, container)
		if err != nil {
			return nil, err
		}
		if err := r.Containers.Remove(ctx, container); err != nil {
			return nil, err
		}
		if image != "" {
			images = append(images, image)
		}
	}
	return images, nil
}

func (r Remover) removeImages(ctx context.Context, images []string) {
	for _, id := range runtime.Unique(images) {
		removed, err := r.Containers.RemoveImage(ctx, id)
		r.Log.Printf("image %s: %s", id, outcome(removed, err))
	}
}

func outcome(removed bool, err error) string {
	if err != nil {
		return "kept: " + err.Error()
	}
	if removed {
		return "removed"
	}
	return "kept: still used"
}
