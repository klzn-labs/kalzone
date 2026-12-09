package state

import (
	"fmt"
	"testing"
	"time"
)

func TestMissingHistoryIsEmpty(t *testing.T) {
	got, err := Store{Dir: t.TempDir()}.History("backend")
	if err != nil || len(got) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestRecordKeepsNewestFirstUpToTheLimit(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	for i := range HistoryLimit + 3 {
		if err := store.Record("backend", Entry{Version: fmt.Sprint(i), At: time.Unix(int64(i), 0).UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.History("backend")
	if err != nil || len(got) != HistoryLimit {
		t.Fatalf("got %d entries, %v", len(got), err)
	}
	if got[0].Version != fmt.Sprint(HistoryLimit+2) || got[HistoryLimit-1].Version != "3" {
		t.Fatalf("first %q, last %q", got[0].Version, got[HistoryLimit-1].Version)
	}
}

func TestDeleteRemovesTheHistoryToo(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	if err := store.Record("api-dev", Entry{Version: "r1"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete("api-dev"); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.History("api-dev"); len(got) != 0 {
		t.Fatalf("history still there: %+v", got)
	}
}
