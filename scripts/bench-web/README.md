# Browser checks

Use Node 22.12 or later, Python 3, the Go version in `go.mod` and a Chromium executable. Install the browser driver outside the repository. Run from the repository root.

```sh
npm install --prefix /tmp/mu-bench-tools playwright-core@1.66.0
export NODE_PATH=/tmp/mu-bench-tools/node_modules
python3 scripts/build-web.py
go build -o bin/mdnote ./cmd/app
python3 scripts/build-web.py --standalone
node scripts/bench-web/product.cjs ./bin/mdnote /path/to/chromium
node scripts/test-mcp-app.cjs /path/to/chromium
```

The MCP Apps probe runs the built helper with a temporary profile, calls `preview_note` over stdio and mounts its UI in a sandbox using the official AppBridge. It checks the read-only editor, embedded fonts, tables, selected text messages, narrow screens, long notes, HTML source switching and untrusted Markdown. It exercises fullscreen, host-driven collapse, picture-in-picture and inline fallback.

The probe also runs a temporary Go server behind the stdio bridge. It verifies excerpt positioning in a long CRLF note, scroll retention, outline navigation, manual editing and conflict copies. For review it checks composition keys, immediate and queued requests, rejection and retry, stale versions, concurrent typing, optional model context and per-passage confirmation. It reads Mu’s event history to confirm that only the accepted change resolves its linked comments.

The same run exercises `test-mcp-spaces.cjs` with a second stdio process and independent AppBridge sandboxes. It checks that chat editing has a single send action and no separate save action, that a denied write or message preserves the text, and that a limited host offers a manual copy. The next turn reads the sent version, cites it and proposes changes. The probe checks Mu’s review colors, accepts one change, verifies the original editor refreshes and checks that no library note appears. All checks use a synthetic notebook and a local test host with no agent login.

The web handoff probe uses the standalone build, a temporary Cloud sync login and independent fullscreen cards. It opens `mu_web_link` results for a note and a chat document, checks access before login, adds web comments and verifies the exact `ui/message` sent to the test host. A second client proposes a change. The probe checks the effect of rejecting and accepting diffs. This is an AppBridge integration test. A real host can impose its own permissions and message handling.

Set `MU_TRACE` to an existing temporary directory outside the checkout to capture the synthetic results, UI, host bridge and screenshots. The `composer`, `queue` and `linked` captures include the 712 px chat layout and the 354 px phone layout. The `space-*` captures show each interaction in a narrow dark card. Look for `web-*` and `fullscreen-*` to compare web and chat interactions.

The product benchmark starts the local workspace service with a temporary home and synthetic Markdown notes on macOS or Linux. Headless Chromium drives CodeMirror at 125% zoom. It checks the saved text after Latin input, Chinese composition and reload. Timing starts at the input event and ends at the next animation frame. The composition measurement adds the durations for two updates and a commit. Each case discards five warm-up samples and reports the median and 95th percentile of 22 samples. It excludes physical display and candidate-window latency.

Add `--sound=Off`, `--sound=Creamy`, `--sound=Thocky` or `--sound=Tactile` to check keyboard audio on the long note. The browser output stays muted.

## Standalone client

```sh
python3 scripts/build-web.py --standalone
node scripts/bench-web/outline.cjs /path/to/chromium
node scripts/test-web-sync.cjs /path/to/chromium
```

The outline probe checks the active heading, visible rows and collapsed indicators during wheel scrolling, zoom, reversal and jumps. Set `MU_TRACE` to an existing directory to save the per-frame data and a screenshot. The sync suite uses a temporary workspace and local server.
