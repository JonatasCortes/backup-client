package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"backup-client/config"
)

const (
	wiringTestCredential = "m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90"
	wiringTestKey        = "b3f1c2d4e5f60718293a4b5c6d7e8f90"

	wiringNotLoggedInText = "not logged in: run backup-client login first"

	wiringOneSnapshotBody = `{"snapshots":[{"snapshot_id":"snap_1","folder_name":"Fotos","label":"","created_at":"2026-10-15T11:35:00Z","file_count":3,"total_size":9}]}`
	wiringNoSnapshotsBody = `{"snapshots":[]}`
)

// wiringRequestState is a copy of what a test server has seen so far.
type wiringRequestState struct {
	Count         int
	Authorization string
	Method        string
	URI           string
}

// wiringRequestLog records the requests received by a test server. It is safe
// for concurrent use, because the server handles requests in its own goroutines.
type wiringRequestLog struct {
	mu    sync.Mutex
	state wiringRequestState
}

// add records one request: it increments the counter and keeps the
// Authorization header, the method and the URI of the latest one.
func (l *wiringRequestLog) add(r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.state.Count++
	l.state.Authorization = r.Header.Get("Authorization")
	l.state.Method = r.Method
	l.state.URI = r.URL.RequestURI()
}

// snapshot returns a copy of the current state.
func (l *wiringRequestLog) snapshot() wiringRequestState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state
}

// wiringStartServer starts a local test server that records every request and
// then answers with respond. The server is closed when the test ends.
func wiringStartServer(t *testing.T, respond http.HandlerFunc) (*httptest.Server, *wiringRequestLog) {
	t.Helper()
	requests := &wiringRequestLog{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.add(r)
		respond(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, requests
}

// wiringRespondJSON returns a handler that answers with the given status and
// JSON body. An empty body sends no content.
func wiringRespondJSON(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if body != "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		if body != "" {
			_, _ = w.Write([]byte(body))
		}
	}
}

// wiringUseTempConfigDir points os.UserConfigDir at a temporary folder on
// every operating system, so run(...) never reads the real configuration.
func wiringUseTempConfigDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir) // Linux
	t.Setenv("HOME", dir)            // macOS (and fallback on Linux)
	t.Setenv("AppData", dir)         // Windows
}

// wiringRun runs the real program entry point with the real command table and
// returns the exit code and what was written to each output.
func wiringRun(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// wiringLogin runs "login" against serverURL and fails the test if it does
// not succeed.
func wiringLogin(t *testing.T, serverURL string) {
	t.Helper()
	code, _, stderr := wiringRun(t, "login", "--server", serverURL, "--credential", wiringTestCredential)
	if code != 0 {
		t.Fatalf("login exit code = %d, want 0 (stderr: %q)", code, stderr)
	}
}

// wiringWriteConfigFile writes content as the config.json of dir, bypassing
// the Store so tests can create invalid files.
func wiringWriteConfigFile(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0o600); err != nil {
		t.Fatalf("writing config.json: %v", err)
	}
}

// TestWiringLoadClientFromSuccess checks that a saved configuration produces a
// client that sends the saved credential to the saved server.
func TestWiringLoadClientFromSuccess(t *testing.T) {
	srv, requests := wiringStartServer(t, wiringRespondJSON(http.StatusOK, wiringNoSnapshotsBody))
	dir := t.TempDir()
	err := config.NewStore(dir).Save(config.Config{Server: srv.URL, Credential: wiringTestCredential})
	if err != nil {
		t.Fatalf("saving config: %v", err)
	}

	client, err := loadClientFrom(dir)
	if err != nil {
		t.Fatalf("loadClientFrom() error = %v, want nil", err)
	}
	if client == nil {
		t.Fatal("loadClientFrom() client = nil, want a client")
	}

	if _, err := client.ListSnapshots(context.Background(), ""); err != nil {
		t.Fatalf("ListSnapshots() error = %v", err)
	}
	got := requests.snapshot()
	if want := "Member " + wiringTestCredential; got.Authorization != want {
		t.Errorf("Authorization = %q, want %q", got.Authorization, want)
	}
}

// TestWiringLoadClientFromDoesNotContactServer checks that building the client
// makes no network request.
func TestWiringLoadClientFromDoesNotContactServer(t *testing.T) {
	srv, requests := wiringStartServer(t, wiringRespondJSON(http.StatusOK, wiringNoSnapshotsBody))
	dir := t.TempDir()
	err := config.NewStore(dir).Save(config.Config{Server: srv.URL, Credential: wiringTestCredential})
	if err != nil {
		t.Fatalf("saving config: %v", err)
	}

	if _, err := loadClientFrom(dir); err != nil {
		t.Fatalf("loadClientFrom() error = %v, want nil", err)
	}

	if got := requests.snapshot().Count; got != 0 {
		t.Errorf("server received %d requests, want 0", got)
	}
}

// TestWiringLoadClientFromNotLoggedIn checks that an empty folder produces
// config.ErrNotLoggedIn, unchanged.
func TestWiringLoadClientFromNotLoggedIn(t *testing.T) {
	client, err := loadClientFrom(t.TempDir())

	if client != nil {
		t.Error("client != nil, want nil")
	}
	if !errors.Is(err, config.ErrNotLoggedIn) {
		t.Fatalf("error = %v, want config.ErrNotLoggedIn", err)
	}
	if err.Error() != wiringNotLoggedInText {
		t.Errorf("error text = %q, want %q", err.Error(), wiringNotLoggedInText)
	}
}

// TestWiringLoadClientFromInvalidFile checks that each kind of broken
// config.json produces the message of the config package and never leaks the key.
func TestWiringLoadClientFromInvalidFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "invalid JSON",
			content: "{not json " + wiringTestKey,
			want:    "config file is not valid JSON: run backup-client login again",
		},
		{
			name:    "invalid credential",
			content: fmt.Sprintf(`{"server":"http://localhost:8080","credential":"not-a-credential-%s"}`, wiringTestKey),
			want:    "invalid credential in the config file",
		},
		{
			name:    "invalid server",
			content: fmt.Sprintf(`{"server":"192.168.0.10:8080","credential":"%s"}`, wiringTestCredential),
			want:    "invalid server in the config file",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			wiringWriteConfigFile(t, dir, tt.content)

			client, err := loadClientFrom(dir)

			if client != nil {
				t.Error("client != nil, want nil")
			}
			if err == nil {
				t.Fatal("error = nil, want an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), tt.want)
			}
			if strings.Contains(err.Error(), wiringTestKey) {
				t.Errorf("error leaks the key: %q", err.Error())
			}
		})
	}
}

// TestWiringDefaultHandlersHasAllCommands checks that the real command table
// has exactly the five subcommands.
func TestWiringDefaultHandlersHasAllCommands(t *testing.T) {
	var got []string
	for name := range defaultHandlers() {
		got = append(got, name)
	}
	sort.Strings(got)

	want := "backup,delete,list,login,restore"
	if joined := strings.Join(got, ","); joined != want {
		t.Errorf("commands = %q, want %q", joined, want)
	}
}

// TestWiringNetworkCommandsRequireLogin checks that, without a login, every
// command that talks to the server asks for it and sends nothing.
func TestWiringNetworkCommandsRequireLogin(t *testing.T) {
	for _, command := range []string{"list", "backup", "restore", "delete"} {
		t.Run(command, func(t *testing.T) {
			wiringUseTempConfigDir(t)
			_, requests := wiringStartServer(t, wiringRespondJSON(http.StatusOK, wiringNoSnapshotsBody))

			code, stdout, stderr := wiringRun(t, command)

			if code != 1 {
				t.Errorf("exit code = %d, want 1", code)
			}
			if !strings.Contains(stderr, wiringNotLoggedInText) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, wiringNotLoggedInText)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if got := requests.snapshot().Count; got != 0 {
				t.Errorf("server received %d requests, want 0", got)
			}
		})
	}
}

// TestWiringNoCommandIsStub checks that no entry of the real table is a
// placeholder that answers "not implemented".
func TestWiringNoCommandIsStub(t *testing.T) {
	wiringUseTempConfigDir(t)
	srv, _ := wiringStartServer(t, wiringRespondJSON(http.StatusOK, wiringNoSnapshotsBody))
	wiringLogin(t, srv.URL)

	for _, command := range []string{"login", "backup", "list", "restore", "delete"} {
		t.Run(command, func(t *testing.T) {
			code, stdout, stderr := wiringRun(t, command, "--help")

			if code != 0 {
				t.Errorf("exit code = %d, want 0 (stderr: %q)", code, stderr)
			}
			if want := "Usage: backup-client " + command; !strings.Contains(stdout, want) {
				t.Errorf("stdout = %q, want it to contain %q", stdout, want)
			}
			if strings.Contains(stdout, "not implemented") || strings.Contains(stderr, "not implemented") {
				t.Errorf("command is a stub (stdout: %q, stderr: %q)", stdout, stderr)
			}
		})
	}
}

// TestWiringLoginThenList checks the whole path of the list command: the
// saved configuration reaches the server and the answer reaches the screen.
func TestWiringLoginThenList(t *testing.T) {
	wiringUseTempConfigDir(t)
	srv, requests := wiringStartServer(t, wiringRespondJSON(http.StatusOK, wiringOneSnapshotBody))
	wiringLogin(t, srv.URL)

	code, stdout, stderr := wiringRun(t, "list")

	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %q)", code, stderr)
	}
	for _, want := range []string{"snap_1", "Fotos"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
	got := requests.snapshot()
	if want := "Member " + wiringTestCredential; got.Authorization != want {
		t.Errorf("Authorization = %q, want %q", got.Authorization, want)
	}
	if got.Method != http.MethodGet || got.URI != "/v1/snapshots" {
		t.Errorf("request = %s %s, want GET /v1/snapshots", got.Method, got.URI)
	}
}

// TestWiringListWithName checks that --name reaches the server as the folder filter.
func TestWiringListWithName(t *testing.T) {
	wiringUseTempConfigDir(t)
	srv, requests := wiringStartServer(t, wiringRespondJSON(http.StatusOK, wiringNoSnapshotsBody))
	wiringLogin(t, srv.URL)

	code, _, stderr := wiringRun(t, "list", "--name", "Minha Pasta")

	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %q)", code, stderr)
	}
	if got, want := requests.snapshot().URI, "/v1/snapshots?folder=Minha+Pasta"; got != want {
		t.Errorf("request URI = %q, want %q", got, want)
	}
}

// TestWiringDeleteEndToEnd checks the whole path of the delete command.
func TestWiringDeleteEndToEnd(t *testing.T) {
	wiringUseTempConfigDir(t)
	srv, requests := wiringStartServer(t, wiringRespondJSON(http.StatusNoContent, ""))
	wiringLogin(t, srv.URL)

	code, stdout, stderr := wiringRun(t, "delete", "--snapshot", "snap_1")

	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %q)", code, stderr)
	}
	if want := "snapshot snap_1 deleted"; !strings.Contains(stdout, want) {
		t.Errorf("stdout = %q, want it to contain %q", stdout, want)
	}
	got := requests.snapshot()
	if got.Method != http.MethodDelete || got.URI != "/v1/snapshots/snap_1" {
		t.Errorf("request = %s %s, want DELETE /v1/snapshots/snap_1", got.Method, got.URI)
	}
	if want := "Member " + wiringTestCredential; got.Authorization != want {
		t.Errorf("Authorization = %q, want %q", got.Authorization, want)
	}
}

// TestWiringServerRejectsCredential checks that a 401 from the server becomes
// the message that tells the person to log in again, without leaking the key.
func TestWiringServerRejectsCredential(t *testing.T) {
	wiringUseTempConfigDir(t)
	srv, _ := wiringStartServer(t, wiringRespondJSON(http.StatusUnauthorized, `{"error":"UNAUTHORIZED","message":"x"}`))
	wiringLogin(t, srv.URL)

	code, _, stderr := wiringRun(t, "list")

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "the server did not accept your credential: run backup-client login again"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
	if strings.Contains(stderr, wiringTestKey) {
		t.Errorf("stderr leaks the key: %q", stderr)
	}
}
