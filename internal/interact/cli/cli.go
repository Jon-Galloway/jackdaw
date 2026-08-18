// Package cli implements interact.Channel over the process's own
// stdin/stdout, so a workflow with interact steps can be exercised
// end-to-end without any telephony provider (Constitution Art. II;
// spec 004 non-goals list this as the second delivered channel
// alongside IVR).
package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"

	"jackdaw/internal/interact"
)

type Channel struct {
	in  *bufio.Scanner
	out io.Writer
}

// New builds a CLI channel reading prompts' answers from stdin and
// writing prompts to stdout.
func New() *Channel {
	return &Channel{in: bufio.NewScanner(os.Stdin), out: os.Stdout}
}

func (c *Channel) Name() string { return "cli" }

// Fill prompts for each field on stdout and reads answers from stdin,
// including a confirm readback when a field declares it (FR-402). It
// has no drop/resume semantics — a terminal session is not a phone call
// — so EOF on stdin surfaces as a normal fill_failed outcome rather
// than the non-terminal error ivr.Channel uses for a dropped call.
func (c *Channel) Fill(ctx context.Context, req interact.FillRequest) (interact.FillOutcome, error) {
	filled := map[string]any{}
	for _, f := range req.Fields {
		value, outcome, done := c.fillField(f)
		if done {
			return outcome, nil
		}
		filled[f.Name] = value
	}
	return interact.FillOutcome{Kind: interact.OutcomeCompleted, Fields: filled}, nil
}

// fillField prompts, validates, and (if the field declares confirm)
// reads the value back for one field. done is true if the whole
// exchange must stop here (decline, retries exhausted, or stdin EOF);
// outcome is only meaningful when done is true.
func (c *Channel) fillField(f interact.FieldSchema) (value any, outcome interact.FillOutcome, done bool) {
	prompt := f.Prompt
	for attempt := 1; attempt <= f.MaxAttempts(); attempt++ {
		raw, ok := c.ask(prompt)
		if !ok {
			return nil, interact.FillOutcome{Kind: interact.OutcomeFillFailed, FailedField: f.Name}, true
		}
		if raw == "cancel" {
			return nil, interact.FillOutcome{Kind: interact.OutcomeUserDeclined}, true
		}
		v, err := interact.ParseAnswer(f, raw)
		if err != nil {
			if attempt >= f.MaxAttempts() {
				return nil, interact.FillOutcome{Kind: interact.OutcomeFillFailed, FailedField: f.Name}, true
			}
			prompt = repromptText(f, err)
			continue
		}
		if f.Confirm {
			answer, ok := c.ask(fmt.Sprintf("Confirm %s = %v? (yes/no)", f.Name, v))
			if !ok {
				return nil, interact.FillOutcome{Kind: interact.OutcomeFillFailed, FailedField: f.Name}, true
			}
			confirmed, cerr := interact.ParseAnswer(interact.FieldSchema{Type: interact.FieldBool}, answer)
			if cerr != nil || confirmed != true {
				prompt = f.Prompt
				continue
			}
		}
		return v, interact.FillOutcome{}, false
	}
	return nil, interact.FillOutcome{Kind: interact.OutcomeFillFailed, FailedField: f.Name}, true
}

func (c *Channel) ask(prompt string) (string, bool) {
	fmt.Fprintf(c.out, "%s ", prompt)
	if !c.in.Scan() {
		return "", false
	}
	return c.in.Text(), true
}

func repromptText(f interact.FieldSchema, err error) string {
	if f.Reprompt != "" {
		return f.Reprompt
	}
	return fmt.Sprintf("(%s) %s", err, f.Prompt)
}
