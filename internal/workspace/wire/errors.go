package wire

import (
	"errors"
	"fmt"
	"sort"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// JSON-RPC error codes this protocol uses.
const (
	CodeRefused        = -32001 // a *workspace.Coded refusal (arch 002, C3 *Errors*)
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternal       = -32603
)

// rpcError is a JSON-RPC 2.0 error object.
type rpcError struct {
	Code    int        `json:"code"`
	Message string     `json:"message"`
	Data    *codedData `json:"data,omitempty"`
}

// codedData carries a refusal's code and params in rpcError.Data.
type codedData struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
}

// Error is a JSON-RPC error that is not a coded refusal: a method the far
// side does not know, params it cannot decode, or a handler's plain error.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("remote error %d: %s", e.Code, e.Message) }

// toRPCError is how a handler's error travels. A *workspace.Coded that says
// all of err (workspace.CodeOf) goes as -32001 with its code and params, so
// the caller gets the same refusal back; anything else is -32603 with its
// text. An *Error keeps its number, except -32001: without a code it is
// not a refusal, and the far side would read it as a protocol break.
func toRPCError(err error) *rpcError {
	var e *Error
	if code, params := workspace.CodeOf(err); code != "" {
		return &rpcError{Code: CodeRefused, Message: err.Error(), Data: &codedData{Code: code, Params: params}}
	} else if errors.As(err, &e) {
		if e.Code == CodeRefused {
			return &rpcError{Code: CodeInternal, Message: e.Message}
		}
		return &rpcError{Code: e.Code, Message: e.Message}
	}
	return &rpcError{Code: CodeInternal, Message: err.Error()}
}

// fromRPCError rebuilds the caller's error: a *workspace.Coded for a
// refusal, an *Error otherwise.
func fromRPCError(r *rpcError) error {
	if r.Code == CodeRefused && r.Data != nil && r.Data.Code != "" {
		keys := make([]string, 0, len(r.Data.Params))
		for k := range r.Data.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		kv := make([]string, 0, 2*len(keys))
		for _, k := range keys {
			kv = append(kv, k, r.Data.Params[k])
		}
		return workspace.NewCoded(r.Data.Code, r.Message, kv...)
	}
	return &Error{Code: r.Code, Message: r.Message}
}

// errOffline is what a call gets once the connection is gone.
func errOffline() error {
	return workspace.NewCoded("remote.offline", "the connection to the server is closed")
}

// errBusy is what a call past MaxCallsInFlight gets, without being sent.
func errBusy() error {
	return workspace.NewCoded("remote.busy", "the server is busy with too many requests")
}

// IsOffline reports whether err is a remote.offline refusal.
func IsOffline(err error) bool {
	code, _ := workspace.CodeOf(err)
	return code == "remote.offline"
}
