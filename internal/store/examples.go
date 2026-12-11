//go:build !js

package store

import (
	"embed"
	"errors"
	"io/fs"
	"os"
	"strings"
)

//go:embed examples
var examples embed.FS

func (s *Store) seedOnce(marker string, seedExamples bool) error {
	first, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := first.Close(); err != nil {
		os.Remove(marker)
		return err
	}
	if !seedExamples {
		return nil
	}
	entries, err := fs.ReadDir(s.root.FS(), ".")
	if err == nil && len(entries) == 0 {
		err = s.seed()
	}
	if err != nil {
		os.Remove(marker)
	}
	return err
}

func (s *Store) seed() error {
	var created []string
	err := fs.WalkDir(examples, "examples", func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == "examples" {
			return err
		}
		target := strings.TrimPrefix(name, "examples/")
		if d.IsDir() {
			err = s.Mkdir(target)
		} else {
			data, readErr := examples.ReadFile(name)
			if readErr != nil {
				return readErr
			}
			err = s.Create(target, string(data))
		}
		if err == nil {
			created = append(created, target)
		}
		return err
	})
	if err != nil {
		for i := len(created) - 1; i >= 0; i-- {
			err = errors.Join(err, s.root.Remove(created[i]))
		}
	}
	return err
}
