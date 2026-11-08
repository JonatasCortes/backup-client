package config

type Config struct {
    Server     string `json:"server"`
    Credential string `json:"credential"`
}

var ErrNotLoggedIn error

func DefaultDir() (string, error)
func ParseServer(raw string) (string, error)
func ParseCredential(raw string) (id, key string, err error)

type Store struct { /* the folder */ }
func NewStore(dir string) *Store
func (s *Store) Load() (Config, error)
func (s *Store) Save(c Config) error