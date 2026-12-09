package record

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/grafana"
	"github.com/klzn-labs/kalzone/internal/deployctl/pushgw"
	"github.com/klzn-labs/kalzone/internal/deployctl/state"
)

const reasonLimit = 200

type Event struct {
	Service  string
	Version  string
	Previous string
	Colour   string
	Strategy string
}

type Failure struct {
	Step  string
	Cause error
}

type Marker struct {
	AnnotationID int64
	Start        time.Time
}

type Annotator interface {
	Create(ctx context.Context, a grafana.Annotation) (int64, error)
	Update(ctx context.Context, id int64, a grafana.Annotation) error
}

type Pusher interface {
	Deployed(ctx context.Context, r pushgw.Release) error
	RolledBack(ctx context.Context, r pushgw.Rollback) error
}

type History interface {
	Record(service string, entry state.Entry) error
}

type Recorder struct {
	Grafana Annotator
	Push    Pusher
	History History
	Now     func() time.Time
	RunURL  string
	Log     *log.Logger
}

func (r Recorder) Started(ctx context.Context, e Event) Marker {
	start := r.Now()
	id, err := r.Grafana.Create(ctx, grafana.Annotation{
		Time: grafana.Millis(start),
		Tags: e.tags("deploy"),
		Text: r.text(e, "deploying"),
	})
	r.warn(err)
	return Marker{AnnotationID: id, Start: start}
}

func (r Recorder) Succeeded(ctx context.Context, m Marker, e Event) {
	r.closeRegion(ctx, m, e, "deployed")
	r.warn(r.Push.Deployed(ctx, e.release()))
	r.warn(r.History.Record(e.Service, r.entry(e, "deployed", Failure{})))
}

func (r Recorder) RolledBack(ctx context.Context, m Marker, e Event, f Failure) {
	r.closeRegion(ctx, m, e, "rolled back")
	now := r.Now()
	_, err := r.Grafana.Create(ctx, grafana.Annotation{
		Time: grafana.Millis(now),
		Tags: e.tags("rollback"),
		Text: r.text(e, "ROLLED BACK: "+f.Cause.Error()),
	})
	r.warn(err)
	r.warn(r.Push.RolledBack(ctx, r.rollback(e, f, now)))
	r.warn(r.History.Record(e.Service, r.entry(e, "rolled_back", f)))
}

func (r Recorder) rollback(e Event, f Failure, at time.Time) pushgw.Rollback {
	return pushgw.Rollback{
		Service: e.Service, Version: e.Version, Previous: e.Previous, Strategy: e.Strategy,
		Step: f.Step, Reason: f.reason(), RunURL: r.RunURL, At: at,
	}
}

func (r Recorder) entry(e Event, outcome string, f Failure) state.Entry {
	return state.Entry{
		At: r.Now().UTC(), Version: e.Version, Outcome: outcome, Step: f.Step, Reason: f.reason(),
		Strategy: e.Strategy, Colour: e.Colour, RunURL: r.RunURL,
	}
}

func (f Failure) reason() string {
	if f.Cause == nil {
		return ""
	}
	line := []rune(strings.Join(strings.Fields(f.Cause.Error()), " "))
	if len(line) <= reasonLimit {
		return string(line)
	}
	return string(line[:reasonLimit-1]) + "…"
}

func (r Recorder) closeRegion(ctx context.Context, m Marker, e Event, outcome string) {
	if m.AnnotationID == 0 {
		return
	}
	r.warn(r.Grafana.Update(ctx, m.AnnotationID, grafana.Annotation{
		Time:    grafana.Millis(m.Start),
		TimeEnd: grafana.Millis(r.Now()),
		Tags:    e.tags("deploy"),
		Text:    r.text(e, outcome),
	}))
}

func (r Recorder) text(e Event, outcome string) string {
	text := fmt.Sprintf("%s %s %s (%s, %s)", e.Service, e.Version, outcome, e.Strategy, e.Colour)
	if r.RunURL == "" {
		return text
	}
	return fmt.Sprintf(`%s <a href="%s">run</a>`, text, r.RunURL)
}

func (r Recorder) warn(err error) {
	if err != nil {
		r.Log.Printf("warning: %v", err)
	}
}

func (e Event) tags(extra ...string) []string {
	return append([]string{e.Service, e.Strategy}, extra...)
}

func (e Event) release() pushgw.Release {
	return pushgw.Release{Service: e.Service, Version: e.Version, Colour: e.Colour, Strategy: e.Strategy}
}
