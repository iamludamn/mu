package ui

import (
	"bytes"
	"encoding/base64"
	"strings"
	"syscall/js"

	"github.com/egoist/mygo/transfer"
)

// WebKit describes the positions of mixed text and attachments in HTML.
// Its IMG may contain a data URL or refer to a separate clipboard file.
// Parsing in a detached template keeps embedded resources and scripts inert.
func pasteHTMLImages(data transfer.Data) []clipboardPart {
	html, err := data.Read(transfer.HTML)
	if err != nil || !strings.Contains(strings.ToLower(string(html)), "<img") {
		return nil
	}
	var files [][]byte
	for _, item := range data.Items() {
		for _, format := range clipboardImageFormats {
			if image, err := item.Read(format); err == nil {
				files = append(files, image)
				break
			}
		}
	}
	template := js.Global().Get("document").Call("createElement", "template")
	template.Set("innerHTML", string(html))
	var text strings.Builder
	var parts []clipboardPart
	var count int
	used := make([]bool, len(files))
	flush := func() {
		if text.Len() > 0 {
			parts = append(parts, clipboardPart{text: text.String()})
			text.Reset()
		}
	}
	var walk func(js.Value)
	walk = func(node js.Value) {
		tag := node.Get("nodeName").String()
		switch tag {
		case "#text":
			text.WriteString(node.Get("nodeValue").String())
			return
		case "SCRIPT", "STYLE", "HEAD", "NOSCRIPT":
			return
		case "BR":
			text.WriteByte('\n')
			return
		case "IMG":
			var picture []byte
			src := node.Call("getAttribute", "src")
			if src.Type() == js.TypeString {
				header, payload, ok := strings.Cut(src.String(), ",")
				if ok && strings.HasPrefix(strings.ToLower(header), "data:image/") && strings.HasSuffix(strings.ToLower(header), ";base64") && len(payload) <= base64.StdEncoding.EncodedLen(32<<20) {
					picture, _ = base64.StdEncoding.DecodeString(payload)
				}
			}
			for i, file := range files {
				if !used[i] && (len(picture) == 0 || bytes.Equal(picture, file)) {
					picture, used[i] = file, true
					break
				}
			}
			part := clipboardImage(picture)
			if part.image.Data != nil {
				flush()
				parts = append(parts, part)
				count++
			} else if alt := node.Call("getAttribute", "alt"); alt.Type() == js.TypeString {
				text.WriteString(alt.String())
			}
			return
		}
		block := tag == "P" || tag == "DIV" || tag == "LI"
		lineBreak := func() {
			if text.Len() > 0 && !strings.HasSuffix(text.String(), "\n") {
				text.WriteByte('\n')
			}
		}
		if block {
			lineBreak()
		}
		for child := node.Get("firstChild"); child.Truthy(); child = child.Get("nextSibling") {
			walk(child)
		}
		if block && node.Get("nextSibling").Truthy() {
			lineBreak()
		}
	}
	walk(template.Get("content"))
	if count == 0 {
		return nil
	}
	flush()
	for i, file := range files {
		if !used[i] {
			if part := clipboardImage(file); part.image.Data != nil {
				parts = append(parts, part)
			}
		}
	}
	return parts
}
