package main

import (
	"backup-client/commands"
	"backup-client/config"
	"backup-client/httpclient"
	"context"
	"errors"
	"io"
	"os"

	"backup-client/scan"
)

// realScanner is the real fileScanner of commands.Backup: it forwards each
// method to the scan package and to the operating system.
type realScanner struct{}

// List delegates folder traversal to scan.List.
func (realScanner) List(ctx context.Context, root string, warn io.Writer) ([]scan.Entry, error) {
	return scan.List(ctx, root, warn)
}

// HashFile delegates file hashing to scan.HashFile.
func (realScanner) HashFile(ctx context.Context, absPath string) (string, int64, error) {
	return scan.HashFile(ctx, absPath)
}

// Open opens the file at absPath for reading via os.Open. The caller is
// responsible for closing the returned ReadCloser.
func (realScanner) Open(absPath string) (io.ReadCloser, error) {
	return os.Open(absPath)
}

// loadClient reads the configuration and returns a ready-to-use HTTP client.
// It returns an error stub ("not implemented") for now.
func loadClient() (*httpclient.Client, error) {
	return nil, errors.New("not implemented")
}

// defaultHandlers returns the table of real subcommands, keyed by their name:
// login, backup, list, restore and delete.
// Entries must be separated by a blank line to avoid merge conflicts.
func defaultHandlers() map[string]handler {
	return map[string]handler{
		"login": func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
			dir, err := config.DefaultDir()
			if err != nil {
				return err
			}
			return commands.Login(args, stdout, config.NewStore(dir))
		},

		"backup": func(ctx context.Context, args []string, stdout, stderr io.Writer) error {

			client, err := loadClient()

			if err != nil {
				return err
			}
			return commands.Backup(ctx, args, stdout, stderr, client, realScanner{})
		},

		"list": func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
			client, err := loadClient()
			if err != nil {
				return err
			}
			return commands.List(ctx, args, stdout, client)
		},

		"restore": func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
			client, err := loadClient()
			if err != nil {
				return err
			}
			return commands.Restore(ctx, args, stdout, client)
		},

		"delete": func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
			client, err := loadClient()
			if err != nil {
				return err
			}
			return commands.Delete(ctx, args, stdout, client)
		},
	}
}
