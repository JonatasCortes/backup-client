package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type Config struct {
	Server     string `json:"server"`
	Credential string `json:"credential"`
}

var ErrNotLoggedIn = errors.New("not logged in: run backup-client login first")

func DefaultDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("finding the user config directory: %w", err)
	}
	return filepath.Join(base, "backup-client"), nil
}

func ParseServer(raw string) (string, error)
func ParseCredential(raw string) (id, key string, err error)

type Store struct { /* the folder */
}

func NewStore(dir string) *Store
func (s *Store) Load() (Config, error)
func (s *Store) Save(c Config) error
