// Package fake implements ivr.Provider in memory for tests: a scripted
// sequence of user turns, no network, no real telephony. It is what
// spec 004's acceptance tests run against, and what proves the
// ivr.Provider interface is implementable without a real vendor.
package fake

import (
	"context"
	"errors"
	"sync"

	"jackdaw/internal/interact/ivr"
)

// Turn is one scripted response to whatever the channel plays next.
type Turn struct {
	Text  string
	Digit string
	Drop  bool // simulate the call ending before this turn is captured
}

// Provider replays Turns in order across however many calls are placed
// or accepted against it, so a resumed exchange (second Fill call after
// a drop) continues the same script from where it left off.
type Provider struct {
	mu     sync.Mutex
	turns  []Turn
	idx    int
	Played []string // prompts played, for test assertions
}

func New(turns []Turn) *Provider {
	return &Provider{turns: turns}
}

func (p *Provider) PlaceCall(ctx context.Context, to string) (ivr.CallSession, error) {
	return &session{p: p}, nil
}

func (p *Provider) AwaitInbound(ctx context.Context, code string) (ivr.CallSession, error) {
	return &session{p: p}, nil
}

type session struct{ p *Provider }

func (s *session) Play(ctx context.Context, prompt ivr.Prompt) error {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	s.p.Played = append(s.p.Played, prompt.Text)
	return nil
}

func (s *session) Capture(ctx context.Context, mode ivr.CaptureMode) (ivr.Utterance, error) {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	if s.p.idx >= len(s.p.turns) {
		return ivr.Utterance{}, errors.New("fake: script exhausted")
	}
	t := s.p.turns[s.p.idx]
	s.p.idx++
	if t.Drop {
		return ivr.Utterance{Dropped: true}, nil
	}
	return ivr.Utterance{Text: t.Text, Digits: t.Digit}, nil
}

func (s *session) End(ctx context.Context) error { return nil }
