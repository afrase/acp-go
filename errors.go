package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Error returns the error's code and message.
func (e *Error) Error() string {
	return fmt.Sprintf("acp: %s (%d)", e.Message, e.Code)
}

// ErrClosed is the error a call returns once the connection has ended: the
// other side went away, or Close was called. errors.Is finds it in what
// [AgentConn.Err] and [ClientConn.Err] return, which wraps why it ended
// (io.EOF when the other side closed its end).
var ErrClosed = errors.New("acp: connection closed")

// ErrTooLarge is returned for a message over the write limit
// ([WithWriteLimit]), which isn't sent, and by a call whose answer is over
// the read limit ([WithReadLimit]), which is skipped.
var ErrTooLarge = errors.New("acp: message too large")

// closedError is why a connection ended.
type closedError struct{ cause error }

func (e *closedError) Error() string {
	if e.cause == nil {
		return ErrClosed.Error()
	}
	return ErrClosed.Error() + ": " + e.cause.Error()
}

func (e *closedError) Is(target error) bool { return target == ErrClosed }
func (e *closedError) Unwrap() error        { return e.cause }

// errInNotification is returned by a call made from a notification
// handler, which would wait forever: the answer can't be read until the
// handler returns.
var errInNotification = errors.New("acp: a call from a notification handler can't be answered until the handler returns; make it from another goroutine, with a context not derived from the handler's, and don't wait for it in the handler")

// errUnknownNotification is what an Unimplemented type's ExtNotification
// returns: the connection logs the notification as ignored.
var errUnknownNotification = errors.New("acp: unknown notification")

func methodNotFound(method string) error {
	data, _ := json.Marshal(map[string]string{"method": method})
	return &Error{Code: ErrorCodeMethodNotFound, Message: "Method not found", Data: data}
}

// errorFor is the error a request's handler failure is sent as: an *Error
// as it is, a request the caller withdrew as ACP's "Request cancelled",
// anything else as an internal error with its text.
func errorFor(ctx context.Context, err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		if e == nil { // a nil *Error in a non-nil error: it has no text to send
			return &Error{Code: ErrorCodeInternalError, Message: "Internal error: the handler returned a nil *acp.Error as its error"}
		}
		return e
	}
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		return &Error{Code: ErrorCodeRequestCancelled, Message: "Request cancelled"}
	}
	return &Error{Code: ErrorCodeInternalError, Message: err.Error()}
}

// decodeParams decodes a message's params; none or null leaves dst zero.
// A request's params must have the properties its type requires.
func decodeParams(params json.RawMessage, dst any, required ...string) error {
	if len(params) == 0 || bytes.Equal(params, []byte("null")) {
		params = []byte("{}")
	}
	if len(required) > 0 {
		var keys map[string]json.RawMessage
		if json.Unmarshal(params, &keys) == nil {
			for _, k := range required {
				if _, ok := keys[k]; !ok {
					return &Error{Code: ErrorCodeInvalidParams, Message: fmt.Sprintf("Invalid params: no %q", k)}
				}
			}
		}
	}
	if err := json.Unmarshal(params, dst); err != nil {
		return &Error{Code: ErrorCodeInvalidParams, Message: "Invalid params: " + err.Error()}
	}
	return nil
}

// handle answers a request: it decodes params as decodeParams does and
// passes them to fn. A nil response is answered as an empty one.
func handle[Req, Resp any](ctx context.Context, params json.RawMessage, fn func(context.Context, *Req) (*Resp, error), required ...string) (any, error) {
	var req Req
	if err := decodeParams(params, &req, required...); err != nil {
		return nil, err
	}
	resp, err := fn(ctx, &req)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		resp = new(Resp)
	}
	return resp, nil
}

// isExtension reports whether method is an extension's: ACP reserves names
// starting with "_" for them.
func isExtension(method string) bool { return strings.HasPrefix(method, "_") }
