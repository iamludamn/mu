//go:build !windows && !js

package store

func (s *Store) renameCase(oldName, newName string) error {
	return s.root.Rename(oldName, newName)
}

func (s *Store) recoverCaseRename() error { return nil }
