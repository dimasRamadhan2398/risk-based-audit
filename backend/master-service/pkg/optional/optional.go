// Package optional holds JSON request fields that tell an absent key apart
// from an explicit null, for partial updates where null clears a value and an
// absent key keeps the stored one.
package optional

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

// Value is a JSON field that records whether the key was present. Set is
// false when the key is absent; Null is true when it was sent as null.
type Value[T any] struct {
	Set  bool
	Null bool
	V    T
}

// UnmarshalJSON implements json.Unmarshaler. It is only called when the key is
// present in the object.
func (o *Value[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Null = true
		var zero T
		o.V = zero
		return nil
	}
	o.Null = false
	return json.Unmarshal(b, &o.V)
}

// Ptr returns nil when absent or null, else a pointer to the value.
func (o Value[T]) Ptr() *T {
	if !o.Set || o.Null {
		return nil
	}
	v := o.V
	return &v
}

// String is an optional JSON string.
type String = Value[string]

// Float64 is an optional JSON number.
type Float64 = Value[float64]

// UUID parses an optional string id. Absent, null and "" all give a nil id;
// ok is false when the value is present but not a UUID.
func UUID(o String) (id *uuid.UUID, ok bool) {
	if !o.Set || o.Null || strings.TrimSpace(o.V) == "" {
		return nil, true
	}
	parsed, err := uuid.Parse(strings.TrimSpace(o.V))
	if err != nil {
		return nil, false
	}
	return &parsed, true
}
