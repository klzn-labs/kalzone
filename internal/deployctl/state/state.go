package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/atomicfile"
)

type State struct {
	Colour    string    `json:"colour"`
	Image     string    `json:"image"`
	Version   string    `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Store struct {
	Dir string
}

func (s Store) Load(service string) (State, error) {
	raw, err := os.ReadFile(s.path(service))
	if errors.Is(err, os.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	var current State
	return current, json.Unmarshal(raw, &current)
}

func (s Store) Save(service string, next State) error {
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path(service), raw)
}

func (s Store) Delete(service string) error {
	return errors.Join(removeIfPresent(s.path(service)), removeIfPresent(s.historyPath(service)))
}

func removeIfPresent(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s Store) path(service string) string {
	return filepath.Join(s.Dir, service+".json")
}
