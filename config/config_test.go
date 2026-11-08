package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

func TestParseServer(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"http with ip and port", "http://192.168.0.10:8080", "http://192.168.0.10:8080"},
		{"https with name", "https://backup.example.com", "https://backup.example.com"},
		{"http without port", "http://localhost", "http://localhost"},
		{"trailing slash removed", "http://localhost:8080/", "http://localhost:8080"},
		{"scheme in upper case", "HTTP://localhost:8080", "http://localhost:8080"},
		{"mixed case https", "HtTpS://localhost", "https://localhost"},
		{"ipv6 with port", "http://[::1]:8080", "http://[::1]:8080"},
		{"spaces around", "  http://localhost:8080  ", "http://localhost:8080"},

		{"empty", "", ""},
		{"only spaces", "   ", ""},
		{"no scheme", "localhost:8080", ""},
		{"no scheme with ip", "192.168.0.10:8080", ""},
		{"scheme without slashes", "http:localhost", ""},
		{"ftp scheme", "ftp://localhost", ""},
		{"file scheme", "file:///tmp/x", ""},
		{"no host", "http://", ""},
		{"no host with port", "http://:8080", ""},
		{"empty port", "http://localhost:", ""},
		{"port with letters", "http://localhost:80a", ""},
		{"negative port", "http://localhost:-1", ""},
		{"user info", "http://user@localhost", ""},
		{"user and password", "http://user:pass@localhost:8080", ""},
		{"path", "http://localhost:8080/api", ""},
		{"double slash path", "http://localhost//", ""},
		{"query", "http://localhost?a=1", ""},
		{"empty query", "http://localhost?", ""},
		{"query after slash", "http://localhost/?a=1", ""},
		{"fragment", "http://localhost#top", ""},
		{"empty fragment", "http://localhost#", ""},
		{"space inside host", "http://local host", ""},
		{"control character", "http://local\nhost", ""},
		{"bad escape", "http://localhost/%zz", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseServer(tt.in)
			if tt.want == "" {
				if err == nil {
					t.Fatalf("ParseServer(%q) = %q, want an error", tt.in, got)
				}
				if got != "" {
					t.Errorf("ParseServer(%q) = %q on error, want empty", tt.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseServer(%q) error = %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("ParseServer(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseServerErrorsDoNotLeakInput(t *testing.T) {
	const marker = "zq9leak"
	inputs := []string{
		marker,
		"ftp://" + marker,
		"http://" + marker + ":pw@host",
		"http://" + marker + "@host",
		"http://host/" + marker,
		"http://host?" + marker,
		"http://host#" + marker,
		"http://" + marker + ":port",
		"http://" + marker + " host",
		"http://host/%zz" + marker,
	}
	for _, in := range inputs {
		_, err := ParseServer(in)
		if err == nil {
			t.Errorf("ParseServer(%q) accepted the address, want an error", in)
			continue
		}
		if strings.Contains(err.Error(), marker) {
			t.Errorf("ParseServer(%q) error leaks the input: %q", in, err.Error())
		}
	}
}
