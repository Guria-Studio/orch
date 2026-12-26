package contract

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// A dispatch carries the whole environment of the machine, secrets included:
// printing it, in a log or a failed assertion, must show none of it.
func TestAnEnvironmentIsNeverPrinted(t *testing.T) {
	const value = "invented-value-7f3a" // no real secret: the test's own
	env := []string{"SOME_TOKEN=" + value, "HOME=/home/you"}
	d := Dispatch{Env: env}
	r := VerifyRequest{Env: env}
	hexed := fmt.Sprintf("%x", "invented")

	check := func(t *testing.T, got string) {
		t.Helper()
		for _, part := range []string{value, "SOME_TOKEN", hexed, strings.ToUpper(hexed), "0x69, 0x6e"} {
			if strings.Contains(got, part) {
				t.Errorf("the output holds %q", part)
			}
		}
		if !strings.Contains(got, "2 variables") {
			t.Error("the output does not say how many variables there are")
		}
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		for name, x := range map[string]any{
			"the field": d.Env, "a dispatch": d, "its pointer": &d, "a verify request": r,
		} {
			t.Run(verb+" "+name, func(t *testing.T) { check(t, fmt.Sprintf(verb, x)) })
		}
	}
	for name, handler := range map[string]func(*bytes.Buffer) slog.Handler{
		"slog text": func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
		"slog json": func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			slog.New(handler(&out)).Info("dispatch", "env", d.Env)
			check(t, out.String())
		})
	}
}
