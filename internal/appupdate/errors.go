package appupdate

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// Why an attempt failed (UpdateStatus.Reason).
const (
	ReasonNetwork   = "network"
	ReasonDisk      = "disk"
	ReasonChecksum  = "checksum"
	ReasonCancelled = "cancelled"
)

var (
	// ErrBusy is another download or clean-up holding the updates folder.
	ErrBusy = errors.New("another process or download is using the update folder")
	// ErrCancelled is the cause to cancel with when the person presses
	// Cancel; any other cancellation (the app closing) records nothing.
	ErrCancelled = errors.New("the update download was cancelled")
)

// Failure is an attempt that failed, and why.
type Failure struct {
	Reason string
	Err    error
}

func (f *Failure) Error() string { return f.Reason + ": " + f.Err.Error() }
func (f *Failure) Unwrap() error { return f.Err }

func failure(reason string, err error) error { return &Failure{Reason: reason, Err: err} }

// Reason is the code of err, "" when it says nothing about the build (the app
// closing, another download running).
func Reason(err error) string {
	var f *Failure
	var v *VerifyError
	switch {
	case errors.Is(err, ErrCancelled):
		return ReasonCancelled
	case errors.As(err, &f):
		return f.Reason
	case errors.As(err, &v):
		return v.Check
	}
	return ""
}

// DiskError reports whether err came from the file system.
func DiskError(err error) bool {
	var p *fs.PathError
	var l *os.LinkError // a rename or a link
	return errors.As(err, &p) || errors.As(err, &l) || errors.Is(err, syscall.ENOSPC)
}
