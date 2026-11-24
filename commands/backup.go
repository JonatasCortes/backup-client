package commands

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"backup-client/httpclient"
	"backup-client/scan"
)

// backupSynopsis is the usage line shown by "backup-client backup --help".
const backupSynopsis = "backup-client backup --path <folder> [--name <name>] [--label <text>]"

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

// Backup runs "backup-client backup --path <path> [--label <text>]".
func Backup(ctx context.Context, args []string, stdout io.Writer, client snapshotCreator, scanner fileScanner) error {

	// create the flag backup
	fs := newFlagSet("backup")
	path := fs.String("path", "", "folder to back up (required)")
	name := fs.String("name", "", "name of the snapshots folder (default: the name of --path)")
	label := fs.String("label", "", "text that describe this snapshot")

	//parsing of the input
	if err := parseFlags(fs, args, backupSynopsis, stdout); err != nil {
		return err
	}

	if err := requireOptions(fs, "path"); err != nil {
		return err
	}

	// return the name of folder that will be backup
	folderName, err := snapshotFolderName(*path, *name)

	if err != nil {
		return err
	}

}

// snapshotFolderName returns the folder name of the snapshot: --name when
// given, otherwise the last element of the absolute --path.
func snapshotFolderName(path, name string) (string, error) {
	if name != "" {
		return name, nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("cannot derive a folder name from %s: use --name", path)
	}
	base := filepath.Base(abs)
	// The root of a disk is its own parent; its Base is a separator.
	if filepath.Dir(abs) == abs || base == "." || base == string(filepath.Separator) {
		return "", fmt.Errorf("cannot derive a folder name from %s: use --name", path)
	}
	return base, nil
}
