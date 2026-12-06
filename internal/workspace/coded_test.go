package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestCodedKeepsCodeAndParams(t *testing.T) {
	var err error = NewCoded("git.paths_too_many", "too many files at once (7)", "count", "7")
	wrapped := fmt.Errorf("%w", err) // no added text: the code still says it all

	var c *Coded
	if !errors.As(wrapped, &c) || c.Code != "git.paths_too_many" {
		t.Fatalf("errors.As lost the code: %v", c)
	}
	code, params := CodeOf(wrapped)
	if code != "git.paths_too_many" || !reflect.DeepEqual(params, map[string]string{"count": "7"}) {
		t.Errorf("CodeOf = %q %v", code, params)
	}
	b, merr := json.Marshal(&err)
	if merr != nil {
		t.Fatalf("json.Marshal: %v", merr)
	}
	if string(b) != `{"code":"git.paths_too_many","params":{"count":"7"}}` {
		t.Errorf("json = %s", b)
	}

	more := fmt.Errorf("x: %w", err)
	if code, _ := CodeOf(more); code != "" {
		t.Errorf("CodeOf(with added text) = %q, want none", code)
	}
	if code, _ := CodeOf(nil); code != "" {
		t.Errorf("CodeOf(nil) = %q", code)
	}
}
