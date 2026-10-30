package httpclient

import "fmt"

// Codes of the protocol, found in APIError.Code.
const (
	CodeUnauthorized   = "UNAUTHORIZED"
	CodeInvalidRequest = "INVALID_REQUEST"
	CodeInvalidHash    = "INVALID_HASH"
	CodeNotFound       = "NOT_FOUND"
	CodeMissingBlobs   = "MISSING_BLOBS"
	CodeInternalError  = "INTERNAL_ERROR"
)

// APIError is an error response from the server. Status is the HTTP status
// and Code is the "error" field of the response body, or empty when the
// response did not follow the protocol (for example, a body that is not JSON
// sent by a proxy). The "message" field of the body is deliberately not kept:
// callers must decide by Code, never by the text.
//
// Functions of this package return *APIError, so callers recognize it with
// errors.As(err, &apiErr), where apiErr is declared as *APIError.
type APIError struct {
	Status int
	Code   string
}

// Error describes the response without exposing anything but the protocol
// code and the HTTP status.
func (e *APIError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("unexpected response from the server: HTTP %d", e.Status)
	}
	return fmt.Sprintf("the server answered %s (HTTP %d)", e.Code, e.Status)
}

// ConnectError is a failure to reach the server: it is turned off, the
// address is wrong or the network is down. Server is the server address and
// Err is the reason.
type ConnectError struct {
	Server string
	Err    error
}

// Error describes where the connection failed and why.
func (e *ConnectError) Error() string {
	return fmt.Sprintf("cannot reach the server at %s: %v", e.Server, e.Err)
}

// Unwrap returns the reason of the failure, so errors.Is and errors.As can
// look inside it (for example, to find a context.Canceled).
func (e *ConnectError) Unwrap() error {
	return e.Err
}
