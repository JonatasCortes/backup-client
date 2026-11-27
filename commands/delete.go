package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"backup-client/httpclient"
)

// snapshotDeleter represents the httpclient method needed by Delete.
type snapshotDeleter interface {
	DeleteSnapshot(ctx context.Context, id string) error
}

// Delete runs "backup-client delete --snapshot <id>". It removes the record of
// the snapshot on the server and confirms it on stdout.
func Delete(ctx context.Context, args []string, stdout io.Writer, client snapshotDeleter) error {
	fs := newFlagSet("delete")
	snapshot := fs.String("snapshot", "", "ID of the snapshot to delete, as shown by backup-client list")

	if err := parseFlags(fs, args, "backup-client delete --snapshot <id>", stdout); err != nil {
		return err
	}
	if err := requireOptions(fs, "snapshot"); err != nil {
		return err
	}
	snapshotID := strings.TrimSpace(*snapshot)

	if err := client.DeleteSnapshot(ctx, snapshotID); err != nil {
		return deleteError(snapshotID, err)
	}

	fmt.Fprintf(stdout, "snapshot %s deleted\n", snapshotID)
	return nil
}

// deleteError translates the errors that are specific to deleting a snapshot
// and leaves the global ones (network, credential, server failure) to
// FormatAPIError.
func deleteError(snapshotID string, err error) error {
	var apiErr *httpclient.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case httpclient.CodeNotFound:
			return fmt.Errorf("snapshot %s not found", snapshotID)
		case httpclient.CodeInvalidRequest:
			return fmt.Errorf("invalid snapshot id %s: use an ID shown by backup-client list", snapshotID)
		}
	}
	return FormatAPIError(err)
}
