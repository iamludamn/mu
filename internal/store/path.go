package store

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
)

var (
	ErrFolderDepth = errors.New("Folders can only be created at the library root. Put notes in the root or a top-level folder.")
	ErrPath        = errors.New("Choose a visible path inside the notes folder without symbolic links")
	ErrNote        = errors.New("Choose a UTF-8 Markdown (.md) file")
	ErrConflict    = errors.New("Another app changed this note on disk")
)

const untitled = "Untitled"

const NewNoteBody = "# "

func isNote(name string) bool { return strings.EqualFold(path.Ext(name), ".md") }

func validPath(name string) error {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(name)) {
		return fmt.Errorf("%w: %q", ErrPath, name)
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") {
			return fmt.Errorf("%w: %s", ErrPath, part)
		}
	}
	return nil
}

// ValidateNewNotePath applies only to user-created paths. Sync and existing
// notes may still use older, deeper paths.
func ValidateNewNotePath(name string) error {
	if err := ValidateNotePath(name); err != nil {
		return err
	}
	if strings.Count(name, "/") > 1 {
		return ErrFolderDepth
	}
	return nil
}

func ValidateNotePath(name string) error {
	if err := validPath(name); err != nil {
		return err
	}
	if !isNote(name) {
		return ErrNote
	}
	return nil
}

// os.Root also enforces confinement if a path changes between validation and use.
