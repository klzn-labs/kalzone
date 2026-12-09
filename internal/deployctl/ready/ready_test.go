package ready

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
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

type addresses map[string]string

func (a addresses) Address(_ context.Context, container string) (string, error) {
	ip, ok := a[container]
	if !ok {
		return "", errors.New("no such container")
	}
	return ip, nil
}

func probe(t *testing.T, handler http.HandlerFunc) (Prober, service.Service) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	number, _ := strconv.Atoi(port)
	p := Prober{Addresses: addresses{"api-dev-green": host}, Client: server.Client(), Clock: &fakeClock{}, Timeout: 10 * time.Second, Interval: time.Second}
	return p, service.Service{Name: "api-dev", Port: number, HealthPath: "/ping"}
}

func TestCheckWaitsUntilTheHealthPathAnswers(t *testing.T) {
	calls := 0
	p, svc := probe(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 || r.URL.Path != "/ping" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})

	if err := p.Ready(context.Background(), svc, "green"); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestCheckGivesUpAfterTheTimeoutWithTheLastError(t *testing.T) {
	p, svc := probe(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })

	err := p.Ready(context.Background(), svc, "green")

	if err == nil || !strings.Contains(err.Error(), "ready api-dev-green: status 404") {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckSkipsAServiceWithoutHealthPath(t *testing.T) {
	p, svc := probe(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	svc.HealthPath = ""

	if err := p.Ready(context.Background(), svc, "green"); err != nil {
		t.Fatal(err)
	}
}

func TestCheckFailsWhenTheContainerHasNoAddress(t *testing.T) {
	p, svc := probe(t, func(http.ResponseWriter, *http.Request) {})

	err := p.Ready(context.Background(), svc, "blue")

	if err == nil || !strings.Contains(err.Error(), "ready api-dev-blue") {
		t.Fatalf("err = %v", err)
	}
}
