package workspace

import (
	"path/filepath"
	"testing"
)

func TestParseRootRemote(t *testing.T) {
	server, p, remote, err := ParseRoot("remote://ab12cd34/srv/app")
	if err != nil || !remote || server != "ab12cd34" || p != "/srv/app" {
		t.Fatalf("ParseRoot(remote://ab12cd34/srv/app) = %q, %q, %v, %v", server, p, remote, err)
	}
	if got := QualifyRoot(server, p); got != "remote://ab12cd34/srv/app" {
		t.Errorf("QualifyRoot(%q, %q) = %q, want remote://ab12cd34/srv/app", server, p, got)
	}
}

// A local absolute root comes back as given, not remote.
func TestParseRootLocal(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	server, p, remote, err := ParseRoot(root)
	if err != nil || remote || server != "" || p != root {
		t.Errorf("ParseRoot(%q) = %q, %q, %v, %v; want %q, local", root, server, p, remote, err, root)
	}
}

func TestParseRootRefusesBadTargets(t *testing.T) {
	for _, bad := range []string{
		"",
		// remote roots that break remote://<8 lowercase hex><absolute clean path>
		"remote://AB/srv",
		"remote://AB12CD34/srv",
		"remote://ab12cd3/srv",
		"remote://ab12cd34relative",
		"remote://ab12cd34",
		"remote://ab12cd34/srv/../etc",
		"remote://ab12cd34/srv/",
		"remote://ab12cd34//srv",
		// NUL bytes, refused before deciding local or remote
		"remote://ab12cd34/srv/\x00app",
		"/srv/\x00app",
		"\x00",
		// relative local roots
		"srv/app",
		"../etc",
		".",
		"remote:/ab12cd34/srv",
	} {
		server, p, remote, err := ParseRoot(bad)
		code, params := CodeOf(err)
		if code != "remote.bad_target" || params["target"] != bad {
			t.Errorf("ParseRoot(%q) err = %v (code %q, params %v), want remote.bad_target {target: %q}", bad, err, code, params, bad)
			continue
		}
		if server != "" || p != "" || remote {
			t.Errorf("ParseRoot(%q) refused but returned %q, %q, %v", bad, server, p, remote)
		}
		if want := "not a valid remote folder: " + bad; err.Error() != want {
			t.Errorf("ParseRoot(%q) text = %q, want %q (the en message with {target})", bad, err.Error(), want)
		}
	}
}
