package acp

import "errors"

// The causes an agent cannot be run or approved, as a window names them.
const (
	ProblemProgramNotFound     = "program_not_found"    // {program}
	ProblemProjectFile         = "project_file"         // {path}
	ProblemFileUnreadable      = "file_unreadable"      // {path}
	ProblemConfigUnreadable    = "config_unreadable"    // {path}
	ProblemNoFixedVersion      = "no_fixed_version"     // {package}
	ProblemUnverifiableCommand = "unverifiable_command" // {program}
	ProblemCommandEmpty        = "command_empty"
	ProblemUnknownAgent        = "unknown_agent"
	ProblemNoDistribution      = "no_distribution"
	ProblemInvalidAgent        = "invalid_agent"
	ProblemOther               = "other"
)

// CodedError is an error with its cause's name and what it is about.
type CodedError struct {
	Code   string
	Params map[string]string
	Err    error
}

func (e *CodedError) Error() string { return e.Err.Error() }

func (e *CodedError) Unwrap() error { return e.Err }

// Coded names err's cause; param and value may be empty.
func Coded(code, param, value string, err error) error {
	e := &CodedError{Code: code, Err: err}
	if param != "" {
		e.Params = map[string]string{param: value}
	}
	return e
}

// CauseOf is the name of err's cause and what it is about.
func CauseOf(err error) (code string, params map[string]string) {
	var e *CodedError
	if errors.As(err, &e) {
		return e.Code, e.Params
	}
	return ProblemOther, nil
}
