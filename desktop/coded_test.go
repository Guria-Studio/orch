package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

// A coded error reads as its English sentence, and reaches the page with its
// code and params as the Wails error's cause: Wails marshals a bound method's
// error with json.Marshal(&err) (pkg/application/bindings.go,
// defaultMarshalError), which this mimics.
func TestCodedError(t *testing.T) {
	err := codedErr("git.paths_too_many", "too many files at once (7); use Stage all", "count", "7")
	if err.Error() != "too many files at once (7); use Stage all" {
		t.Errorf("Error() = %q", err.Error())
	}
	b, jerr := json.Marshal(&err)
	if jerr != nil {
		t.Fatal(jerr)
	}
	if string(b) != `{"code":"git.paths_too_many","params":{"count":"7"}}` {
		t.Errorf("cause = %s", b)
	}
	if code, params := codeOf(err); code != "git.paths_too_many" || !reflect.DeepEqual(params, map[string]string{"count": "7"}) {
		t.Errorf("codeOf = %q %v", code, params)
	}

	// Without params the field is left out.
	plain := codedErr("share.shutting_down", "orch is shutting down")
	if b, _ := json.Marshal(&plain); string(b) != `{"code":"share.shutting_down"}` {
		t.Errorf("cause = %s", b)
	}

	// A code says what the whole message says: once wrapped with more text it
	// no longer does, and the page shows the text instead.
	wrapped := fmt.Errorf("%q is %w", "x", plain)
	if code, _ := codeOf(wrapped); code != "" {
		t.Errorf("codeOf(wrapped) = %q, want none", code)
	}
	if !errors.Is(wrapped, plain) {
		t.Error("a wrapped coded error is no longer found by errors.Is")
	}
	if code, _ := codeOf(errors.New("plain")); code != "" {
		t.Errorf("codeOf(plain) = %q", code)
	}
	if code, _ := codeOf(nil); code != "" {
		t.Errorf("codeOf(nil) = %q", code)
	}
}
