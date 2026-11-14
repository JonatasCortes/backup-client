package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Config holds the saved connection data of the client.
type Config struct {
	Server     string `json:"server"`
	Credential string `json:"credential"`
}

// ErrNotLoggedIn is returned when there is no saved configuration.
var ErrNotLoggedIn = errors.New("not logged in: run backup-client login first")

// DefaultDir returns the folder where the client keeps config.json, without creating it.
func DefaultDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("finding the user config directory: %w", err)
	}
	return filepath.Join(base, "backup-client"), nil
}

// ParseServer validates a server address and returns it as scheme://host[:port].
func ParseServer(raw string) (string, error) {
	raw = strings.TrimSpace(raw)

	if strings.ContainsAny(raw, "?#") {
		return "", errors.New("invalid server address: it must not have parameters (?...) or an anchor (#...)")
	}

	// The error of url.Parse is dropped on purpose: it quotes the typed address.
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("invalid server address: use the form http://host:port")
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("invalid server address: the scheme must be http or https")
	}
	if u.Opaque != "" || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return "", errors.New("invalid server address: it needs a host and, optionally, a numeric port, such as http://host:8080")
	}
	if u.User != nil {
		return "", errors.New("invalid server address: it must not have a user or password")
	}
	if u.Path != "" && u.Path != "/" {
		return "", errors.New("invalid server address: it must not have a path")
	}

	return u.Scheme + "://" + u.Host, nil
}

// ParseCredential validates an ID:key credential and returns its two parts.
func ParseCredential(raw string) (id, key string, err error) {
	raw = strings.TrimSpace(raw)

	if strings.Count(raw, ":") != 1 {
		return "", "", errors.New("invalid credential: use the form ID:key, with exactly one colon")
	}
	id, key, _ = strings.Cut(raw, ":")

	hexID, ok := strings.CutPrefix(id, "m_")
	if !ok || !isLowerHex(hexID, 16) {
		return "", "", errors.New("invalid credential: the ID must be m_ followed by 16 lower case hexadecimal digits")
	}
	if !isLowerHex(key, 32) {
		return "", "", errors.New("invalid credential: the key must have 32 lower case hexadecimal digits")
	}

	return id, key, nil
}

func isLowerHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Store reads and writes the config.json file of a folder.
type Store struct {
	dir string
}

// NewStore returns a Store that keeps config.json inside dir.
func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

func (s *Store) path() string {
	return filepath.Join(s.dir, "config.json")
}

// Save writes the configuration atomically, so a failure never corrupts the existing file.
func (s *Store) Save(c Config) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding config: %w", err)
	}
	data = append(data, '\n')

	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("creating config folder: %w", err)
	}

	tmp, err := os.CreateTemp(s.dir, "config-*.tmp")
	if err != nil {
		return fmt.Errorf("creating temporary config file: %w", err)
	}
	tmpName := tmp.Name()

	if err := writeAndClose(tmp, data); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("writing temporary config file: %w", err)
	}
	if err := os.Rename(tmpName, s.path()); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("replacing config file: %w", err)
	}
	return nil
}

func writeAndClose(f *os.File, data []byte) error {
	_, err := f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Load reads and validates the saved configuration, returning ErrNotLoggedIn when there is none.
func (s *Store) Load() (Config, error) {
	data, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, ErrNotLoggedIn
	}
	if err != nil {
		return Config{}, fmt.Errorf("reading config file: %w", err)
	}

	// Some Windows editors add a UTF-8 BOM, which the JSON decoder rejects.
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))

	// The decoder error is not wrapped on purpose: it may quote part of the file, which holds the credential.
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return Config{}, errors.New("config file is not valid JSON: run backup-client login again")
	}

	server, err := ParseServer(c.Server)
	if err != nil {
		return Config{}, fmt.Errorf("invalid server in the config file: %w: run backup-client login again", err)
	}
	id, key, err := ParseCredential(c.Credential)
	if err != nil {
		return Config{}, fmt.Errorf("invalid credential in the config file: %w: run backup-client login again", err)
	}

	return Config{Server: server, Credential: id + ":" + key}, nil
}
