package appupdate

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// Each failed download and verification is told of, once, and nothing else.
func TestManagerReportsFailures(t *testing.T) {
	r := newManagerRig(t)
	var told []string
	r.m.Report = func(err error) {
		r.set(func() { told = append(told, err.Error()) })
	}
	r.m.Start(context.Background())
	r.offer("v0.31.0")
	r.set(func() { r.fetchErr = errors.New("download broke") })
	r.offer("v0.32.0")
	// Kept by an earlier run, and no longer what it was.
	r.set(func() { r.fetchErr, r.verifyErr = nil, &VerifyError{Check: CheckSignature, Err: errors.New("changed")} })
	r.kept("v0.33.0")
	r.manager("v0.30.0").Start(context.Background()) // another process: no Report
	r.kept("v0.33.0")
	later := r.manager("v0.30.0")
	later.Report = r.m.Report
	later.Start(context.Background())
	want := []string{"download broke", "the update failed the signature check: changed"}
	if !slices.Equal(told, want) {
		t.Errorf("told %q, want %q", told, want)
	}
}
