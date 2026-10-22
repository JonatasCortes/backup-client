package main

import (
	"context"
	"errors"
	"io"

	"backup-client/httpclient"
)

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
			return errors.New("login is not implemented yet")
		},

		"backup": func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
			return errors.New("backup is not implemented yet")
		},

		"list": func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
			return errors.New("list is not implemented yet")
		},

		"restore": func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
			return errors.New("restore is not implemented yet")
		},

		"delete": func(ctx context.Context, args []string, stdout, stderr io.Writer) error {
			return errors.New("delete is not implemented yet")
		},
	}
}
