package smoke

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/analysis"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
)

type Checker struct {
	URL      string
	Client   *http.Client
	Clock    analysis.Clock
	Timeout  time.Duration
	Interval time.Duration
}

func (c Checker) Check(ctx context.Context, svc service.Service, colour string) error {
	deadline := c.Clock.Now().Add(c.Timeout)
	for {
		err := c.probe(ctx, svc, colour)
		if err == nil || !c.Clock.Now().Before(deadline) {
			return err
		}
		if err := c.Clock.Sleep(ctx, c.Interval); err != nil {
			return err
		}
	}
}

func (c Checker) probe(ctx context.Context, svc service.Service, colour string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+svc.HealthPath, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Plateful-Service", svc.Name)
	req.Header.Set("X-Plateful-Color", colour)
	resp, err := c.Client.Do(req)
	if err != nil {
		return fmt.Errorf("smoke %s-%s: %w", svc.Name, colour, err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("smoke %s-%s: status %d", svc.Name, colour, resp.StatusCode)
	}
	return nil
}
