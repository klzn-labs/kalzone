package retention

import (
	"context"
	"log"

	"github.com/klzn-labs/kalzone/internal/deployctl/runtime"
)

const DefaultKeep = 3

type Images interface {
	Images(ctx context.Context, repository string) ([]string, error)
	RemoveImage(ctx context.Context, id string) (bool, error)
}

type Retention struct {
	Images Images
	Keep   int
	Log    *log.Logger
}

func (r Retention) Prune(ctx context.Context, image string) {
	repository := runtime.Repository(image)
	ids, err := r.Images.Images(ctx, repository)
	if err != nil {
		r.Log.Printf("images of %s kept: %v", repository, err)
		return
	}
	removed := 0
	for _, id := range Surplus(ids, r.Keep) {
		gone, err := r.Images.RemoveImage(ctx, id)
		if err != nil {
			r.Log.Printf("image %s kept: %v", id, err)
		}
		if gone {
			removed++
		}
	}
	r.Log.Printf("%s: %d old images removed, newest %d kept", repository, removed, r.Keep)
}

func Surplus(newestFirst []string, keep int) []string {
	if keep < 1 || len(newestFirst) <= keep {
		return nil
	}
	return newestFirst[keep:]
}
