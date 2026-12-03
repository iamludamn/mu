package cloud

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// A cutover uses a different wire format so older clients reject it instead
// of treating the destination as a fresh connection without a merge base.
type connectionSettings struct {
	Server    string `json:"server"`
	Migration *struct {
		Migration
		To string `json:"to"`
	} `json:"migration"`
}

func (s connectionSettings) target() (string, Migration, error) {
	if s.Migration == nil {
		return s.Server, Migration{}, nil
	}
	if s.Server != "" || s.Migration.From == "" || s.Migration.To == "" || s.Migration.Workspace == "" {
		return "", Migration{}, errors.New("use migration.from, to and workspace instead of server for a cutover")
	}
	return s.Migration.To, s.Migration.Migration, nil
}

// Config binds one connection to one local notes directory.
type Config struct {
	Directory string
	Server    string
	migration Migration
	tokenFile string
}

func LoadConfig(configDir string) (*Config, error) {
	path := filepath.Join(configDir, "sync.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var config struct {
		Directory string `json:"directory"`
		connectionSettings
	}
	if json.Unmarshal(data, &config) != nil || !filepath.IsAbs(config.Directory) {
		return nil, fmt.Errorf("%s must specify an absolute directory and a server URL", path)
	}
	server, migration, err := config.target()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(server) == "" {
		return nil, fmt.Errorf("%s must specify a server URL", path)
	}
	return &Config{Directory: config.Directory, Server: server, migration: migration, tokenFile: filepath.Join(configDir, "sync.token")}, nil
}

func (c *Config) Matches(directory string) bool {
	if c == nil {
		return false
	}
	configured, err := os.Stat(c.Directory)
	if err != nil {
		return false
	}
	actual, err := os.Stat(directory)
	return err == nil && os.SameFile(configured, actual)
}

func (c *Config) Client() (*Client, error) {
	return clientFromTokenFile(c.Server, c.tokenFile, "", c.migration)
}

// ClientFromTokenFile prefers the named file over a supplied environment token.
func ClientFromTokenFile(endpoint, file, token string) (*Client, error) {
	return clientFromTokenFile(endpoint, file, token, Migration{})
}

func clientFromTokenFile(endpoint, file, token string, migration Migration) (*Client, error) {
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		token = string(data)
		if strings.HasSuffix(token, "\n") {
			token = strings.TrimSuffix(token[:len(token)-1], "\r")
		}
	}
	return NewMigratingClient(endpoint, token, migration)
}
