package vcs

import "testing"

func TestHideUserinfo(t *testing.T) {
	for in, want := range map[string]string{
		"fatal: 'https://tok@host/o/r.git/' and http://a:b@h:8/p": "fatal: 'https://host/o/r.git/' and http://h:8/p",
		"https://host/o/r@v2, mail a@b.test":                      "https://host/o/r@v2, mail a@b.test",
		"git@host:o/r.git":                                        "git@host:o/r.git",
	} {
		if got := HideUserinfo(in, ""); got != want {
			t.Errorf("HideUserinfo(%q) = %q, want %q", in, got, want)
		}
	}
}
