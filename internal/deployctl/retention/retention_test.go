package retention

import (
	"context"
	"errors"
	"io"
	"log"
	"reflect"
	"testing"
)

type images struct {
	listed  []string
	inUse   map[string]bool
	removed []string
	listErr error
}

func (i *images) Images(context.Context, string) ([]string, error) { return i.listed, i.listErr }

func (i *images) RemoveImage(_ context.Context, id string) (bool, error) {
	if i.inUse[id] {
		return false, nil
	}
	i.removed = append(i.removed, id)
	return true, nil
}

func retain(i *images) Retention {
	return Retention{Images: i, Keep: DefaultKeep, Log: log.New(io.Discard, "", 0)}
}

func TestPruneKeepsTheNewestThreeAndAnythingInUse(t *testing.T) {
	i := &images{listed: []string{"i6", "i5", "i4", "i3", "i2", "i1"}, inUse: map[string]bool{"i2": true}}

	retain(i).Prune(context.Background(), "docker.io/adrianozdp/api@sha256:abc")

	if !reflect.DeepEqual(i.removed, []string{"i3", "i1"}) {
		t.Fatalf("removed = %v", i.removed)
	}
}

func TestPruneLeavesAShortListAlone(t *testing.T) {
	i := &images{listed: []string{"i2", "i1"}}
	retain(i).Prune(context.Background(), "adrianozdp/api:v2")
	if len(i.removed) != 0 {
		t.Fatalf("removed = %v", i.removed)
	}
}

func TestPruneGivesUpQuietlyWhenItCannotList(t *testing.T) {
	i := &images{listErr: errors.New("daemon down")}
	retain(i).Prune(context.Background(), "adrianozdp/api:v2")
	if len(i.removed) != 0 {
		t.Fatalf("removed = %v", i.removed)
	}
}

func TestSurplusNeverRemovesWithoutAKeepCount(t *testing.T) {
	if got := Surplus([]string{"a", "b"}, 0); got != nil {
		t.Fatalf("Surplus = %v", got)
	}
}
