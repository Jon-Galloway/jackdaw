// Package api is the thin HTTP surface jackdaw-nest (spec 005) talks to.
// It owns no business logic: every handler validates/decodes a request,
// calls straight into agent/workflow/tool/interact/web, and encodes the
// result. Loading, validating, executing, and field-validating a
// workflow all stay in those packages, never reimplemented here or in
// the browser (FR-501).
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"jackdaw/internal/agent"
	"jackdaw/internal/interact/web"
	"jackdaw/internal/tool"
	"jackdaw/internal/workflow"
)

// Server wires an Agent, its tool registry, and its web interact channel
// into an http.Handler (FR-502).
type Server struct {
	agent   *agent.Agent
	tools   *tool.Registry
	channel *web.Channel

	mu   sync.Mutex
	runs map[string]*runRecord // run ID -> in-memory status, filled in as Start completes
}

type runRecord struct {
	done   bool
	result agent.Result
	err    string
}

func New(a *agent.Agent, tools *tool.Registry, channel *web.Channel) *Server {
	return &Server{agent: a, tools: tools, channel: channel, runs: map[string]*runRecord{}}
}

// Handler returns the routed http.Handler (FR-502, FR-508: no auth, no
// TLS — a local test-harness surface only).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/tools", s.handleTools)
	mux.HandleFunc("POST /api/workflows/validate", s.handleValidate)
	mux.HandleFunc("POST /api/runs", s.handleStartRun)
	mux.HandleFunc("GET /api/runs/{id}", s.handleGetRun)
	mux.HandleFunc("GET /api/runs/{id}/events", s.handleGetEvents)
	mux.HandleFunc("GET /api/runs/{id}/pending", s.handleGetPending)
	mux.HandleFunc("POST /api/runs/{id}/answer", s.handleAnswer)
	return withCORS(mux)
}

// withCORS allows the Vite dev server (a different origin/port) to call
// this API during local development (FR-508: still no auth — CORS is
// about which browser origins may call, not who may call).
func withCORS(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func (s *Server) knownTools() map[string]bool {
	known := map[string]bool{}
	for _, d := range s.tools.List() {
		known[d.Name] = true
	}
	return known
}

func (s *Server) handleTools(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.tools.List())
}

type validateRequest struct {
	Workflow string `json:"workflow"`
}

func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	var req validateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	_, err := workflow.Load([]byte(req.Workflow), s.knownTools())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true})
}

type startRunRequest struct {
	Workflow string         `json:"workflow"`
	Goal     string         `json:"goal"`
	Inputs   map[string]any `json:"inputs"`
}

// handleStartRun validates the document, then starts the run in the
// background and returns its ID immediately (FR-502) — Start blocks
// until the run reaches a terminal or suspended state, which for a
// workflow with an interact step can require a human answer, so the
// caller must not wait on it inline.
func (s *Server) handleStartRun(w http.ResponseWriter, r *http.Request) {
	var req startRunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	def, err := workflow.Load([]byte(req.Workflow), s.knownTools())
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid workflow: %w", err))
		return
	}

	runID := agent.NewRunID()
	s.mu.Lock()
	s.runs[runID] = &runRecord{}
	s.mu.Unlock()

	go func() {
		res, err := s.agent.StartWithID(context.Background(), runID, def, req.Goal, req.Inputs)
		s.mu.Lock()
		defer s.mu.Unlock()
		rec := s.runs[runID]
		rec.done = true
		rec.result = res
		if err != nil {
			rec.err = err.Error()
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]string{"run_id": runID})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	s.mu.Lock()
	rec, known := s.runs[runID]
	s.mu.Unlock()
	if !known {
		writeError(w, http.StatusNotFound, fmt.Errorf("unknown run %q", runID))
		return
	}
	if !rec.done {
		writeJSON(w, http.StatusOK, map[string]any{"run_id": runID, "status": "running"})
		return
	}
	if rec.err != "" {
		writeJSON(w, http.StatusOK, map[string]any{"run_id": runID, "status": "error", "error": rec.err})
		return
	}
	writeJSON(w, http.StatusOK, rec.result)
}

type displayEvent struct {
	Seq       int            `json:"seq"`
	Timestamp string         `json:"timestamp"`
	Kind      string         `json:"kind"`
	Payload   map[string]any `json:"payload"`
}

func (s *Server) handleGetEvents(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	evs, err := s.agent.Events.Stream(runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := make([]displayEvent, len(evs))
	for i, e := range evs {
		out[i] = displayEvent{Seq: e.Seq, Timestamp: e.Timestamp.Format("2006-01-02T15:04:05Z07:00"), Kind: string(e.Kind), Payload: e.Redact()}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetPending(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	p, ok := s.channel.Pending(runID)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"pending": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pending": true, "field": p})
}

type answerRequest struct {
	Field    string `json:"field"`
	Value    string `json:"value"`
	Declined bool   `json:"declined"`
}

func (s *Server) handleAnswer(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	var req answerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.channel.Answer(runID, req.Field, req.Value, req.Declined); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
