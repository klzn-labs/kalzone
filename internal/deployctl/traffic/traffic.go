package traffic

import (
	"context"
	"log"

	"github.com/klzn-labs/kalzone/internal/deployctl/pushgw"
	"github.com/klzn-labs/kalzone/internal/deployctl/router"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
)

type Router interface {
	Route(svc service.Service, weights []router.Weight) error
}

type Pusher interface {
	Traffic(ctx context.Context, service string, shares []pushgw.Share) error
}

type Reporting struct {
	Router Router
	Push   Pusher
	Log    *log.Logger
}

func (r Reporting) Route(svc service.Service, weights []router.Weight) error {
	if err := r.Router.Route(svc, weights); err != nil {
		return err
	}
	if err := r.Push.Traffic(context.Background(), svc.Name, Shares(weights)); err != nil {
		r.Log.Printf("warning: report traffic for %s: %v", svc.Name, err)
	}
	return nil
}

func Shares(weights []router.Weight) []pushgw.Share {
	shares := make([]pushgw.Share, 0, len(router.Colours))
	for _, colour := range router.Colours {
		shares = append(shares, pushgw.Share{Colour: colour, Percent: percentOf(weights, colour)})
	}
	return shares
}

func percentOf(weights []router.Weight, colour string) int {
	for _, w := range weights {
		if w.Colour == colour {
			return w.Percent
		}
	}
	return 0
}
