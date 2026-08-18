// Package eventlog is the agent's append-only, replayable record of what
// happened in a run (spec 001, FR-003/004; Constitution Art. VI). Each
// run gets one gapless, ordered sequence of events. Fields named as
// sensitive by the caller are stored encrypted at rest; callers doing
// display (the CLI transcript) redact them, while internal replay
// decrypts transparently.
package eventlog

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type Kind string

const (
	KindRunStarted      Kind = "run_started"
	KindStepEntered     Kind = "step_entered"
	KindToolInvoked     Kind = "tool_invoked"
	KindToolCompleted   Kind = "tool_completed"
	KindStateWritten    Kind = "state_written"
	KindFillRequested   Kind = "fill_requested"
	KindPromptPlayed    Kind = "prompt_played"
	KindAnswerCaptured  Kind = "answer_captured"
	KindFieldConfirmed  Kind = "field_confirmed"
	KindExchangeResumed Kind = "exchange_resumed"
	KindFillCompleted   Kind = "fill_completed"
	KindStepCompleted   Kind = "step_completed"
	KindStepFailed      Kind = "step_failed"
	KindRunFinished     Kind = "run_finished"
)

const redactedPlaceholder = "«redacted:%s»"

// Redacted renders a display-safe placeholder for a sensitive field.
func Redacted(field string) string {
	return fmt.Sprintf(redactedPlaceholder, field)
}

// Event is one immutable record in a run's log.
type Event struct {
	RunID     string         `json:"run_id"`
	Seq       int            `json:"seq"`
	Timestamp time.Time      `json:"timestamp"`
	Kind      Kind           `json:"kind"`
	Payload   map[string]any `json:"payload"`
	Sensitive []string       `json:"sensitive,omitempty"`
}

// Redact returns a copy of the event's payload with sensitive fields
// replaced by display placeholders. Used only for human-facing output
// (e.g. `jackdaw transcript`) — never for replay.
func (e Event) Redact() map[string]any {
	if len(e.Sensitive) == 0 {
		return e.Payload
	}
	sensitive := make(map[string]bool, len(e.Sensitive))
	for _, k := range e.Sensitive {
		sensitive[k] = true
	}
	out := make(map[string]any, len(e.Payload))
	for k, v := range e.Payload {
		if sensitive[k] {
			out[k] = Redacted(k)
			continue
		}
		out[k] = v
	}
	return out
}

// Store is what the agent and workflow engine depend on to persist and
// replay run history.
type Store interface {
	Append(runID string, kind Kind, payload map[string]any, sensitive []string) (Event, error)
	Stream(runID string) ([]Event, error)
	ListRuns() ([]string, error)
}

// FileStore persists each run as its own append-only JSONL file, with
// payloads encrypted at rest using a key generated on first use.
type FileStore struct {
	dir string
	key [32]byte

	mu   sync.Mutex
	seqs map[string]int
}

// NewFileStore opens (creating if needed) a directory-backed event
// store rooted at dir.
func NewFileStore(dir string) (*FileStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("eventlog: create dir: %w", err)
	}
	key, err := loadOrCreateKey(filepath.Join(dir, ".key"))
	if err != nil {
		return nil, err
	}
	return &FileStore{dir: dir, key: key, seqs: map[string]int{}}, nil
}

func loadOrCreateKey(path string) ([32]byte, error) {
	var key [32]byte
	if data, err := os.ReadFile(path); err == nil {
		if len(data) != 32 {
			return key, fmt.Errorf("eventlog: key file %s has unexpected length %d", path, len(data))
		}
		copy(key[:], data)
		return key, nil
	} else if !os.IsNotExist(err) {
		return key, fmt.Errorf("eventlog: read key: %w", err)
	}
	if _, err := rand.Read(key[:]); err != nil {
		return key, fmt.Errorf("eventlog: generate key: %w", err)
	}
	if err := os.WriteFile(path, key[:], 0o600); err != nil {
		return key, fmt.Errorf("eventlog: write key: %w", err)
	}
	return key, nil
}

func (s *FileStore) runPath(runID string) string {
	return filepath.Join(s.dir, runID+".jsonl")
}

type onDiskRecord struct {
	RunID     string    `json:"run_id"`
	Seq       int       `json:"seq"`
	Timestamp time.Time `json:"timestamp"`
	Kind      Kind      `json:"kind"`
	Sensitive []string  `json:"sensitive,omitempty"`
	PayloadCT string    `json:"payload_ct"`
}

func (s *FileStore) Append(runID string, kind Kind, payload map[string]any, sensitive []string) (Event, error) {
	if payload == nil {
		payload = map[string]any{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.seqs[runID]; !ok {
		n, err := s.countExisting(runID)
		if err != nil {
			return Event{}, err
		}
		s.seqs[runID] = n
	}
	seq := s.seqs[runID] + 1

	ct, err := s.encrypt(payload)
	if err != nil {
		return Event{}, fmt.Errorf("eventlog: encrypt: %w", err)
	}

	ev := Event{RunID: runID, Seq: seq, Timestamp: time.Now().UTC(), Kind: kind, Payload: payload, Sensitive: sensitive}
	rec := onDiskRecord{RunID: runID, Seq: seq, Timestamp: ev.Timestamp, Kind: kind, Sensitive: sensitive, PayloadCT: ct}

	line, err := json.Marshal(rec)
	if err != nil {
		return Event{}, fmt.Errorf("eventlog: marshal: %w", err)
	}

	f, err := os.OpenFile(s.runPath(runID), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return Event{}, fmt.Errorf("eventlog: open: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return Event{}, fmt.Errorf("eventlog: write: %w", err)
	}

	s.seqs[runID] = seq
	return ev, nil
}

// countExisting scans the file (if any) to recover the last seq, so a
// FileStore reopened against an existing directory continues gaplessly.
func (s *FileStore) countExisting(runID string) (int, error) {
	f, err := os.Open(s.runPath(runID))
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("eventlog: open for count: %w", err)
	}
	defer f.Close()
	last := 0
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		var rec onDiskRecord
		if err := json.Unmarshal(scanner.Bytes(), &rec); err != nil {
			return 0, fmt.Errorf("eventlog: corrupt record: %w", err)
		}
		last = rec.Seq
	}
	if err := scanner.Err(); err != nil {
		return 0, fmt.Errorf("eventlog: scan: %w", err)
	}
	return last, nil
}

func (s *FileStore) Stream(runID string) ([]Event, error) {
	f, err := os.Open(s.runPath(runID))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("eventlog: open: %w", err)
	}
	defer f.Close()

	var events []Event
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		var rec onDiskRecord
		if err := json.Unmarshal(scanner.Bytes(), &rec); err != nil {
			return nil, fmt.Errorf("eventlog: corrupt record: %w", err)
		}
		payload, err := s.decrypt(rec.PayloadCT)
		if err != nil {
			return nil, fmt.Errorf("eventlog: decrypt seq %d: %w", rec.Seq, err)
		}
		events = append(events, Event{
			RunID: rec.RunID, Seq: rec.Seq, Timestamp: rec.Timestamp,
			Kind: rec.Kind, Payload: payload, Sensitive: rec.Sensitive,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("eventlog: scan: %w", err)
	}
	return events, nil
}

func (s *FileStore) ListRuns() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("eventlog: read dir: %w", err)
	}
	var runs []string
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() && filepath.Ext(name) == ".jsonl" {
			runs = append(runs, name[:len(name)-len(".jsonl")])
		}
	}
	sort.Strings(runs)
	return runs, nil
}

func (s *FileStore) encrypt(payload map[string]any) (string, error) {
	plaintext, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(s.key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, plaintext, nil)
	return base64.StdEncoding.EncodeToString(ct), nil
}

func (s *FileStore) decrypt(encoded string) (map[string]any, error) {
	ct, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(s.key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(ct) < gcm.NonceSize() {
		return nil, fmt.Errorf("ciphertext too short")
	}
	nonce, body := ct[:gcm.NonceSize()], ct[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return nil, err
	}
	var payload map[string]any
	if err := json.Unmarshal(plaintext, &payload); err != nil {
		return nil, err
	}
	return payload, nil
}
