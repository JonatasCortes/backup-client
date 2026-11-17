package commands

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"backup-client/httpclient"
)

const snapshotDateLayout = "2006-01-02 15:04"

// snapshotLister represents the httpclient method needed by List.
type snapshotLister interface {
	ListSnapshots(ctx context.Context, folder string) ([]httpclient.SnapshotSummary, error)
}

// List runs "backup-client list [--name <folder>]".
func List(ctx context.Context, args []string, stdout io.Writer, client snapshotLister) error {
	fs := newFlagSet("list")
	folder := fs.String("name", "", "show only the snapshots of the folder with this name")

	if err := parseFlags(fs, args, "backup-client list [--name <name>]", stdout); err != nil {
		return err
	}

	snapshots, err := client.ListSnapshots(ctx, *folder)
	if err != nil {
		return FormatAPIError(err)
	}
	if len(snapshots) == 0 {
		return nil
	}

	table := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	for _, snapshot := range snapshots {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n",
			snapshot.SnapshotID,
			snapshot.FolderName,
			snapshot.CreatedAt.UTC().Format(snapshotDateLayout),
			fileCountText(snapshot.FileCount),
			snapshot.Label,
		)
	}
	if err := table.Flush(); err != nil {
		return fmt.Errorf("writing the list: %w", err)
	}
	return nil
}

// fileCountText returns "1 file" or "<n> files".
func fileCountText(count int) string {
	if count == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", count)
}
