package analysis

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func promServer(t *testing.T, respond func(query string) string) Prometheus {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.Write([]byte(respond(r.URL.Query().Get("query"))))
	}))
	t.Cleanup(server.Close)
	return Prometheus{URL: server.URL, Client: server.Client()}
}

func vector(value string) string {
	return `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1,"` + value + `"]}]}}`
}

var scalarCases = []struct {
	name    string
	body    string
	want    float64
	wantErr bool
}{
	{"value", vector("12.5"), 12.5, false},
	{"empty result", `{"status":"success","data":{"resultType":"vector","result":[]}}`, 0, false},
	{"nan", vector("NaN"), 0, false},
	{"inf", vector("+Inf"), 0, false},
	{"error status", `{"status":"error","error":"bad query"}`, 0, true},
	{"garbage", `not json`, 0, true},
}

func TestScalar(t *testing.T) {
	for _, tc := range scalarCases {
		prom := promServer(t, func(string) string { return tc.body })
		got, err := prom.Scalar(context.Background(), "up")
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("%s: got %v, %v; want %v, err=%v", tc.name, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestMeasureQueriesTheTargetService(t *testing.T) {
	prom := promServer(t, func(query string) string {
		switch {
		case !strings.Contains(query, `service="api-green@file"`) || !strings.Contains(query, "[90s]"):
			return `{"status":"error","error":"wrong selector"}`
		case strings.HasPrefix(query, "histogram_quantile"):
			return vector("0.25")
		case strings.Contains(query, `code=~"5.."`):
			return vector("0.1")
		}
		return vector("42")
	})
	got, err := Meter{Prom: prom}.Measure(context.Background(), "api-green@file", 90*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	want := Sample{Requests: 42, ErrorRatio: 0.1, P95: 250 * time.Millisecond}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
