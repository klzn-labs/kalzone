package state

import (
	"path/filepath"
	"testing"
	"time"
)

func TestMissingStateIsEmpty(t *testing.T) {
	got, err := Store{Dir: t.TempDir()}.Load("backend")
	if err != nil || got != (State{}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestSaveThenLoad(t *testing.T) {
	store := Store{Dir: filepath.Join(t.TempDir(), "nested")}
	want := State{Colour: "green", Image: "img:abc", Version: "abc+cfg.1", UpdatedAt: time.Date(2026, 9, 24, 0, 0, 0, 0, time.UTC)}
	if err := store.Save("backend", want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load("backend")
	if err != nil || got != want {
		t.Fatalf("got %+v, %v; want %+v", got, err, want)
	}
}

func TestDeleteRemovesTheStateAndToleratesItMissing(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.Save("api-dev", State{Colour: "blue"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("api-dev"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Load("api-dev"); got.Colour != "" {
		t.Fatalf("state still there: %+v", got)
	}
	if err := s.Delete("api-dev"); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}
