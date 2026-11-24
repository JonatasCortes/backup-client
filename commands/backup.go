package commands

import (
	"backup-client/httpclient"
	"backup-client/scan"
	"context"
	"io"
)

// snapshotCreator represents the network methods needed by Backup.
type snapshotCreator interface {
	Propose(ctx context.Context, hashes []string) ([]string, error)
	PutBlob(ctx context.Context, hash string, r io.Reader, size int64) error
	CreateSnapshot(ctx context.Context, req httpclient.CreateSnapshotRequest) (httpclient.CreatedSnapshot, error)
}

// fileScanner represents the local disk operations needed by Backup.
type fileScanner interface {
	List(ctx context.Context, root string, warn io.Writer) ([]scan.Entry, error)
	HashFile(ctx context.Context, absPath string) (hash string, size int64, err error)
}

// Backup runs "backup-client backup --folder <path> [--label <text>]".
func Backup(ctx context.Context, args []string, stdout io.Writer, client snapshotCreator, scanner fileScanner) error
