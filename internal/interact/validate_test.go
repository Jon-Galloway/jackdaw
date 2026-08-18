package interact

import "testing"

func TestParseAnswer_IntRange(t *testing.T) {
	max := 12.0
	f := FieldSchema{Name: "party_size", Type: FieldInt, Max: &max}
	if _, err := ParseAnswer(f, "14"); err == nil {
		t.Fatal("expected range error for 14 > 12")
	}
	v, err := ParseAnswer(f, "4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v.(int64) != 4 {
		t.Fatalf("expected 4, got %v", v)
	}
}

func TestParseAnswer_E164(t *testing.T) {
	f := FieldSchema{Name: "phone", Type: FieldE164}
	if _, err := ParseAnswer(f, "555-1234"); err == nil {
		t.Fatal("expected error for non-E164 input")
	}
	v, err := ParseAnswer(f, "+15551234567")
	if err != nil || v != "+15551234567" {
		t.Fatalf("unexpected result: %v %v", v, err)
	}
}

func TestParseAnswer_Date(t *testing.T) {
	f := FieldSchema{Name: "date", Type: FieldDate}
	if _, err := ParseAnswer(f, "next friday"); err == nil {
		t.Fatal("expected error for unparseable date")
	}
	v, err := ParseAnswer(f, "2026-08-21")
	if err != nil || v != "2026-08-21" {
		t.Fatalf("unexpected result: %v %v", v, err)
	}
}

func TestParseAnswer_Digits(t *testing.T) {
	f := FieldSchema{Name: "pin", Type: FieldDigits, DigitsLength: 4}
	if _, err := ParseAnswer(f, "12a4"); err == nil {
		t.Fatal("expected error for non-digit input")
	}
	if _, err := ParseAnswer(f, "123"); err == nil {
		t.Fatal("expected error for wrong length")
	}
	v, err := ParseAnswer(f, "1234")
	if err != nil || v != "1234" {
		t.Fatalf("unexpected result: %v %v", v, err)
	}
}
