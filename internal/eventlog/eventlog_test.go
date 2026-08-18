package eventlog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendAndStream_GaplessSeq(t *testing.T) {
	dir := t.TempDir()
	store, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := store.Append("run-1", KindStepEntered, map[string]any{"i": i}, nil); err != nil {
			t.Fatal(err)
		}
	}
	events, err := store.Stream("run-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}
	for i, e := range events {
		if e.Seq != i+1 {
			t.Fatalf("expected gapless seq, event %d has seq %d", i, e.Seq)
		}
	}
}

func TestAppend_ReopenedStoreContinuesSeq(t *testing.T) {
	dir := t.TempDir()
	store1, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store1.Append("run-1", KindStepEntered, map[string]any{}, nil)
	store1.Append("run-1", KindStepEntered, map[string]any{}, nil)

	store2, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := store2.Append("run-1", KindStepEntered, map[string]any{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Seq != 3 {
		t.Fatalf("expected seq 3 after reopen, got %d", ev.Seq)
	}
}

func TestSensitiveField_EncryptedAtRestButReplayable(t *testing.T) {
	dir := t.TempDir()
	store, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.Append("run-1", KindAnswerCaptured, map[string]any{"phone": "+15551234567"}, []string{"phone"})

	raw, err := os.ReadFile(filepath.Join(dir, "run-1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "+15551234567") {
		t.Fatal("plaintext sensitive value found on disk")
	}

	events, err := store.Stream("run-1")
	if err != nil {
		t.Fatal(err)
	}
	if events[0].Payload["phone"] != "+15551234567" {
		t.Fatalf("replay should recover true value, got %v", events[0].Payload["phone"])
	}
	redacted := events[0].Redact()
	if redacted["phone"] != Redacted("phone") {
		t.Fatalf("display redaction should mask value, got %v", redacted["phone"])
	}
}

func TestListRuns(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewFileStore(dir)
	store.Append("run-a", KindRunStarted, map[string]any{}, nil)
	store.Append("run-b", KindRunStarted, map[string]any{}, nil)
	runs, err := store.ListRuns()
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Fatalf("expected 2 runs, got %v", runs)
	}
}

func TestStream_UnknownRunReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewFileStore(dir)
	events, err := store.Stream("does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("expected no events, got %d", len(events))
	}
}
