package commands

import (
	"fmt"
	"io"

	"backup-client/config"
)

type configSaver interface {
	Save(config.Config) error
}

// Login runs "backup-client login": it checks --server and --credential and saves them.
func Login(args []string, stdout io.Writer, store configSaver) error {
	fs := newFlagSet("login")
	server := fs.String("server", "", "address of the server, such as http://host:8080")
	credential := fs.String("credential", "", "credential of the member, in the form ID:key")

	if err := parseFlags(fs, args, "backup-client login --server <url> --credential <id:key>", stdout); err != nil {
		return err
	}
	if err := requireOptions(fs, "server", "credential"); err != nil {
		return err
	}

	address, err := config.ParseServer(*server)
	if err != nil {
		return fmt.Errorf("invalid --server: %w", err)
	}
	id, key, err := config.ParseCredential(*credential)
	if err != nil {
		return fmt.Errorf("invalid --credential: %w", err)
	}

	cleanConfig := config.Config{Server: address, Credential: id + ":" + key}
	if err := store.Save(cleanConfig); err != nil {
		return fmt.Errorf("saving login: %w", err)
	}

	fmt.Fprintf(stdout, "login saved for %s\n", address)
	return nil
}
