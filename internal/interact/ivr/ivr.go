// Package ivr implements the interact.Channel contract over a telephony
// call: prompt, capture (speech or DTMF), validate, re-prompt, confirm,
// per field (spec 004). It depends only on the project-owned Provider
// interface below — no vendor SDK types cross this boundary (FR-406).
package ivr

import (
	"context"
	"errors"
	"fmt"
	"time"

	"jackdaw/internal/interact"
)

// CaptureMode tells the provider what kind of input a field accepts.
type CaptureMode string

const (
	CaptureSpeech CaptureMode = "speech"
	CaptureDTMF   CaptureMode = "dtmf"
	CaptureEither CaptureMode = "either"
)

// Prompt is what the channel asks the provider to play.
type Prompt struct {
	Text string
}

// Utterance is what the provider captured. Dropped indicates the call
// ended (hangup, network loss) before an answer was captured — this is
// not a validation failure, it is grounds for the whole exchange to be
// left durably parked (see Channel.Fill).
type Utterance struct {
	Text    string
	Digits  string
	Dropped bool
}

// Raw returns whichever of Text/Digits was actually captured.
func (u Utterance) Raw() string {
	if u.Digits != "" {
		return u.Digits
	}
	return u.Text
}

// CallSession is one active or reconnected phone call.
type CallSession interface {
	Play(ctx context.Context, p Prompt) error
	Capture(ctx context.Context, mode CaptureMode) (Utterance, error)
	End(ctx context.Context) error
}

// Provider is the project-owned seam a telephony vendor adapter
// implements (FR-406). CallSession, not this interface, carries the
// actual conversation.
type Provider interface {
	PlaceCall(ctx context.Context, to string) (CallSession, error)
	AwaitInbound(ctx context.Context, code string) (CallSession, error)
}

// ErrCallDropped is returned by Channel.Fill when the call ends before
// a terminal FillOutcome is reached. The exchange has already been
// persisted to ExchangeStore; the caller should treat the run as
// suspended and retry Fill later (a fresh call, or process restart).
var ErrCallDropped = errors.New("ivr: call dropped before fill completed")

const cancelKeyword = "cancel"

// Channel drives interact.FillRequest fulfillment over a Provider.
type Channel struct {
	provider Provider
	store    interact.ExchangeStore
	events   interact.EventSink
}

func New(provider Provider, store interact.ExchangeStore, events interact.EventSink) *Channel {
	return &Channel{provider: provider, store: store, events: events}
}

func (c *Channel) Name() string { return "ivr" }

func (c *Channel) emit(kind string, payload map[string]any, sensitive []string) {
	if c.events != nil {
		c.events.Emit(kind, payload, sensitive)
	}
}

// Fill drives the field-by-field conversation for req (FR-401/403/404).
// It resumes from any existing ExchangeState for (req.RunID, req.StepID)
// before placing/accepting a call, so a second call to Fill after a
// drop or process restart never re-asks a confirmed field (FR-405).
func (c *Channel) Fill(ctx context.Context, req interact.FillRequest) (interact.FillOutcome, error) {
	state, resumed, err := c.store.Load(req.RunID, req.StepID)
	if err != nil {
		return interact.FillOutcome{}, fmt.Errorf("ivr: load exchange state: %w", err)
	}
	if state == nil {
		state = &interact.ExchangeState{RunID: req.RunID, StepID: req.StepID, Filled: map[string]any{}, Attempts: map[string]int{}}
	}
	if resumed {
		c.emit(string(exchangeResumed), map[string]any{"step": req.StepID, "resume_at": nextFieldName(req, state)}, nil)
	}

	if !req.Deadline.IsZero() && time.Now().After(req.Deadline) {
		c.store.Delete(req.RunID, req.StepID)
		return interact.FillOutcome{Kind: interact.OutcomeFillTimeout}, nil
	}

	var session CallSession
	if req.Initiation == interact.InitiationInbound {
		session, err = c.provider.AwaitInbound(ctx, req.Code)
	} else {
		session, err = c.provider.PlaceCall(ctx, req.To)
	}
	if err != nil {
		return interact.FillOutcome{}, fmt.Errorf("ivr: establish call: %w", err)
	}

	for i := state.NextIdx; i < len(req.Fields); i++ {
		field := req.Fields[i]
		if _, already := state.Filled[field.Name]; already {
			continue
		}

		outcome, terminal, err := c.fillField(ctx, session, req, field, state)
		if err != nil {
			c.store.Save(state)
			return interact.FillOutcome{}, err
		}
		if terminal {
			session.End(ctx)
			c.store.Delete(req.RunID, req.StepID)
			c.emit(string(fillCompleted), map[string]any{"step": req.StepID, "outcome": string(outcome.Kind), "failed_field": outcome.FailedField}, nil)
			return outcome, nil
		}
		state.NextIdx = i + 1
		if err := c.store.Save(state); err != nil {
			return interact.FillOutcome{}, fmt.Errorf("ivr: save exchange state: %w", err)
		}
	}

	session.End(ctx)
	c.store.Delete(req.RunID, req.StepID)
	c.emit(string(fillCompleted), map[string]any{"step": req.StepID, "outcome": string(interact.OutcomeCompleted)}, nil)
	return interact.FillOutcome{Kind: interact.OutcomeCompleted, Fields: state.Filled}, nil
}

// fillField runs the prompt/capture/validate/confirm loop for one
// field. It returns (outcome, terminal=true) if the field's failure
// should end the whole exchange (retries exhausted, user declined), or
// (zero, false) once the field is filled and the caller should move on.
func (c *Channel) fillField(ctx context.Context, session CallSession, req interact.FillRequest, field interact.FieldSchema, state *interact.ExchangeState) (interact.FillOutcome, bool, error) {
	sensitive := fieldSensitiveList(field)
	prompt := field.Prompt

	for {
		if !req.Deadline.IsZero() && time.Now().After(req.Deadline) {
			return interact.FillOutcome{Kind: interact.OutcomeFillTimeout}, true, nil
		}

		state.Attempts[field.Name]++
		attempt := state.Attempts[field.Name]

		if err := session.Play(ctx, Prompt{Text: prompt}); err != nil {
			return interact.FillOutcome{}, false, fmt.Errorf("ivr: play prompt: %w", err)
		}
		c.emit(string(promptPlayed), map[string]any{"step": req.StepID, "field": field.Name, "attempt": attempt}, nil)

		mode := CaptureSpeech
		if field.Type == interact.FieldDigits || field.Type == interact.FieldE164 {
			mode = CaptureDTMF
		}
		utt, err := session.Capture(ctx, mode)
		if err != nil {
			return interact.FillOutcome{}, false, fmt.Errorf("ivr: capture: %w", err)
		}
		if utt.Dropped {
			return interact.FillOutcome{}, false, ErrCallDropped
		}
		if utt.Raw() == cancelKeyword {
			c.emit(string(answerCaptured), map[string]any{"step": req.StepID, "field": field.Name, "valid": true, "declined": true}, nil)
			return interact.FillOutcome{Kind: interact.OutcomeUserDeclined}, true, nil
		}

		value, perr := interact.ParseAnswer(field, utt.Raw())
		if perr != nil {
			payload := map[string]any{"step": req.StepID, "field": field.Name, "valid": false, "reason": perr.Error()}
			if field.Sensitive {
				delete(payload, "reason")
			}
			c.emit(string(answerCaptured), payload, sensitive)
			if attempt >= field.MaxAttempts() {
				return interact.FillOutcome{Kind: interact.OutcomeFillFailed, FailedField: field.Name}, true, nil
			}
			prompt = repromptText(field)
			continue
		}

		payload := map[string]any{"step": req.StepID, "field": field.Name, "valid": true, "value": value}
		c.emit(string(answerCaptured), payload, sensitive)

		if field.Confirm {
			if !c.confirmField(ctx, session, req, field) {
				prompt = field.Prompt
				continue
			}
			c.emit(string(fieldConfirmed), map[string]any{"step": req.StepID, "field": field.Name}, sensitive)
		}

		state.Filled[field.Name] = value
		return interact.FillOutcome{}, false, nil
	}
}

func (c *Channel) confirmField(ctx context.Context, session CallSession, req interact.FillRequest, field interact.FieldSchema) bool {
	session.Play(ctx, Prompt{Text: fmt.Sprintf("Is that correct for %s?", field.Name)})
	utt, err := session.Capture(ctx, CaptureEither)
	if err != nil || utt.Dropped {
		return false
	}
	v, _ := interact.ParseAnswer(interact.FieldSchema{Type: interact.FieldBool}, utt.Raw())
	confirmed, _ := v.(bool)
	return confirmed
}

func repromptText(f interact.FieldSchema) string {
	if f.Reprompt != "" {
		return f.Reprompt
	}
	return "Sorry, I didn't get that. " + f.Prompt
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

type eventKind string

const (
	promptPlayed    eventKind = "prompt_played"
	answerCaptured  eventKind = "answer_captured"
	fieldConfirmed  eventKind = "field_confirmed"
	exchangeResumed eventKind = "exchange_resumed"
	fillCompleted   eventKind = "fill_completed"
)
