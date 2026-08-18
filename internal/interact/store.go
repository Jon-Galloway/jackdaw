package interact

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// FileExchangeStore persists ExchangeState as one JSON file per
// (runID, stepID), written atomically (temp file + rename) so a crash
// mid-write never leaves a corrupt suspension record.
type FileExchangeStore struct {
	mu  sync.Mutex
	dir string
}

func NewFileExchangeStore(dir string) (*FileExchangeStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("interact: create dir: %w", err)
	}
	return &FileExchangeStore{dir: dir}, nil
}

func (s *FileExchangeStore) path(runID, stepID string) string {
	return filepath.Join(s.dir, fmt.Sprintf("%s__%s.json", runID, stepID))
}

func (s *FileExchangeStore) Load(runID, stepID string) (*ExchangeState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path(runID, stepID))
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("interact: read exchange: %w", err)
	}
	var state ExchangeState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, false, fmt.Errorf("interact: corrupt exchange state: %w", err)
	}
	return &state, true, nil
}

func (s *FileExchangeStore) Save(state *ExchangeState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("interact: marshal exchange: %w", err)
	}
	final := s.path(state.RunID, state.StepID)
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("interact: write exchange: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		return fmt.Errorf("interact: commit exchange: %w", err)
	}
	return nil
}

func (s *FileExchangeStore) Delete(runID, stepID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := os.Remove(s.path(runID, stepID))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("interact: delete exchange: %w", err)
	}
	return nil
}
