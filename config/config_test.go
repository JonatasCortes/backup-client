package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testID  = "m_3f9a1c7e5b2d4a60"
	testKey = "b3f1c2d4e5f60718293a4b5c6d7e8f90"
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
		want string // empty means the address must be rejected
	}{
		{"http with ip and port", "http://192.168.0.10:8080", "http://192.168.0.10:8080"},
		{"https with name", "https://backup.example.com", "https://backup.example.com"},
		{"without port", "http://localhost", "http://localhost"},
		{"trailing slash removed", "http://localhost:8080/", "http://localhost:8080"},
		{"scheme in upper case", "HTTP://localhost:8080", "http://localhost:8080"},
		{"spaces around", "  http://localhost:8080  ", "http://localhost:8080"},

		{"empty", "", ""},
		{"no scheme", "localhost:8080", ""},
		{"scheme without slashes", "http:localhost", ""},
		{"scheme not allowed", "ftp://localhost", ""},
		{"no host", "http://", ""},
		{"empty port", "http://localhost:", ""},
		{"port with letters", "http://localhost:80a", ""},
		{"user and password", "http://user:pass@localhost:8080", ""},
		{"path", "http://localhost:8080/api", ""},
		{"query", "http://localhost?a=1", ""},
		{"fragment", "http://localhost#top", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseServer(tt.in)
			if tt.want == "" {
				if err == nil {
					t.Fatalf("ParseServer(%q) = %q, want an error", tt.in, got)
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
		"http://host/" + marker,
		"http://host?" + marker,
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

func TestParseCredential(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantID  string // empty means the credential must be rejected
		wantKey string
	}{
		{"valid", testID + ":" + testKey, testID, testKey},
		{"spaces around", "  " + testID + ":" + testKey + "  ", testID, testKey},
		{"tabs and newline around", "\t" + testID + ":" + testKey + "\r\n", testID, testKey},

		{"empty", "", "", ""},
		{"no colon", testID + testKey, "", ""},
		{"two colons", testID + ":" + testKey + ":" + testKey, "", ""},
		{"id without prefix", "3f9a1c7e5b2d4a60:" + testKey, "", ""},
		{"id too short", "m_3f9a1c7e5b2d4a6:" + testKey, "", ""},
		{"id in upper case", "m_3F9A1C7E5B2D4A60:" + testKey, "", ""},
		{"key too short", testID + ":" + testKey[:31], "", ""},
		{"key in upper case", testID + ":" + strings.ToUpper(testKey), "", ""},
		{"space inside", testID + ": " + testKey, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, key, err := ParseCredential(tt.in)
			if tt.wantID == "" {
				if err == nil {
					t.Fatalf("ParseCredential(%q) accepted the credential, want an error", tt.in)
				}
				if id != "" || key != "" {
					t.Errorf("ParseCredential(%q) = %q, %q on error, want both empty", tt.in, id, key)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseCredential(%q) error = %v", tt.in, err)
			}
			if id != tt.wantID || key != tt.wantKey {
				t.Errorf("ParseCredential(%q) = %q, %q, want %q, %q", tt.in, id, key, tt.wantID, tt.wantKey)
			}
		})
	}
}

func TestParseCredentialErrorsDoNotLeakInput(t *testing.T) {
	const marker = "zq9leak"
	inputs := []string{
		marker,
		marker + ":" + testKey,
		testID + ":" + marker,
		testID + ":" + testKey + ":" + marker,
		strings.ToUpper(testID) + ":" + testKey + marker,
	}
	for _, in := range inputs {
		_, _, err := ParseCredential(in)
		if err == nil {
			t.Errorf("ParseCredential(%q) accepted the credential, want an error", in)
			continue
		}
		// Neither the marker nor the valid-looking parts may be repeated.
		for _, secret := range []string{marker, testID, testKey} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("ParseCredential(%q) error leaks %q: %q", in, secret, err.Error())
			}
		}
	}
}
