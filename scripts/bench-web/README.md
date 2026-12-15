# Browser checks

Use Node 22.12 or later, Python 3, the Go version in `go.mod` and a Chromium executable. Install the browser driver outside the repository. Run from the repository root.

```sh
npm install --prefix /tmp/mu-bench-tools playwright-core@1.66.0
export NODE_PATH=/tmp/mu-bench-tools/node_modules
python3 scripts/build-web.py
go build -o bin/mdnote ./cmd/app
node scripts/bench-web/product.cjs ./bin/mdnote /path/to/chromium
node scripts/test-mcp-app.cjs /path/to/chromium
```

The MCP Apps probe runs the built helper with a temporary offline profile, calls `preview_note` over stdio and mounts its UI in a sandbox using the official AppBridge. It checks Mu’s read-only editor, embedded fonts, tables, selected text messages, narrow screens, long notes, HTML source switching and untrusted Markdown. It exercises fullscreen, host-driven collapse, picture-in-picture and inline fallback. A temporary Go server behind the stdio bridge checks excerpt positioning in a long CRLF note, scroll retention, outline navigation, manual edits, unified near-selection comment/immediate-rewrite shortcuts, top-right queued batch handoff with stale-version/cancellation/double-click guards, per-passage comment settlement safety, non-consuming history, optional model context, conflict copies, capability fallbacks and a two-change proposal with cancellation, double-click protection and revision-guarded confirmation. Set `MU_TRACE` to an existing temporary directory outside the checkout to capture the synthetic results, UI, host bridge and screenshots.

The product benchmark starts the local workspace service with a temporary home and synthetic Markdown notes on macOS or Linux. Headless Chromium drives CodeMirror at 125% zoom. It checks the saved text after Latin input, Chinese composition and reload. Timing starts at the input event and ends at the next animation frame. The composition measurement adds the durations for two updates and a commit. Each case discards five warm-up samples and reports the median and 95th percentile of 22 samples. It excludes physical display and candidate-window latency.

Add `--sound=Off`, `--sound=Creamy`, `--sound=Thocky` or `--sound=Tactile` to check keyboard audio on the long note. The browser output stays muted.

## Standalone client

```sh
python3 scripts/build-web.py --standalone
node scripts/bench-web/outline.cjs /path/to/chromium
node scripts/test-web-sync.cjs /path/to/chromium
```

The outline probe checks the active heading, visible rows and collapsed indicators during wheel scrolling, zoom, reversal and jumps. Set `MU_TRACE` to an existing directory to save the per-frame data and a screenshot. The sync suite uses a temporary workspace and local server.
