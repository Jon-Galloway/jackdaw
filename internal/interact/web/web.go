// Package web implements the interact.Channel contract over HTTP
// request/response instead of a phone call: the browser-based test
// harness (jackdaw-nest, spec 005) polls for the field currently
// awaiting an answer and posts answers back. It depends only on
// interact — no HTTP types cross this boundary, so it stays testable
// without a server (Constitution Art. II, mirroring internal/interact/ivr).
package web

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"jackdaw/internal/interact"
)

// ErrDisconnected is returned by Channel.Fill when the exchange's
// context is cancelled (e.g. server shutdown) before a terminal
// FillOutcome is reached. Like ivr.ErrCallDropped, the exchange has
// already been persisted; the caller should treat the run as suspended.
var ErrDisconnected = errors.New("web: disconnected before fill completed")

const cancelKeyword = "cancel"

// Pending describes the one field a run is currently waiting on an
// answer for — everything the browser needs to render a prompt.
type Pending struct {
	RunID      string
	StepID     string
	Field      string
	Type       interact.FieldType
	Prompt     string
	Confirm    bool // true while re-reading the value back for confirmation
	Sensitive  bool
	Attempt    int
	MaxAttempt int
	EnumValues []string
}

type answer struct {
	raw      string
	declined bool
}

// Channel drives interact.FillRequest fulfillment over HTTP polling.
type Channel struct {
	store  interact.ExchangeStore
	events interact.EventSink

	mu      sync.Mutex
	pending map[string]Pending     // runID -> field currently awaiting an answer
	waiting map[string]chan answer // runID -> delivery channel for that field's answer
}

func New(store interact.ExchangeStore, events interact.EventSink) *Channel {
	return &Channel{
		store:   store,
		events:  events,
		pending: map[string]Pending{},
		waiting: map[string]chan answer{},
	}
}

func (c *Channel) Name() string { return "web" }

func (c *Channel) emit(kind string, payload map[string]any, sensitive []string) {
	if c.events != nil {
		c.events.Emit(kind, payload, sensitive)
	}
}

// Pending returns the field a run is currently waiting on, if any.
func (c *Channel) Pending(runID string) (Pending, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.pending[runID]
	return p, ok
}

// Answer delivers a raw answer for the run's current pending field.
// declined=true short-circuits the whole exchange with OutcomeUserDeclined
// (used for a "cancel" action and for a declined confirmation readback).
// It returns an error if the run has no pending field, or if field does
// not match the field currently awaiting an answer (a stale submission).
//
// The pending entry is consumed (deleted) atomically with this
// validation, not later when ask() wakes up and processes it. Without
// that, a second Answer call arriving before ask()'s goroutine is
// scheduled would still see the just-answered field as "pending" (it
// polls the same map) and misdeliver into a channel nobody will ever
// read from again, hanging its sender forever.
func (c *Channel) Answer(runID, field, raw string, declined bool) error {
	c.mu.Lock()
	p, ok := c.pending[runID]
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("web: run %q has no pending fill", runID)
	}
	if field != "" && field != p.Field {
		c.mu.Unlock()
		return fmt.Errorf("web: run %q is waiting on field %q, not %q", runID, p.Field, field)
	}
	ch := c.waiting[runID]
	delete(c.pending, runID)
	delete(c.waiting, runID)
	c.mu.Unlock()
	if ch == nil {
		return fmt.Errorf("web: run %q has no pending fill", runID)
	}
	ch <- answer{raw: raw, declined: declined}
	return nil
}

// Fill drives the field-by-field exchange for req (FR-401/403 as
// applied by spec 005), resuming from any existing ExchangeState so a
// disconnect/reconnect never re-asks an already-confirmed field.
func (c *Channel) Fill(ctx context.Context, req interact.FillRequest) (interact.FillOutcome, error) {
	state, resumed, err := c.store.Load(req.RunID, req.StepID)
	if err != nil {
		return interact.FillOutcome{}, fmt.Errorf("web: load exchange state: %w", err)
	}
	if state == nil {
		state = &interact.ExchangeState{RunID: req.RunID, StepID: req.StepID, Filled: map[string]any{}, Attempts: map[string]int{}}
	}
	if resumed {
		c.emit("exchange_resumed", map[string]any{"step": req.StepID, "resume_at": nextFieldName(req, state)}, nil)
	}

	if !req.Deadline.IsZero() && time.Now().After(req.Deadline) {
		c.store.Delete(req.RunID, req.StepID)
		return interact.FillOutcome{Kind: interact.OutcomeFillTimeout}, nil
	}

	defer c.clearPending(req.RunID)

	for i := state.NextIdx; i < len(req.Fields); i++ {
		field := req.Fields[i]
		if _, already := state.Filled[field.Name]; already {
			continue
		}

		outcome, terminal, err := c.fillField(ctx, req, field, state)
		if err != nil {
			c.store.Save(state)
			return interact.FillOutcome{}, err
		}
		if terminal {
			c.store.Delete(req.RunID, req.StepID)
			c.emit("fill_completed", map[string]any{"step": req.StepID, "outcome": string(outcome.Kind), "failed_field": outcome.FailedField}, nil)
			return outcome, nil
		}
		state.NextIdx = i + 1
		if err := c.store.Save(state); err != nil {
			return interact.FillOutcome{}, fmt.Errorf("web: save exchange state: %w", err)
		}
	}

	c.store.Delete(req.RunID, req.StepID)
	c.emit("fill_completed", map[string]any{"step": req.StepID, "outcome": string(interact.OutcomeCompleted)}, nil)
	return interact.FillOutcome{Kind: interact.OutcomeCompleted, Fields: state.Filled}, nil
}

func (c *Channel) fillField(ctx context.Context, req interact.FillRequest, field interact.FieldSchema, state *interact.ExchangeState) (interact.FillOutcome, bool, error) {
	sensitive := fieldSensitiveList(field)
	prompt := field.Prompt

	for {
		if !req.Deadline.IsZero() && time.Now().After(req.Deadline) {
			return interact.FillOutcome{Kind: interact.OutcomeFillTimeout}, true, nil
		}

		state.Attempts[field.Name]++
		attempt := state.Attempts[field.Name]

		ans, err := c.ask(ctx, req, field, prompt, attempt, false)
		if err != nil {
			return interact.FillOutcome{}, false, err
		}
		c.emit("prompt_played", map[string]any{"step": req.StepID, "field": field.Name, "attempt": attempt}, nil)
		if ans.declined || ans.raw == cancelKeyword {
			c.emit("answer_captured", map[string]any{"step": req.StepID, "field": field.Name, "valid": true, "declined": true}, nil)
			return interact.FillOutcome{Kind: interact.OutcomeUserDeclined}, true, nil
		}

		value, perr := interact.ParseAnswer(field, ans.raw)
		if perr != nil {
			payload := map[string]any{"step": req.StepID, "field": field.Name, "valid": false, "reason": perr.Error()}
			if field.Sensitive {
				delete(payload, "reason")
			}
			c.emit("answer_captured", payload, sensitive)
			if attempt >= field.MaxAttempts() {
				return interact.FillOutcome{Kind: interact.OutcomeFillFailed, FailedField: field.Name}, true, nil
			}
			prompt = repromptText(field)
			continue
		}

		payload := map[string]any{"step": req.StepID, "field": field.Name, "valid": true, "value": value}
		c.emit("answer_captured", payload, sensitive)

		if field.Confirm {
			confirmAns, err := c.ask(ctx, req, field, fmt.Sprintf("Confirm %s = %v?", field.Name, value), attempt, true)
			if err != nil {
				return interact.FillOutcome{}, false, err
			}
			confirmed, _ := interact.ParseAnswer(interact.FieldSchema{Type: interact.FieldBool}, confirmAns.raw)
			if confirmAns.declined || confirmed != true {
				prompt = field.Prompt
				continue
			}
			c.emit("field_confirmed", map[string]any{"step": req.StepID, "field": field.Name}, sensitive)
		}

		state.Filled[field.Name] = value
		return interact.FillOutcome{}, false, nil
	}
}

// ask publishes the current prompt as Pending and blocks until Answer
// delivers a reply or ctx is cancelled.
func (c *Channel) ask(ctx context.Context, req interact.FillRequest, field interact.FieldSchema, prompt string, attempt int, confirm bool) (answer, error) {
	ch := make(chan answer, 1)
	c.mu.Lock()
	c.pending[req.RunID] = Pending{
		RunID: req.RunID, StepID: req.StepID, Field: field.Name, Type: field.Type,
		Prompt: prompt, Confirm: confirm, Sensitive: field.Sensitive,
		Attempt: attempt, MaxAttempt: field.MaxAttempts(), EnumValues: field.EnumValues,
	}
	c.waiting[req.RunID] = ch
	c.mu.Unlock()

	// Clear this field's pending/waiting entry the instant it stops being
	// current — either because it was answered or because ctx ended —
	// and only if nothing has already replaced it. Without this, a fast
	// poller can observe this field's Pending after it's already been
	// answered and send a second, orphaned answer into ch, which nobody
	// will ever read (the next field's ask has already installed its own
	// channel), deadlocking the sender.
	defer c.clearIfCurrent(req.RunID, ch)

	select {
	case a := <-ch:
		return a, nil
	case <-ctx.Done():
		return answer{}, ErrDisconnected
	}
}

// clearIfCurrent removes runID's pending/waiting entry only if ch is
// still the channel registered for it — i.e. nothing has superseded it.
func (c *Channel) clearIfCurrent(runID string, ch chan answer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.waiting[runID] == ch {
		delete(c.pending, runID)
		delete(c.waiting, runID)
	}
}

func (c *Channel) clearPending(runID string) {
	c.mu.Lock()
	delete(c.pending, runID)
	delete(c.waiting, runID)
	c.mu.Unlock()
}

func repromptText(f interact.FieldSchema) string {
	if f.Reprompt != "" {
		return f.Reprompt
	}
	return "Sorry, that didn't work. " + f.Prompt
}

func fieldSensitiveList(f interact.FieldSchema) []string {
	if f.Sensitive {
		return []string{"value"}
	}
	return nil
}

func nextFieldName(req interact.FillRequest, state *interact.ExchangeState) string {
	if state.NextIdx < len(req.Fields) {
		return req.Fields[state.NextIdx].Name
	}
	return ""
}
