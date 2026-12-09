package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/atomicfile"
)

const HistoryLimit = 20

type Entry struct {
	At       time.Time `json:"at"`
	Version  string    `json:"version"`
	Outcome  string    `json:"outcome"`
	Step     string    `json:"step,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Strategy string    `json:"strategy"`
	Colour   string    `json:"colour"`
	RunURL   string    `json:"run_url,omitempty"`
}

func (s Store) History(service string) ([]Entry, error) {
	raw, err := os.ReadFile(s.historyPath(service))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []Entry
	return entries, json.Unmarshal(raw, &entries)
}

func (s Store) Record(service string, entry Entry) error {
	entries, err := s.History(service)
	if err != nil {
		return err
	}
	entries = append([]Entry{entry}, entries...)
	raw, err := json.MarshalIndent(entries[:min(len(entries), HistoryLimit)], "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(s.historyPath(service), raw)
}

func (s Store) historyPath(service string) string {
	return filepath.Join(s.Dir, service+".history.json")
}
