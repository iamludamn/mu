package store

import (
	"crypto/rand"
	"errors"
	"os"
	"path"
	"strings"
)

type PastedImage struct {
	Data   []byte
	Format string
}

// SavePastedImages saves a paste beside the note and returns paths relative
// to the note. If a write fails, remove the files created for this paste.
func (s *Store) SavePastedImages(note string, images []PastedImage) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := s.entryInfo(note)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, ErrNote
	}

	dir := path.Dir(note)
	assets := path.Join(dir, "assets")
	if err := s.check(assets); err != nil {
		return nil, err
	}
	if err := s.root.MkdirAll(assets, 0o755); err != nil {
		return nil, err
	}
	refs := make([]string, 0, len(images))
	for _, img := range images {
		ref, err := s.writePastedImage(dir, img)
		if err != nil {
			for _, created := range refs {
				err = errors.Join(err, s.root.Remove(path.Join(dir, created)))
			}
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

func (s *Store) writePastedImage(dir string, img PastedImage) (string, error) {
	ext := img.Format
	switch ext {
	case "png", "gif", "webp":
	case "jpeg":
		ext = "jpg"
	default:
		return "", errors.New("Unsupported image format")
	}
	if len(img.Data) == 0 || len(img.Data) > maxImageBytes {
		return "", errors.New("Image must be between 1 byte and 32 MiB")
	}
	ref := "assets/image-" + strings.ToLower(rand.Text()) + "." + ext
	name := path.Join(dir, ref)
	f, err := s.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	_, err = f.Write(img.Data)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return "", errors.Join(err, s.root.Remove(name))
	}
	return ref, nil
}
