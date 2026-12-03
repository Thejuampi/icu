package icu

import (
	"encoding/json"
	"errors"
	"testing"
)

// A malformed string literal (only reachable when UnmarshalJSON is called
// directly) keeps both the sentinel and the JSON cause in the chain.
func TestZeppDistanceBadStringLiteralWrapsBothCauses(t *testing.T) {
	t.Parallel()

	var d zeppDistance

	err := d.UnmarshalJSON([]byte(`"unterminated`))
	if !errors.Is(err, ErrZeppWorkoutDistance) {
		t.Fatalf("err = %v, want ErrZeppWorkoutDistance", err)
	}

	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) {
		t.Fatalf("err = %v, want a wrapped *json.SyntaxError", err)
	}
}
