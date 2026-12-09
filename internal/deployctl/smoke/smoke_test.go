package smoke

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/service"
)

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	c.now = c.now.Add(d)
	return nil
}

var backend = service.Service{Name: "backend", HealthPath: "/ping"}

func checker(t *testing.T, handler http.HandlerFunc) Checker {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return Checker{URL: server.URL, Client: server.Client(), Clock: &fakeClock{}, Timeout: 10 * time.Second, Interval: time.Second}
}

func TestCheckRetriesUntilRouteIsLive(t *testing.T) {
	calls := 0
	c := checker(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 || r.URL.Path != "/ping" || r.Header.Get("X-Plateful-Color") != "green" || r.Header.Get("X-Plateful-Service") != "backend" {
			w.WriteHeader(http.StatusNotFound)
		}
	})
	if err := c.Check(context.Background(), backend, "green"); err != nil || calls != 3 {
		t.Fatalf("err = %v, calls = %d", err, calls)
	}
}

func TestCheckGivesUpAfterTimeout(t *testing.T) {
	c := checker(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	if err := c.Check(context.Background(), backend, "green"); err == nil {
		t.Fatal("expected error")
	}
}
