package httpclient

import (
	"encoding/json"
	"testing"
	"time"
)

func TestCreateSnapshotRequestEncode(t *testing.T) {
	hash := "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"

	tests := []struct {
		name string
		req  CreateSnapshotRequest
		want string
	}{
		{
			name: "full request uses protocol field names",
			req: CreateSnapshotRequest{
				FolderName: "Projetos_Faculdade",
				Label:      "Entrega parcial",
				Files: []FileEntry{{
					Path:    "docs/trabalho.txt",
					Size:    4,
					ModTime: time.Date(2026, 10, 15, 10, 30, 0, 0, time.UTC),
					Hash:    hash,
				}},
			},
			want: `{"folder_name":"Projetos_Faculdade","label":"Entrega parcial","files":[` +
				`{"path":"docs/trabalho.txt","size":4,"mod_time":"2026-10-15T10:30:00Z","hash":"` + hash + `"}]}`,
		},
		{
			name: "empty label is omitted",
			req:  CreateSnapshotRequest{FolderName: "docs", Files: []FileEntry{}},
			want: `{"folder_name":"docs","files":[]}`,
		},
		{
			name: "empty list is sent as []",
			req:  CreateSnapshotRequest{FolderName: "docs", Label: "x", Files: []FileEntry{}},
			want: `{"folder_name":"docs","label":"x","files":[]}`,
		},
		{
			// Documents the pitfall: the protocol forbids null, so callers
			// must never leave Files nil.
			name: "nil list becomes null",
			req:  CreateSnapshotRequest{FolderName: "docs"},
			want: `{"folder_name":"docs","files":null}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.req)
			if err != nil {
				t.Fatalf("Marshal() error = %v", err)
			}
			if string(data) != tt.want {
				t.Errorf("Marshal() = %s, want %s", data, tt.want)
			}
		})
	}
}

func TestResponsesDecode(t *testing.T) {
	hash := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"

	t.Run("created snapshot", func(t *testing.T) {
		in := `{"snapshot_id":"snap_3","created_at":"2026-10-15T11:35:00Z"}`
		var got CreatedSnapshot
		if err := json.Unmarshal([]byte(in), &got); err != nil {
			t.Fatalf("Unmarshal() error = %v", err)
		}
		want := time.Date(2026, 10, 15, 11, 35, 0, 0, time.UTC)
		if got.SnapshotID != "snap_3" || !got.CreatedAt.Equal(want) {
			t.Errorf("Unmarshal() = %+v, want snap_3 at %v", got, want)
		}
	})

	t.Run("snapshot summary", func(t *testing.T) {
		// total_size above the int32 range checks that it is an int64.
		in := `{"snapshots":[{"snapshot_id":"snap_3","folder_name":"Projetos_Faculdade",` +
			`"label":"Entrega parcial","created_at":"2026-10-15T11:35:00Z",` +
			`"file_count":3,"total_size":5000000000}]}`
		var got struct {
			Snapshots []SnapshotSummary `json:"snapshots"`
		}
		if err := json.Unmarshal([]byte(in), &got); err != nil {
			t.Fatalf("Unmarshal() error = %v", err)
		}
		if len(got.Snapshots) != 1 {
			t.Fatalf("got %d summaries, want 1", len(got.Snapshots))
		}
		s := got.Snapshots[0]
		if s.SnapshotID != "snap_3" || s.FolderName != "Projetos_Faculdade" ||
			s.Label != "Entrega parcial" || s.FileCount != 3 || s.TotalSize != 5000000000 {
			t.Errorf("Unmarshal() = %+v, fields not decoded as expected", s)
		}
		if s.CreatedAt.IsZero() {
			t.Error("CreatedAt was not decoded")
		}
	})

	t.Run("snapshot with files", func(t *testing.T) {
		in := `{"snapshot_id":"snap_3","folder_name":"Projetos_Faculdade",` +
			`"label":"Entrega parcial","created_at":"2026-10-15T11:35:00Z",` +
			`"files":[{"path":"notas.txt","size":5,"mod_time":"2026-10-14T09:00:00Z","hash":"` + hash + `"}]}`
		var got Snapshot
		if err := json.Unmarshal([]byte(in), &got); err != nil {
			t.Fatalf("Unmarshal() error = %v", err)
		}
		if got.SnapshotID != "snap_3" || got.FolderName != "Projetos_Faculdade" || got.Label != "Entrega parcial" {
			t.Errorf("Unmarshal() = %+v, header fields not decoded as expected", got)
		}
		if len(got.Files) != 1 {
			t.Fatalf("got %d files, want 1", len(got.Files))
		}
		f := got.Files[0]
		wantTime := time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)
		if f.Path != "notas.txt" || f.Size != 5 || f.Hash != hash || !f.ModTime.Equal(wantTime) {
			t.Errorf("file = %+v, fields not decoded as expected", f)
		}
	})

	t.Run("snapshot with no files and no label", func(t *testing.T) {
		in := `{"snapshot_id":"snap_4","folder_name":"docs","label":"",` +
			`"created_at":"2026-10-15T11:35:00Z","files":[]}`
		var got Snapshot
		if err := json.Unmarshal([]byte(in), &got); err != nil {
			t.Fatalf("Unmarshal() error = %v", err)
		}
		if got.Label != "" || len(got.Files) != 0 {
			t.Errorf("Unmarshal() = %+v, want empty label and no files", got)
		}
	})
}

func TestDecodeIgnoresUnknownFields(t *testing.T) {
	in := `{"snapshot_id":"snap_3","created_at":"2026-10-15T11:35:00Z","new_field":"x"}`
	var got CreatedSnapshot
	if err := json.Unmarshal([]byte(in), &got); err != nil {
		t.Fatalf("Unmarshal() error = %v, want unknown fields ignored", err)
	}
	if got.SnapshotID != "snap_3" {
		t.Errorf("SnapshotID = %q, want snap_3", got.SnapshotID)
	}
}

func TestDecodeInvalidInput(t *testing.T) {
	tests := []struct {
		name string
		in   string
		into any
	}{
		{"invalid date", `{"snapshot_id":"snap_3","created_at":"15/10/2026"}`, &CreatedSnapshot{}},
		{"size is not a number", `{"path":"a.txt","size":"big","mod_time":"2026-10-14T09:00:00Z","hash":"x"}`, &FileEntry{}},
		{"body is not json", `<html>bad gateway</html>`, &Snapshot{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := json.Unmarshal([]byte(tt.in), tt.into); err == nil {
				t.Errorf("Unmarshal(%q) succeeded, want an error", tt.in)
			}
		})
	}
}
