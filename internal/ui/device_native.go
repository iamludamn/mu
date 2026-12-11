//go:build !js

package ui

import (
	"github.com/egoist/mygo/transfer"
	"runtime"
)

func touchFirst() bool { return runtime.GOOS == "ios" }

func appleShortcuts() bool { return runtime.GOOS == "darwin" || runtime.GOOS == "ios" }

// AppKit provides original rich pasteboard attachments through RTFD.
func pasteHTMLImages(transfer.Data) []clipboardPart { return nil }
