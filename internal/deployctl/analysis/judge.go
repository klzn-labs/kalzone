package analysis

import (
	"fmt"
	"time"
)

type Limits struct {
	MinRequests   float64       `yaml:"min_requests"`
	MaxErrorRatio float64       `yaml:"max_error_ratio"`
	ErrorFactor   float64       `yaml:"error_factor"`
	MaxP95        time.Duration `yaml:"max_p95"`
	LatencyFactor float64       `yaml:"latency_factor"`
	LatencySlack  time.Duration `yaml:"latency_slack"`
}

type Sample struct {
	Requests   float64
	ErrorRatio float64
	P95        time.Duration
}

type Status int

const (
	Inconclusive Status = iota
	Pass
	Fail
)

type Verdict struct {
	Status Status
	Reason string
}

func Judge(candidate, baseline Sample, limits Limits) Verdict {
	if candidate.Requests < limits.MinRequests {
		return Verdict{Status: Inconclusive, Reason: fmt.Sprintf("only %.0f requests", candidate.Requests)}
	}
	if limit := errorLimit(baseline, limits); candidate.ErrorRatio > limit {
		return failure("error ratio %.2f%% above %.2f%%", candidate.ErrorRatio*100, limit*100)
	}
	if limit := latencyLimit(baseline, limits); candidate.P95 > limit {
		return failure("p95 latency %s above limit %s (%s), %.0f requests, %.2f%% 5xx",
			ms(candidate.P95), ms(limit), basis(baseline, limits), candidate.Requests, candidate.ErrorRatio*100)
	}
	return Verdict{Status: Pass}
}

func errorLimit(baseline Sample, limits Limits) float64 {
	if baseline.Requests < limits.MinRequests {
		return limits.MaxErrorRatio
	}
	return max(limits.MaxErrorRatio, baseline.ErrorRatio*limits.ErrorFactor)
}

func latencyLimit(baseline Sample, limits Limits) time.Duration {
	if baseline.Requests < limits.MinRequests {
		return limits.MaxP95
	}
	scaled := time.Duration(float64(baseline.P95) * limits.LatencyFactor)
	return max(scaled, baseline.P95+limits.LatencySlack)
}

func basis(baseline Sample, limits Limits) string {
	if baseline.Requests < limits.MinRequests {
		return "fixed limit, too little baseline traffic"
	}
	return "baseline " + ms(baseline.P95)
}

func ms(d time.Duration) string {
	return d.Round(time.Millisecond).String()
}

func failure(format string, args ...any) Verdict {
	return Verdict{Status: Fail, Reason: fmt.Sprintf(format, args...)}
}
