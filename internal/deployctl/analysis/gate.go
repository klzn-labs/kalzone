package analysis

import (
	"context"
	"errors"
	"log"
	"time"
)

const (
	failStrikes  = 2
	recheckPolls = 2
)

type Policy struct {
	Limits Limits
	Bake   time.Duration
	Poll   time.Duration
}

type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

type Measurer interface {
	Measure(ctx context.Context, target string, window time.Duration) (Sample, error)
}

type Gate struct {
	Meter Measurer
	Clock Clock
	Log   *log.Logger
}

func (g Gate) Watch(ctx context.Context, target string, baseline Sample, policy Policy) error {
	start := g.Clock.Now()
	deadline := start.Add(policy.Bake)
	extended, strikes := false, 0
	for {
		verdict, err := g.poll(ctx, target, baseline, policy, g.since(start, strikes > 0, policy))
		if err != nil {
			return err
		}
		if strikes = g.strike(target, verdict, strikes); strikes >= failStrikes {
			return errors.New(verdict.Reason)
		}
		if g.Clock.Now().Before(deadline) || strikes > 0 {
			continue
		}
		if verdict.Status == Pass || extended {
			return nil
		}
		g.Log.Printf("%s: %s, extending bake", target, verdict.Reason)
		deadline, extended = deadline.Add(policy.Bake), true
	}
}

func (g Gate) strike(target string, verdict Verdict, strikes int) int {
	if verdict.Status != Fail {
		return 0
	}
	if strikes+1 < failStrikes {
		g.Log.Printf("%s: %s, checking once more before rolling back", target, verdict.Reason)
	}
	return strikes + 1
}

func (g Gate) since(start time.Time, recheck bool, policy Policy) func() time.Duration {
	return func() time.Duration {
		if recheck {
			return recheckPolls * policy.Poll
		}
		return max(g.Clock.Now().Sub(start), 3*policy.Poll)
	}
}

func (g Gate) poll(ctx context.Context, target string, baseline Sample, policy Policy, window func() time.Duration) (Verdict, error) {
	if err := g.Clock.Sleep(ctx, policy.Poll); err != nil {
		return Verdict{}, err
	}
	sample, err := g.Meter.Measure(ctx, target, window())
	if err != nil {
		return Verdict{}, err
	}
	verdict := Judge(sample, baseline, policy.Limits)
	g.Log.Printf("%s: %.0f req, %.2f%% 5xx, p95 %s", target, sample.Requests, sample.ErrorRatio*100, sample.P95.Round(time.Millisecond))
	return verdict, nil
}
