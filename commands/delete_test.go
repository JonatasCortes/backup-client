package commands

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"strings"
	"testing"

	"backup-client/httpclient"
)

// fakeSnapshotDeleter records the calls to DeleteSnapshot and returns the
// configured error.
type fakeSnapshotDeleter struct {
	err error

	calls      int
	gotContext context.Context
	gotID      string
}

func (f *fakeSnapshotDeleter) DeleteSnapshot(ctx context.Context, id string) error {
	f.calls++
	f.gotContext = ctx
	f.gotID = id
	return f.err
}

type deleteTestContextKey struct{}

func TestDeleteRemovesTheSnapshotAndConfirms(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		wantID string
	}{
		{"separate value", []string{"--snapshot", "snap_1"}, "snap_1"},
		{"value joined by equals sign", []string{"--snapshot=snap_2"}, "snap_2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deleter := &fakeSnapshotDeleter{}
			ctx := context.WithValue(context.Background(), deleteTestContextKey{}, "marker")
			var stdout bytes.Buffer

			err := Delete(ctx, tt.args, &stdout, deleter)

			if err != nil {
				t.Fatalf("Delete() error = %v, want nil", err)
			}
			if want := "snapshot " + tt.wantID + " deleted\n"; stdout.String() != want {
				t.Errorf("stdout = %q, want %q", stdout.String(), want)
			}
			if deleter.calls != 1 || deleter.gotID != tt.wantID {
				t.Errorf("DeleteSnapshot calls = %d, id = %q, want 1 call with id %q", deleter.calls, deleter.gotID, tt.wantID)
			}
			if deleter.gotContext != ctx {
				t.Error("DeleteSnapshot did not receive the context of the command")
			}
		})
	}
}

func TestDeleteRejectsInvalidOptionsWithoutCallingTheServer(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		wantErr      string
		wantHelpErr  bool
		wantInStdout string
	}{
		{name: "missing option", args: []string{}, wantErr: "missing required option --snapshot"},
		{name: "empty option", args: []string{"--snapshot", ""}, wantErr: "missing required option --snapshot"},
		{name: "unknown option", args: []string{"--snapshot", "snap_1", "--foo"}, wantErr: "flag provided but not defined: -foo"},
		{name: "loose argument", args: []string{"--snapshot", "snap_1", "extra"}, wantErr: "unexpected argument: run backup-client delete --help"},
		{name: "help", args: []string{"--help"}, wantHelpErr: true, wantInStdout: "--snapshot"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deleter := &fakeSnapshotDeleter{}
			var stdout bytes.Buffer

			err := Delete(context.Background(), tt.args, &stdout, deleter)

			if tt.wantHelpErr {
				if !errors.Is(err, flag.ErrHelp) {
					t.Fatalf("Delete() error = %v, want flag.ErrHelp", err)
				}
				if !strings.Contains(stdout.String(), tt.wantInStdout) {
					t.Errorf("stdout = %q, want it to show %q", stdout.String(), tt.wantInStdout)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Delete() error = %v, want it to contain %q", err, tt.wantErr)
				}
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}
			}
			if deleter.calls != 0 {
				t.Errorf("DeleteSnapshot was called %d times, want 0", deleter.calls)
			}
		})
	}
}

func TestDeleteNeverRepeatsALooseArgument(t *testing.T) {
	deleter := &fakeSnapshotDeleter{}
	var stdout bytes.Buffer

	err := Delete(context.Background(), []string{"--snapshot", "snap_1", "extra"}, &stdout, deleter)

	if err == nil {
		t.Fatal("Delete() error = nil, want an error")
	}
	if strings.Contains(err.Error(), "extra") {
		t.Errorf("error %q repeats the loose argument", err)
	}
}

func TestDeleteTranslatesTheErrorsOfTheServer(t *testing.T) {
	tests := []struct {
		name    string
		id      string
		err     error
		wantErr string
		wantIs  error
	}{
		{
			name:    "snapshot not found",
			id:      "snap_99",
			err:     &httpclient.APIError{Status: 404, Code: httpclient.CodeNotFound},
			wantErr: "snapshot snap_99 not found",
		},
		{
			name:    "malformed snapshot id",
			id:      "invalido",
			err:     &httpclient.APIError{Status: 400, Code: httpclient.CodeInvalidRequest},
			wantErr: "invalid snapshot id invalido: use an ID shown by backup-client list",
		},
		{
			name:    "credential not accepted",
			id:      "snap_1",
			err:     &httpclient.APIError{Status: 401, Code: httpclient.CodeUnauthorized},
			wantErr: "the server did not accept your credential: run backup-client login again",
		},
		{
			name:    "server failure",
			id:      "snap_1",
			err:     &httpclient.APIError{Status: 500, Code: httpclient.CodeInternalError},
			wantErr: "the server failed: look at the server terminal",
		},
		{
			name:    "connection failure",
			id:      "snap_1",
			err:     &httpclient.ConnectError{Server: "http://localhost:8080", Err: errors.New("connection refused")},
			wantErr: "cannot reach the server at http://localhost:8080: connection refused",
		},
		{
			name:    "response outside the protocol",
			id:      "snap_1",
			err:     &httpclient.APIError{Status: 502},
			wantErr: "unexpected response from the server: HTTP 502",
		},
		{
			name:   "cancelled by the user",
			id:     "snap_1",
			err:    context.Canceled,
			wantIs: context.Canceled,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deleter := &fakeSnapshotDeleter{err: tt.err}
			var stdout bytes.Buffer

			err := Delete(context.Background(), []string{"--snapshot", tt.id}, &stdout, deleter)

			if err == nil {
				t.Fatal("Delete() error = nil, want an error")
			}
			if tt.wantErr != "" && err.Error() != tt.wantErr {
				t.Errorf("Delete() error = %q, want %q", err, tt.wantErr)
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("Delete() error = %v, want it to be %v", err, tt.wantIs)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty on failure", stdout.String())
			}
		})
	}
}
