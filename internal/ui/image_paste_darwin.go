//go:build darwin && !ios

package ui

import (
	"bytes"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var loadClipboardAppKit = sync.OnceValue(func() bool {
	_, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	return err == nil
})

// AppKit decodes RTFD into a string with an attributed object replacement
// character at each attachment. Preserve their positions using UTF-16 offsets.
func decodeRTFD(data []byte) []clipboardPart {
	if len(data) == 0 || !loadClipboardAppKit() {
		return nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := clipboardSend[objc.ID](objc.ID(objc.GetClass("NSAutoreleasePool")), "new")
	defer clipboardSend[objc.ID](pool, "drain")
	blob := clipboardSend[objc.ID](objc.ID(objc.GetClass("NSData")), "dataWithBytes:length:", &data[0], len(data))
	runtime.KeepAlive(data)
	rich := clipboardSend[objc.ID](objc.ID(objc.GetClass("NSAttributedString")), "alloc")
	rich = clipboardSend[objc.ID](rich, "initWithRTFD:documentAttributes:", blob, uintptr(0))
	if rich == 0 {
		return nil
	}
	defer clipboardSend[objc.ID](rich, "release")

	str := clipboardSend[objc.ID](rich, "string")
	p := clipboardSend[*byte](str, "UTF8String")
	if p == nil {
		return nil
	}
	n := clipboardSend[int](str, "lengthOfBytesUsingEncoding:", uintptr(4)) // NSUTF8StringEncoding
	plain := string(unsafe.Slice(p, n))
	key := clipboardSend[objc.ID](objc.ID(objc.GetClass("NSString")), "stringWithUTF8String:", "NSAttachment")
	attributeAt := objc.RegisterName("attribute:atIndex:effectiveRange:")
	var parts []clipboardPart
	var offset, start int
	for i, r := range plain {
		if r == '\uFFFC' {
			attachment := objc.Send[objc.ID](rich, attributeAt, key, offset, uintptr(0))
			if attachment != 0 {
				if i > start {
					parts = append(parts, clipboardPart{text: strings.ReplaceAll(plain[start:i], "\r\n", "\n")})
				}
				if img := clipboardImage(rtfdAttachmentBytes(attachment)); img.image.Data != nil {
					parts = append(parts, img)
				}
				start = i + len("\uFFFC")
			}
		}
		offset += utf16.RuneLen(r)
	}
	if start < len(plain) {
		parts = append(parts, clipboardPart{text: strings.ReplaceAll(plain[start:], "\r\n", "\n")})
	}
	for _, part := range parts {
		if part.image.Data != nil {
			return parts
		}
	}
	return nil
}

func rtfdAttachmentBytes(attachment objc.ID) []byte {
	wrapper := clipboardSend[objc.ID](attachment, "fileWrapper")
	data := clipboardSend[objc.ID](attachment, "contents")
	if clipboardSend[bool](wrapper, "isRegularFile") {
		data = clipboardSend[objc.ID](wrapper, "regularFileContents")
	}
	size := clipboardSend[int](data, "length")
	if size == 0 {
		return nil
	}
	return bytes.Clone(unsafe.Slice(clipboardSend[*byte](data, "bytes"), size))
}

func clipboardSend[T any](id objc.ID, selector string, args ...any) T {
	return objc.Send[T](id, objc.RegisterName(selector), args...)
}
