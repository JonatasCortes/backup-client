package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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

func ParseServer(raw string) (string, error) {
	raw = strings.TrimSpace(raw)

	if strings.ContainsAny(raw, "?#") {
		return "", errors.New("invalid server address: it must not have parameters (?...) or an anchor (#...)")
	}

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


type Store struct { /* the folder */
}

func NewStore(dir string) *Store
func (s *Store) Load() (Config, error)
func (s *Store) Save(c Config) error
