package commands

import (
	"bytes"
	"errors"
	"flag"
	"strings"
	"testing"

	"backup-client/config"
)

const (
	loginTestServer     = "http://localhost:8080"
	loginTestCredential = "m_3f9a1c7e5b2d4a60:0123456789abcdef0123456789abcdef"
	loginTestBadKey     = "m_3f9a1c7e5b2d4a60:0123456789abcdef0123456789abcdeg"
)

var errLoginTestDiskFull = errors.New("disk full")

type fakeConfigSaver struct {
	saved []config.Config
	err   error
}

func (f *fakeConfigSaver) Save(c config.Config) error {
	f.saved = append(f.saved, c)
	return f.err
}

func TestLoginSavesCleanedValuesAndReportsTheServer(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"separate values", []string{"--server", loginTestServer, "--credential", loginTestCredential}},
		{"values joined by equals sign", []string{"--server=" + loginTestServer, "--credential=" + loginTestCredential}},
		{"trailing slash and spaces around the values", []string{"--server", "  " + loginTestServer + "/  ", "--credential", "  " + loginTestCredential + "  "}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			saver := &fakeConfigSaver{}
			var stdout bytes.Buffer

			err := Login(tt.args, &stdout, saver)

			if err != nil {
				t.Fatalf("Login() error = %v, want nil", err)
			}
			want := config.Config{Server: loginTestServer, Credential: loginTestCredential}
			if len(saver.saved) != 1 || saver.saved[0] != want {
				t.Errorf("saved = %+v, want exactly [%+v]", saver.saved, want)
			}
			if got, wantOut := stdout.String(), "login saved for "+loginTestServer+"\n"; got != wantOut {
				t.Errorf("stdout = %q, want %q", got, wantOut)
			}
		})
	}
}

func TestLoginHelpPrintsUsageWithoutSaving(t *testing.T) {
	saver := &fakeConfigSaver{}
	var stdout bytes.Buffer

	err := Login([]string{"--help"}, &stdout, saver)

	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("Login() error = %v, want flag.ErrHelp", err)
	}
	for _, want := range []string{"backup-client login --server <url> --credential <id:key>", "--credential", "--server"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout = %q, want it to contain %q", stdout.String(), want)
		}
	}
	if len(saver.saved) != 0 {
		t.Errorf("saved = %+v, want nothing", saver.saved)
	}
}

func TestLoginRejectsInvalidInputWithoutSaving(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		want    string
		notWant string
	}{
		{"no options", nil, "missing required option --server", ""},
		{"only the server", []string{"--server", loginTestServer}, "missing required option --credential", ""},
		{"only the credential", []string{"--credential", loginTestCredential}, "missing required option --server", ""},
		{"empty server", []string{"--server=", "--credential", loginTestCredential}, "missing required option --server", ""},
		{"credential with only spaces", []string{"--server", loginTestServer, "--credential", "   "}, "missing required option --credential", ""},
		{"invalid server", []string{"--server", "ftp://localhost", "--credential", loginTestCredential}, "invalid --server:", ""},
		{"invalid credential", []string{"--server", loginTestServer, "--credential", loginTestBadKey}, "invalid --credential:", ""},
		{"server is checked before the credential", []string{"--server", "ftp://localhost", "--credential", loginTestBadKey}, "invalid --server:", "--credential"},
		{"unknown option", []string{"--server", loginTestServer, "--foo"}, "flag provided but not defined", ""},
		{"stray argument", []string{"--server", loginTestServer, "--credential", loginTestCredential, "extra"}, "unexpected argument", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			saver := &fakeConfigSaver{}
			var stdout bytes.Buffer

			err := Login(tt.args, &stdout, saver)

			if err == nil {
				t.Fatal("Login() error = nil, want an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to contain %q", err, tt.want)
			}
			if tt.notWant != "" && strings.Contains(err.Error(), tt.notWant) {
				t.Errorf("error = %q, must not contain %q", err, tt.notWant)
			}
			if len(saver.saved) != 0 {
				t.Errorf("saved = %+v, want nothing", saver.saved)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}

func TestLoginErrorsNeverContainTheCredential(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		secret   string
		saverErr error
	}{
		{"invalid server", []string{"--server", "ftp://localhost", "--credential", loginTestCredential}, loginTestCredential, nil},
		{"invalid credential", []string{"--server", loginTestServer, "--credential", loginTestBadKey}, loginTestBadKey, nil},
		{"credential typed without its option name", []string{"--server", loginTestServer, loginTestCredential}, loginTestCredential, nil},
		{"misspelled option", []string{"--server", loginTestServer, "--credencial=" + loginTestCredential}, loginTestCredential, nil},
		{"malformed option syntax", []string{"--server", loginTestServer, "---credential=" + loginTestCredential}, loginTestCredential, nil},
		{"failure while saving", []string{"--server", loginTestServer, "--credential", loginTestCredential}, loginTestCredential, errors.New("write failed")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			saver := &fakeConfigSaver{err: tt.saverErr}
			var stdout bytes.Buffer

			err := Login(tt.args, &stdout, saver)

			if err == nil {
				t.Fatal("Login() error = nil, want an error")
			}
			_, key, _ := strings.Cut(tt.secret, ":")
			for _, leaked := range []string{tt.secret, key} {
				if strings.Contains(err.Error(), leaked) {
					t.Errorf("error = %q, leaks %q", err, leaked)
				}
				if strings.Contains(stdout.String(), leaked) {
					t.Errorf("stdout = %q, leaks %q", stdout.String(), leaked)
				}
			}
		})
	}
}

func TestLoginReportsSaveFailureWithoutClaimingSuccess(t *testing.T) {
	saver := &fakeConfigSaver{err: errLoginTestDiskFull}
	var stdout bytes.Buffer

	err := Login([]string{"--server", loginTestServer, "--credential", loginTestCredential}, &stdout, saver)

	if !errors.Is(err, errLoginTestDiskFull) {
		t.Errorf("Login() error = %v, want it to wrap %v", err, errLoginTestDiskFull)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
}
