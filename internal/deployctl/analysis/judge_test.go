package analysis

import (
	"testing"
	"time"
)

var limits = Limits{
	MinRequests:   30,
	MaxErrorRatio: 0.01,
	ErrorFactor:   2,
	MaxP95:        time.Second,
	LatencyFactor: 1.5,
	LatencySlack:  200 * time.Millisecond,
}

type judgeCase struct {
	name      string
	candidate Sample
	baseline  Sample
	want      Status
}

var noBaseline = Sample{}

var busyBaseline = Sample{Requests: 1000, ErrorRatio: 0.02, P95: time.Second}

var judgeCases = []judgeCase{
	{"too few requests", Sample{Requests: 10, ErrorRatio: 1}, noBaseline, Inconclusive},
	{"healthy without baseline", Sample{Requests: 100, ErrorRatio: 0.005, P95: 500 * time.Millisecond}, noBaseline, Pass},
	{"errors above absolute limit", Sample{Requests: 100, ErrorRatio: 0.02}, noBaseline, Fail},
	{"errors within doubled baseline", Sample{Requests: 100, ErrorRatio: 0.03, P95: time.Second}, busyBaseline, Pass},
	{"errors above doubled baseline", Sample{Requests: 100, ErrorRatio: 0.05, P95: time.Second}, busyBaseline, Fail},
	{"latency above absolute limit", Sample{Requests: 100, P95: 1100 * time.Millisecond}, noBaseline, Fail},
	{"latency within scaled baseline", Sample{Requests: 100, P95: 1400 * time.Millisecond}, busyBaseline, Pass},
	{"latency above scaled baseline", Sample{Requests: 100, P95: 1600 * time.Millisecond}, busyBaseline, Fail},
	{"slack wins for fast baseline", Sample{Requests: 100, P95: 250 * time.Millisecond}, Sample{Requests: 100, P95: 100 * time.Millisecond}, Pass},
}

func TestJudge(t *testing.T) {
	for _, tc := range judgeCases {
		got := Judge(tc.candidate, tc.baseline, limits)
		if got.Status != tc.want {
			t.Errorf("%s: status = %v (%s), want %v", tc.name, got.Status, got.Reason, tc.want)
		}
	}
}

func TestJudgeFailureExplainsTheMetric(t *testing.T) {
	got := Judge(Sample{Requests: 100, ErrorRatio: 0.5}, Sample{}, limits)
	if got.Reason != "error ratio 50.00% above 1.00%" {
		t.Fatalf("reason = %q", got.Reason)
	}
}

func TestLatencyFailureExplainsTheLimit(t *testing.T) {
	baseline := Sample{Requests: 100, P95: 93 * time.Millisecond}
	got := Judge(Sample{Requests: 30, P95: 331 * time.Millisecond}, baseline, limits)
	want := "p95 latency 331ms above limit 293ms (baseline 93ms), 30 requests, 0.00% 5xx"
	if got.Reason != want {
		t.Fatalf("reason = %q", got.Reason)
	}
}
