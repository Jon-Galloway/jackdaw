// Package interact defines the channel-agnostic contract the workflow
// engine uses to fill a schema of fields from a human (spec 004). IVR is
// the first concrete channel (internal/interact/ivr); this package knows
// nothing about telephony.
package interact

import (
	"context"
	"time"
)

type FieldType string

const (
	FieldString FieldType = "string"
	FieldInt    FieldType = "int"
	FieldNumber FieldType = "decimal"
	FieldBool   FieldType = "bool"
	FieldDate   FieldType = "date"
	FieldTime   FieldType = "time"
	FieldEnum   FieldType = "enum"
	FieldE164   FieldType = "e164"
	FieldDigits FieldType = "digits"
)

// FieldSchema is one field of a fill request (FR-402).
type FieldSchema struct {
	Name         string
	Type         FieldType
	Prompt       string
	Reprompt     string
	Required     bool
	Confirm      bool
	Sensitive    bool
	Retries      int // max attempts; 0 means default of 3
	Min          *float64
	Max          *float64
	Pattern      string
	EnumValues   []string
	DigitsLength int
}

// MaxAttempts returns the field's retry limit, defaulting to 3.
func (f FieldSchema) MaxAttempts() int {
	if f.Retries <= 0 {
		return 3
	}
	return f.Retries
}

// Initiation controls which side starts the exchange (FR-408).
type Initiation string

const (
	InitiationOutbound Initiation = "outbound"
	InitiationInbound  Initiation = "inbound"
)

// FillRequest is what the engine asks a channel to collect (FR-401).
type FillRequest struct {
	RunID      string
	StepID     string
	Fields     []FieldSchema
	Deadline   time.Time
	Locale     string
	Initiation Initiation
	To         string // e164 destination for outbound initiation
	Code       string // reference code for inbound initiation
}

type OutcomeKind string

const (
	OutcomeCompleted    OutcomeKind = "completed"
	OutcomeFillFailed   OutcomeKind = "fill_failed"
	OutcomeUserDeclined OutcomeKind = "user_declined"
	OutcomeFillTimeout  OutcomeKind = "fill_timeout"
)

// FillOutcome is the terminal result of a fill request (FR-401).
type FillOutcome struct {
	Kind        OutcomeKind
	Fields      map[string]any // set when Kind == OutcomeCompleted
	FailedField string         // set when Kind == OutcomeFillFailed
}

// EventSink lets a channel record exchange events into the run's event
// log without depending on the eventlog package directly.
type EventSink interface {
	Emit(kind string, payload map[string]any, sensitive []string)
}

// Channel is the engine-to-channel contract (FR-401). A non-nil error
// return means the exchange did not reach a terminal outcome — e.g. a
// dropped call — and was left durably parked via ExchangeStore; the
// caller should treat the run as suspended, not failed. Calling Fill
// again with the same request resumes at the first unfilled field
// (FR-405).
type Channel interface {
	Name() string
	Fill(ctx context.Context, req FillRequest) (FillOutcome, error)
}

// ExchangeState is the durable, resumable progress of one fill request
// (spec 004 edge cases; data-and-events.md "Suspensions").
type ExchangeState struct {
	RunID    string
	StepID   string
	Filled   map[string]any
	Attempts map[string]int
	NextIdx  int // index into the FillRequest's Fields of the first unfilled field
}

// ExchangeStore persists ExchangeState across process restarts and
// dropped calls (FR-405).
type ExchangeStore interface {
	Load(runID, stepID string) (*ExchangeState, bool, error)
	Save(state *ExchangeState) error
	Delete(runID, stepID string) error
}
