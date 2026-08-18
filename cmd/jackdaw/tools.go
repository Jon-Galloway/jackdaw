package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"

	"jackdaw/internal/schema"
	"jackdaw/internal/tool"
)

// registerBuiltinTools registers a couple of side-effect-free example
// tools so `jackdaw run` is exercisable out of the box. A real
// deployment registers its own handlers here instead.
func registerBuiltinTools(r *tool.Registry) {
	r.Register(tool.Definition{
		Name:        "text.uppercase",
		Description: "uppercases the 'text' field",
		Input:       schema.Schema{Fields: []schema.Field{{Name: "text", Type: schema.TypeString, Required: true}}},
		Output:      schema.Schema{Fields: []schema.Field{{Name: "text", Type: schema.TypeString, Required: true}}},
	}, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		s, _ := args["text"].(string)
		return map[string]any{"text": strings.ToUpper(s)}, nil
	})

	r.Register(tool.Definition{
		Name:        "math.add",
		Description: "adds fields 'a' and 'b'",
		Input: schema.Schema{Fields: []schema.Field{
			{Name: "a", Type: schema.TypeNumber, Required: true},
			{Name: "b", Type: schema.TypeNumber, Required: true},
		}},
		Output: schema.Schema{Fields: []schema.Field{{Name: "sum", Type: schema.TypeNumber, Required: true}}},
	}, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		a, _ := toFloat(args["a"])
		b, _ := toFloat(args["b"])
		return map[string]any{"sum": a + b}, nil
	})

	// restaurant.book and sms.send are stubs matching the worked example
	// in docs/data-and-events.md, so that documented workflow is
	// literally runnable (`jackdaw validate`/`run`) against this
	// reference binary. A real deployment replaces both with handlers
	// that call an actual booking system and SMS provider.
	r.Register(tool.Definition{
		Name:        "restaurant.book",
		Description: "books a table (stub) and returns a booking reference",
		Input: schema.Schema{Fields: []schema.Field{
			{Name: "restaurant_id", Type: schema.TypeString, Required: true},
			{Name: "date", Type: schema.TypeString, Required: true},
			{Name: "party_size", Type: schema.TypeInt, Required: true},
		}},
		Output: schema.Schema{Fields: []schema.Field{{Name: "booking_ref", Type: schema.TypeString, Required: true}}},
	}, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		return map[string]any{"booking_ref": "bk-" + randomHex(4)}, nil
	})

	r.Register(tool.Definition{
		Name:        "sms.send",
		Description: "sends an SMS (stub) and returns a message SID",
		Input: schema.Schema{Fields: []schema.Field{
			{Name: "phone", Type: schema.TypeString, Required: true, Sensitive: true},
			{Name: "booking_ref", Type: schema.TypeString, Required: true},
		}},
		Output: schema.Schema{Fields: []schema.Field{{Name: "sms_sid", Type: schema.TypeString, Required: true}}},
	}, func(ctx context.Context, args map[string]any) (map[string]any, error) {
		return map[string]any{"sms_sid": "sms-" + randomHex(4)}, nil
	})
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	default:
		return 0, false
	}
}
