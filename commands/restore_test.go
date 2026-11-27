package commands

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"backup-client/httpclient"
)

var (
	restoreTestTime1 = time.Date(2026, 10, 15, 10, 30, 0, 0, time.UTC)
	restoreTestTime2 = time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)
	restoreTestOld   = time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
)

// restoreTestBlob is what the fake GetBlob delivers for one hash.
type restoreTestBlob struct {
	data    string // bytes the body delivers
	size    int64  // size promised by GetBlob (the Content-Length)
	readErr error  // returned by Read after data, instead of io.EOF
	err     error  // returned by GetBlob itself, with no body
}

// restoreTestBody is a response body that records whether it was closed.
type restoreTestBody struct {
	reader  *strings.Reader
	readErr error
	closed  bool
}

func (b *restoreTestBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	if err == io.EOF && b.readErr != nil {
		return n, b.readErr
	}
	return n, err
}

func (b *restoreTestBody) Close() error {
	b.closed = true
	return nil
}

// fakeSnapshotRestorer is a snapshotRestorer that returns the snapshot and the
// blobs a test configures and records what it was asked for.
type fakeSnapshotRestorer struct {
	snapshot    httpclient.Snapshot
	snapshotErr error
	blobs       map[string]restoreTestBlob // by hash; a missing hash answers 404

	snapshotCalls []string
	blobCalls     []string
	bodies        []*restoreTestBody
}

func (f *fakeSnapshotRestorer) GetSnapshot(_ context.Context, id string) (httpclient.Snapshot, error) {
	f.snapshotCalls = append(f.snapshotCalls, id)
	return f.snapshot, f.snapshotErr
}

func (f *fakeSnapshotRestorer) GetBlob(_ context.Context, hash string) (io.ReadCloser, int64, error) {
	f.blobCalls = append(f.blobCalls, hash)
	blob, ok := f.blobs[hash]
	if !ok {
		return nil, 0, &httpclient.APIError{Status: 404, Code: httpclient.CodeNotFound}
	}
	if blob.err != nil {
		return nil, 0, blob.err
	}
	body := &restoreTestBody{reader: strings.NewReader(blob.data), readErr: blob.readErr}
	f.bodies = append(f.bodies, body)
	return body, blob.size, nil
}

func restoreTestSHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// restoreTestEntry describes a file of a snapshot whose content is content.
func restoreTestEntry(path, content string, mod time.Time) httpclient.FileEntry {
	return httpclient.FileEntry{Path: path, Size: int64(len(content)), ModTime: mod, Hash: restoreTestSHA256(content)}
}

// newRestoreTestFake returns a fake whose snapshot has the given files and
// whose blobs deliver exactly the content of each one.
func newRestoreTestFake(contents map[string]string, files ...httpclient.FileEntry) *fakeSnapshotRestorer {
	blobs := make(map[string]restoreTestBlob, len(contents))
	for _, content := range contents {
		blobs[restoreTestSHA256(content)] = restoreTestBlob{data: content, size: int64(len(content))}
	}
	return &fakeSnapshotRestorer{
		snapshot: httpclient.Snapshot{SnapshotID: "snap_1", FolderName: "Fotos", Files: files},
		blobs:    blobs,
	}
}

// restoreTestFixedFake is the usual fake: two files in different folders.
func restoreTestFixedFake() *fakeSnapshotRestorer {
	return newRestoreTestFake(
		map[string]string{"one": "hello", "two": "world!"},
		restoreTestEntry("a/one.txt", "hello", restoreTestTime1),
		restoreTestEntry("b/c/two.txt", "world!", restoreTestTime2),
	)
}

func restoreTestArgs(id string) func(to string) []string {
	return func(to string) []string { return []string{"--snapshot", id, "--to", to} }
}

func restoreTestReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(data)
}

func restoreTestAssertContent(t *testing.T, path, want string) {
	t.Helper()
	if got := restoreTestReadFile(t, path); got != want {
		t.Errorf("content of %s = %q, want %q", filepath.Base(path), got, want)
	}
}

func restoreTestAssertModTime(t *testing.T, path string, want time.Time) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if !info.ModTime().Equal(want) {
		t.Errorf("ModTime of %s = %v, want %v", filepath.Base(path), info.ModTime(), want)
	}
}

func restoreTestAssertMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s exists (stat error = %v), want it not to exist", path, err)
	}
}

// restoreTestFindTemps returns the temporary files of the client found under root.
func restoreTestFindTemps(t *testing.T, root string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ok, _ := filepath.Match(".backup-client-*.tmp", d.Name()); ok {
			found = append(found, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	return found
}

// restoreTestResult is what a table case can inspect after Restore returns.
type restoreTestResult struct {
	to     string
	stdout string
	client *fakeSnapshotRestorer
	err    error
}

func TestRestore(t *testing.T) {
	expectNoCalls := func(t *testing.T, r restoreTestResult) {
		t.Helper()
		if len(r.client.snapshotCalls) != 0 || len(r.client.blobCalls) != 0 {
			t.Errorf("the server was called: snapshots %v, blobs %v", r.client.snapshotCalls, r.client.blobCalls)
		}
	}
	expectNothingOnDisk := func(t *testing.T, r restoreTestResult) {
		t.Helper()
		restoreTestAssertMissing(t, r.to)
	}
	hashHello := restoreTestSHA256("hello")

	tests := []struct {
		name    string
		args    func(to string) []string
		setup   func(t *testing.T, to string)
		client  func() *fakeSnapshotRestorer
		wantErr string // substring of the error; empty means success
		check   func(t *testing.T, r restoreTestResult)
	}{
		{
			name:   "restores two files in different folders with their dates",
			args:   restoreTestArgs("snap_1"),
			client: restoreTestFixedFake,
			check: func(t *testing.T, r restoreTestResult) {
				restoreTestAssertContent(t, filepath.Join(r.to, "a", "one.txt"), "hello")
				restoreTestAssertContent(t, filepath.Join(r.to, "b", "c", "two.txt"), "world!")
				restoreTestAssertModTime(t, filepath.Join(r.to, "a", "one.txt"), restoreTestTime1)
				restoreTestAssertModTime(t, filepath.Join(r.to, "b", "c", "two.txt"), restoreTestTime2)
				if want := "restored 2 files to " + r.to + "\n"; r.stdout != want {
					t.Errorf("stdout = %q, want %q", r.stdout, want)
				}
				if got := strings.Join(r.client.snapshotCalls, ","); got != "snap_1" {
					t.Errorf("GetSnapshot ids = %q, want snap_1", got)
				}
			},
		},
		{
			name:   "accepts the option=value syntax",
			args:   func(to string) []string { return []string{"--snapshot=snap_1", "--to=" + to} },
			client: restoreTestFixedFake,
			check: func(t *testing.T, r restoreTestResult) {
				restoreTestAssertContent(t, filepath.Join(r.to, "a", "one.txt"), "hello")
			},
		},
		{
			name: "restores three files and closes every body",
			args: restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer {
				return newRestoreTestFake(
					map[string]string{"1": "one", "2": "two", "3": "three"},
					restoreTestEntry("1.txt", "one", restoreTestTime1),
					restoreTestEntry("2.txt", "two", restoreTestTime1),
					restoreTestEntry("3.txt", "three", restoreTestTime1),
				)
			},
			check: func(t *testing.T, r restoreTestResult) {
				if len(r.client.bodies) != 3 {
					t.Errorf("bodies opened = %d, want 3", len(r.client.bodies))
				}
			},
		},
		{
			name:   "an empty snapshot creates the destination",
			args:   restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer { return newRestoreTestFake(nil) },
			check: func(t *testing.T, r restoreTestResult) {
				if info, err := os.Stat(r.to); err != nil || !info.IsDir() {
					t.Errorf("destination was not created (stat error = %v)", err)
				}
				if want := "restored 0 files to " + r.to + "\n"; r.stdout != want {
					t.Errorf("stdout = %q, want %q", r.stdout, want)
				}
			},
		},
		{
			name: "keeps the other files and replaces the ones with the same name",
			args: restoreTestArgs("snap_1"),
			setup: func(t *testing.T, to string) {
				if err := os.MkdirAll(to, 0o755); err != nil {
					t.Fatal(err)
				}
				for name, content := range map[string]string{"extra.txt": "keep me", "a.txt": "old content"} {
					if err := os.WriteFile(filepath.Join(to, name), []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			},
			client: func() *fakeSnapshotRestorer {
				return newRestoreTestFake(
					map[string]string{"a": "new content"},
					restoreTestEntry("a.txt", "new content", restoreTestTime1),
				)
			},
			check: func(t *testing.T, r restoreTestResult) {
				restoreTestAssertContent(t, filepath.Join(r.to, "a.txt"), "new content")
				restoreTestAssertContent(t, filepath.Join(r.to, "extra.txt"), "keep me")
			},
		},
		{
			name:    "missing --to",
			args:    func(string) []string { return []string{"--snapshot", "snap_1"} },
			client:  restoreTestFixedFake,
			wantErr: "missing required option --to",
			check:   expectNoCalls,
		},
		{
			name:    "missing --snapshot",
			args:    func(to string) []string { return []string{"--to", to} },
			client:  restoreTestFixedFake,
			wantErr: "missing required option --snapshot",
			check:   expectNoCalls,
		},
		{
			name:    "no options",
			args:    func(string) []string { return nil },
			client:  restoreTestFixedFake,
			wantErr: "missing required option",
			check:   expectNoCalls,
		},
		{
			name:    "loose argument",
			args:    func(to string) []string { return []string{"--snapshot", "snap_1", "--to", to, "extra"} },
			client:  restoreTestFixedFake,
			wantErr: "unexpected argument",
			check:   expectNoCalls,
		},
		{
			name:    "unknown option",
			args:    func(string) []string { return []string{"--dest", "x"} },
			client:  restoreTestFixedFake,
			wantErr: "flag provided but not defined",
			check:   expectNoCalls,
		},
		{
			name:    "help prints the usage",
			args:    func(string) []string { return []string{"--help"} },
			client:  restoreTestFixedFake,
			wantErr: flag.ErrHelp.Error(),
			check: func(t *testing.T, r restoreTestResult) {
				if !errors.Is(r.err, flag.ErrHelp) {
					t.Errorf("error = %v, want flag.ErrHelp", r.err)
				}
				if !strings.Contains(r.stdout, "Usage: backup-client restore --snapshot <id> --to <folder>") {
					t.Errorf("stdout = %q, want the usage", r.stdout)
				}
				expectNoCalls(t, r)
			},
		},
		{
			name: "snapshot not found does not create the destination",
			args: restoreTestArgs("snap_x"),
			client: func() *fakeSnapshotRestorer {
				f := restoreTestFixedFake()
				f.snapshotErr = &httpclient.APIError{Status: 404, Code: httpclient.CodeNotFound}
				return f
			},
			wantErr: "snapshot snap_x not found",
			check: func(t *testing.T, r restoreTestResult) {
				expectNothingOnDisk(t, r)
				if len(r.client.blobCalls) != 0 {
					t.Errorf("GetBlob was called: %v", r.client.blobCalls)
				}
			},
		},
		{
			name: "malformed snapshot id",
			args: restoreTestArgs("snap_01"),
			client: func() *fakeSnapshotRestorer {
				f := restoreTestFixedFake()
				f.snapshotErr = &httpclient.APIError{Status: 400, Code: httpclient.CodeInvalidRequest}
				return f
			},
			wantErr: "invalid snapshot id snap_01: use an ID shown by backup-client list",
			check:   expectNothingOnDisk,
		},
		{
			name: "connection failure",
			args: restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer {
				f := restoreTestFixedFake()
				f.snapshotErr = &httpclient.ConnectError{Server: "http://host:8080", Err: errors.New("connection refused")}
				return f
			},
			wantErr: "cannot reach the server at http://host:8080: connection refused",
			check:   expectNothingOnDisk,
		},
		{
			name: "server failure",
			args: restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer {
				f := restoreTestFixedFake()
				f.snapshotErr = &httpclient.APIError{Status: 500, Code: httpclient.CodeInternalError}
				return f
			},
			wantErr: "the server failed: look at the server terminal",
			check:   expectNothingOnDisk,
		},
		{
			name: "credential refused while downloading a blob",
			args: restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer {
				f := restoreTestFixedFake()
				f.blobs[restoreTestSHA256("hello")] = restoreTestBlob{err: &httpclient.APIError{Status: 401, Code: httpclient.CodeUnauthorized}}
				return f
			},
			wantErr: "the server did not accept your credential: run backup-client login again",
		},
		{
			name: "path traversal is blocked before any download",
			args: restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer {
				return newRestoreTestFake(
					map[string]string{"ok": "hello"},
					restoreTestEntry("ok.txt", "hello", restoreTestTime1),
					restoreTestEntry("../../../etc/passwd", "evil", restoreTestTime1),
				)
			},
			wantErr: "security error: invalid path in snapshot: ../../../etc/passwd",
			check: func(t *testing.T, r restoreTestResult) {
				if len(r.client.blobCalls) != 0 {
					t.Errorf("GetBlob was called before the paths were checked: %v", r.client.blobCalls)
				}
				expectNothingOnDisk(t, r)
			},
		},
		{
			name: "blob not found stops at that file",
			args: restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer {
				return newRestoreTestFake(
					map[string]string{"ok": "hello"},
					restoreTestEntry("one.txt", "hello", restoreTestTime1),
					restoreTestEntry("sub/two.txt", "lost", restoreTestTime1),
					restoreTestEntry("three.txt", "hello", restoreTestTime1),
				)
			},
			wantErr: "failed to download file sub/two.txt: blob " + restoreTestSHA256("lost") + " not found on server",
			check: func(t *testing.T, r restoreTestResult) {
				restoreTestAssertContent(t, filepath.Join(r.to, "one.txt"), "hello")
				restoreTestAssertMissing(t, filepath.Join(r.to, "sub", "two.txt"))
				restoreTestAssertMissing(t, filepath.Join(r.to, "three.txt"))
				if len(r.client.blobCalls) != 2 {
					t.Errorf("GetBlob calls = %d, want 2 (it must stop at the first failure)", len(r.client.blobCalls))
				}
			},
		},
		{
			name: "size smaller than promised",
			args: restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer {
				content := strings.Repeat("x", 100)
				f := newRestoreTestFake(nil, restoreTestEntry("big.txt", content, restoreTestTime1))
				f.blobs[restoreTestSHA256(content)] = restoreTestBlob{data: strings.Repeat("x", 50), size: 100}
				return f
			},
			wantErr: "download corrupted for big.txt: expected 100 bytes, got 50",
			check: func(t *testing.T, r restoreTestResult) {
				restoreTestAssertMissing(t, filepath.Join(r.to, "big.txt"))
			},
		},
		{
			name: "different content keeps the good file that was already there",
			args: restoreTestArgs("snap_1"),
			setup: func(t *testing.T, to string) {
				if err := os.MkdirAll(to, 0o755); err != nil {
					t.Fatal(err)
				}
				good := filepath.Join(to, "a.txt")
				if err := os.WriteFile(good, []byte("good"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(good, restoreTestOld, restoreTestOld); err != nil {
					t.Fatal(err)
				}
			},
			client: func() *fakeSnapshotRestorer {
				f := newRestoreTestFake(nil, restoreTestEntry("a.txt", "hello", restoreTestTime1))
				f.blobs[hashHello] = restoreTestBlob{data: "HELLO", size: 5} // right size, other bytes
				return f
			},
			wantErr: "download corrupted for a.txt: hash mismatch",
			check: func(t *testing.T, r restoreTestResult) {
				restoreTestAssertContent(t, filepath.Join(r.to, "a.txt"), "good")
				restoreTestAssertModTime(t, filepath.Join(r.to, "a.txt"), restoreTestOld)
			},
		},
		{
			name: "Ctrl+C in the middle of a download",
			args: restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer {
				f := newRestoreTestFake(
					map[string]string{"one": "hello"},
					restoreTestEntry("one.txt", "hello", restoreTestTime1),
					restoreTestEntry("two.txt", "world", restoreTestTime1),
				)
				f.blobs[restoreTestSHA256("world")] = restoreTestBlob{data: "wo", size: 5, readErr: context.Canceled}
				return f
			},
			wantErr: context.Canceled.Error(),
			check: func(t *testing.T, r restoreTestResult) {
				if !errors.Is(r.err, context.Canceled) || r.err.Error() != context.Canceled.Error() {
					t.Errorf("error = %v, want the context.Canceled itself, untranslated", r.err)
				}
				restoreTestAssertContent(t, filepath.Join(r.to, "one.txt"), "hello")
				restoreTestAssertMissing(t, filepath.Join(r.to, "two.txt"))
			},
		},
		{
			name: "connection lost in the middle of a download",
			args: restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer {
				f := newRestoreTestFake(
					map[string]string{"one": "hello"},
					restoreTestEntry("one.txt", "hello", restoreTestTime1),
					restoreTestEntry("two.txt", "world", restoreTestTime1),
				)
				f.blobs[restoreTestSHA256("world")] = restoreTestBlob{data: "wo", size: 5, readErr: errors.New("connection reset by peer")}
				return f
			},
			wantErr: "failed to download file two.txt: connection reset by peer",
			check: func(t *testing.T, r restoreTestResult) {
				restoreTestAssertContent(t, filepath.Join(r.to, "one.txt"), "hello")
				restoreTestAssertMissing(t, filepath.Join(r.to, "two.txt"))
			},
		},
		{
			name: "response without Content-Length",
			args: restoreTestArgs("snap_1"),
			client: func() *fakeSnapshotRestorer {
				f := restoreTestFixedFake()
				f.blobs[hashHello] = restoreTestBlob{err: fmt.Errorf("invalid response from server: %w", httpclient.ErrNoContentLength)}
				return f
			},
			wantErr: "invalid response from the server: file a/one.txt has no Content-Length",
		},
		{
			name: "destination that cannot be created",
			args: restoreTestArgs("snap_1"),
			setup: func(t *testing.T, to string) {
				// A regular file where the destination folder should be.
				if err := os.WriteFile(to, []byte("not a folder"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			client:  restoreTestFixedFake,
			wantErr: "cannot create destination",
			check: func(t *testing.T, r restoreTestResult) {
				if len(r.client.blobCalls) != 0 {
					t.Errorf("GetBlob was called: %v", r.client.blobCalls)
				}
			},
		},
		{
			name: "final path taken by a folder",
			args: restoreTestArgs("snap_1"),
			setup: func(t *testing.T, to string) {
				inner := filepath.Join(to, "a.txt", "inner.txt")
				if err := os.MkdirAll(filepath.Dir(inner), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(inner, []byte("mine"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			client: func() *fakeSnapshotRestorer {
				return newRestoreTestFake(
					map[string]string{"a": "hello"},
					restoreTestEntry("a.txt", "hello", restoreTestTime1),
				)
			},
			wantErr: "cannot write a.txt",
			check: func(t *testing.T, r restoreTestResult) {
				restoreTestAssertContent(t, filepath.Join(r.to, "a.txt", "inner.txt"), "mine")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := t.TempDir()
			to := filepath.Join(base, "out")
			if tt.setup != nil {
				tt.setup(t, to)
			}
			client := tt.client()
			var stdout bytes.Buffer

			err := Restore(context.Background(), tt.args(to), &stdout, client)

			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Restore() error = %v, want nil", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Restore() error = %v, want it to contain %q", err, tt.wantErr)
			}
			if tt.check != nil {
				tt.check(t, restoreTestResult{to: to, stdout: stdout.String(), client: client, err: err})
			}

			if temps := restoreTestFindTemps(t, base); len(temps) != 0 {
				t.Errorf("temporary files left behind: %v", temps)
			}
			for i, body := range client.bodies {
				if !body.closed {
					t.Errorf("body %d was not closed", i)
				}
			}
		})
	}
}

func TestSafeTarget(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "out")

	tests := []struct {
		name            string
		path            string
		rejectAlways    bool
		rejectOnWindows bool // a valid file name on Linux and macOS
	}{
		{name: "parent folder", path: "../x", rejectAlways: true},
		{name: "only the parent folder", path: "..", rejectAlways: true},
		{name: "escapes after a folder", path: "a/../../x", rejectAlways: true},
		{name: "absolute path", path: "/etc/passwd", rejectAlways: true},
		{name: "Windows drive", path: `C:\x`, rejectOnWindows: true},
		{name: "reserved Windows name", path: "NUL", rejectOnWindows: true},
		{name: "empty", path: "", rejectAlways: true},
		{name: "the destination itself", path: ".", rejectAlways: true},
		{name: "comes back to the destination", path: "a/..", rejectAlways: true},
		{name: "plain file", path: "a.txt"},
		{name: "nested file", path: "a/b.txt"},
		{name: "accent and space", path: "relatório final.txt"},
		{name: "dots inside names", path: "a..b/c...txt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target, err := safeTarget(dest, tt.path)

			if tt.rejectAlways || (tt.rejectOnWindows && runtime.GOOS == "windows") {
				want := "security error: invalid path in snapshot: " + tt.path
				if err == nil || err.Error() != want {
					t.Errorf("safeTarget(%q) error = %v, want %q", tt.path, err, want)
				}
				return
			}
			if err != nil {
				t.Fatalf("safeTarget(%q) error = %v, want nil", tt.path, err)
			}
			if want := filepath.Join(dest, filepath.FromSlash(tt.path)); target != want {
				t.Errorf("safeTarget(%q) = %q, want %q", tt.path, target, want)
			}
		})
	}
}
