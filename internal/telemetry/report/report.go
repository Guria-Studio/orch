// Package report builds anonymous error reports from closed lists only, keeps
// them in a small queue on disk and posts them as Sentry envelopes.
//
// It takes no message, no error text and no path: what a caller can say is a
// Component, a Kind, a Code and a Stack, and a Stack only comes from the
// constructors in this package. It never decides whether it may send: every
// call that writes or sends takes the caller's Permission.
package report

// Permission is the caller's answer to "may this computer report errors?".
// False, its zero value, neither queues nor sends.
type Permission bool

// Component is the part of orch that failed.
type Component uint8

// The components.
const (
	CLI Component = iota + 1
	Server
	Dashboard
	App
	Window
)

// Kind is the failure type, sent as exception.type. Zero is "other".
type Kind uint8

// The failure types.
const (
	OtherKind Kind = iota
	Panic
	NilDereference
	IndexOutOfRange
	SliceOutOfRange
	NilMapWrite
	ConcurrentMapAccess
	TypeAssertion
	DivideByZero
	StackOverflow
	OutOfMemory
	Deadlock
	UnexpectedSignal
	JSError
	JSTypeError
	JSReferenceError
	JSRangeError
	JSSyntaxError
	JSRejection
	JSRender
	StartFailed
	UpdateCheck
	UpdateDownload
	UpdateVerify
	UpdateInstall
	UpdateReplace
)

// Code says why, when a Kind alone does not. Zero is "other".
type Code uint8

// The codes: why orch run could not start, then why an update failed.
const (
	OtherCode Code = iota
	Config
	Tasks
	MissingAgent
	NoSession
	Git
	Database
	Sandbox
	Network
	Disk
	Checksum
	Cancelled
	Team
	Signature
	Gatekeeper
	GatekeeperOff
	Version
	System
	SelfCheck
)

// Failure is everything a caller can say about one error.
type Failure struct {
	Component Component
	Kind      Kind
	Code      Code
	Stack     Stack
}
