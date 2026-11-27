package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"backup-client/httpclient"
	"backup-client/scan"
)

// maxPathLength is the longest files[].path the protocol accepts, in characters.
const maxPathLength = 4096

// backupSynopsis is the usage line shown by "backup-client backup --help".
const backupSynopsis = "backup-client backup --path <folder> [--name <name>] [--label <text>]"

// snapshotCreator represents the network methods needed by Backup.
type snapshotCreator interface {
	Propose(ctx context.Context, hashes []string) ([]string, error)
	PutBlob(ctx context.Context, hash string, r io.Reader, size int64) error
	CreateSnapshot(ctx context.Context, req httpclient.CreateSnapshotRequest) (httpclient.CreatedSnapshot, error)
}

// fileScanner represents the local disk operations needed by Backup. Backup
// never calls the os package directly: every disk access goes through here.
type fileScanner interface {
	List(ctx context.Context, root string, warn io.Writer) ([]scan.Entry, error)
	HashFile(ctx context.Context, absPath string) (hash string, size int64, err error)
	Open(absPath string) (io.ReadCloser, error)
}

// blobSource says where the content of a hash can be read again for upload.
type blobSource struct {
	relPath string // shown to the person if the file changes
	absPath string
	size    int64 // bytes read while hashing
}

// Backup runs "backup-client backup --path <path> [--name <name>] [--label <text>]".
// The result goes to stdout; scan warnings and progress messages go to stderr.
func Backup(ctx context.Context, args []string, stdout, stderr io.Writer, client snapshotCreator, scanner fileScanner) error {
	fs := newFlagSet("backup")
	path := fs.String("path", "", "folder to back up (required)")
	name := fs.String("name", "", "name of the snapshot's folder (default: the last element of --path)")
	label := fs.String("label", "", "text that describes this snapshot")

	if err := parseFlags(fs, args, backupSynopsis, stdout); err != nil {
		return err
	}
	if err := requireOptions(fs, "path"); err != nil {
		return err
	}

	snapName, err := folderName(*path, *name)
	if err != nil {
		return err
	}

	// Phase 1: scan. Warnings (skipped files) go to stderr.
	fmt.Fprintln(stderr, "scanning folder...")
	entries, err := scanner.List(ctx, *path, stderr)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return fmt.Errorf("folder %s has no regular files", *path)
	}

	// Before hashing or sending anything, check every file name: the server
	// would only answer INVALID_REQUEST, without saying which file is wrong.
	for _, e := range entries {
		if err := checkProtocolPath(e.Path); err != nil {
			return fmt.Errorf("file name not accepted by the protocol: %s (%w)", e.Path, err)
		}
	}

	// Phase 2: hash. The size is what HashFile read, never os.Stat.
	files := make([]httpclient.FileEntry, 0, len(entries))
	hashes := make([]string, 0, len(entries)) // unique hashes, in order found
	sources := make(map[string]blobSource, len(entries))
	for _, e := range entries {
		hash, size, err := scanner.HashFile(ctx, e.AbsPath)
		if err != nil {
			return err
		}
		files = append(files, httpclient.FileEntry{
			Path:    e.Path,
			Size:    size,
			ModTime: e.ModTime.UTC(),
			Hash:    hash,
		})
		if _, seen := sources[hash]; !seen {
			sources[hash] = blobSource{relPath: e.Path, absPath: e.AbsPath, size: size}
			hashes = append(hashes, hash)
		}
	}

	// Phase 3: propose.
	fmt.Fprintf(stderr, "proposing %d files to the server...\n", len(files))
	missing, err := client.Propose(ctx, hashes)
	if err != nil {
		return formatError(err)
	}

	// Phase 4: upload only what the server does not have.
	if len(missing) > 0 {
		fmt.Fprintf(stderr, "uploading %d missing blobs...\n", len(missing))
	}
	for _, hash := range missing {
		if err := ctx.Err(); err != nil {
			return err
		}
		src, ok := sources[hash]
		if !ok {
			return fmt.Errorf("the server asked for an unknown file: %s", hash)
		}
		if err := uploadBlob(ctx, client, scanner, hash, src); err != nil {
			return err
		}
	}

	// Phase 5: create the snapshot.
	fmt.Fprintln(stderr, "creating snapshot...")
	snapshot, err := client.CreateSnapshot(ctx, httpclient.CreateSnapshotRequest{
		FolderName: snapName,
		Label:      *label,
		Files:      files,
	})
	if err != nil {
		return translateBackupError(err, "")
	}
	fmt.Fprintf(stdout, "snapshot %s created\n", snapshot.SnapshotID)
	return nil
}

// folderName returns --name or, without it, the last element of the absolute path.
func folderName(path, name string) (string, error) {
	if name != "" {
		return name, nil
	}
	fail := fmt.Errorf("cannot derive a folder name from %s: use --name", path)
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fail
	}
	base := filepath.Base(abs)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "", fail
	}
	return base, nil
}

// checkProtocolPath reports why rel cannot be sent to the server, or nil.
// The error text is only the reason; the caller adds the file name.
func checkProtocolPath(rel string) error {
	switch {
	case rel == "":
		return errors.New("is empty")
	case !utf8.ValidString(rel):
		return errors.New("is not valid UTF-8")
	case utf8.RuneCountInString(rel) > maxPathLength:
		return fmt.Errorf("is longer than %d characters", maxPathLength)
	case strings.ContainsRune(rel, '\\'):
		return errors.New("contains a backslash")
	case strings.IndexFunc(rel, unicode.IsControl) >= 0:
		return errors.New("contains a control character")
	}
	return nil
}

// countingReader reads from r and notes if the source ended before want bytes.
type countingReader struct {
	r     io.Reader
	want  int64
	n     int64
	short bool // the source ended before want bytes
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if err == io.EOF && c.n < c.want {
		c.short = true
	}
	return n, err
}

// uploadBlob sends one file. It is a function of its own so that the file is
// closed (by the defer) as soon as this one upload ends, and never stays open
// until the end of the loop in Backup.
func uploadBlob(ctx context.Context, client snapshotCreator, scanner fileScanner, hash string, src blobSource) error {
	f, err := scanner.Open(src.absPath)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", src.relPath, err)
	}
	defer f.Close()

	// LimitReader never sends more than the declared size; if the file grew,
	// the server answers INVALID_HASH. The counter tells a file that shrank
	// apart from a network failure.
	cr := &countingReader{r: io.LimitReader(f, src.size), want: src.size}
	err = client.PutBlob(ctx, hash, cr, src.size)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return err
	case cr.short:
		return fmt.Errorf("the file %s changed while it was being backed up: run the backup again", src.relPath)
	default:
		return translateBackupError(err, src.relPath)
	}
}

// translateBackupError translates the errors that only the backup knows.
// relPath is used only for INVALID_HASH (pass "" for CreateSnapshot). Any
// other error goes to formatError.
func translateBackupError(err error, relPath string) error {
	var apiErr *httpclient.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case "INVALID_HASH":
			return fmt.Errorf("the file %s changed while it was being backed up: run the backup again", relPath)
		case "MISSING_BLOBS":
			return errors.New("the server is missing files that were just uploaded: run the backup again")
		case "INVALID_REQUEST":
			return errors.New("the server refused the snapshot: check --name, --label and the file names")
		}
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
