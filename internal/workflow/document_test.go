package workflow

import "testing"

const validDoc = `
workflow: test/v1
goal:
  description: "reach the end"
  complete_when: { all_present: [result] }
inputs:
  x: string
outputs: [result]
steps:
  - id: step1
    kind: tool
    tool: echo
    args_from: [x]
    writes: [result]
    next: done
  - id: done
    kind: end
    status: achieved
`

func TestLoad_ValidDocument(t *testing.T) {
	def, err := Load([]byte(validDoc), map[string]bool{"echo": true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if def.FirstStepID() != "step1" {
		t.Fatalf("expected first step step1, got %s", def.FirstStepID())
	}
}

func TestLoad_UnreachableStepRejected(t *testing.T) {
	doc := `
workflow: test/v1
goal: { description: "x", complete_when: { all_present: [] } }
steps:
  - id: step1
    kind: end
    status: achieved
  - id: orphan
    kind: end
    status: achieved
`
	_, err := Load([]byte(doc), nil)
	if err == nil {
		t.Fatal("expected error for unreachable step")
	}
}

func TestLoad_DanglingTransitionRejected(t *testing.T) {
	doc := `
workflow: test/v1
goal: { description: "x", complete_when: { all_present: [] } }
steps:
  - id: step1
    kind: tool
    tool: echo
    next: nowhere
`
	_, err := Load([]byte(doc), map[string]bool{"echo": true})
	if err == nil {
		t.Fatal("expected error for dangling transition")
	}
}

func TestLoad_UnknownToolRejected(t *testing.T) {
	doc := `
workflow: test/v1
goal: { description: "x", complete_when: { all_present: [] } }
steps:
  - id: step1
    kind: tool
    tool: ghost
`
	_, err := Load([]byte(doc), map[string]bool{"echo": true})
	if err == nil {
		t.Fatal("expected error for unknown tool")
	}
}

func TestLoad_CycleRejected(t *testing.T) {
	doc := `
workflow: test/v1
goal: { description: "x", complete_when: { all_present: [] } }
steps:
  - id: a
    kind: branch
    on: x
    cases: [{ equals: "1", next: b }]
    default: b
  - id: b
    kind: branch
    on: x
    cases: [{ equals: "1", next: a }]
    default: a
`
	_, err := Load([]byte(doc), nil)
	if err == nil {
		t.Fatal("expected error for cycle")
	}
}

func TestLoad_UndeclaredStateReadRejected(t *testing.T) {
	doc := `
workflow: test/v1
goal: { description: "x", complete_when: { all_present: [] } }
steps:
  - id: step1
    kind: tool
    tool: echo
    args_from: [never_declared]
`
	_, err := Load([]byte(doc), map[string]bool{"echo": true})
	if err == nil {
		t.Fatal("expected error for undeclared state read")
	}
}

func TestLoad_DuplicateStepIDRejected(t *testing.T) {
	doc := `
workflow: test/v1
goal: { description: "x", complete_when: { all_present: [] } }
steps:
  - id: step1
    kind: end
    status: achieved
  - id: step1
    kind: end
    status: achieved
`
	_, err := Load([]byte(doc), nil)
	if err == nil {
		t.Fatal("expected error for duplicate step id")
	}
}
