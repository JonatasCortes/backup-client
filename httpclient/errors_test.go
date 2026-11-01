package httpclient

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestAPIErrorError(t *testing.T) {
	tests := []struct {
		name string
		err  *APIError
		want string
	}{
		{"unauthorized", &APIError{Status: 401, Code: CodeUnauthorized}, "the server answered UNAUTHORIZED (HTTP 401)"},
		{"missing blobs", &APIError{Status: 409, Code: CodeMissingBlobs}, "the server answered MISSING_BLOBS (HTTP 409)"},
		{"outside the protocol", &APIError{Status: 502}, "unexpected response from the server: HTTP 502"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAPIErrorAs(t *testing.T) {
	original := &APIError{Status: 404, Code: CodeNotFound}
	wrapped := fmt.Errorf("deleting snapshot: %w", fmt.Errorf("calling the server: %w", original))

	var apiErr *APIError
	if !errors.As(wrapped, &apiErr) {
		t.Fatal("errors.As did not find an *APIError inside the wrapped error")
	}
	if apiErr.Code != CodeNotFound || apiErr.Status != 404 {
		t.Errorf("got Code = %q, Status = %d, want %q, 404", apiErr.Code, apiErr.Status, CodeNotFound)
	}

	var connErr *ConnectError
	if errors.As(wrapped, &connErr) {
		t.Error("errors.As found a *ConnectError in an *APIError")
	}
}

func TestConnectErrorError(t *testing.T) {
	err := &ConnectError{Server: "http://localhost:8080", Err: errors.New("connection refused")}
	want := "cannot reach the server at http://localhost:8080: connection refused"
	if got := err.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestConnectErrorUnwrap(t *testing.T) {
	err := fmt.Errorf("listing snapshots: %w", &ConnectError{
		Server: "http://localhost:8080",
		Err:    context.Canceled,
	})

	var connErr *ConnectError
	if !errors.As(err, &connErr) {
		t.Fatal("errors.As did not find a *ConnectError inside the wrapped error")
	}
	if connErr.Server != "http://localhost:8080" {
		t.Errorf("Server = %q, want %q", connErr.Server, "http://localhost:8080")
	}
	if !errors.Is(err, context.Canceled) {
		t.Error("errors.Is did not reach the reason inside the *ConnectError")
	}

	var apiErr *APIError
	if errors.As(err, &apiErr) {
		t.Error("errors.As found an *APIError in a *ConnectError")
	}
}
