package judge

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
)

// home is a HOME of the test's own, with the two personal files in it.
func home(t *testing.T) (store, approved string) {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv(TestDirEnv, filepath.Join(h, ".orch"))
	store, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if store != filepath.Join(h, ".orch", "judge.json") {
		t.Fatalf("Path = %s", store)
	}
	return store, filepath.Join(h, ".orch", "approvals.json")
}

func access(t *testing.T, store, destination string) Access {
	t.Helper()
	p, err := Load(store)
	if err != nil {
		t.Fatal(err)
	}
	return p.Access(destination)
}

func TestStoreIsPrivate(t *testing.T) {
	store, _ := home(t)
	if got := access(t, store, "openrouter"); got != (Access{URL: "https://openrouter.ai/api/v1/decisions"}) {
		t.Fatalf("with no file: %+v", got)
	}
	if err := SetKey(store, "openrouter", fakeKey); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{store: 0o600, filepath.Dir(store): 0o700} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want %o", path, info.Mode(), err, want)
		}
	}
	if got := access(t, store, "openrouter"); got.Key != fakeKey {
		t.Error("the key was not kept")
	}
	if got := access(t, store, "typesafe"); got != (Access{URL: "https://api.typesafe.ai/v1/systemone"}) {
		t.Errorf("each destination has its own key: %+v", got)
	}
	// A file somebody else can read is not used.
	if err := os.Chmod(store, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(store); err == nil || strings.Contains(err.Error(), fakeKey) {
		t.Errorf("a readable file: %v", err)
	}
	if err := SetKey(store, "typesafe", fakeKey); err == nil || strings.Contains(err.Error(), fakeKey) {
		t.Errorf("writing over it: %v", err)
	}
}

func TestStoreKeepsWhatItDoesNotKnow(t *testing.T) {
	store, _ := home(t)
	if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store, []byte(`{"later":{"x":1},"openrouter":{"note":"mine"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(store, "openrouter", fakeKey); err != nil {
		t.Fatal(err)
	}
	if err := RemoveKey(store, "openrouter"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"later"`, `"x": 1`, `"note": "mine"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s is gone:\n%s", want, b)
		}
	}
	if strings.Contains(string(b), fakeKey) {
		t.Error("the key was not removed")
	}
}

func TestStoreRefusesABadKeyOrDestination(t *testing.T) {
	store, _ := home(t)
	for _, key := range []string{"", "a b", "a\nb", strings.Repeat("k", 513)} {
		if err := SetKey(store, "openrouter", key); err == nil || key != "" && strings.Contains(err.Error(), key) {
			t.Errorf("SetKey(%.10q) = %v", key, err)
		}
	}
	if err := SetKey(store, "openai", fakeKey); err == nil {
		t.Error("an unknown destination took a key")
	}
}

func TestAnAddressChangeDropsKeyAndApproval(t *testing.T) {
	store, approved := home(t)
	root := t.TempDir()
	if got := access(t, store, "9router").URL; got != "http://localhost:20128" {
		t.Errorf("9router by default: %q", got)
	}
	if got := access(t, store, "own").URL; got != "" {
		t.Errorf("own has no default: %q", got)
	}
	for _, destination := range []string{"own", "9router"} {
		if err := SetAddress(store, destination, "http://127.0.0.1:9999"); err != nil {
			t.Fatal(err)
		}
		if err := SetKey(store, destination, fakeKey); err != nil {
			t.Fatal(err)
		}
		e := approvals.Judge{Model: "m", URL: "http://127.0.0.1:9999"}
		if err := approvals.ApproveJudge(approved, root, destination, e, time.Unix(0, 0)); err != nil {
			t.Fatal(err)
		}
	}
	// The same address again changes nothing.
	if err := SetAddress(store, "own", "http://127.0.0.1:9999"); err != nil {
		t.Fatal(err)
	}
	if access(t, store, "own").Key != fakeKey {
		t.Error("writing the same address dropped the key")
	}
	if err := SetAddress(store, "own", "https://kev.example.com/v1"); err != nil {
		t.Fatal(err)
	}
	if got := access(t, store, "own"); got.Key != "" || got.URL != "https://kev.example.com/v1" {
		t.Errorf("after the change: %q, key kept: %v", got.URL, got.Key != "")
	}
	f, err := approvals.Load(approved)
	if err != nil {
		t.Fatal(err)
	}
	if f.JudgeApproved(root, "", "own", "m", "http://127.0.0.1:9999") {
		t.Error("the old approval of own survived")
	}
	if !f.JudgeApproved(root, "", "9router", "m", "http://127.0.0.1:9999") || access(t, store, "9router").Key != fakeKey {
		t.Error("the other destination was touched")
	}
	if err := SetAddress(store, "openrouter", "https://elsewhere.example"); err == nil {
		t.Error("a fixed destination took an address")
	}
}

func TestAddressRule(t *testing.T) {
	for _, ok := range []string{
		"https://kev.example.com", "http://localhost:11434", "http://127.0.0.1:20128/v1", "http://[::1]:8000",
		"http://192.168.1.20:8000/v1/systemone", "http://10.0.0.4", "http://100.101.2.3:8000",
	} {
		if err := CheckAddress(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"http://kev.example.com", "http://8.8.8.8", "http://169.254.169.254", "ftp://localhost", "localhost:8000",
		"https://user:" + fakeKey + "@host", "https://host/?key=" + fakeKey, "https://host/#x", "https://", "http://0.0.0.0:80", "https://ho st",
		// A name under localhost can be answered by DNS.
		"http://box.localhost", "http://x.localhost:8000", "http://localhost.",
	} {
		if err := CheckAddress(bad); err == nil || strings.Contains(err.Error(), fakeKey) {
			t.Errorf("%s: %v, want a refusal that quotes no secret", bad, err)
		}
	}
}

func TestEndpointDoesNotDoubleV1(t *testing.T) {
	for address, want := range map[string]string{
		"http://localhost:20128":                 "http://localhost:20128/v1/systemone",
		"http://localhost:20128/":                "http://localhost:20128/v1/systemone",
		"http://localhost:20128/v1":              "http://localhost:20128/v1/systemone",
		"http://localhost:20128/v1/":             "http://localhost:20128/v1/systemone",
		"http://localhost:20128/v1/systemone/":   "http://localhost:20128/v1/systemone",
		"https://host/proxy":                     "https://host/proxy/v1/systemone",
		"https://api.perplexity.ai/v1/decisions": "https://api.perplexity.ai/v1/decisions",
		"":                                       "",
	} {
		if got := Endpoint(address); got != want {
			t.Errorf("Endpoint(%q) = %q, want %q", address, got, want)
		}
	}
}

func TestStoreRefusesARelativeHome(t *testing.T) {
	t.Setenv("HOME", "somewhere")
	if _, err := approvals.Dir(); err == nil {
		t.Error("a relative HOME was taken")
	}
}

// Changing an address drops approvals, and under go test without a folder
// given it reaches none, whoever calls it.
func TestSetAddressReachesNoApprovalOfThePersonUnderGoTest(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv(TestDirEnv, "")
	root, approved := t.TempDir(), filepath.Join(dir, ".orch", "approvals.json")
	e := approvals.Judge{Model: "m", URL: "http://127.0.0.1:1"}
	if err := approvals.ApproveJudge(approved, root, "own", e, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(t.TempDir(), "judge.json")
	if err := SetAddress(store, "own", "http://127.0.0.1:2"); err == nil {
		t.Error("an address was set with no folder given")
	}
	f, err := approvals.Load(approved)
	if err != nil || !f.JudgeApproved(root, "", "own", "m", "http://127.0.0.1:1") {
		t.Errorf("the approval was dropped: %v", err)
	}
}

// A key is saved only for the address the person was shown.
func TestSetKeyAt(t *testing.T) {
	store, _ := home(t)
	if err := SetAddress(store, Own, "http://127.0.0.1:2"); err != nil {
		t.Fatal(err)
	}
	var changed *AddressChanged
	if err := SetKeyAt(store, Own, fakeKey, "http://127.0.0.1:1"); !errors.As(err, &changed) || changed.Address != "http://127.0.0.1:2" || strings.Contains(err.Error(), fakeKey) {
		t.Fatalf("err = %v", err)
	}
	if got := access(t, store, Own).Key; got != "" {
		t.Error("the key was saved for another address")
	}
	if err := SetKeyAt(store, Own, fakeKey, "http://127.0.0.1:2"); err != nil || access(t, store, Own).Key != fakeKey {
		t.Fatalf("err = %v", err)
	}
}
