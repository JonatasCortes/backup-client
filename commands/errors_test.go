package commands

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"backup-client/httpclient"
)

var errErrorsTestRefused = errors.New("connection refused")

func TestFormatAPIErrorTranslatesGlobalErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			"server unreachable",
			&httpclient.ConnectError{Server: "http://localhost:8080", Err: errErrorsTestRefused},
			"cannot reach the server at http://localhost:8080: connection refused",
		},
		{
			"credential not accepted",
			&httpclient.APIError{Status: 401, Code: httpclient.CodeUnauthorized},
			"the server did not accept your credential: run backup-client login again",
		},
		{
			"server failure",
			&httpclient.APIError{Status: 500, Code: httpclient.CodeInternalError},
			"the server failed: look at the server terminal",
		},
		{
			"error wrapped by the caller",
			fmt.Errorf("listing snapshots: %w", &httpclient.APIError{Status: 401, Code: httpclient.CodeUnauthorized}),
			"the server did not accept your credential: run backup-client login again",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatAPIError(tt.err)

			if got == nil || got.Error() != tt.want {
				t.Errorf("FormatAPIError() = %v, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatAPIErrorKeepsOtherErrorsUntouched(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"other protocol code", &httpclient.APIError{Status: 404, Code: httpclient.CodeNotFound}},
		{"invalid request code", &httpclient.APIError{Status: 400, Code: httpclient.CodeInvalidRequest}},
		{"401 without a protocol code", &httpclient.APIError{Status: 401}},
		{"500 without a protocol code", &httpclient.APIError{Status: 500}},
		{"cancelled by the person", context.Canceled},
		{"local error", errors.New("reading folder")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatAPIError(tt.err)

			if got != tt.err {
				t.Errorf("FormatAPIError() = %v, want the same error %v", got, tt.err)
			}
		})
	}
}

func TestFormatAPIErrorKeepsTheReasonOfAConnectionFailure(t *testing.T) {
	err := &httpclient.ConnectError{Server: "http://localhost:8080", Err: errErrorsTestRefused}

	got := FormatAPIError(err)

	if !errors.Is(got, errErrorsTestRefused) {
		t.Errorf("FormatAPIError() = %v, want it to wrap %v", got, errErrorsTestRefused)
	}
}

func TestFormatAPIErrorReturnsNilForNil(t *testing.T) {
	if got := FormatAPIError(nil); got != nil {
		t.Errorf("FormatAPIError(nil) = %v, want nil", got)
	}
}
