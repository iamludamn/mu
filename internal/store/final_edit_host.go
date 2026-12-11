//go:build !js

package store

// SaveFinalEdit applies a browser's last edit through the usual optimistic
// concurrency check, including when the file changes between read and save.
func (files *Store) SaveFinalEdit(edit FinalEdit) error {
	text, err := files.Read(edit.Path)
	if err != nil {
		return err
	}
	updated, err := edit.apply(text)
	if err != nil || updated == text {
		return err
	}
	_, err = files.Save(edit.Path, text, updated)
	return err
}
