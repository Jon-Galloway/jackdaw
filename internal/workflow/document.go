// Package workflow implements the declarative workflow document and the
// engine that walks it (spec 003): step sequencing, transactional
// state, error policies, and durable suspension on interact steps.
package workflow

import (
	"fmt"

	"gopkg.in/yaml.v3"
	"jackdaw/internal/interact"
)

type StepKind string

const (
	KindTool     StepKind = "tool"
	KindInteract StepKind = "interact"
	KindBranch   StepKind = "branch"
	KindSubgoal  StepKind = "subgoal"
	KindEnd      StepKind = "end"
)

type ErrorMode string

const (
	ErrorAbort    ErrorMode = "abort"
	ErrorRetry    ErrorMode = "retry"
	ErrorFallback ErrorMode = "fallback"
)

// ErrorPolicy governs what happens when a step fails (FR-303).
type ErrorPolicy struct {
	Mode         ErrorMode `yaml:"mode"`
	RetryCount   int       `yaml:"retry_count"`
	Backoff      string    `yaml:"backoff"`
	FallbackStep string    `yaml:"fallback_step"`
}

// Field mirrors interact.FieldSchema in document form.
type Field struct {
	Name         string   `yaml:"name"`
	Type         string   `yaml:"type"`
	Prompt       string   `yaml:"prompt"`
	Reprompt     string   `yaml:"reprompt"`
	Required     bool     `yaml:"required"`
	Confirm      bool     `yaml:"confirm"`
	Sensitive    bool     `yaml:"sensitive"`
	Retries      int      `yaml:"retries"`
	Min          *float64 `yaml:"min"`
	Max          *float64 `yaml:"max"`
	Pattern      string   `yaml:"pattern"`
	EnumValues   []string `yaml:"enum"`
	DigitsLength int      `yaml:"digits_length"`
}

func (f Field) toInteract() interact.FieldSchema {
	return interact.FieldSchema{
		Name: f.Name, Type: interact.FieldType(f.Type), Prompt: f.Prompt, Reprompt: f.Reprompt,
		Required: f.Required, Confirm: f.Confirm, Sensitive: f.Sensitive, Retries: f.Retries,
		Min: f.Min, Max: f.Max, Pattern: f.Pattern, EnumValues: f.EnumValues, DigitsLength: f.DigitsLength,
	}
}

// BranchCase routes to Next when the branch field equals Equals.
type BranchCase struct {
	Equals string `yaml:"equals"`
	Next   string `yaml:"next"`
}

// CompletionCondition is a predicate over the StateBag (FR-307).
type CompletionCondition struct {
	AllPresent []string `yaml:"all_present"`
}

// Satisfied reports whether state has every key in AllPresent.
func (c CompletionCondition) Satisfied(state StateBag) bool {
	for _, k := range c.AllPresent {
		if _, ok := state[k]; !ok {
			return false
		}
	}
	return true
}

// Step is one node of the workflow graph (FR-302).
type Step struct {
	ID   string   `yaml:"id"`
	Kind StepKind `yaml:"kind"`

	// tool
	Tool     string   `yaml:"tool"`
	ArgsFrom []string `yaml:"args_from"`
	Writes   []string `yaml:"writes"`

	// interact
	Channel    string  `yaml:"channel"`
	Fields     []Field `yaml:"fields"`
	Initiation string  `yaml:"initiation"`
	DeadlineS  int     `yaml:"deadline_seconds"`
	ToField    string  `yaml:"to_field"`

	// branch
	On      string       `yaml:"on"`
	Cases   []BranchCase `yaml:"cases"`
	Default string       `yaml:"default"`

	// subgoal
	Steps        []Step               `yaml:"steps"`
	CompleteWhen *CompletionCondition `yaml:"complete_when"`

	// end
	Status string `yaml:"status"`

	OnError ErrorPolicy `yaml:"on_error"`
	Next    string      `yaml:"next"`
}

// Definition is the fully parsed, validated workflow document (FR-301).
type Definition struct {
	Name string `yaml:"workflow"`
	Goal struct {
		Description  string              `yaml:"description"`
		CompleteWhen CompletionCondition `yaml:"complete_when"`
	} `yaml:"goal"`
	Inputs  map[string]string `yaml:"inputs"`
	Outputs []string          `yaml:"outputs"`
	Steps   []Step            `yaml:"steps"`

	byID      map[string]*Step
	firstStep string
}

// StepByID looks up a step anywhere in the document, including nested
// subgoal steps, by its (document-unique) ID.
func (d *Definition) StepByID(id string) (*Step, bool) {
	s, ok := d.byID[id]
	return s, ok
}

// FirstStepID returns the entry point of the workflow.
func (d *Definition) FirstStepID() string { return d.firstStep }

// ValidationReport collects every structural problem found at load time
// (FR-304) so a workflow document either starts clean or never starts.
type ValidationReport struct {
	Errors []string
}

func (r *ValidationReport) add(format string, args ...any) {
	r.Errors = append(r.Errors, fmt.Sprintf(format, args...))
}

func (r *ValidationReport) ok() bool { return len(r.Errors) == 0 }

func (r ValidationReport) Error() string {
	return fmt.Sprintf("workflow validation failed with %d error(s): %v", len(r.Errors), r.Errors)
}

// Load parses and fully validates a workflow document (FR-304).
// knownTools is the set of tool names available in the registry the
// engine will run against; unknown tool references are rejected here,
// before any run starts.
func Load(doc []byte, knownTools map[string]bool) (*Definition, error) {
	var def Definition
	if err := yaml.Unmarshal(doc, &def); err != nil {
		return nil, fmt.Errorf("workflow: parse: %w", err)
	}
	if err := finalize(&def, knownTools); err != nil {
		return nil, err
	}
	return &def, nil
}

// LoadFromDefinition re-indexes and re-validates a Definition that was
// deserialized directly (e.g. from JSON embedded in an event log, per
// agent.Resume/FR-004) rather than parsed from a YAML document. Tool
// references are not re-checked against a registry here — a missing
// tool still surfaces correctly as a runtime tool_not_found error.
func LoadFromDefinition(def *Definition) (*Definition, error) {
	if err := finalize(def, nil); err != nil {
		return nil, err
	}
	return def, nil
}

func finalize(def *Definition, knownTools map[string]bool) error {
	report := &ValidationReport{}
	def.byID = map[string]*Step{}
	indexSteps(def, def.Steps, report)

	if len(def.Steps) == 0 {
		report.add("workflow has no steps")
	} else {
		def.firstStep = def.Steps[0].ID
	}

	validateSteps(def, report, knownTools)
	checkReachability(def, report)
	checkAcyclic(def, report)

	if !report.ok() {
		return *report
	}
	return nil
}

// indexSteps flattens the (possibly nested, via subgoal) step tree into
// a single ID->*Step map, rejecting duplicate IDs anywhere.
func indexSteps(def *Definition, steps []Step, report *ValidationReport) {
	for i := range steps {
		s := &steps[i]
		if s.ID == "" {
			report.add("a step is missing an id")
			continue
		}
		if _, dup := def.byID[s.ID]; dup {
			report.add("duplicate step id %q", s.ID)
			continue
		}
		def.byID[s.ID] = s
		if s.Kind == KindSubgoal {
			indexSteps(def, s.Steps, report)
		}
	}
}

func validateSteps(def *Definition, report *ValidationReport, knownTools map[string]bool) {
	declared := declaredStateKeys(def)
	for id, s := range def.byID {
		switch s.Kind {
		case KindTool:
			if s.Tool == "" {
				report.add("step %q: tool step must name a tool", id)
			} else if knownTools != nil && !knownTools[s.Tool] {
				report.add("step %q: references unknown tool %q", id, s.Tool)
			}
			for _, a := range s.ArgsFrom {
				if !declared[a] {
					report.add("step %q: args_from references undeclared state key %q", id, a)
				}
			}
		case KindInteract:
			if s.Channel == "" {
				report.add("step %q: interact step must name a channel", id)
			}
			if len(s.Fields) == 0 {
				report.add("step %q: interact step must declare at least one field", id)
			}
		case KindBranch:
			if s.On == "" {
				report.add("step %q: branch step must set 'on'", id)
			} else if !declared[s.On] {
				report.add("step %q: branch 'on' references undeclared state key %q", id, s.On)
			}
			if len(s.Cases) == 0 {
				report.add("step %q: branch step must declare at least one case", id)
			}
			for _, c := range s.Cases {
				if c.Next != "" {
					if _, ok := def.byID[c.Next]; !ok {
						report.add("step %q: branch case targets unknown step %q", id, c.Next)
					}
				}
			}
			if s.Default != "" {
				if _, ok := def.byID[s.Default]; !ok {
					report.add("step %q: branch default targets unknown step %q", id, s.Default)
				}
			}
		case KindSubgoal:
			if s.CompleteWhen == nil {
				report.add("step %q: subgoal step must declare complete_when", id)
			}
			if len(s.Steps) == 0 {
				report.add("step %q: subgoal step must declare nested steps", id)
			}
		case KindEnd:
			if s.Status == "" {
				report.add("step %q: end step must declare status", id)
			}
		default:
			report.add("step %q: unknown kind %q", id, s.Kind)
		}

		if s.Kind != KindEnd {
			if s.OnError.Mode == "" {
				s.OnError.Mode = ErrorAbort
			}
			if s.Next != "" {
				if _, ok := def.byID[s.Next]; !ok {
					report.add("step %q: next targets unknown step %q", id, s.Next)
				}
			}
			if s.OnError.Mode == ErrorFallback && s.OnError.FallbackStep != "" {
				if _, ok := def.byID[s.OnError.FallbackStep]; !ok {
					report.add("step %q: fallback targets unknown step %q", id, s.OnError.FallbackStep)
				}
			}
		}
	}
}

// declaredStateKeys is every key that may legally be read: workflow
// inputs, plus every step's declared writes and every interact field
// name anywhere in the document (FR-304's "declared state reads").
func declaredStateKeys(def *Definition) map[string]bool {
	keys := map[string]bool{}
	for k := range def.Inputs {
		keys[k] = true
	}
	for _, s := range def.byID {
		for _, w := range s.Writes {
			keys[w] = true
		}
		for _, f := range s.Fields {
			keys[f.Name] = true
		}
	}
	return keys
}

func checkReachability(def *Definition, report *ValidationReport) {
	if def.firstStep == "" {
		return
	}
	visited := map[string]bool{}
	var walk func(id string)
	walk = func(id string) {
		if id == "" || visited[id] {
			return
		}
		s, ok := def.byID[id]
		if !ok {
			return
		}
		visited[id] = true
		walk(s.Next)
		for _, c := range s.Cases {
			walk(c.Next)
		}
		walk(s.Default)
		if s.OnError.Mode == ErrorFallback {
			walk(s.OnError.FallbackStep)
		}
		for _, nested := range s.Steps {
			walk(nested.ID)
		}
	}
	walk(def.firstStep)
	// also walk from every subgoal's nested first step explicitly,
	// since subgoals are entered via their parent, not via Next chains
	for _, s := range def.byID {
		if s.Kind == KindSubgoal && len(s.Steps) > 0 && visited[s.ID] {
			walk(s.Steps[0].ID)
		}
	}
	for id := range def.byID {
		if !visited[id] {
			report.add("step %q is unreachable", id)
		}
	}
}

// checkAcyclic rejects any cycle in the Next/Cases/Default/Fallback
// graph. v1 requires an acyclic step graph — stricter than the spec's
// "cycle without an exit condition is rejected" (Constitution Art. V:
// simplest thing that satisfies the requirement), since every rejected
// cycle here is a fortiori a cycle the spec also requires rejecting.
func checkAcyclic(def *Definition, report *ValidationReport) {
	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := map[string]int{}
	var visit func(id string) bool
	visit = func(id string) bool {
		if id == "" {
			return true
		}
		switch color[id] {
		case gray:
			return false
		case black:
			return true
		}
		color[id] = gray
		s, ok := def.byID[id]
		if !ok {
			color[id] = black
			return true
		}
		targets := []string{s.Next, s.Default}
		for _, c := range s.Cases {
			targets = append(targets, c.Next)
		}
		if s.OnError.Mode == ErrorFallback {
			targets = append(targets, s.OnError.FallbackStep)
		}
		for _, t := range targets {
			if !visit(t) {
				return false
			}
		}
		color[id] = black
		return true
	}
	for id := range def.byID {
		if color[id] == white {
			if !visit(id) {
				report.add("step graph contains a cycle reachable from %q", id)
			}
		}
	}
}
