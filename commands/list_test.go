package commands

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"strings"
	"testing"
	"time"

	"backup-client/httpclient"
)

type listTestContextKey struct{}

type fakeSnapshotLister struct {
	snapshots []httpclient.SnapshotSummary
	err       error

	called     bool
	gotContext context.Context
	gotFolder  string
}

func (f *fakeSnapshotLister) ListSnapshots(ctx context.Context, folder string) ([]httpclient.SnapshotSummary, error) {
	f.called = true
	f.gotContext = ctx
	f.gotFolder = folder
	return f.snapshots, f.err
}

func listTestSnapshot(id, folder, label string, createdAt time.Time, fileCount int) httpclient.SnapshotSummary {
	return httpclient.SnapshotSummary{
		SnapshotID: id,
		FolderName: folder,
		Label:      label,
		CreatedAt:  createdAt,
		FileCount:  fileCount,
	}
}

func listTestOneSnapshot() []httpclient.SnapshotSummary {
	return []httpclient.SnapshotSummary{
		listTestSnapshot("snap_1", "Fotos", "", time.Date(2026, 10, 15, 11, 35, 0, 0, time.UTC), 3),
	}
}

func TestListPrintsAlignedColumnsInTheOrderReceived(t *testing.T) {
	lister := &fakeSnapshotLister{snapshots: []httpclient.SnapshotSummary{
		listTestSnapshot("snap_2", "Fotos", "", time.Date(2026, 10, 15, 11, 40, 0, 0, time.UTC), 120),
		listTestSnapshot("snap_1", "Projetos_Faculdade", "Entrega parcial", time.Date(2026, 10, 15, 11, 35, 0, 0, time.UTC), 3),
	}}
	ctx := context.WithValue(context.Background(), listTestContextKey{}, "marker")
	var stdout bytes.Buffer

	err := List(ctx, nil, &stdout, lister)

	if err != nil {
		t.Fatalf("List() error = %v, want nil", err)
	}
	want := "snap_2  " + "Fotos" + strings.Repeat(" ", 15) + "2026-10-15 11:40  " + "120 files  " + "\n" +
		"snap_1  " + "Projetos_Faculdade  " + "2026-10-15 11:35  " + "3 files" + strings.Repeat(" ", 4) + "Entrega parcial" + "\n"
	if got := stdout.String(); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if lister.gotFolder != "" {
		t.Errorf("ListSnapshots received folder %q, want empty", lister.gotFolder)
	}
	if lister.gotContext != ctx {
		t.Error("ListSnapshots did not receive the context of the command")
	}
}

func TestListForwardsTheNameFilter(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"value after the option", []string{"--name", "Fotos"}},
		{"value joined by equals sign", []string{"--name=Fotos"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lister := &fakeSnapshotLister{snapshots: listTestOneSnapshot()}
			var stdout bytes.Buffer

			err := List(context.Background(), tt.args, &stdout, lister)

			if err != nil {
				t.Fatalf("List() error = %v, want nil", err)
			}
			if lister.gotFolder != "Fotos" {
				t.Errorf("ListSnapshots received folder %q, want %q", lister.gotFolder, "Fotos")
			}
			if !strings.Contains(stdout.String(), "snap_1") {
				t.Errorf("stdout = %q, want the snapshot returned by the server", stdout.String())
			}
		})
	}
}

func TestListPrintsNothingWhenThereAreNoSnapshots(t *testing.T) {
	tests := []struct {
		name      string
		snapshots []httpclient.SnapshotSummary
	}{
		{"empty list", []httpclient.SnapshotSummary{}},
		{"nil list", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout bytes.Buffer

			err := List(context.Background(), nil, &stdout, &fakeSnapshotLister{snapshots: tt.snapshots})

			if err != nil {
				t.Fatalf("List() error = %v, want nil", err)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}

func TestListUsesSingularOnlyForOneFile(t *testing.T) {
	tests := []struct {
		fileCount int
		want      string
	}{
		{0, "0 files"},
		{1, "1 file"},
		{2, "2 files"},
		{120, "120 files"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			snapshot := listTestSnapshot("snap_1", "Fotos", "", time.Date(2026, 10, 15, 11, 35, 0, 0, time.UTC), tt.fileCount)
			var stdout bytes.Buffer

			err := List(context.Background(), nil, &stdout, &fakeSnapshotLister{snapshots: []httpclient.SnapshotSummary{snapshot}})

			if err != nil {
				t.Fatalf("List() error = %v, want nil", err)
			}
			fields := strings.Fields(stdout.String())
			if got := strings.Join(fields[4:], " "); got != tt.want {
				t.Errorf("file count text = %q, want %q (stdout = %q)", got, tt.want, stdout.String())
			}
		})
	}
}

func TestListShowsDatesInUTC(t *testing.T) {
	saoPaulo := time.FixedZone("BRT", -3*60*60)
	snapshot := listTestSnapshot("snap_1", "Fotos", "", time.Date(2026, 10, 15, 22, 30, 0, 0, saoPaulo), 1)
	var stdout bytes.Buffer

	err := List(context.Background(), nil, &stdout, &fakeSnapshotLister{snapshots: []httpclient.SnapshotSummary{snapshot}})

	if err != nil {
		t.Fatalf("List() error = %v, want nil", err)
	}
	if !strings.Contains(stdout.String(), "2026-10-16 01:30") {
		t.Errorf("stdout = %q, want the date converted to UTC (2026-10-16 01:30)", stdout.String())
	}
}

func TestListHelpPrintsUsageWithoutCallingTheServer(t *testing.T) {
	lister := &fakeSnapshotLister{}
	var stdout bytes.Buffer

	err := List(context.Background(), []string{"--help"}, &stdout, lister)

	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("List() error = %v, want flag.ErrHelp", err)
	}
	for _, want := range []string{"backup-client list [--name <name>]", "--name"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout = %q, want it to contain %q", stdout.String(), want)
		}
	}
	if lister.called {
		t.Error("ListSnapshots was called, want no call")
	}
}

func TestListRejectsInvalidArgumentsWithoutCallingTheServer(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown option", []string{"--foo"}, "flag provided but not defined"},
		{"stray argument", []string{"minha-pasta"}, "unexpected argument"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lister := &fakeSnapshotLister{}
			var stdout bytes.Buffer

			err := List(context.Background(), tt.args, &stdout, lister)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("List() error = %v, want it to contain %q", err, tt.want)
			}
			if lister.called {
				t.Error("ListSnapshots was called, want no call")
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}

func TestListTranslatesGlobalErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			"credential not accepted",
			&httpclient.APIError{Status: 401, Code: httpclient.CodeUnauthorized},
			"the server did not accept your credential: run backup-client login again",
		},
		{
			"server failure",
			&httpclient.APIError{Status: 500, Code: httpclient.CodeInternalError},
			"the server failed: look at the server terminal",
		},
		{
			"server unreachable",
			&httpclient.ConnectError{Server: "http://localhost:8080", Err: errors.New("connection refused")},
			"cannot reach the server at http://localhost:8080: connection refused",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout bytes.Buffer

			err := List(context.Background(), nil, &stdout, &fakeSnapshotLister{err: tt.err})

			if err == nil || err.Error() != tt.want {
				t.Errorf("List() error = %v, want %q", err, tt.want)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}

func TestListKeepsOtherErrorsUntouched(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"other protocol code", &httpclient.APIError{Status: 400, Code: httpclient.CodeInvalidRequest}},
		{"cancelled by the person", context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout bytes.Buffer

			err := List(context.Background(), nil, &stdout, &fakeSnapshotLister{err: tt.err})

			if err != tt.err {
				t.Errorf("List() error = %v, want the same error %v", err, tt.err)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}
