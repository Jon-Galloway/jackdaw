package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"jackdaw/internal/agent"
	"jackdaw/internal/api"
	"jackdaw/internal/eventlog"
	"jackdaw/internal/interact"
	"jackdaw/internal/interact/web"
	"jackdaw/internal/schema"
	"jackdaw/internal/tool"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	events, err := eventlog.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tools := tool.NewRegistry(nil)
	if err := tools.Register(tool.Definition{
		Name:        "text.uppercase",
		Description: "uppercases the 'text' field",
		Input:       schema.Schema{Fields: []schema.Field{{Name: "text", Type: schema.TypeString, Required: true}}},
		Output:      schema.Schema{Fields: []schema.Field{{Name: "out", Type: schema.TypeString, Required: true}}},
	}, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		return map[string]any{"out": args["text"]}, nil
	}); err != nil {
		t.Fatal(err)
	}
	exchanges, err := interact.NewFileExchangeStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// events=nil matches how the reference CLI channel is wired in
	// cmd/jackdaw (clichannel.New() takes no EventSink either): the
	// engine's own fill_requested/state_written/step_completed events
	// already land in the run's event log regardless; only a channel's
	// own sub-events (prompt_played, answer_captured, ...) would need a
	// run-scoped sink, which the interact.EventSink contract (no run ID
	// parameter) does not support for a long-lived, multi-run channel.
	channel := web.New(exchanges, nil)

	a := agent.New(events, tools, map[string]interact.Channel{"web": channel})
	srv := api.New(a, tools, channel)
	return httptest.NewServer(srv.Handler())
}

func TestAPI_ListTools(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/tools")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var tools []map[string]any
	json.NewDecoder(resp.Body).Decode(&tools)
	if len(tools) != 1 || tools[0]["Name"] != "text.uppercase" {
		t.Fatalf("expected text.uppercase tool, got %+v", tools)
	}
}

func TestAPI_ValidateWorkflow(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	valid := `
workflow: test/v1
goal: { description: "x", complete_when: { all_present: [out] } }
inputs: { text: string }
steps:
  - id: step1
    kind: tool
    tool: text.uppercase
    args_from: [text]
    writes: [out]
    next: done
  - id: done
    kind: end
    status: achieved
`
	body, _ := json.Marshal(map[string]string{"workflow": valid})
	resp, err := http.Post(srv.URL+"/api/workflows/validate", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	if out["valid"] != true {
		t.Fatalf("expected valid=true, got %+v", out)
	}

	invalid := `workflow: test/v1
steps: [{ id: a, kind: tool, tool: nope, next: a }]`
	body, _ = json.Marshal(map[string]string{"workflow": invalid})
	resp, err = http.Post(srv.URL+"/api/workflows/validate", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	json.NewDecoder(resp.Body).Decode(&out)
	if out["valid"] != false {
		t.Fatalf("expected valid=false for a broken document, got %+v", out)
	}
}

func TestAPI_RunToolOnlyWorkflow(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	doc := `
workflow: test/v1
goal: { description: "x", complete_when: { all_present: [out] } }
inputs: { text: string }
steps:
  - id: step1
    kind: tool
    tool: text.uppercase
    args_from: [text]
    writes: [out]
    next: done
  - id: done
    kind: end
    status: achieved
`
	body, _ := json.Marshal(map[string]any{"workflow": doc, "goal": "shout", "inputs": map[string]any{"text": "hi"}})
	resp, err := http.Post(srv.URL+"/api/runs", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", resp.StatusCode)
	}
	var started map[string]string
	json.NewDecoder(resp.Body).Decode(&started)
	runID := started["run_id"]
	if runID == "" {
		t.Fatal("expected a run_id")
	}

	deadline := time.Now().Add(2 * time.Second)
	var status map[string]any
	for time.Now().Before(deadline) {
		r, _ := http.Get(srv.URL + "/api/runs/" + runID)
		json.NewDecoder(r.Body).Decode(&status)
		r.Body.Close()
		if status["status"] != "running" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if status["status"] != "achieved" {
		t.Fatalf("expected achieved, got %+v", status)
	}

	r, _ := http.Get(srv.URL + "/api/runs/" + runID + "/events")
	var evs []map[string]any
	json.NewDecoder(r.Body).Decode(&evs)
	r.Body.Close()
	if len(evs) == 0 {
		t.Fatal("expected a non-empty transcript")
	}
}

func TestAPI_InteractRun_PendingAndAnswer(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	doc := `
workflow: test/v1
goal: { description: "x", complete_when: { all_present: [date] } }
steps:
  - id: step1
    kind: interact
    channel: web
    fields: [{ name: date, type: date, prompt: "which date?" }]
    next: done
  - id: done
    kind: end
    status: achieved
`
	body, _ := json.Marshal(map[string]any{"workflow": doc, "goal": "book"})
	resp, err := http.Post(srv.URL+"/api/runs", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var started map[string]string
	json.NewDecoder(resp.Body).Decode(&started)
	resp.Body.Close()
	runID := started["run_id"]

	var pending map[string]any
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r, _ := http.Get(srv.URL + "/api/runs/" + runID + "/pending")
		json.NewDecoder(r.Body).Decode(&pending)
		r.Body.Close()
		if pending["pending"] == true {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if pending["pending"] != true {
		t.Fatalf("expected a pending field, got %+v", pending)
	}
	field := pending["field"].(map[string]any)
	if field["Field"] != "date" {
		t.Fatalf("expected pending field 'date', got %+v", field)
	}

	answerBody, _ := json.Marshal(map[string]any{"field": "date", "value": "2026-08-21"})
	ar, err := http.Post(srv.URL+"/api/runs/"+runID+"/answer", "application/json", bytes.NewReader(answerBody))
	if err != nil {
		t.Fatal(err)
	}
	ar.Body.Close()
	if ar.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 answering, got %d", ar.StatusCode)
	}

	var status map[string]any
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r, _ := http.Get(srv.URL + "/api/runs/" + runID)
		json.NewDecoder(r.Body).Decode(&status)
		r.Body.Close()
		if status["status"] != "running" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if status["status"] != "achieved" {
		t.Fatalf("expected achieved after answering, got %+v", status)
	}
}

func TestAPI_AnswerWithNoPendingFieldReturnsConflict(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	body, _ := json.Marshal(map[string]any{"field": "x", "value": "y"})
	resp, err := http.Post(srv.URL+"/api/runs/no-such-run/answer", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409, got %d", resp.StatusCode)
	}
}
