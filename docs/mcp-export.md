# Export static Mu HTML over MCP

Use `export_mu_html` to inspect a draft before saving or to share an image of a saved block. It does not write notes, read comments, save a file or publish a link. Use one of these argument objects.

Preview a fragment without a note. Use the expected frame height to check for clipping.

```json
{"html":"<article class=\"card\"><h2>Release</h2><p>All checks passed.</p></article>","width":330,"height":96}
```

Export the second top-level Mu HTML block in a synced note.

```json
{"path":"project/report.md","block":2,"width":696}
```

Export Markdown with relative PNG links and the corresponding images.

```json
{"path":"project/report.md","format":"markdown"}
```

- Supply either an HTML fragment without fences or a workspace Markdown path. A connected Mu note link also works. The default format is `png` and the default block is 1. Block numbers follow the editor's parser, which excludes nested examples, unfinished fences and ordinary HTML code samples.
- The width is 320–1200 CSS pixels and defaults to 696. Inline height is 64–800 and defaults to 200. For notes the fence supplies the height, including `narrow` at widths up to 480.
- Each PNG arrives as a JSON text item followed by a standard MCP image item with MIME type `image/png`. Decode the image item's base64 `data` when saving it. JSON reports frame `width` and `height`, layout `contentWidth` (scroll width, at least the frame width) and `contentHeight`, `overflowX` and `overflowY`, and actual PNG `pixelsWide` and `pixelsHigh`. An image can extend past the frame. For example, content 216 px high in a 330 × 96 frame reports vertical overflow even when the 660 × 432 PNG shows everything. Try a height of 220 and preview again.
- Markdown mode starts with the Markdown text, then a metadata and image pair per block. Use each metadata item's `path` for the matching generated attachment, preserving the relative directory beside the Markdown. Existing attachments stay as references. Plain notes return just the text.
- Limits per call are 64 KiB of inline HTML or a 1 MiB note, up to eight PNGs totaling 4 MiB, and 12 seconds in Chromium. One render runs at a time per process. Large, blank or failed renders return an error without partial images. Layout checks cover the outer document. Negative offsets, nested scroll areas, hidden overflow and differences in installed fonts can affect the result. Keep content inside 1400 × 1600 CSS pixels.

## Rendering host

The macOS and Linux stdio helper renders locally. It can preview inline HTML offline with an existing Mu profile. A saved note requires access to the configured server's `read_note` tool. The helper looks for Google Chrome in Applications on Mac or Chromium or Google Chrome under `/usr/bin` on Linux. Set `MU_CHROMIUM` to an absolute browser executable path to override detection.

For authenticated Go HTTP, the operator must explicitly set `MU_CHROMIUM` on the server and restart it. Use a current sandboxed Chromium as an unprivileged account, with suitable fonts and memory limits. If sandbox startup is unavailable, use local stdio. The browser is a separate system dependency. Windows and the Cloudflare Worker do not run this renderer.

Release builds include the renderer code. When building from source, run `python3 scripts/build-web.py` before compiling the Go server or helper. A Go-only build still supports the other tools. To exercise the browser tests, run `MU_CHROMIUM=/absolute/path/to/chromium go test -count=1 ./internal/render ./internal/backend`.

Mu uses a temporary browser profile and private pipes. It passes author input as data to the bundled code. Layout uses the editor allowlist, a scriptless frame and a restrictive content policy. Rendering uses the existing SVG image decoder and canvas. The page runs offline with URL blocking. There are no caller-controlled browser arguments, resource fetches, file inputs or output paths.
