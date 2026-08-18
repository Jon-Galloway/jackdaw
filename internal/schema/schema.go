// Package schema validates map[string]any payloads against a small,
// JSON-Schema-flavored field declaration: types, required, enum, numeric
// range, string length/pattern. It backs tool input/output validation
// (spec 002) and is deliberately a practical subset, not a full JSON
// Schema implementation (Constitution Art. V).
package schema

import (
	"fmt"
	"regexp"
	"sort"
)

type Type string

const (
	TypeString Type = "string"
	TypeInt    Type = "int"
	TypeNumber Type = "number"
	TypeBool   Type = "bool"
	TypeObject Type = "object"
	TypeArray  Type = "array"
)

// Field declares one payload field's shape and constraints.
type Field struct {
	Name      string
	Type      Type
	Required  bool
	Sensitive bool
	Enum      []string
	Min       *float64
	Max       *float64
	MinLength *int
	MaxLength *int
	Pattern   string
}

// Schema is an ordered set of field declarations.
type Schema struct {
	Fields []Field
}

// SensitiveNames returns the names of fields marked sensitive.
func (s Schema) SensitiveNames() []string {
	var names []string
	for _, f := range s.Fields {
		if f.Sensitive {
			names = append(names, f.Name)
		}
	}
	sort.Strings(names)
	return names
}

// ValidationError reports one or more field-level failures.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validation failed for %d field(s)", len(e.Fields))
}

func newValidationError() *ValidationError {
	return &ValidationError{Fields: map[string]string{}}
}

// Validate checks data against the schema, returning a *ValidationError
// naming every offending field if any check fails.
func (s Schema) Validate(data map[string]any) error {
	verr := newValidationError()
	for _, f := range s.Fields {
		v, present := data[f.Name]
		if !present {
			if f.Required {
				verr.Fields[f.Name] = "required field is missing"
			}
			continue
		}
		if msg := validateField(f, v); msg != "" {
			verr.Fields[f.Name] = msg
		}
	}
	if len(verr.Fields) > 0 {
		return verr
	}
	return nil
}

func validateField(f Field, v any) string {
	switch f.Type {
	case TypeString:
		s, ok := v.(string)
		if !ok {
			return "expected string"
		}
		if f.MinLength != nil && len(s) < *f.MinLength {
			return fmt.Sprintf("shorter than minimum length %d", *f.MinLength)
		}
		if f.MaxLength != nil && len(s) > *f.MaxLength {
			return fmt.Sprintf("longer than maximum length %d", *f.MaxLength)
		}
		if f.Pattern != "" {
			re, err := regexp.Compile(f.Pattern)
			if err != nil {
				return fmt.Sprintf("invalid pattern in schema: %v", err)
			}
			if !re.MatchString(s) {
				return fmt.Sprintf("does not match pattern %q", f.Pattern)
			}
		}
		if len(f.Enum) > 0 && !contains(f.Enum, s) {
			return fmt.Sprintf("must be one of %v", f.Enum)
		}
	case TypeInt:
		n, ok := asFloat(v)
		if !ok || n != float64(int64(n)) {
			return "expected integer"
		}
		if msg := checkRange(f, n); msg != "" {
			return msg
		}
	case TypeNumber:
		n, ok := asFloat(v)
		if !ok {
			return "expected number"
		}
		if msg := checkRange(f, n); msg != "" {
			return msg
		}
	case TypeBool:
		if _, ok := v.(bool); !ok {
			return "expected bool"
		}
	case TypeObject:
		if _, ok := v.(map[string]any); !ok {
			return "expected object"
		}
	case TypeArray:
		if _, ok := v.([]any); !ok {
			return "expected array"
		}
	default:
		return fmt.Sprintf("unknown field type %q in schema", f.Type)
	}
	return ""
}

func checkRange(f Field, n float64) string {
	if f.Min != nil && n < *f.Min {
		return fmt.Sprintf("below minimum %v", *f.Min)
	}
	if f.Max != nil && n > *f.Max {
		return fmt.Sprintf("above maximum %v", *f.Max)
	}
	return ""
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
