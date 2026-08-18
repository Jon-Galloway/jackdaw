package web_test

import (
	"context"
	"testing"
	"time"

	"jackdaw/internal/interact"
	"jackdaw/internal/interact/web"
)

type collectingSink struct{ events []recorded }

type recorded struct {
	kind      string
	payload   map[string]any
	sensitive []string
}

func (s *collectingSink) Emit(kind string, payload map[string]any, sensitive []string) {
	s.events = append(s.events, recorded{kind: kind, payload: payload, sensitive: sensitive})
}

func maxF(f float64) *float64 { return &f }

func threeFieldRequest() interact.FillRequest {
	return interact.FillRequest{
		RunID:  "run-1",
		StepID: "collect",
		Fields: []interact.FieldSchema{
			{Name: "date", Type: interact.FieldDate, Prompt: "Which date?"},
			{Name: "party_size", Type: interact.FieldInt, Prompt: "How many?", Max: maxF(12), Retries: 3},
			{Name: "phone", Type: interact.FieldE164, Prompt: "Your number?", Sensitive: true},
		},
	}
}

// waitPending polls until a field is pending for runID, or fails the test.
func waitPending(t *testing.T, ch *web.Channel, runID string) web.Pending {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if p, ok := ch.Pending(runID); ok {
			return p
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for a pending field on run %q", runID)
	return web.Pending{}
}

func TestFill_HappyPath(t *testing.T) {
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	ch := web.New(store, sink)

	result := make(chan interact.FillOutcome, 1)
	errc := make(chan error, 1)
	go func() {
		out, err := ch.Fill(context.Background(), threeFieldRequest())
		result <- out
		errc <- err
	}()

	for _, raw := range []string{"2026-08-21", "4", "+15551234567"} {
		p := waitPending(t, ch, "run-1")
		if err := ch.Answer("run-1", p.Field, raw, false); err != nil {
			t.Fatalf("answer: %v", err)
		}
	}

	outcome, err := <-result, <-errc
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.Kind != interact.OutcomeCompleted {
		t.Fatalf("expected completed, got %v", outcome.Kind)
	}
	if outcome.Fields["party_size"].(int64) != 4 {
		t.Fatalf("expected party_size 4, got %v", outcome.Fields["party_size"])
	}
	if _, pending := ch.Pending("run-1"); pending {
		t.Fatal("expected no pending field once fill completes")
	}
}

func TestFill_ConstraintReprompt(t *testing.T) {
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	ch := web.New(store, sink)

	resultc := make(chan interact.FillOutcome, 1)
	go func() {
		out, _ := ch.Fill(context.Background(), threeFieldRequest())
		resultc <- out
	}()

	waitPending(t, ch, "run-1")
	ch.Answer("run-1", "date", "2026-08-21", false)
	waitPending(t, ch, "run-1")
	ch.Answer("run-1", "party_size", "14", false) // over max
	waitPending(t, ch, "run-1")
	ch.Answer("run-1", "party_size", "4", false)
	waitPending(t, ch, "run-1")
	ch.Answer("run-1", "phone", "+15551234567", false)

	outcome := <-resultc
	if outcome.Kind != interact.OutcomeCompleted {
		t.Fatalf("expected completed after reprompt, got %v", outcome.Kind)
	}
	repromptSeen := false
	for _, e := range sink.events {
		if e.kind == "answer_captured" && e.payload["field"] == "party_size" && e.payload["valid"] == false {
			repromptSeen = true
		}
	}
	if !repromptSeen {
		t.Fatal("expected an invalid answer_captured event for party_size")
	}
}

func TestFill_RetryExhausted(t *testing.T) {
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	ch := web.New(store, sink)

	req := threeFieldRequest()
	req.Fields = req.Fields[:2]

	resultc := make(chan interact.FillOutcome, 1)
	go func() {
		out, _ := ch.Fill(context.Background(), req)
		resultc <- out
	}()

	waitPending(t, ch, "run-1")
	ch.Answer("run-1", "date", "2026-08-21", false)
	for _, bad := range []string{"99", "98", "97"} {
		waitPending(t, ch, "run-1")
		ch.Answer("run-1", "party_size", bad, false)
	}

	outcome := <-resultc
	if outcome.Kind != interact.OutcomeFillFailed || outcome.FailedField != "party_size" {
		t.Fatalf("expected fill_failed on party_size, got %+v", outcome)
	}
}

func TestFill_UserDeclined(t *testing.T) {
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	ch := web.New(store, sink)

	resultc := make(chan interact.FillOutcome, 1)
	go func() {
		out, _ := ch.Fill(context.Background(), threeFieldRequest())
		resultc <- out
	}()

	waitPending(t, ch, "run-1")
	ch.Answer("run-1", "date", "cancel", false)

	outcome := <-resultc
	if outcome.Kind != interact.OutcomeUserDeclined {
		t.Fatalf("expected user_declined, got %v", outcome.Kind)
	}
}

func TestFill_DisconnectResumesAtFirstUnfilledField(t *testing.T) {
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	req := threeFieldRequest()

	ctx1, cancel1 := context.WithCancel(context.Background())
	ch1 := web.New(store, sink)
	errc := make(chan error, 1)
	go func() {
		_, err := ch1.Fill(ctx1, req)
		errc <- err
	}()

	waitPending(t, ch1, "run-1")
	ch1.Answer("run-1", "date", "2026-08-21", false)
	waitPending(t, ch1, "run-1") // now waiting on party_size
	cancel1()                    // simulate the browser tab disconnecting mid-fill

	if err := <-errc; err == nil {
		t.Fatal("expected non-terminal error for disconnect")
	}

	ch2 := web.New(store, sink)
	resultc := make(chan interact.FillOutcome, 1)
	go func() {
		out, _ := ch2.Fill(context.Background(), req)
		resultc <- out
	}()

	p := waitPending(t, ch2, "run-1")
	if p.Field != "party_size" {
		t.Fatalf("expected resume at party_size, got %q", p.Field)
	}
	ch2.Answer("run-1", "party_size", "4", false)
	waitPending(t, ch2, "run-1")
	ch2.Answer("run-1", "phone", "+15551234567", false)

	outcome := <-resultc
	if outcome.Kind != interact.OutcomeCompleted {
		t.Fatalf("expected completed on resume, got %v", outcome.Kind)
	}
	if outcome.Fields["date"] != "2026-08-21" {
		t.Fatalf("expected already-confirmed date preserved, got %v", outcome.Fields["date"])
	}

	resumedEventSeen := false
	for _, e := range sink.events {
		if e.kind == "exchange_resumed" {
			resumedEventSeen = true
		}
	}
	if !resumedEventSeen {
		t.Fatal("expected exchange_resumed event on resumed fill")
	}
}

func TestFill_TimeoutWhenDeadlinePassed(t *testing.T) {
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	ch := web.New(store, sink)

	req := threeFieldRequest()
	req.Deadline = time.Now().Add(-time.Minute)
	outcome, err := ch.Fill(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.Kind != interact.OutcomeFillTimeout {
		t.Fatalf("expected fill_timeout, got %v", outcome.Kind)
	}
}

func TestFill_SensitiveFieldRedactedInEvents(t *testing.T) {
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	ch := web.New(store, sink)

	resultc := make(chan interact.FillOutcome, 1)
	go func() {
		out, _ := ch.Fill(context.Background(), threeFieldRequest())
		resultc <- out
	}()
	for _, raw := range []string{"2026-08-21", "4", "+15551234567"} {
		p := waitPending(t, ch, "run-1")
		ch.Answer("run-1", p.Field, raw, false)
	}
	<-resultc

	found := false
	for _, e := range sink.events {
		if e.kind == "answer_captured" && e.payload["field"] == "phone" {
			found = true
			if len(e.sensitive) == 0 || e.sensitive[0] != "value" {
				t.Fatalf("expected phone answer event marked sensitive, got sensitive=%v", e.sensitive)
			}
		}
	}
	if !found {
		t.Fatal("expected an answer_captured event for phone")
	}
}

func TestFill_ConfirmFieldDeclineReprompts(t *testing.T) {
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	ch := web.New(store, sink)

	req := interact.FillRequest{
		RunID:  "run-1",
		StepID: "collect",
		Fields: []interact.FieldSchema{
			{Name: "date", Type: interact.FieldDate, Prompt: "Which date?", Confirm: true},
		},
	}

	resultc := make(chan interact.FillOutcome, 1)
	go func() {
		out, _ := ch.Fill(context.Background(), req)
		resultc <- out
	}()

	p := waitPending(t, ch, "run-1")
	if p.Confirm {
		t.Fatal("first prompt should not be a confirmation")
	}
	ch.Answer("run-1", "date", "2026-08-21", false)

	p = waitPending(t, ch, "run-1")
	if !p.Confirm {
		t.Fatal("expected a confirmation prompt after a valid answer on a confirm field")
	}
	ch.Answer("run-1", "date", "no", false) // decline the readback

	p = waitPending(t, ch, "run-1") // re-prompted for the original field
	if p.Confirm {
		t.Fatal("expected re-prompt of the original field after declined confirmation")
	}
	ch.Answer("run-1", "date", "2026-08-22", false)
	p = waitPending(t, ch, "run-1")
	ch.Answer("run-1", "date", "yes", false)

	outcome := <-resultc
	if outcome.Kind != interact.OutcomeCompleted {
		t.Fatalf("expected completed, got %v", outcome.Kind)
	}
	if outcome.Fields["date"] != "2026-08-22" {
		t.Fatalf("expected the re-confirmed value, got %v", outcome.Fields["date"])
	}
}
