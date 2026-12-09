package traffic

import (
	"context"
	"errors"
	"io"
	"log"
	"reflect"
	"testing"

	"github.com/klzn-labs/kalzone/internal/deployctl/pushgw"
	"github.com/klzn-labs/kalzone/internal/deployctl/router"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
)

type fakeRouter struct{ err error }

func (f fakeRouter) Route(service.Service, []router.Weight) error { return f.err }

type fakePusher struct {
	service string
	shares  []pushgw.Share
	err     error
}

func (f *fakePusher) Traffic(_ context.Context, service string, shares []pushgw.Share) error {
	f.service, f.shares = service, shares
	return f.err
}

func reporting(routeErr, pushErr error) (Reporting, *fakePusher) {
	push := &fakePusher{err: pushErr}
	return Reporting{Router: fakeRouter{routeErr}, Push: push, Log: log.New(io.Discard, "", 0)}, push
}

func TestRouteReportsEveryColour(t *testing.T) {
	r, push := reporting(nil, nil)
	if err := r.Route(service.Service{Name: "api-prod"}, []router.Weight{{Colour: "green", Percent: 25}}); err != nil {
		t.Fatal(err)
	}
	want := []pushgw.Share{{Colour: "blue", Percent: 0}, {Colour: "green", Percent: 25}}
	if push.service != "api-prod" || !reflect.DeepEqual(push.shares, want) {
		t.Fatalf("pushed %s %+v", push.service, push.shares)
	}
}

func TestRouteWithoutWeightsReportsZeroTraffic(t *testing.T) {
	r, push := reporting(nil, nil)
	if err := r.Route(service.Service{Name: "api-prod"}, nil); err != nil {
		t.Fatal(err)
	}
	want := []pushgw.Share{{Colour: "blue", Percent: 0}, {Colour: "green", Percent: 0}}
	if !reflect.DeepEqual(push.shares, want) {
		t.Fatalf("pushed %+v", push.shares)
	}
}

func TestRouteFailureIsNotReported(t *testing.T) {
	r, push := reporting(errors.New("disk full"), nil)
	if err := r.Route(service.Service{Name: "api-prod"}, nil); err == nil {
		t.Fatal("expected error")
	}
	if push.service != "" {
		t.Fatal("reported a route that failed")
	}
}

func TestPushFailureDoesNotFailTheRoute(t *testing.T) {
	r, _ := reporting(nil, errors.New("pushgateway down"))
	if err := r.Route(service.Service{Name: "api-prod"}, nil); err != nil {
		t.Fatal(err)
	}
}
