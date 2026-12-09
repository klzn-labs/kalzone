package ready

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/analysis"
	"github.com/klzn-labs/kalzone/internal/deployctl/router"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
)

type Addresses interface {
	Address(ctx context.Context, container string) (string, error)
}

type Prober struct {
	Addresses Addresses
	Client    *http.Client
	Clock     analysis.Clock
	Timeout   time.Duration
	Interval  time.Duration
}

func (p Prober) Ready(ctx context.Context, svc service.Service, colour string) error {
	if svc.HealthPath == "" {
		return nil
	}
	container := router.ColourService(svc.Name, colour)
	deadline := p.Clock.Now().Add(p.Timeout)
	for {
		err := p.probe(ctx, svc, container)
		if err == nil {
			return nil
		}
		if !p.Clock.Now().Before(deadline) {
			return fmt.Errorf("ready %s: %w", container, err)
		}
		if err := p.Clock.Sleep(ctx, p.Interval); err != nil {
			return fmt.Errorf("ready %s: %w", container, err)
		}
	}
}

func (p Prober) probe(ctx context.Context, svc service.Service, container string) error {
	ip, err := p.Addresses.Address(ctx, container)
	if err != nil {
		return err
	}
	url := "http://" + net.JoinHostPort(ip, strconv.Itoa(svc.Port)) + svc.HealthPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}
