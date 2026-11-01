package httpclient

import "time"

// FileEntry describes one regular file inside a snapshot.
type FileEntry struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
	Hash    string    `json:"hash"`
}

// CreateSnapshotRequest is the body of POST /v1/snapshots.
type CreateSnapshotRequest struct {
	FolderName string      `json:"folder_name"`
	Label      string      `json:"label,omitempty"`
	Files      []FileEntry `json:"files"`
}

// CreatedSnapshot is the server response to a snapshot creation.
type CreatedSnapshot struct {
	SnapshotID string    `json:"snapshot_id"`
	CreatedAt  time.Time `json:"created_at"`
}

// SnapshotSummary is one item of the GET /v1/snapshots list.
type SnapshotSummary struct {
	SnapshotID string    `json:"snapshot_id"`
	FolderName string    `json:"folder_name"`
	Label      string    `json:"label"`
	CreatedAt  time.Time `json:"created_at"`
	FileCount  int       `json:"file_count"`
	TotalSize  int64     `json:"total_size"`
}

// Snapshot is the full content of a snapshot, returned by GET /v1/snapshots/{id}.
type Snapshot struct {
	SnapshotID string      `json:"snapshot_id"`
	FolderName string      `json:"folder_name"`
	Label      string      `json:"label"`
	CreatedAt  time.Time   `json:"created_at"`
	Files      []FileEntry `json:"files"`
}
