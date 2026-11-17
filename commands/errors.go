package commands

import (
	"errors"
	"fmt"

	"backup-client/httpclient"
)

// FormatAPIError translates global API and network errors into standard
// user-friendly messages. It returns the original error if no translation applies.
func FormatAPIError(err error) error {
	var connectErr *httpclient.ConnectError
	if errors.As(err, &connectErr) {
		return fmt.Errorf("cannot reach the server at %s: %w", connectErr.Server, connectErr.Err)
	}

	var apiErr *httpclient.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case httpclient.CodeUnauthorized:
			return errors.New("the server did not accept your credential: run backup-client login again")
		case httpclient.CodeInternalError:
			return errors.New("the server failed: look at the server terminal")
		}
	}

	return err
}
