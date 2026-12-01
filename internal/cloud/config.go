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

// Config binds one connection to one local notes directory.
type Config struct {
	Directory string `json:"directory"`
	Server    string `json:"server"`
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
	var config Config
	if json.Unmarshal(data, &config) != nil || !filepath.IsAbs(config.Directory) || strings.TrimSpace(config.Server) == "" {
		return nil, fmt.Errorf("%s must specify an absolute directory and a server URL", path)
	}
	config.tokenFile = filepath.Join(configDir, "sync.token")
	return &config, nil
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
	return ClientFromTokenFile(c.Server, c.tokenFile, "")
}

// ClientFromTokenFile prefers the named file over a supplied environment token.
func ClientFromTokenFile(endpoint, file, token string) (*Client, error) {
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
	return NewClient(endpoint, token)
}
