package ui

import (
	"bytes"
	"fmt"
	"image"
	"slices"
	"strings"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
)

const clipboardRTFD transfer.Format = "com.apple.flat-rtfd"

var clipboardImageFormats = [...]transfer.Format{transfer.PNG, "image/jpeg", "image/gif", "image/webp"}

type clipboardPart struct {
	text    string
	image   store.PastedImage
	preview *ui.Bitmap
}

func isPaste(ev ui.InputEvent) bool {
	return ev.Kind == ui.InputCommand && ev.Text == "paste" ||
		ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyV && ev.Mods == commandKey()
}

func (a *App) pasteImages(services ui.Services) bool {
	formats := append([]transfer.Format{clipboardRTFD, transfer.HTML}, clipboardImageFormats[:]...)
	available := services.ClipboardFormats()
	formats = slices.DeleteFunc(formats, func(format transfer.Format) bool { return !slices.Contains(available, format) })
	if len(formats) == 0 {
		return false
	}
	parts := clipboardParts(services.ReadClipboardData(append(formats, transfer.Text)...))
	var images []store.PastedImage
	for _, part := range parts {
		if part.image.Data != nil {
			images = append(images, part.image)
		}
	}
	if len(images) == 0 {
		return false
	}
	refs, err := a.files.SavePastedImages(a.current, images)
	if err != nil {
		a.report(fmt.Errorf("Could not save pasted images: %w", err))
		return true
	}
	p := a.page
	p.inputMethod.UnmarkText()
	if p.assets == nil {
		p.assets = make(map[string]ui.ImageSource)
	}
	var markdown strings.Builder
	var nextImage int
	for i, part := range parts {
		isImage := part.image.Data != nil
		if i > 0 && (isImage || parts[i-1].image.Data != nil) {
			markdown.WriteString(strings.Repeat("\n", imageParagraphGap(markdown.String(), part.text)))
		}
		if isImage {
			ref := refs[nextImage]
			p.assets[ref] = part.preview
			fmt.Fprintf(&markdown, "![Image](%s)", ref)
			nextImage++
		} else {
			markdown.WriteString(part.text)
		}
	}

	// Put the first and last image on their own lines even when replacing
	// a selection in the middle of a paragraph.
	var before, after int
	snap := p.state.Buffer.Snapshot()
	for _, sel := range p.state.Selections() {
		if start := sel.Start(); parts[0].image.Data != nil && start > 0 {
			before = max(before, imageParagraphGap(snap.Slice(max(0, start-2), start), ""))
		}
		if end := sel.End(); parts[len(parts)-1].image.Data != nil {
			after = max(after, 1)
			if end < snap.Len() {
				after = max(after, imageParagraphGap("", snap.Slice(end, min(end+2, snap.Len()))))
			}
		}
	}
	p.state.Insert(strings.Repeat("\n", before) + markdown.String() + strings.Repeat("\n", after))
	return true
}

func imageParagraphGap(left, right string) int {
	trailing := len(left) - len(strings.TrimRight(left, "\n"))
	leading := len(right) - len(strings.TrimLeft(right, "\n"))
	return max(0, 2-trailing-leading)
}

func clipboardParts(data transfer.Data) []clipboardPart {
	if parts := pasteHTMLImages(data); len(parts) != 0 {
		return parts
	}
	var parts []clipboardPart
	for _, item := range data.Items() {
		var next []clipboardPart
		if rtfd, err := item.Read(clipboardRTFD); err == nil {
			next = decodeRTFD(rtfd)
		}
		if len(next) == 0 {
			if text, err := item.Read(transfer.Text); err == nil && len(text) > 0 {
				next = append(next, clipboardPart{text: strings.ReplaceAll(string(text), "\r\n", "\n")})
			}
			for _, format := range clipboardImageFormats {
				if b, err := item.Read(format); err == nil {
					if img := clipboardImage(b); img.image.Data != nil {
						next = append(next, img)
						break
					}
				}
			}
		}
		if len(parts) != 0 && len(next) != 0 && parts[len(parts)-1].image.Data == nil && next[0].image.Data == nil {
			parts = append(parts, clipboardPart{text: "\n\n"})
		}
		parts = append(parts, next...)
	}
	return parts
}

func clipboardImage(data []byte) clipboardPart {
	// MyGo's bitmap renderer registers the PNG, JPEG, GIF and WebP decoders.
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return clipboardPart{}
	}
	switch format {
	case "png", "jpeg", "gif", "webp":
		preview, err := ui.DecodeBitmapScaled(data, imageDecodeMaxSide)
		if err == nil {
			return clipboardPart{image: store.PastedImage{Data: data, Format: format}, preview: preview}
		}
	}
	return clipboardPart{}
}
