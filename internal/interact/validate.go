package interact

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

var e164Pattern = regexp.MustCompile(`^\+[1-9]\d{6,14}$`)

// ParseAnswer converts a captured raw string (speech transcript or DTMF
// digits) into a typed value per the field's schema, or returns an error
// describing why the answer is invalid (FR-403). It is capture-time
// validation: only values that parse successfully are ever handed to
// the engine.
func ParseAnswer(f FieldSchema, raw string) (any, error) {
	switch f.Type {
	case FieldString:
		if raw == "" {
			return nil, fmt.Errorf("empty answer")
		}
		if len(f.EnumValues) > 0 && !stringIn(f.EnumValues, raw) {
			return nil, fmt.Errorf("must be one of %v", f.EnumValues)
		}
		if f.Pattern != "" {
			re, err := regexp.Compile(f.Pattern)
			if err != nil {
				return nil, fmt.Errorf("invalid pattern in schema: %w", err)
			}
			if !re.MatchString(raw) {
				return nil, fmt.Errorf("does not match expected format")
			}
		}
		return raw, nil

	case FieldEnum:
		if !stringIn(f.EnumValues, raw) {
			return nil, fmt.Errorf("must be one of %v", f.EnumValues)
		}
		return raw, nil

	case FieldInt:
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("expected a whole number")
		}
		if f.Min != nil && float64(n) < *f.Min {
			return nil, fmt.Errorf("must be at least %v", *f.Min)
		}
		if f.Max != nil && float64(n) > *f.Max {
			return nil, fmt.Errorf("must be at most %v", *f.Max)
		}
		return n, nil

	case FieldNumber:
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("expected a number")
		}
		if f.Min != nil && n < *f.Min {
			return nil, fmt.Errorf("must be at least %v", *f.Min)
		}
		if f.Max != nil && n > *f.Max {
			return nil, fmt.Errorf("must be at most %v", *f.Max)
		}
		return n, nil

	case FieldBool:
		switch raw {
		case "yes", "y", "true", "1":
			return true, nil
		case "no", "n", "false", "0":
			return false, nil
		default:
			return nil, fmt.Errorf("expected yes or no")
		}

	case FieldDate:
		t, err := time.Parse("2006-01-02", raw)
		if err != nil {
			return nil, fmt.Errorf("expected a date (YYYY-MM-DD)")
		}
		return t.Format("2006-01-02"), nil

	case FieldTime:
		t, err := time.Parse("15:04", raw)
		if err != nil {
			return nil, fmt.Errorf("expected a time (HH:MM)")
		}
		return t.Format("15:04"), nil

	case FieldE164:
		if !e164Pattern.MatchString(raw) {
			return nil, fmt.Errorf("expected a phone number in E.164 format")
		}
		return raw, nil

	case FieldDigits:
		if f.DigitsLength > 0 && len(raw) != f.DigitsLength {
			return nil, fmt.Errorf("expected exactly %d digits", f.DigitsLength)
		}
		for _, c := range raw {
			if c < '0' || c > '9' {
				return nil, fmt.Errorf("expected digits only")
			}
		}
		return raw, nil

	default:
		return nil, fmt.Errorf("unknown field type %q", f.Type)
	}
}

func stringIn(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
