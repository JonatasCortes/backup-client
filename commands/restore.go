package commands

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"backup-client/httpclient"
)

// snapshotRestorer represents the httpclient methods needed by Restore.
type snapshotRestorer interface {
	GetSnapshot(ctx context.Context, id string) (httpclient.Snapshot, error)
	GetBlob(ctx context.Context, hash string) (io.ReadCloser, int64, error)
}

// Restore runs "backup-client restore --snapshot <id> --to <folder>".
func Restore(ctx context.Context, args []string, stdout io.Writer, client snapshotRestorer) error {
	fs := newFlagSet("restore")
	snapshotID := fs.String("snapshot", "", "ID of the snapshot to restore, as shown by list")
	to := fs.String("to", "", "folder where the files are restored")

	if err := parseFlags(fs, args, "backup-client restore --snapshot <id> --to <folder>", stdout); err != nil {
		return err
	}
	if err := requireOptions(fs, "snapshot", "to"); err != nil {
		return err
	}

	// Nothing is created on disk until the snapshot exists and every path in it is safe.
	snapshot, err := client.GetSnapshot(ctx, *snapshotID)
	if err != nil {
		return snapshotError(err, *snapshotID)
	}

	targets := make([]string, len(snapshot.Files))
	for i, file := range snapshot.Files {
		target, err := safeTarget(*to, file.Path)
		if err != nil {
			return err
		}
		targets[i] = target
	}

	if err := os.MkdirAll(*to, 0o755); err != nil {
		return fmt.Errorf("cannot create destination %s: %w", *to, err)
	}

	for i, file := range snapshot.Files {
		if err := restoreFile(ctx, client, file, targets[i]); err != nil {
			return err
		}
	}

	fmt.Fprintf(stdout, "restored %d files to %s\n", len(snapshot.Files), *to)
	return nil
}

// safeTarget joins a snapshot path (stored with "/") to the destination
// and fails if the result would fall outside it.
func safeTarget(dest, snapshotPath string) (string, error) {
	local := filepath.FromSlash(snapshotPath)
	if !filepath.IsLocal(local) {
		return "", invalidPathError(snapshotPath)
	}
	target := filepath.Join(dest, local)
	rel, err := filepath.Rel(dest, target)
	// A path like "." or "a/.." is local but points at the destination itself,
	// not at a file inside it.
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", invalidPathError(snapshotPath)
	}
	return target, nil
}

func invalidPathError(snapshotPath string) error {
	return fmt.Errorf("security error: invalid path in snapshot: %s", snapshotPath)
}

// restoreFile downloads one file into a temporary file next to target, checks
// its size and SHA-256 and only then replaces target. It is a function of its
// own so that its defers run after each file, not at the end of the restore.
func restoreFile(ctx context.Context, client snapshotRestorer, file httpclient.FileEntry, target string) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot write %s: %w", file.Path, err)
	}

	body, size, err := client.GetBlob(ctx, file.Hash)
	if err != nil {
		return blobError(err, file)
	}
	defer body.Close()

	tmp, err := os.CreateTemp(dir, ".backup-client-*.tmp")
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", file.Path, err)
	}
	committed := false
	defer func() {
		if !committed {
			tmp.Close() // fine if it is already closed
			os.Remove(tmp.Name())
		}
	}()

	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hash), body)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		return fmt.Errorf("failed to download file %s: %w", file.Path, err)
	}
	if written != size {
		return fmt.Errorf("download corrupted for %s: expected %d bytes, got %d", file.Path, size, written)
	}
	if hex.EncodeToString(hash.Sum(nil)) != file.Hash {
		return fmt.Errorf("download corrupted for %s: hash mismatch", file.Path)
	}

	// CreateTemp makes the file with 0600, and restored files must be 0644.
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("cannot write %s: %w", file.Path, err)
	}
	// On Windows the file must be closed before it is renamed or removed.
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cannot write %s: %w", file.Path, err)
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return fmt.Errorf("cannot write %s: %w", file.Path, err)
	}
	committed = true

	if err := os.Chtimes(target, file.ModTime, file.ModTime); err != nil {
		return fmt.Errorf("cannot set the modification time of %s: %w", file.Path, err)
	}
	return nil
}

// snapshotError translates the errors of GetSnapshot. A canceled context
// (Ctrl+C) is returned as it came.
func snapshotError(err error, id string) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	var apiErr *httpclient.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case httpclient.CodeNotFound:
			return fmt.Errorf("snapshot %s not found", id)
		case httpclient.CodeInvalidRequest:
			return fmt.Errorf("invalid snapshot id %s: use an ID shown by backup-client list", id)
		}
	}
	return FormatAPIError(err)
}

// blobError translates the errors of GetBlob. A canceled context (Ctrl+C) is
// returned as it came.
func blobError(err error, file httpclient.FileEntry) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	if errors.Is(err, httpclient.ErrNoContentLength) {
		return fmt.Errorf("invalid response from the server: file %s has no Content-Length", file.Path)
	}
	var apiErr *httpclient.APIError
	if errors.As(err, &apiErr) && apiErr.Code == httpclient.CodeNotFound {
		return fmt.Errorf("failed to download file %s: blob %s not found on server", file.Path, file.Hash)
	}
	return FormatAPIError(err)
}
