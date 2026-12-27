package report

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Turning reports off waits for a report being queued, and then deletes it
// with the rest.
func TestDeleteWaitsForAQueue(t *testing.T) {
	r, _ := newReporter(t)
	number := filepath.Join(r.Dir, "install_id")
	if err := os.WriteFile(number, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	deleted := make(chan error, 1)
	r.Still = func() Permission {
		go func() { deleted <- Delete(r.Dir, "install_id") }()
		select {
		case err := <-deleted:
			t.Errorf("deleted while a report was being queued: %v", err)
		case <-time.After(50 * time.Millisecond):
		}
		return true
	}
	r.Queue(true, failureOf("F"))
	select {
	case err := <-deleted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("never deleted")
	}
	for _, p := range []string{number, filepath.Join(r.Dir, "telemetry")} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s is back: %v", p, err)
		}
	}
}

// The permission is asked again once the queue is held.
func TestQueueAsksAgainUnderTheLock(t *testing.T) {
	r, _ := newReporter(t)
	r.Still = func() Permission { return false }
	if r.Queue(true, failureOf("F")) || len(queued(t, r)) != 0 {
		t.Errorf("queued %q", queued(t, r))
	}
}

func TestALinkedDataFolderIsNotUsed(t *testing.T) {
	r, _ := newReporter(t)
	c := newCollector(t)
	r.Queue(true, failureOf("F"))
	elsewhere := filepath.Join(t.TempDir(), "kept")
	link := filepath.Join(r.Dir, "telemetry")
	if err := os.Rename(link, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	if r.Queue(true, failureOf("G")) {
		t.Error("queued through a link")
	}
	if n := r.Flush(context.Background(), allow, c.dsn()); n != 0 {
		t.Errorf("sent %d through a link", n)
	}
	if err := Delete(r.Dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Errorf("the link is still there: %v", err)
	}
}
