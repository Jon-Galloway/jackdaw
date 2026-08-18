package ivr_test

import (
	"context"
	"testing"

	"jackdaw/internal/interact"
	"jackdaw/internal/interact/ivr"
	"jackdaw/internal/interact/ivr/fake"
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

func TestFill_HappyPath(t *testing.T) { // 004-AS1
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	provider := fake.New([]fake.Turn{
		{Text: "2026-08-21"},
		{Text: "4"},
		{Digit: "+15551234567"},
	})
	ch := ivr.New(provider, store, sink)

	outcome, err := ch.Fill(context.Background(), threeFieldRequest())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.Kind != interact.OutcomeCompleted {
		t.Fatalf("expected completed, got %v", outcome.Kind)
	}
	if outcome.Fields["party_size"].(int64) != 4 {
		t.Fatalf("expected party_size 4, got %v", outcome.Fields["party_size"])
	}
	if outcome.Fields["phone"] != "+15551234567" {
		t.Fatalf("expected phone captured, got %v", outcome.Fields["phone"])
	}
}

func TestFill_ConstraintReprompt(t *testing.T) { // 004-AS2
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	provider := fake.New([]fake.Turn{
		{Text: "2026-08-21"},
		{Text: "14"}, // over max, should reprompt
		{Text: "4"},
		{Digit: "+15551234567"},
	})
	ch := ivr.New(provider, store, sink)

	outcome, err := ch.Fill(context.Background(), threeFieldRequest())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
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

func TestFill_RetryExhausted(t *testing.T) { // 004-AS3
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	req := threeFieldRequest()
	req.Fields = req.Fields[:2] // only date, party_size (retries=3)
	provider := fake.New([]fake.Turn{
		{Text: "2026-08-21"},
		{Text: "99"}, {Text: "98"}, {Text: "97"}, // 3 bad attempts
	})
	ch := ivr.New(provider, store, sink)

	outcome, err := ch.Fill(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.Kind != interact.OutcomeFillFailed || outcome.FailedField != "party_size" {
		t.Fatalf("expected fill_failed on party_size, got %+v", outcome)
	}
}

func TestFill_UserDeclined(t *testing.T) { // 004-AS5
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	provider := fake.New([]fake.Turn{{Text: "cancel"}})
	ch := ivr.New(provider, store, sink)

	outcome, err := ch.Fill(context.Background(), threeFieldRequest())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.Kind != interact.OutcomeUserDeclined {
		t.Fatalf("expected user_declined, got %v", outcome.Kind)
	}
}

func TestFill_CallDropResumesAtFirstUnfilledField(t *testing.T) { // 004-AS4
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	req := threeFieldRequest()

	dropProvider := fake.New([]fake.Turn{
		{Text: "2026-08-21"}, // date confirmed
		{Drop: true},         // call drops mid-party_size
	})
	ch1 := ivr.New(dropProvider, store, sink)
	_, err := ch1.Fill(context.Background(), req)
	if err == nil {
		t.Fatal("expected non-terminal error for dropped call")
	}

	resumeProvider := fake.New([]fake.Turn{
		{Text: "4"},
		{Digit: "+15551234567"},
	})
	ch2 := ivr.New(resumeProvider, store, sink)
	outcome, err := ch2.Fill(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error on resume: %v", err)
	}
	if outcome.Kind != interact.OutcomeCompleted {
		t.Fatalf("expected completed on resume, got %v", outcome.Kind)
	}
	if outcome.Fields["date"] != "2026-08-21" {
		t.Fatalf("expected already-confirmed date preserved, got %v", outcome.Fields["date"])
	}

	for _, p := range resumeProvider.Played {
		if p == "Which date?" {
			t.Fatal("date must not be re-prompted after resume")
		}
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
	provider := fake.New(nil)
	ch := ivr.New(provider, store, sink)

	req := threeFieldRequest()
	req.Deadline = req.Deadline.Add(-1) // already past (zero-ish, but AddDate keeps zero+neg -> still before now)
	outcome, err := ch.Fill(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.Kind != interact.OutcomeFillTimeout {
		t.Fatalf("expected fill_timeout, got %v", outcome.Kind)
	}
}

func TestFill_SensitiveFieldRedactedInEvents(t *testing.T) { // 004-AS6
	store, _ := interact.NewFileExchangeStore(t.TempDir())
	sink := &collectingSink{}
	provider := fake.New([]fake.Turn{
		{Text: "2026-08-21"},
		{Text: "4"},
		{Digit: "+15551234567"},
	})
	ch := ivr.New(provider, store, sink)
	ch.Fill(context.Background(), threeFieldRequest())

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
