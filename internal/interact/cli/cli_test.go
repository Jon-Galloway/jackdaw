package cli

import (
	"bufio"
	"bytes"
	"context"
	"strings"
	"testing"

	"jackdaw/internal/interact"
)

func newTestChannel(input string) (*Channel, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &Channel{in: bufio.NewScanner(strings.NewReader(input)), out: out}, out
}

func TestFill_HappyPath(t *testing.T) {
	ch, _ := newTestChannel("2026-08-21\n4\n")
	req := interact.FillRequest{Fields: []interact.FieldSchema{
		{Name: "date", Type: interact.FieldDate, Prompt: "date?"},
		{Name: "party_size", Type: interact.FieldInt, Prompt: "how many?"},
	}}
	outcome, err := ch.Fill(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Kind != interact.OutcomeCompleted {
		t.Fatalf("expected completed, got %v", outcome.Kind)
	}
	if outcome.Fields["date"] != "2026-08-21" {
		t.Fatalf("unexpected fields: %v", outcome.Fields)
	}
}

func TestFill_ConfirmDeclineRetries(t *testing.T) {
	// first date rejected at confirm, second date accepted
	ch, out := newTestChannel("2026-08-21\nno\n2026-08-22\nyes\n")
	req := interact.FillRequest{Fields: []interact.FieldSchema{
		{Name: "date", Type: interact.FieldDate, Prompt: "date?", Confirm: true, Retries: 3},
	}}
	outcome, err := ch.Fill(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Kind != interact.OutcomeCompleted || outcome.Fields["date"] != "2026-08-22" {
		t.Fatalf("expected confirmed second date, got %+v", outcome)
	}
	if !strings.Contains(out.String(), "Confirm date") {
		t.Fatal("expected a confirmation prompt")
	}
}

func TestFill_UserDeclined(t *testing.T) {
	ch, _ := newTestChannel("cancel\n")
	req := interact.FillRequest{Fields: []interact.FieldSchema{{Name: "date", Type: interact.FieldDate, Prompt: "date?"}}}
	outcome, err := ch.Fill(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Kind != interact.OutcomeUserDeclined {
		t.Fatalf("expected user_declined, got %v", outcome.Kind)
	}
}

func TestFill_RetriesExhausted(t *testing.T) {
	ch, _ := newTestChannel("nope\nnope\nnope\n")
	req := interact.FillRequest{Fields: []interact.FieldSchema{{Name: "date", Type: interact.FieldDate, Prompt: "date?", Retries: 3}}}
	outcome, err := ch.Fill(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Kind != interact.OutcomeFillFailed || outcome.FailedField != "date" {
		t.Fatalf("expected fill_failed on date, got %+v", outcome)
	}
}

func TestFill_EOFIsTerminalFillFailed(t *testing.T) {
	ch, _ := newTestChannel("")
	req := interact.FillRequest{Fields: []interact.FieldSchema{{Name: "date", Type: interact.FieldDate, Prompt: "date?"}}}
	outcome, err := ch.Fill(context.Background(), req)
	if err != nil {
		t.Fatalf("EOF must surface as a terminal outcome, not an error: %v", err)
	}
	if outcome.Kind != interact.OutcomeFillFailed {
		t.Fatalf("expected fill_failed, got %v", outcome.Kind)
	}
}
