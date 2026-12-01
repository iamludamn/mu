package cloud

import (
	"encoding/json"
	"errors"
	"io"
	"os"
)

// ReadSetup reads a one-time connection file supplied by the device owner.
func ReadSetup(path string) (*Client, string, error) {
	const maxSize = 8192
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSize {
		return nil, "", errors.New("mu-sync.json must be a regular file of at most 8 KiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return nil, "", err
	}
	var setup struct {
		Server string `json:"server"`
		Token  string `json:"token"`
	}
	if len(data) > maxSize || json.Unmarshal(data, &setup) != nil {
		return nil, "", errors.New("mu-sync.json must contain a server and token")
	}
	client, err := NewClient(setup.Server, setup.Token)
	if err != nil {
		return nil, "", err
	}
	return client, setup.Token, nil
}
