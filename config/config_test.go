package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestErrNotLoggedIn(t *testing.T) {
	const want = "not logged in: run backup-client login first"
	if got := ErrNotLoggedIn.Error(); got != want {
		t.Errorf("ErrNotLoggedIn = %q, want %q", got, want)
	}

	wrapped := errors.Join(errors.New("context"), ErrNotLoggedIn)
	if !errors.Is(wrapped, ErrNotLoggedIn) {
		t.Error("errors.Is does not recognize a wrapped ErrNotLoggedIn")
	}
}

func TestDefaultDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)
	t.Setenv("AppData", tmp)

	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatalf("os.UserConfigDir() error = %v", err)
	}
	want := filepath.Join(base, "backup-client")

	got, err := DefaultDir()
	if err != nil {
		t.Fatalf("DefaultDir() error = %v", err)
	}
	if got != want {
		t.Errorf("DefaultDir() = %q, want %q", got, want)
	}

	if _, err := os.Stat(got); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("DefaultDir() must not create the folder, Stat error = %v", err)
	}
}
