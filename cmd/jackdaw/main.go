// Command jackdaw is the headless CLI for the agent (FR-006): start
// a run, resume a run, inspect a transcript, list registered tools,
// validate a workflow document — each producing JSON on stdout.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"

	"jackdaw/internal/agent"
	"jackdaw/internal/eventlog"
	"jackdaw/internal/interact"
	clichannel "jackdaw/internal/interact/cli"
	"jackdaw/internal/tool"
	"jackdaw/internal/workflow"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "jackdaw:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: jackdaw <command> [flags]

commands:
  run        --workflow FILE --goal TEXT [--input k=v ...] [--data DIR]
  resume     --run RUNID [--data DIR]
  transcript --run RUNID [--data DIR]
  tools      [--data DIR]
  validate   --workflow FILE
  serve      [--addr HOST:PORT] [--data DIR] [--static DIR]`)
}

func run(cmd string, args []string) error {
	switch cmd {
	case "run":
		return cmdRun(args)
	case "resume":
		return cmdResume(args)
	case "transcript":
		return cmdTranscript(args)
	case "tools":
		return cmdTools(args)
	case "validate":
		return cmdValidate(args)
	case "serve":
		return cmdServe(args)
	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

type keyValueList map[string]string

func (l keyValueList) String() string { return "" }
func (l keyValueList) Set(s string) error {
	for i := 0; i < len(s); i++ {
		if s[i] == '=' {
			l[s[:i]] = s[i+1:]
			return nil
		}
	}
	return fmt.Errorf("expected key=value, got %q", s)
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	workflowPath := fs.String("workflow", "", "path to workflow YAML document")
	goal := fs.String("goal", "", "goal description")
	dataDir := fs.String("data", defaultDataDir(), "agent data directory")
	inputs := keyValueList{}
	fs.Var(inputs, "input", "workflow input as key=value (repeatable)")
	fs.Parse(args)

	if *workflowPath == "" {
		return fmt.Errorf("--workflow is required")
	}

	a, err := buildAgent(*dataDir)
	if err != nil {
		return err
	}

	doc, err := os.ReadFile(*workflowPath)
	if err != nil {
		return fmt.Errorf("read workflow: %w", err)
	}
	knownTools := map[string]bool{}
	for _, d := range a.Tools.List() {
		knownTools[d.Name] = true
	}
	def, err := workflow.Load(doc, knownTools)
	if err != nil {
		return fmt.Errorf("load workflow: %w", err)
	}

	inputMap := map[string]any{}
	for k, v := range inputs {
		inputMap[k] = parseInputValue(v)
	}

	res, err := a.Start(context.Background(), def, *goal, inputMap)
	if err != nil {
		return err
	}
	return printJSON(res)
}

func cmdResume(args []string) error {
	fs := flag.NewFlagSet("resume", flag.ExitOnError)
	runID := fs.String("run", "", "run ID to resume")
	dataDir := fs.String("data", defaultDataDir(), "agent data directory")
	fs.Parse(args)

	if *runID == "" {
		return fmt.Errorf("--run is required")
	}
	a, err := buildAgent(*dataDir)
	if err != nil {
		return err
	}
	res, err := a.Resume(context.Background(), *runID)
	if err != nil {
		return err
	}
	return printJSON(res)
}

func cmdTranscript(args []string) error {
	fs := flag.NewFlagSet("transcript", flag.ExitOnError)
	runID := fs.String("run", "", "run ID")
	dataDir := fs.String("data", defaultDataDir(), "agent data directory")
	fs.Parse(args)

	if *runID == "" {
		return fmt.Errorf("--run is required")
	}
	events, err := eventlog.NewFileStore(eventsDir(*dataDir))
	if err != nil {
		return err
	}
	evs, err := events.Stream(*runID)
	if err != nil {
		return err
	}
	type displayEvent struct {
		Seq       int            `json:"seq"`
		Timestamp string         `json:"timestamp"`
		Kind      string         `json:"kind"`
		Payload   map[string]any `json:"payload"`
	}
	out := make([]displayEvent, len(evs))
	for i, e := range evs {
		out[i] = displayEvent{Seq: e.Seq, Timestamp: e.Timestamp.Format("2006-01-02T15:04:05Z07:00"), Kind: string(e.Kind), Payload: e.Redact()}
	}
	return printJSON(out)
}

func cmdTools(args []string) error {
	fs := flag.NewFlagSet("tools", flag.ExitOnError)
	dataDir := fs.String("data", defaultDataDir(), "agent data directory")
	fs.Parse(args)

	a, err := buildAgent(*dataDir)
	if err != nil {
		return err
	}
	type displayTool struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
	}
	defs := a.Tools.List()
	out := make([]displayTool, len(defs))
	for i, d := range defs {
		perms := make([]string, len(d.Permissions))
		for j, p := range d.Permissions {
			perms[j] = string(p)
		}
		out[i] = displayTool{Name: d.Name, Description: d.Description, Permissions: perms}
	}
	return printJSON(out)
}

func cmdValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ExitOnError)
	workflowPath := fs.String("workflow", "", "path to workflow YAML document")
	dataDir := fs.String("data", defaultDataDir(), "agent data directory")
	fs.Parse(args)

	if *workflowPath == "" {
		return fmt.Errorf("--workflow is required")
	}
	doc, err := os.ReadFile(*workflowPath)
	if err != nil {
		return fmt.Errorf("read workflow: %w", err)
	}
	a, err := buildAgent(*dataDir)
	if err != nil {
		return err
	}
	knownTools := map[string]bool{}
	for _, d := range a.Tools.List() {
		knownTools[d.Name] = true
	}
	_, loadErr := workflow.Load(doc, knownTools)
	result := map[string]any{"valid": loadErr == nil}
	if loadErr != nil {
		result["error"] = loadErr.Error()
	}
	return printJSON(result)
}

// parseInputValue turns a raw --input value (always a string on the
// command line) into the typed value a tool or interact field schema
// expects: a JSON-shaped guess (bool, number, else string).
func parseInputValue(s string) any {
	switch s {
	case "true":
		return true
	case "false":
		return false
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return s
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func defaultDataDir() string {
	if d := os.Getenv("JACKDAW_DATA"); d != "" {
		return d
	}
	return ".jackdaw"
}

func eventsDir(dataDir string) string { return dataDir + "/events" }

// buildAgent wires the registered tools and interaction channels used
// by this CLI binary. Real deployments register real tool handlers and
// a real IVR provider here; this reference build registers example
// tools and a CLI-only interact channel so `run` is exercisable without
// any external service (Constitution Art. II).
func buildAgent(dataDir string) (*agent.Agent, error) {
	events, err := eventlog.NewFileStore(eventsDir(dataDir))
	if err != nil {
		return nil, err
	}
	tools := registerExampleTools()
	channels := map[string]interact.Channel{"cli": clichannel.New()}
	return agent.New(events, tools, channels), nil
}

func registerExampleTools() *tool.Registry {
	r := tool.NewRegistry(nil)
	registerBuiltinTools(r)
	return r
}
