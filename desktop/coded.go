package main

import "github.com/Guria-Studio/orch/internal/workspace"

// Coded is a message the window shows a person, with a stable code the page
// translates (desktop/frontend/src/i18n). It lives in internal/workspace so
// the seam and the server side return the same type; see the doc there for
// how the code reaches the page. The alias keeps the bound types' JSON and
// the Wails bindings as they were.
type Coded = workspace.Coded

// codedErr is a *Coded with params given as key, value pairs.
func codedErr(code, text string, kv ...string) error {
	return workspace.NewCoded(code, text, kv...)
}

func newCoded(code, text string, kv ...string) *Coded {
	return workspace.NewCoded(code, text, kv...)
}

// codeOf is err's code and params when a *Coded says all of err (it is err,
// or wraps it with no added text); "" and nil otherwise.
func codeOf(err error) (string, map[string]string) {
	return workspace.CodeOf(err)
}
