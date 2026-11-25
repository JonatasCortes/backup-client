package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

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

// blobSource says where the content of a hash can be read again for upload.
type blobSource struct {
	relPath string // shown to the person if the file changes
	absPath string
	size    int64 // bytes read while hashing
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

	// makes path mandatory
	if err := requireOptions(fs, "path"); err != nil {
		return err
	}

	// save the name of folder that will be backup
	folderName, err := snapshotFolderName(*path, *name)

	if err != nil {
		return err
	}

	//phase 1: scan. Warnings (skipped files) go to stderr.
	fmt.Fprintln(stdout, "scanning folder...")

	entries, err := scanner.List(ctx, *path, os.Stderr)

	if err != nil {
		return err
	}

	if len(entries) == 0 {
		return fmt.Errorf("folder %s has no regular files", *path)
	}

	// Before hashing or sending anything we verify files names: the server would only say
	// INVALID_REQUEST, without saying which file is the problem.
	for _, e := range entries {
		if reason := invalidPathReason(e.Path); reason != "" {
			return fmt.Errorf("file name %q is not accepted: %s", e.Path, reason)
		}
	}

	//phase 2: hash
	files := make([]httpclient.FileEntry, 0, len(entries))
	hashes := make([]string, 0, len(entries))
	// sources save the files characteristics  of each hash in a dict. will be useful in phase 4
	sources := make(map[string]blobSource, len(entries))
	//extract the hashes of each file and compile a list of files
	for _, e := range entries {
		hash, tam, err := scanner.HashFile(ctx, e.AbsPath)
		hashes = append(hashes, hash)

		if err != nil {
			return err
		}

		files = append(files, httpclient.FileEntry{
			Path:    e.Path,
			Size:    tam,
			ModTime: e.ModTime,
			Hash:    hash,
		})

		if _, jaVisto := sources[hash]; !jaVisto {
			sources[hash] = blobSource{relPath: e.Path, absPath: e.AbsPath, size: tam}
		}
	}

	//// Phase 3: propose.

	fmt.Println(stdout, "proposing %d files to the server...\n", len(files))

	// catch the hashes that the serve does not have yet
	missing, err := client.Propose(ctx, hashes)

	if err != nil {
		return FormatAPIError(err)
	}

	if len(missing) > 0 {
		fmt.Println(stdout, "uploading %d blobs", len(missing))
	}

	for _, hash := range missing {
		if err := ctx.Err(); err != nil {
			return err
		}
		src := sources[hash]

		if err := uploadBlob(ctx, client, hash, src); err != nil {
			return err
		}
	}

	fmt.Println(stdout, "creating snapshot...")
	snapshot, err := client.CreateSnapshot(ctx, httpclient.CreateSnapshotRequest{FolderName: folderName,
		Label: *label,
		Files: files})

	fmt.Println(stdout, "snapshot %s created succefully.", snapshot.SnapshotID)

	if err != nil {
		return snapshotError(err)
	}
	return nil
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

// invalidPathReason returns why the protocol would refuse p, or "" if it is fine.
func invalidPathReason(p string) string {
	switch {
	case !utf8.ValidString(p):
		return "it is not valid UTF-8"
	case strings.ContainsRune(p, '\\'):
		return "it contains a backslash"
	case strings.IndexFunc(p, unicode.IsControl) >= 0:
		return "it contains a control character"
	}
	return ""
}

// uploadBlob sends one file. It is a function of its own so that the file is
// closed (by the defer) as soon as this one upload ends, and never stays open
// until the end of the loop in Backup.
func uploadBlob(ctx context.Context, client snapshotCreator, hash string, src blobSource) error {
	f, err := os.Open(src.absPath)
	if err != nil {
		return fmt.Errorf("opening %s: %w", src.relPath, err)
	}
	defer f.Close()

	if err := client.PutBlob(ctx, hash, f, src.size); err != nil {
		return uploadError(err, src.relPath)
	}
	return nil
}

// uploadError translates the error of PutBlob. INVALID_HASH needs the file
// name, which FormatAPIError does not have.
func uploadError(err error, file string) error {
	var apiErr *httpclient.APIError
	if errors.As(err, &apiErr) && apiErr.Code == "INVALID_HASH" {
		return fmt.Errorf("the file %s changed while it was being backed up: run the backup again", file)
	}
	return formatError(err)
}

// snapshotError translates the error of CreateSnapshot. Here INVALID_REQUEST
// points at --name, --label and the file names.
func snapshotError(err error) error {
	var apiErr *httpclient.APIError
	if errors.As(err, &apiErr) && apiErr.Code == "INVALID_REQUEST" {
		return errors.New("the server refused the snapshot: check --name, --label and the file names")
	}
	return formatError(err)
}

// formatError passes network errors through FormatAPIError. A cancelled
// context (Ctrl+C) is returned untouched, so the caller can print "interrupted".
func formatError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return FormatAPIError(err)
}
