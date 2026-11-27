package commands

import (
	"context"
	"io"
)

// snapshotDeleter represents the httpclient method needed by Delete.
type snapshotDeleter interface {
	DeleteSnapshot(ctx context.Context, id string) error
}

// Delete runs "backup-client delete --snapshot <id>".
func Delete(ctx context.Context, args []string, stdout io.Writer, client snapshotDeleter) error {
	// 1. fs := newFlagSet("delete") + registrar --snapshot
	// 2. parseFlags(fs, args, "backup-client delete --snapshot <id>", stdout)
	// 3. requireOptions(fs, "snapshot")
	// 4. client.DeleteSnapshot(ctx, snapshotID)
	//    - erro   -> deleteError(snapshotID, err)
	//    - sucesso -> "snapshot <id> deleted\n" em stdout, return nil
}

// deleteError traduz 404 e 400; o resto vai para FormatAPIError.
func deleteError(snapshotID string, err error) error {
	// errors.As(*httpclient.APIError):
	//   CodeNotFound       -> "snapshot <id> not found"
	//   CodeInvalidRequest -> "invalid snapshot id <id>: use an ID shown by backup-client list"
	// default: return FormatAPIError(err)
}
