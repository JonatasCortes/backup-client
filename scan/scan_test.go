package scan

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// writeTree creates the files in files (relative path -> content) under root,
// creating folders as needed.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("creating folder for %s: %v", rel, err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("writing %s: %v", rel, err)
		}
	}
}

// sha256Hex returns the SHA-256 of s as lowercase hex.
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func paths(entries []Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Path
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestListFiles(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		dirs  []string
		want  []string
	}{
		{
			name: "tree with nested, empty and accented files",
			files: map[string]string{
				"a.txt":               "a",
				"sub/b.txt":           "b",
				"vazio.txt":           "",
				"relatório final.txt": "r",
			},
			want: []string{"a.txt", "relatório final.txt", "sub/b.txt", "vazio.txt"},
		},
		{name: "empty folder", want: []string{}},
		{name: "only empty subfolders", dirs: []string{"x/y", "z"}, want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeTree(t, root, tt.files)
			for _, d := range tt.dirs {
				if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
					t.Fatal(err)
				}
			}

			entries, err := List(context.Background(), root, nil)
			if err != nil {
				t.Fatalf("List() error = %v", err)
			}
			if entries == nil {
				t.Fatal("List() returned nil, want a non-nil slice")
			}
			if got := paths(entries); !equalStrings(got, tt.want) {
				t.Fatalf("List() = %v, want %v", got, tt.want)
			}
			for _, e := range entries {
				if strings.Contains(e.Path, `\`) {
					t.Errorf("path %q contains a backslash", e.Path)
				}
				if !filepath.IsAbs(e.AbsPath) {
					t.Errorf("AbsPath %q is not absolute", e.AbsPath)
				}
				if _, err := os.Stat(e.AbsPath); err != nil {
					t.Errorf("AbsPath %q does not exist: %v", e.AbsPath, err)
				}
			}

			again, err := List(context.Background(), root, nil)
			if err != nil {
				t.Fatalf("second List() error = %v", err)
			}
			if !equalStrings(paths(again), paths(entries)) {
				t.Errorf("order changed between runs: %v vs %v", paths(entries), paths(again))
			}
		})
	}
}

func TestListModTime(t *testing.T) {
	tests := []struct {
		name string
		mod  time.Time
	}{
		{"past date", time.Date(2020, 5, 17, 10, 30, 0, 0, time.UTC)},
		{"recent date", time.Date(2026, 10, 15, 11, 35, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeTree(t, root, map[string]string{"a.txt": "a"})
			if err := os.Chtimes(filepath.Join(root, "a.txt"), tt.mod, tt.mod); err != nil {
				t.Fatal(err)
			}

			entries, err := List(context.Background(), root, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 {
				t.Fatalf("got %d entries, want 1", len(entries))
			}
			if !entries[0].ModTime.Equal(tt.mod) {
				t.Errorf("ModTime = %v, want %v", entries[0].ModTime, tt.mod)
			}
		})
	}
}

func TestListSymlinks(t *testing.T) {
	symlink := func(t *testing.T, target, link string) {
		t.Helper()
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}
	}

	// skippedLinks builds a root with one regular file plus a link to a file
	// and a link to a folder, both living outside the root.
	skippedLinks := func(t *testing.T) string {
		root, outside := t.TempDir(), t.TempDir()
		writeTree(t, root, map[string]string{"real.txt": "x"})
		writeTree(t, outside, map[string]string{"inside.txt": "y", "target.txt": "z"})
		symlink(t, filepath.Join(outside, "target.txt"), filepath.Join(root, "link-file"))
		symlink(t, outside, filepath.Join(root, "link-dir"))
		return root
	}

	tests := []struct {
		name     string
		setup    func(t *testing.T) string
		nilWarn  bool
		want     []string
		wantWarn []string
	}{
		{
			name:     "links to a file and to a folder are skipped with a warning",
			setup:    skippedLinks,
			want:     []string{"real.txt"},
			wantWarn: []string{"link-file", "link-dir"},
		},
		{
			name:    "nil warn does not panic",
			setup:   skippedLinks,
			nilWarn: true,
			want:    []string{"real.txt"},
		},
		{
			name: "root that is a symlink lists the target folder",
			setup: func(t *testing.T) string {
				target := t.TempDir()
				writeTree(t, target, map[string]string{"a.txt": "a", "sub/b.txt": "b"})
				link := filepath.Join(t.TempDir(), "link")
				symlink(t, target, link)
				return link
			},
			want: []string{"a.txt", "sub/b.txt"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := tt.setup(t)

			var warn bytes.Buffer
			var w io.Writer = &warn
			if tt.nilWarn {
				w = nil
			}
			entries, err := List(context.Background(), root, w)
			if err != nil {
				t.Fatalf("List() error = %v", err)
			}

			if got := paths(entries); !equalStrings(got, tt.want) {
				t.Errorf("List() = %v, want %v", got, tt.want)
			}
			for _, e := range entries {
				if !filepath.IsAbs(e.AbsPath) {
					t.Errorf("AbsPath %q is not absolute", e.AbsPath)
				}
			}
			for _, name := range tt.wantWarn {
				want := "warning: skipping " + name + " (not a regular file)"
				if !strings.Contains(warn.String(), want) {
					t.Errorf("warn = %q, want it to contain %q", warn.String(), want)
				}
			}
		})
	}
}

func TestListErrors(t *testing.T) {
	tests := []struct {
		name         string
		setup        func(t *testing.T) (context.Context, string)
		wantCanceled bool
		wantMsg      string
	}{
		{
			name: "missing root",
			setup: func(t *testing.T) (context.Context, string) {
				return context.Background(), filepath.Join(t.TempDir(), "nope")
			},
		},
		{
			name: "root is a regular file",
			setup: func(t *testing.T) (context.Context, string) {
				root := t.TempDir()
				writeTree(t, root, map[string]string{"file.txt": "x"})
				return context.Background(), filepath.Join(root, "file.txt")
			},
			wantMsg: "is not a folder",
		},
		{
			name: "context already cancelled",
			setup: func(t *testing.T) (context.Context, string) {
				root := t.TempDir()
				writeTree(t, root, map[string]string{"a.txt": "a"})
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx, root
			},
			wantCanceled: true,
		},
		{
			name: "subfolder without read permission",
			setup: func(t *testing.T) (context.Context, string) {
				if runtime.GOOS == "windows" {
					t.Skip("folder permissions work differently on Windows")
				}
				if os.Geteuid() == 0 {
					t.Skip("root can read any folder")
				}
				root := t.TempDir()
				writeTree(t, root, map[string]string{"ok.txt": "x", "locked/secret.txt": "y"})
				locked := filepath.Join(root, "locked")
				if err := os.Chmod(locked, 0o000); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(locked, 0o755) })
				return context.Background(), root
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, root := tt.setup(t)

			_, err := List(ctx, root, nil)
			if err == nil {
				t.Fatal("List() error = nil, want error")
			}
			if tt.wantCanceled && !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", err)
			}
			if tt.wantMsg != "" && !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantMsg)
			}
		})
	}
}

func TestHashFile(t *testing.T) {
	big := strings.Repeat("0123456789abcdef", 3*1024*1024/16)

	tests := []struct {
		name     string
		content  string
		wantHash string
		wantSize int64
	}{
		{"test", "test", "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08", 4},
		{"hello", "hello", "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", 5},
		{"empty", "", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", 0},
		{"3 MiB", big, sha256Hex(big), 3145728},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "f.bin")
			if err := os.WriteFile(path, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}

			hash, size, err := HashFile(context.Background(), path)
			if err != nil {
				t.Fatalf("HashFile() error = %v", err)
			}
			if hash != tt.wantHash {
				t.Errorf("hash = %s, want %s", hash, tt.wantHash)
			}
			if hash != sha256Hex(tt.content) {
				t.Errorf("hash = %s, differs from sha256Hex of the content", hash)
			}
			if size != tt.wantSize {
				t.Errorf("size = %d, want %d", size, tt.wantSize)
			}
			if len(hash) != 64 {
				t.Fatalf("len(hash) = %d, want 64", len(hash))
			}
			for _, r := range hash {
				if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
					t.Fatalf("hash %q has character %q outside 0-9a-f", hash, r)
				}
			}
		})
	}
}

func TestHashFileErrors(t *testing.T) {
	tests := []struct {
		name         string
		setup        func(t *testing.T) (context.Context, string)
		wantCanceled bool
	}{
		{
			name: "missing file",
			setup: func(t *testing.T) (context.Context, string) {
				return context.Background(), filepath.Join(t.TempDir(), "nope")
			},
		},
		{
			name: "context already cancelled",
			setup: func(t *testing.T) (context.Context, string) {
				root := t.TempDir()
				writeTree(t, root, map[string]string{"f.txt": "hello"})
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx, filepath.Join(root, "f.txt")
			},
			wantCanceled: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, path := tt.setup(t)

			_, _, err := HashFile(ctx, path)
			if err == nil {
				t.Fatal("HashFile() error = nil, want error")
			}
			if tt.wantCanceled && !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", err)
			}
		})
	}
}

func TestHashFileDoesNotModifyFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		mod     time.Time
	}{
		{"small file", "keep me", time.Date(2021, 1, 2, 3, 4, 5, 0, time.UTC)},
		{"empty file", "", time.Date(2019, 6, 7, 8, 9, 10, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "f.txt")
			if err := os.WriteFile(path, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, tt.mod, tt.mod); err != nil {
				t.Fatal(err)
			}

			if _, _, err := HashFile(context.Background(), path); err != nil {
				t.Fatal(err)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.content {
				t.Errorf("content = %q, want %q", got, tt.content)
			}
			fi, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !fi.ModTime().Equal(tt.mod) {
				t.Errorf("ModTime = %v, want %v", fi.ModTime(), tt.mod)
			}
		})
	}
}
