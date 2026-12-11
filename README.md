# Mu

Mu is a local-first Markdown notebook for desktop and iPad. The page typesets as you write. Every note is a UTF-8 `.md` file in a folder you choose, ready to open in another editor or keep in Git.

[Download Mu](https://github.com/iamludamn/mu/releases/tag/v0.12.1) · [Packaging guide](docs/release.md)

## Run on desktop

Mu runs the editor in a web client. The desktop and iPad apps present it in the system WebView. The browser runs the Markdown parser, layout, input methods and sound locally using Go WebAssembly and MyGo. A Go companion opens the selected folder, checks file revisions before saving, tracks collaboration and talks to your sync server. It uses the existing Markdown files, workspace settings, databases and system credentials in place.

Build with Go 1.27.3 and Python 3. The desktop window on Linux requires GTK 3, WebKitGTK and a graphical session.

```sh
git clone https://github.com/iamludamn/mu.git
cd mu
python3 scripts/build-web.py
go build -o bin/mdnote ./cmd/app
./bin/mdnote
```

The window opens in A4 portrait proportions and can be resized. The command-line default is `./notes`. Opening the app from Finder on macOS uses `~/notes`. To open an existing collection, pass its folder when you launch Mu.

```sh
./bin/mdnote -dir "$HOME/Documents/Notes"
```

To use the same editor in a regular browser, start the companion and open the private URL printed by the command. The URL belongs to that running workspace. Markdown, attachments and cloud credentials stay under the companion's existing local storage rules. The page and fonts are bundled with Mu and work without an Internet connection.

```sh
./bin/mdnote -web -dir "$HOME/Documents/Notes"
```

An empty workspace opens with two linked field notes, [Rain on Three Roofs](internal/store/examples/Rain%20on%20Three%20Roofs.md) and [Sound Archive](internal/store/examples/Methods/Sound%20Archive.md). Mu adds them on the first visit. If you delete them, the folder stays empty.

Classic Light places white note sheets and library cards on a cool gray canvas.

## Write and browse

- Click the **+** tile or the blank first row to start writing. The first line becomes the display title. On disk, Mu uses `Untitled.md`, `Untitled 2.md`, and so on until you rename the file.
- The library groups notes by their last edit, starting with today and yesterday. Cards show a miniature Markdown preview below the title and edit date. Switch between cards and a compact list, search filenames and text, filter by folder, or sort by filename.
- The back arrow returns to the library. Click the title at the top right to create a note in the same folder or switch to a recently edited note.
- Use the outline button midway down the left edge of the editor or press **⌘⇧O** / **Ctrl+Shift+O** to toggle the outline. Choose a heading to jump there without changing your selection. On narrow windows and touch devices, the editor slides aside and returns when you select a heading or tap the sheet. Mu remembers whether the sidebar is open.
- Headings, emphasis, quotes, links, tables, and line-numbered code blocks take shape on the page as you type. Type `[]` and a space to start a task, then click the checkbox to mark it complete. Enter continues a list or quote. Enter on the first empty bullet or numbered item keeps it and starts the next item. Enter on a later empty item starts a paragraph. Tables use compact sans-serif type, a fine square grid, and columns sized to their contents. Click a cell to edit it directly. In the command palette (⌘K on Mac), choose **Insert table** to start with two columns. Tab and Shift+Tab move between cells, Enter moves down, and Tab in the last cell adds a row. Right-click a cell to insert or delete rows and columns. Escape returns to the note.
- In a list, press **Shift+Enter** to add a detail under the current item. Press **Enter** on that line to start the next item. **Tab** nests the current item under the previous one, and **Shift+Tab** brings it back one level. Child items and their detail lines move together. You can also select several sibling items and move them together.
- To turn a phrase into a link, copy an HTTP or HTTPS address, select the words on one line, and press **⌘V** / **Ctrl+V**. Undo restores the selected words.
- On desktop, the centered writing column grows and shrinks with the window, rewrapping the open note as you resize. On touch devices, the column is at most 560 px wide. Body text is 15.5 px with a 27 px line height, 8 px between adjacent list items, and 16 px between paragraphs. Quotation text is centered on each line within a full-width background. Lists, tables and code inside a quote keep their own alignment. The interface, prose, and tables use the system sans-serif stack. On Apple devices, Core Text matches SF Pro with PingFang SC for Simplified Chinese. Code uses the system monospaced face on Apple devices and installed monospace fonts elsewhere.
- Click the link icon beside the open note’s title to copy its absolute local Markdown file path. Paste the path into a local agent to edit that file.
- Link to another note by relative path or to a heading by its anchor. Place an image on its own line for a centered preview. Images can reference a workspace file or an HTTP(S) URL. Inline image references stay editable as Markdown text.
- Create folders from the folder filter. Right-click a note or open its **…** menu to rename, move, or delete it. Moving a note accepts a workspace-relative path. Deleting a folder that also contains attachments or hidden files asks you to move those items first.

Mu saves 500 ms after the last edit, and immediately when you switch notes, leave the editor, or close the window. If another program changes the file, you can save a separate copy, retry, or discard your draft and reload. Each workspace remembers the last note, library layout, sort order, theme, and zoom.

## Cloud sync and MCP

For managed hosting, deploy the [Cloudflare Worker](docs/cloudflare.md). It serves the same sync protocol and provides an OAuth-protected MCP endpoint. The Linux self-hosted backend is described below.

Mu can sync one local folder with a self-hosted notebook. Each server instance serves one notebook, and anyone with its bearer token can read and change those notes.

For a Linux host, the [self-hosting guide](docs/self-hosting.md) covers the systemd installer, a private Tailscale HTTPS endpoint, a public reverse proxy, and connecting an MCP client.

### Start the backend

```sh
go build -o bin/mu-server ./cmd/mu-server
go build -o bin/mu-sync ./cmd/mu-sync
# Supply the same private MU_SYNC_TOKEN on the server and authorized clients.
./bin/mu-server -db /path/to/private/mu.db -listen 127.0.0.1:8787
```

Create the database's parent directory first. The server creates the database on first launch. Keep the database on persistent storage and stop the server before making a filesystem copy for backup. To connect other devices, place the service behind an HTTPS reverse proxy. Set `MU_PUBLIC_URL` (or `-public-url`) to the external HTTPS notebook URL if the proxy forwards the original Host header. Both sync and MCP use the same listener and bearer token. A service can read its token from `MU_SYNC_TOKEN_FILE`.

### Connect a folder

On desktop, a per-user configuration can open and sync your notes on launch. Create `sync.json` in Mu's user config directory. Choose one absolute local notes folder and the server's base URL:

```json
{
  "directory": "/home/alex/notes",
  "server": "https://notes.example.com"
}
```

Use `${XDG_CONFIG_HOME:-$HOME/.config}/Mu` on Linux, `~/Library/Application Support/Mu` on macOS, or `%APPDATA%\Mu` on Windows. Place the server's one-line bearer token in a separate `sync.token` file in that same config directory. Keep the file readable only by your account (mode `0600` on Linux and macOS).

Launch Mu normally to open the configured folder and start syncing. Run `mu-sync` with no arguments for a one-off sync of the same folder. An explicit `-dir` in the app opens the selected folder and only uses the file-based connection when that folder matches. Edit or remove `sync.json` and restart Mu to change or remove the file-based connection. Removing it restores any earlier GUI connection for that folder.

On iPad, you can set up a connection through Files. Save the following as `mu-sync.json` using your own server URL and token:

```json
{
  "server": "https://notes.example.com",
  "token": "YOUR_BEARER_TOKEN"
}
```

Put it in **Files → On My iPad → Mu**, next to the `notes` folder (use **Mu Dev** for a development build). Open or return to Mu. It saves the connection and stores the token in Keychain, then removes the setup file from its local folder and starts syncing. Transfer the file privately, and remove any copies left at the source. To connect to an unrelated notebook, disconnect in Mu before supplying a new file.

#### Move a configured client to the same notebook at a new URL

Upgrade Mu on each device before switching its configuration. Copy the notebook with its original workspace ID to the new endpoint and verify its manifest. Retire writes at the old endpoint during cutover so a device running an older build cannot create a second writable copy.

For a migration, replace the top-level `server` field with the following object in the desktop `sync.json` or the iPad `mu-sync.json`. Keep the desktop `directory` or the iPad `token` alongside `migration`, and supply the token accepted by the new endpoint. Use the exact old URL from the client's existing configuration and the original `workspace` value from the authenticated `GET /v1/notes` response.

```json
{
  "migration": {
    "from": "https://old.example.com",
    "to": "https://notes.example.com",
    "workspace": "ORIGINAL_WORKSPACE_ID"
  }
}
```

Restart desktop Mu or bring the iPad app to the foreground. An iPad already connected to the specified source accepts the handoff directly. On the first sync Mu authenticates to the new endpoint, checks the workspace ID, and copies the original revisions and common text in one local transaction before reconciling changes. It reports a mismatch or independent destination history before changing notes. Offline edits and deletions follow the usual merge rules. Leave the migration settings in the desktop profile to keep checking the destination identity.

For interactive setup, open **Cloud sync**, enter the HTTPS server URL and bearer token, and choose **Connect**. For same-machine use, the URL can be `http://127.0.0.1:8787`. Mu keeps GUI-entered tokens in the system credential store when available. **Disconnect** stops syncing a saved connection and removes its token.

The first sync combines the local and cloud notes. While Mu is running, it checks again every 30 seconds. Choose **Sync now** to save the current draft and sync immediately. Offline edits stay in the local folder. For a one-off CLI override, set `MU_SYNC_TOKEN_FILE` or `MU_SYNC_TOKEN` and pass the folder and server explicitly:

```sh
./bin/mu-sync -dir "$HOME/Documents/Notes" -server https://notes.example.com
```

- Visible UTF-8 Markdown files up to 16 MiB sync with their relative paths. Attachments, empty folders, hidden files and symlinks stay local.
- On matching v0.12.1 or later clients and servers, a case-only file or directory rename propagates with its exact spelling. Upgrade the server before uploading a case-only rename. Other renames propagate as a creation and a deletion. A deletion on one device also removes the unchanged copy on other devices when they next sync.
- Concurrent edits use line-based three-way merge (diff3). Mu compares both drafts with the last common text and combines independent changes. If the edits overlap, the cloud version keeps its name and Mu syncs the complete local draft as a sibling with `(local conflict …)` in its name. The same fallback protects notes without a common text and versions over 512 KiB or with 2,048 or more newline characters. If a deletion races with an edit, the edited note survives.
- Each workspace keeps a private checkpoint outside the notes folder with SHA-256 revisions and the mergeable text of the last successful sync. The server checks expected revisions before applying writes. Successful changes are checkpointed individually so a later sync can resume after an error.

### Connect an MCP client

Add a **Streamable HTTP** server using the notebook URL with `/mcp` appended. Set its `Authorization` header to `Bearer <your token>` using the client's secret settings. The endpoint exposes four tools:

| Tool | Inputs | Result |
| --- | --- | --- |
| `list_notes` | None | Note paths and revisions |
| `read_note` | `path` | Markdown content and revision |
| `write_note` | `path`, `content`, optional `revision` | Creates a note, or replaces the supplied revision |
| `delete_note` | `path`, `revision` | Deletes that revision |

Read a note before updating or deleting it. A stale revision returns an error, allowing the client to read and reconcile the latest edit. MCP changes reach connected folders on their next sync.

## Keyboard shortcuts

| Action | macOS / iPad keyboard | Windows / Linux |
| --- | --- | --- |
| Open the command palette | `⌘K` | `Ctrl+K` |
| Toggle the outline sidebar | `⌘⇧O` | `Ctrl+Shift+O` |
| Create a note | `⌘N` | `Ctrl+N` |
| Save now | `⌘S` | `Ctrl+S` |
| Return to the library | `⌘\` | `Ctrl+\` |
| Zoom out | `⌘−` | `Ctrl+-` |
| Zoom in | `⌘+` or `⌘=` | `Ctrl++` or `Ctrl+=` |
| Reset zoom to 100% | `⌘0` | `Ctrl+0` |
| Bold / italic | `⌘B` / `⌘I` | `Ctrl+B` / `Ctrl+I` |
| Inline code | `⌘E` | `Ctrl+E` |
| Continue a quote or the current list item on the next line | `Shift+Enter` | `Shift+Enter` |
| Nest / lift list items | `Tab` / `Shift+Tab` | `Tab` / `Shift+Tab` |
| Strikethrough | `⌘⇧S` | `Ctrl+Shift+S` |
| Underline | `⌘U` | `Ctrl+U` |

The palette searches note titles and commands. Use the arrow keys to choose a result, Enter to open it, and Esc to dismiss. Zoom ranges from 75% to 200% and applies to the whole interface. Underline is saved as `<u>…</u>`.

## Run on iPad

On an Apple silicon Mac with Xcode and an iPadOS simulator installed, run these commands from the repository root. Use the name or UDID reported by `mygo devices`.

```sh
go install github.com/egoist/mygo/cmd/mygo@"$(GOWORK=off go list -m -f '{{.Version}}' github.com/egoist/mygo)"
export PATH="$(go env GOPATH)/bin:$PATH"
python3 scripts/build-web.py
mygo devices
mygo dev -platform ios -device "iPad mini (A17 Pro)"
```

`mygo build -platform ios/simulator` builds `dist/ios-simulator/Mu.app`. To run on a physical iPad with iPadOS 17 or later, enable Developer Mode and use `mygo dev -platform ios -device <UDID>`. Your Mac needs an Apple Development signing certificate and a provisioning profile that covers the device and `com.iamludamn.mu.dev`.

Tap the page to bring up the system keyboard. Notes appear in **Files → On My iPad → Mu → notes**. The development build uses **Mu Dev**. Mu saves when it enters the background and checks for file changes when you return.

### iPad gestures

- Swipe right from the left edge of the writing area and release to save and return to the library.

- Pinch with two fingers on the note body to adjust the workspace zoom from 75% to 200%. Mu remembers the zoom for that workspace.
- At the top of the library, pull down and release to rescan the notes folder. Use this after adding or editing Markdown files in Files. It works in both Cards and List.
- Touch and hold a note in either library view to open its Rename and Delete menu. Deletion asks for confirmation.

## Development checks

The browser build prepares the patched MyGo workspace, compiles the WebAssembly client and stages the matching runtime and fonts for embedding. Rebuild the web client after editing its Go sources.

```sh
python3 scripts/build-web.py
go mod tidy
go vet ./...
go test ./...
go build -o bin/mdnote ./cmd/app
```

The [client performance comparison](scripts/bench-web/README.md) includes the native baseline, browser measurements and commands to repeat them.

### Automatically update the development Mac

From the Linux development checkout, run `scripts/mac-sync install` once. The installer adds local Git hooks and enables the `mu-mac-sync` systemd user timer. It uses the configured `origin` for pushes and the SSH host alias `mac` for the Apple silicon build. The Mac needs Git access to this repository, Go, Xcode command line tools, and write access to `/Applications`.

Each task-branch commit queues a normal push to the same branch on `origin`. The latest queued revision is tested, built, signed and installed as `/Applications/Mu.app`. Open windows keep their session until the next launch. Offline updates retry every two minutes while the Linux user service is running. Uncommitted changes, detached HEAD, `main` and `master` are excluded.

Use `journalctl --user -u mu-mac-sync.service -n 40` for recent activity. To queue the current task-branch commit manually, run `scripts/mac-sync enqueue`. Run the installer again after editing the automation scripts.
