package main

import "errors"

// Coded is a message the window shows a person, with a stable code the page
// translates (desktop/frontend/src/i18n) and the values its sentence embeds
// as Params. Error() is the English sentence, which the page shows as is when
// it does not know the code.
//
// How the code reaches the page:
//   - A bound method that returns a *Coded as its error: Wails v3 sends the
//     page a RuntimeError whose message is Error() and whose cause is
//     json.Marshal(&err) (pkg/application/bindings.go, defaultMarshalError),
//     that is {"code": "...", "params": {...}}. The page reads
//     err.cause?.code and err.cause?.params. A Coded wrapped in more text
//     marshals as {} and is shown as text: the code no longer says it all.
//   - A struct field that carries a reason as text (VaultStatus.Error,
//     GitCommitResult.Error, Share.Error, CLIUsage.Note…) has sibling code and
//     params fields, filled by codeOf.
//
// Codes are namespaced snake_case ("vault.not_configured") and never change
// meaning; a new sentence gets a new code.
type Coded struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
	text   string
}

func (e *Coded) Error() string { return e.text }

// codedErr is a *Coded with params given as key, value pairs.
func codedErr(code, text string, kv ...string) error {
	return newCoded(code, text, kv...)
}

func newCoded(code, text string, kv ...string) *Coded {
	c := &Coded{Code: code, text: text}
	if len(kv) > 0 {
		c.Params = make(map[string]string, len(kv)/2)
		for i := 0; i+1 < len(kv); i += 2 {
			c.Params[kv[i]] = kv[i+1]
		}
	}
	return c
}

// codeOf is err's code and params when a *Coded says all of err (it is err,
// or wraps it with no added text); "" and nil otherwise.
func codeOf(err error) (string, map[string]string) {
	var c *Coded
	if err == nil || !errors.As(err, &c) || c.Error() != err.Error() {
		return "", nil
	}
	return c.Code, c.Params
}
