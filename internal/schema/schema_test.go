package schema

import "testing"

func ptr(f float64) *float64 { return &f }

func TestValidate_RequiredMissing(t *testing.T) {
	s := Schema{Fields: []Field{{Name: "date", Type: TypeString, Required: true}}}
	err := s.Validate(map[string]any{})
	if err == nil {
		t.Fatal("expected error for missing required field")
	}
	verr := err.(*ValidationError)
	if _, ok := verr.Fields["date"]; !ok {
		t.Fatalf("expected field 'date' named in error, got %v", verr.Fields)
	}
}

func TestValidate_WrongType(t *testing.T) {
	s := Schema{Fields: []Field{{Name: "party_size", Type: TypeInt, Required: true, Max: ptr(12)}}}
	err := s.Validate(map[string]any{"party_size": "fourteen"})
	if err == nil {
		t.Fatal("expected error for wrong type")
	}
}

func TestValidate_RangeAndEnum(t *testing.T) {
	s := Schema{Fields: []Field{
		{Name: "party_size", Type: TypeInt, Max: ptr(12)},
		{Name: "status", Type: TypeString, Enum: []string{"open", "closed"}},
	}}
	err := s.Validate(map[string]any{"party_size": float64(14), "status": "pending"})
	if err == nil {
		t.Fatal("expected error")
	}
	verr := err.(*ValidationError)
	if len(verr.Fields) != 2 {
		t.Fatalf("expected 2 field errors, got %v", verr.Fields)
	}
}

func TestValidate_Success(t *testing.T) {
	s := Schema{Fields: []Field{
		{Name: "party_size", Type: TypeInt, Max: ptr(12)},
		{Name: "name", Type: TypeString, Required: true},
	}}
	err := s.Validate(map[string]any{"party_size": float64(4), "name": "Jon"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidate_OptionalMissingOK(t *testing.T) {
	s := Schema{Fields: []Field{{Name: "note", Type: TypeString}}}
	if err := s.Validate(map[string]any{}); err != nil {
		t.Fatalf("optional field should not error when missing: %v", err)
	}
}

func TestSensitiveNames(t *testing.T) {
	s := Schema{Fields: []Field{
		{Name: "phone", Type: TypeString, Sensitive: true},
		{Name: "name", Type: TypeString},
	}}
	got := s.SensitiveNames()
	if len(got) != 1 || got[0] != "phone" {
		t.Fatalf("expected [phone], got %v", got)
	}
}
