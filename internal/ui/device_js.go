package ui

import (
	"strings"
	"syscall/js"
)

func touchFirst() bool {
	match := js.Global().Get("matchMedia")
	return match.Type() == js.TypeFunction && match.Invoke("(pointer: coarse)").Get("matches").Bool()
}

func appleShortcuts() bool {
	platform := js.Global().Get("navigator").Get("platform").String()
	return strings.HasPrefix(platform, "Mac") || strings.HasPrefix(platform, "iP")
}
