package store

import (
	"crypto/sha256"
	"encoding/hex"
	"unicode/utf8"
)

// FinalEdit is the one outstanding edit sent when a browser page goes away.
// A small insertion into a large note fits in the browser's keepalive quota.
// Offsets are UTF-8 byte offsets at rune boundaries in the original note.
type FinalEdit struct {
	Path, BaseHash, ResultHash, Insert string
	Start, End                         int
}

func textHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (edit FinalEdit) apply(current string) (string, error) {
	hash := textHash(current)
	if hash == edit.ResultHash {
		return current, nil
	}
	if hash != edit.BaseHash {
		return "", ErrConflict
	}
	if edit.Start < 0 || edit.End < edit.Start || edit.End > len(current) {
		return "", ErrNote
	}
	result := current[:edit.Start] + edit.Insert + current[edit.End:]
	if !utf8.ValidString(result) || textHash(result) != edit.ResultHash {
		return "", ErrNote
	}
	return result, nil
}
