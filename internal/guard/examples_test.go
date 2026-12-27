package guard

import "testing"

func TestMaySendBesidesExamples(t *testing.T) {
	for text, want := range map[string]bool{
		"+AKIAIOSFODNN7EXAMPLE": true, "a ghp_16C7e42F292c6912E7710c838347Ae178B4a.": true,
		"XAKIAIOSFODNN7EXAMPLE AKIAIOSFODNN7EXAMPLE": true,
		"AKIAIOSFODNN7EXAMPLF":                       false, "ghp_16C7e42F292c6912E7710c838347Ae178B4b": false,
		"AKIAIOSFODNN7EXAMPLE -----BEGIN " + "PRIVATE KEY-----": false,
	} {
		if got := MaySendBesidesExamples(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}
