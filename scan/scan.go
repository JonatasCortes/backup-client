package scan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Entry is one regular file found by List.
type Entry struct {
	Path    string    // relative to the scanned folder, always with "/" as separator
	AbsPath string    // absolute path on disk, used to open the file
	ModTime time.Time // modification time reported by the operating system
}

// List walks root and returns its regular files in the order found. Anything
// that is not a regular file is skipped with a warning written to warn. It
// does not read file contents.
func List(ctx context.Context, root string, warn io.Writer) ([]Entry, error) {
	if warn == nil {
		warn = io.Discard
	}

	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("reading folder: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", root)
	}

	// Only the root itself may be a symbolic link; everything below it is not followed.
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("reading folder: %w", err)
	}
	absRoot, err := filepath.Abs(resolved)
	if err != nil {
		return nil, fmt.Errorf("reading folder: %w", err)
	}

	entries := []Entry{}
	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return fmt.Errorf("walking folder: %w", walkErr)
		}
		if d.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return fmt.Errorf("walking folder: %w", err)
		}
		rel = filepath.ToSlash(rel)

		if !d.Type().IsRegular() {
			fmt.Fprintf(warn, "warning: skipping %s (not a regular file)\n", rel)
			return nil
		}

		fi, err := d.Info()
		if err != nil {
			return fmt.Errorf("walking folder: %w", err)
		}
		entries = append(entries, Entry{Path: rel, AbsPath: path, ModTime: fi.ModTime()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// HashFile reads the file at absPath in a stream and returns its SHA-256 as
// 64 lowercase hex characters and the number of bytes read.
func HashFile(ctx context.Context, absPath string) (hash string, size int64, err error) {
	f, err := os.Open(absPath)
	if err != nil {
		return "", 0, fmt.Errorf("hashing file: %w", err)
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, ctxReader{ctx: ctx, r: f})
	if err != nil {
		return "", 0, fmt.Errorf("hashing file: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// ctxReader stops reading as soon as its context is cancelled.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
