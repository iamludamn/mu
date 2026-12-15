# Mu

Mu is a local-first Markdown notebook for macOS and the web. The Mac app keeps UTF-8 `.md` files in a folder you choose. The web app keeps a local copy in your browser. Both can sync with the same Mu cloud notebook.

[Previous published release](https://github.com/iamludamn/mu/releases/tag/v0.12.1) · [Mac packaging guide](docs/release.md)

## Run the standalone web app

Install Node.js 22.12 or later and Python 3.8 or later. From the repository root, build the static site and start a local server.

```sh
python3 scripts/build-web.py --standalone
python3 -m http.server 8080 --bind 127.0.0.1 --directory dist/web
```

Open `http://localhost:8080/` on the same machine. To host the app, publish `dist/web/` to an HTTPS static site or [serve it from your existing Mu sync server](docs/self-hosting.md#serve-the-browser-app-at-the-notebook-url). The build includes the editor, styles, and fonts.

In the library, open **Settings → Cloud sync**. Enter the same server URL and bearer token that you use on the Mac, then choose **Connect**. Mu combines the browser and cloud notes on the first sync. Changes travel in both directions after edits, on reconnect and at periodic checks while the app is open. **Sync now** runs a check immediately. The Mac app writes incoming changes to its configured Markdown folder. When the same note has changed on both sides, the browser keeps a conflict copy.

Host the site over HTTPS or use localhost. For a separate website origin, use a Mu sync server or Cloudflare Worker with browser CORS support from this revision. A reverse proxy serving the site and the sync API at the same origin also works. The browser stores its connection and cache in IndexedDB for this site, directory and browser profile. Use **Disconnect** to remove the saved credential. Once the site has cached its assets, you can reopen it offline and sync later.

Refresh the standalone site to load an update. Mu checks the entry page and verifies changed files before switching builds. Offline or incomplete updates keep the last complete version. Other open tabs stay on their current version until refreshed. When upgrading from the original cache-first worker, the first refresh may install the new worker in the background. Refresh once more after installation. Keep site data intact to preserve unsynced edits.

Library **Settings → Import Markdown** accepts one or more UTF-8 files. To download a note, choose **Export Markdown** from its menu. Pasted images are embedded in the Markdown; external attachment files, empty folders and browser-local comments do not travel through Markdown sync. Clearing site data removes the browser copy and any edits that have not yet synced.

## Run on desktop

The macOS app uses Electron, a DOM interface and CodeMirror 6 with Lezer's Markdown grammar. Chromium handles text input and composition. The local Go service opens your Markdown folder, saves attachments, checks for conflicting edits and syncs with your notebook. The same web client also runs against the service in a browser. macOS is the currently maintained desktop platform.

To run the desktop app from source, install Node.js 22.12 or later, Go 1.27.3 and Python 3. From the repository root:

```sh
npm --prefix desktop ci
npm --prefix desktop start
```

The app opens the configured sync folder, or `~/notes` if no folder is configured. To choose a folder explicitly:

```sh
npm --prefix desktop start -- --dir "$HOME/Documents/Notes"
```

### Open a desktop notes folder in a browser

Click **Open in browser** in the upper-right toolbar or press **⌘⇧B** on Mac (**Ctrl+Shift+B** on other desktop platforms). Mu saves the active note and opens it in your default browser. In the library, choose **Settings → Open in browser** or use the same shortcut to open the current folder. Both views edit the same files, even offline. On Mac you can close the window and keep editing in the browser. Quitting Mu with **⌘Q** stops the service. The private address grants access to this workspace and changes on restart. Do not share it.

For command-line use, start the same workspace service and open the private local URL it prints. The URL is valid while that process is running. The editor, fonts and notes are available offline. Close any other Mu process that owns the same folder before starting a second service.

```sh
python3 scripts/build-web.py
go build -o bin/mdnote ./cmd/app
./bin/mdnote -web -dir "$HOME/Documents/Notes"
```

An empty workspace opens with two linked field notes, [Rain on Three Roofs](internal/store/examples/Rain%20on%20Three%20Roofs.md) and [Sound Archive](internal/store/examples/Methods/Sound%20Archive.md). Mu adds them on the first visit. If you delete them, the folder stays empty.

## Write and browse

- Click the first **+** card to start writing in the current folder. Mu reserves an untitled file, then names it from your first heading when you finish the title.
- The library groups notes by their last edit. Cards preview the beginning of each note, including checklists, tables and code blocks.
- Search filenames and text in the search field. Click **New folder** at the library root to create a folder. Open a folder card or use **Settings → Filter by folder**. Click **Library** to return to the root. Choose **Settings → Sort notes** to order by filename or last edit.
- Mu uses a light interface and follows the system’s reduced motion preference.
- The back arrow returns to the library. Click the title in the editor toolbar to create a note in the same folder or switch to another note.
- Use the outline button midway down the left edge of the editor or press **⌘⇧O** / **Ctrl+Shift+O** to toggle the outline. Choose a heading to jump there without changing your selection. On narrow windows and touch devices, the editor slides aside and returns when you select a heading or tap the sheet. Mu remembers whether the sidebar is open.
- Headings, emphasis, quotes, links, tables, and line-numbered code blocks take shape on the page as you type. Type `[]` and a space to start a task, then click the checkbox to mark it complete. Enter continues a list or quote. Enter on the first empty bullet or numbered item keeps it and starts the next item. Enter on a later empty item starts a paragraph. Tables use compact sans-serif type, a fine square grid, and columns sized to their contents. Click a cell to edit it directly. In the command palette (⌘K on Mac), choose **Insert table** to start with two columns. Tab and Shift+Tab move between cells, Enter moves down, and Tab in the last cell adds a row. Right-click a cell to insert or delete rows and columns. Escape returns to the note.
- In a list, press **Shift+Enter** to add a detail under the current item. Press **Enter** on that line to start the next item. **Tab** nests the current item under the previous one, and **Shift+Tab** brings it back one level. Child items and their detail lines move together. You can also select several sibling items and move them together.
- To turn a phrase into a link, copy an HTTP or HTTPS address, select the words on one line, and press **⌘V** / **Ctrl+V**. Undo restores the selected words.
- The centered writing column reflows as you resize the window. Quotes center the prose while keeping lists, tables and code aligned. Mu bundles Inter and Source Han Sans for writing and uses the system font for controls.
- Click the **Share** icon (an upward arrow from a square) to copy a synced note link. The command palette also offers **Copy file path** on desktop and **Copy note link** in the standalone web app.
- Link to another note by relative path or to a heading by its anchor. Place an image on its own line for a centered preview. Images can reference a workspace file or an HTTP(S) URL. Inline image references stay editable as Markdown text.
- Right-click a note or open its **…** menu to rename, move, or delete it. Moving a note accepts a workspace-relative path. Deleting a folder that also contains attachments or hidden files asks you to move those items first.

Mu saves 500 ms after the last edit, and immediately when you switch notes, leave the editor, or close the window. If another program changes the file, you can save a separate copy, retry, or discard your draft and reload. Each workspace remembers the last note, sort order, and zoom.

### Render HTML components in notes

Paste this block into a Mu note. Move the caret outside the fence to preview it. Choose the **Edit HTML** code icon in the right margin to edit the source. Choose **Preview** or press **Esc** to return. Ordinary `html` and `css` fences stay code examples.

```mu-html height=78 narrow=324
<figure class="uml stack" aria-label="Mail delivery dependencies">
  <article class="component"><header>Client</header><small>Compose</small></article>
  <div class="edge dependency"><span>Submit</span></div>
  <article class="component"><header>Service</header><small>Queue</small></article>
  <div class="edge dependency"><span>Send</span></div>
  <article class="component"><header>Gateway</header><small>SMTP</small></article>
</figure>
```

Open the [mail delivery design](skills/mu-html/references/mail-delivery.md) in Mu for class, sequence and component diagrams, all six relationship styles and a local color override. These are static HTML and CSS building blocks. Mu draws the lines between adjacent grid items. Authors control placement, message order and branching with ordinary markup and CSS. See the [skill](skills/mu-html/SKILL.md) for the classes and variables.

For reports and agent output, the [pattern guide](skills/mu-html/references/blocks.md) covers metrics, comparison bars, key/value rows, procedures, timelines, tool traces, transcripts, changes, lists, sources and trees. These are static snapshots in the note. Keep navigation and links in Markdown. A tool trace describes actions already taken. It cannot trigger a command or stream live events.

The default theme uses Mu’s prose and table sizes, thin rules and unfilled containers. Use `.card`, `.muted`, `.badge` and `.badge.success` for summaries. Tables and progress bars have built-in styles. Ordinary CSS rules outside a cascade layer override the presets without `!important`.

Each closed, top-level `mu-html` fence gets its own sandboxed frame. CSS in `<style>` or `style` attributes applies only to that frame. Use static headings, text, sections, lists, tables, progress bars and meters. Mu strips unsupported elements with their contents, including links, scripts, images, forms, SVG and embedded pages, and blocks external resources. Use plain Markdown outside the block for navigation and attachments. Previews scroll internally and default to 200 px. Set `height` to 64–800 px. Optionally append `narrow=324` to reserve a different height at frame widths up to 480 px, for example when `.uml.stack` turns a horizontal row into a column. Both heights are explicit and independent of content. Regular UML rows reserve at least 300 px on narrow screens and sequences reserve 100 px per participant. In smaller spaces, scroll horizontally within the diagram. Blocks larger than 65,536 UTF-16 units including fences stay in source form. Library cards and other Markdown readers do not run the preview.

[Connect Mu MCP](#connect-an-mcp-client) and ask “Use the Mu HTML guide to add a sequence diagram for mail delivery to Design.md. Keep all existing text.” The agent can load the [mu-html skill](skills/mu-html/SKILL.md) on demand through [MCP discovery or the guide tool](docs/mcp-skills.md). Grant write access to save changes. The resulting Markdown syncs like any other edit.

### Take a note to another Markdown editor

Open the note title menu or the command palette and choose **Markdown with images…**. Mu works locally on a snapshot of the current text. It converts each previewable `mu-html` block into a PNG, including blocks outside the visible area. Ordinary Markdown, HTML code examples and the original note stay intact.

- **Download ZIP** creates `note.md` and an `images/` folder. Unzip them together and keep the relative paths when moving or publishing the note. Only the generated PNGs are included. Copy any pre-existing attachments separately.
- **Copy Markdown** puts plain text with inline `data:image/png;base64,…` images on the clipboard. No upload or Mu connection is required. Some destinations remove data URLs or limit paste size. Use the ZIP in that case. The standalone browser's existing **Export Markdown** still downloads the editable source.

Use the desktop app or a Chromium browser for PNG export. The image uses a white background and the 696 px desktop column at double resolution, even on narrow screens. The renderer checks for visible overflow within 1400 × 1600 CSS pixels. Avoid negative positions, scrolling subcontainers and viewport-dependent artwork that extends beyond the frame. Blank blocks, unsupported browser rendering and content reaching the capture boundary can stop the export. Split large documents above 100 blocks or 32 MiB of generated PNGs. Clipboard output is limited to 16,777,216 UTF-16 units.

## Cloud sync and MCP

For managed hosting, deploy the [Cloudflare Worker](docs/cloudflare.md). It serves the same sync protocol and provides an OAuth-protected MCP endpoint. The Linux self-hosted backend is described below.

Mu can sync one local folder with a self-hosted notebook. Each server instance serves one notebook, and anyone with its bearer token can read and change those notes.

For a Linux host, the [self-hosting guide](docs/self-hosting.md) covers the systemd installer, a private Tailscale HTTPS endpoint, a public reverse proxy, and connecting an MCP client.

### Start the backend

```sh
python3 scripts/build-web.py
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

For interactive setup, open **Settings → Cloud sync**, enter the HTTPS server URL and bearer token, and choose **Connect**. For same-machine use, the URL can be `http://127.0.0.1:8787`. Mu keeps GUI-entered tokens in the system credential store when available. **Disconnect** stops syncing a saved connection and removes its token.

The first sync combines the local and cloud notes. While Mu is running, it checks again every 30 seconds. The desktop editor also schedules a sync 1.5 seconds after saving. On macOS, closing a connected notebook window keeps Mu running in the background. Reopen it from the Dock or press ⌘Q to stop the app and local sync. Choose **Sync now** to save the current draft and sync immediately. Offline edits stay in the local folder. For a one-off CLI override, set `MU_SYNC_TOKEN_FILE` or `MU_SYNC_TOKEN` and pass the folder and server explicitly:

```sh
./bin/mu-sync -dir "$HOME/Documents/Notes" -server https://notes.example.com
```

- Visible UTF-8 Markdown files up to 16 MiB sync with their relative paths. Attachments, empty folders, hidden files and symlinks stay local.
- On matching v0.12.1 or later clients and servers, a case-only file or directory rename propagates with its exact spelling. Upgrade the server before uploading a case-only rename. Other renames propagate as a creation and a deletion. A deletion on one device also removes the unchanged copy on other devices when they next sync.
- Concurrent edits use line-based three-way merge (diff3). Mu compares both drafts with the last common text and combines independent changes. If the edits overlap, the cloud version keeps its name and Mu syncs the complete local draft as a sibling with `(local conflict …)` in its name. The same fallback protects notes without a common text and versions over 512 KiB or with 2,048 or more newline characters. If a deletion races with an edit, the edited note survives.
- Local saves work without a network connection. Before uploading an edit or deletion, Mu records the pending revision locally. If the app closes or the reply is lost, the next sync checks the server revision against those writes. An exact match confirms the upload and leaves newer local edits in place. Unrecognized revisions still follow the conflict rules above.
- Each workspace keeps a private checkpoint outside the notes folder with SHA-256 revisions and the mergeable text of the last successful sync. The server checks expected revisions before applying writes. Successful changes are checkpointed individually so a later sync can resume after an error.

### Connect an MCP client

For the self-hosted Go server, the desktop helper also provides a **stdio** entry point. On macOS, configure the agent's MCP server named `mu` with command `/Applications/Mu.app/Contents/Resources/bin/mu-workspace` and the single argument `-mcp`. It uses Mu's `sync.json` and `sync.token`. The helper advertises tools locally, then connects to the configured remote MCP server on demand. It does not open the editor or lock the notes folder. The remote server must be reachable to read and write.

**Share** saves the note, syncs it, verifies the remote revision and copies a single link such as `https://notes.example.com/app/#note=projects/design.md`. Paste the link into an agent connected to the same notebook. Mu MCP accepts the link in `path` for both reading and editing. Writes still require the current revision from `read_note`.

The link points to the current note at that path. It includes the notebook address and relative filename, carries no credentials and grants no access. To open it in a browser, [serve the web app at the notebook URL](docs/self-hosting.md#serve-the-browser-app-at-the-notebook-url) and connect the browser to the same notebook.

Add a **Streamable HTTP** server using the notebook URL with `/mcp` appended. Set its `Authorization` header to `Bearer <your token>` using the client's secret settings. The note tools include the following.

| Tool | Inputs | Result |
| --- | --- | --- |
| `read_mu_html_guide` | Optional `file` | Reads the bundled Mu HTML guide or one reference without accessing notes |
| [`export_mu_html`](docs/mcp-export.md) | `path` or inline `html`, optional `block`, `width`, `height`, `format` | PNG and layout measurements or Markdown with PNGs. Requires Chromium on the Mac or Linux helper or configured Go server |
| `mu_view` | `markdown`, `path` or `space_id`, optional `revision`, `quote`, `quote_start` | Read-only reference, including when expanded |
| `mu_edit` | Initial `markdown` or existing `space_id`, optional `revision` and `comments` when reopening | Editable chat document with a stable ID and a version |
| `mu_web_link` | One existing `path` or `space_id`, optional `revision` | Live Mu Web review URL and a `localOnly` flag. Requires the server’s web client |
| `mu_propose` | `path` or `space_id`, `revision`, `summary`, and either `quote` with `replacement` or complete `content` | One review decision per card |
| `preview_note` | `markdown` or `path`, optional `quote`, `quote_start`, `revision`, `display_mode` | Read-only preview of drafts, notes or exact excerpts up to 128 KiB, expandable into Mu |
| `propose_edit` | `path`, `revision`, `summary`, plus `content` or `quote`, `replacement` and optional `comments` | One inline passage diff or a whole-note review, up to 128 KiB per side |
| `list_notes` | None | Note paths and revisions |
| `read_note` | `path` | Markdown content and revision |
| `write_note` | `path`, `content`, optional `revision` | Creates a note, or replaces the supplied revision |
| `delete_note` | `path`, `revision` | Deletes that revision |
| `get_timeline` | `path`, optional `since_id` or `comments` | Current note, revision and events. Marks only returned user comments as read |
| `settle_comments` | `path`, `revision`, `comments`, `body` | Marks the selected user comments as handled and posts one plain text summary in one transaction |
| `post_comment` | `path`, `body`, optional `reply_to` | Posts a multiline plain text reply. Use bare URLs and line breaks. Set `reply_to` to answer a specific user comment ID |

#### Document spaces in chat

Update both the Go server and the stdio helper, then reconnect the host. The three tools share the offline [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview) resource with `preview_note` and `propose_edit`. Each accepts an optional `display_mode`. The default is `inline`. The host decides where to show `fullscreen`. If the host declines or lacks support, Mu can expand inside the card. An unsupported `pip` request stays inline. Changing the display mode keeps the current edits and review state.

1. If the intended document or passage is unclear, use the agent’s own question interface to ask the reader. Wait for their reply.
2. Open an editor with `mu_edit({"markdown":"# Weekend walk\n\nStart at the bridge."})`. Edits stay in the card while the reader types. Choose **发送给 Agent** to send the edited version back in one action. The host may ask for permission. If delivery fails, the text stays available for retry or manual copying. A host without tool forwarding or text messages offers a copyable message instead. Send or copy edits before closing the card.
3. On the next turn, call `mu_edit` with the supplied `space_id` and `revision`. Include only the handed-off `comments` if needed. Reopening without them returns the text without the private comment queue. A background context update cannot stand in for a user reply or approval.
4. Cite a passage with `mu_view`. To suggest a change, use `mu_propose` with the current revision, an exact `quote`, its `replacement` and a short `summary`. Use a one-based UTF-16 `quote_start` for repeated text. Send independent suggestions in separate cards. The reader can accept, decline or request another version. Accepting a suggestion updates the targeted document and resolves only its linked comments. An open editor preserves local typing on conflict.

Chat documents live in the connected Go server’s database outside the note list and folder sync. They can contain up to 128 KiB of Markdown and do not expire automatically. Sending a version or accepting a proposal against a `space_id` leaves the notebook unchanged. Use the existing note tools for an explicit request to create or edit a library note. The server retains up to 256 recent review cards per notebook. Ask for a fresh card if one has expired.

Hosts control forwarding of the app-only tools `mu_space_read`, `mu_space_save`, `mu_space_comment` and `mu_apply_proposal`. They use the same notebook credentials. The send action can update the server version before the host delivers the message. If delivery is uncertain, check the conversation before retrying.

#### Open Mu in a side preview

Ask the agent to open a saved note or the current chat document in the side preview. For a note, call `mu_web_link({"path":"Walk.md"})`. For a chat document, use the `space_id` from `mu_edit`. An optional `revision` checks the version when the link is created. Opening it later shows the current server copy. Send any local changes first if the reviewer needs to see them.

When the reader requests a side preview in T3 Code, check that the preview browser can reach the server. A `localOnly` link works only on the server machine. Use `preview_open` with the returned `url` unchanged when available. If the preview is unavailable, use a chat card. The host controls where previews and fullscreen cards appear.

An existing [Mu Web deployment](docs/self-hosting.md#serve-the-browser-app-at-the-notebook-url) can reuse its `-web-dir` and HTTPS `-public-url` after updating the server, web files and any stdio helper. In the preview browser, connect **Settings → Cloud sync** to that same origin. The browser has its own login, separate from the desktop app and the agent. Never add a token to a link or a chat message.

- **From the web preview**, select text, choose **批注**, enter a comment and click the check mark. The review page shares comments with the corresponding chat card. Open `preview_note` with the same note path or `mu_edit` with the same space ID in `fullscreen`. Check the pending comments and click the send button in the card to start the next turn. The ordinary **Share** link still opens the regular web editor.
- **Directly in the fullscreen card**, select text, choose **批注**, enter feedback and click the paper plane (**立即交给 Agent 改写**). A host supporting text messages receives the selected passage, its position, the source version and the feedback. The agent can now return a proposed change. Review the diff and choose **接受**, **拒绝** or **请重改**. If messaging is unavailable, copy the request into the conversation.

The web page itself has no channel to start a chat turn. Saving a web comment or opening a card never authorizes an edit. The host may ask the reader to confirm a message. Mu waits up to five minutes for the host’s reply when sending edits or comments. After a timeout, check the conversation before retrying to avoid sending twice.

#### Existing preview and review tools

**Preview in chat.** Ask “Use Mu to preview this Markdown without saving it.” In an [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview) host, the preview mounts Mu’s own note sheet and editor in read-only mode. Select text and choose **提问** to ask about just that passage when the host supports text messages. Use the code icon on a `mu-html` block to inspect its source. The offline bundle includes Mu’s Latin fonts and a subset of its Chinese fonts. Other characters use system fallback fonts. Opening the preview does not write a note or mark comments read. The tool result includes the Markdown for the connected client. Images outside the document are unavailable.

**Quote a passage.** Pass `path` and the exact Markdown as `quote` to `preview_note`. The result contains only that excerpt, its source path, revision and one-based UTF-16 position (`quoteStart`). For repeated text, pass that position as `quote_start`. Supply `revision` to pin the source version. An incorrect position or stale revision fails without guessing.

**Locate in an open browser.** Choose **定位原文** on a citation or passage diff to briefly highlight it in an already visible web editor. The connected browser waits on the authenticated Go server’s `/v1/reveal` endpoint with a digest of the note path and saved revision. The request carries a range, without Markdown or a private workspace URL. If there is no single matching reader, the editor is busy, or a highlight is not acknowledged, Mu expands the card instead. This does not focus a tab, navigate another page, or change its selection.

**Expand into Mu.** Choose **展开** on either kind of card to open the editor. For an explicit request to open a note, use `preview_note` with `display_mode: "fullscreen"`. The default is `inline`. Use `pip` for picture-in-picture when requested. Mu requests fullscreen when the host offers it and otherwise expands within the card. Picture-in-picture is available on supporting hosts. A saved excerpt opens the full note via `read_note` and selects the passage. If the version has changed, Mu only follows a unique match. A failed read leaves a read-only snapshot. **收起** returns to the original chat snapshot. Unsaved changes and reading position stay in memory only while that view is alive.

Use **大纲** to jump between headings, **保存** or Cmd/Ctrl+S to save a manual edit, and **另存为** to create a note from a draft. A stale revision opens a comparison with the latest note and lets you keep a separate copy.

**Annotate a saved note.** Select a passage or use the comment control on a whole HTML block. Choose **批注** and type your feedback.

- Press **Enter** or click the **checkmark** to save a comment in Mu. The top-right count updates while the timeline stays closed. **Shift+Enter** inserts a line break.
- Click the **paper plane** next to the checkmark or press **⌘+Enter** on Mac (**Ctrl+Enter** elsewhere) to send only this draft and its selection to the agent for one proposed edit. Existing comments stay queued. Hover over either icon or use **Tab** to see its action and shortcut.
- Click the top-right count to send all queued comments in one message. The count excludes unfinished drafts. Open **事件流** only if you want to adjust the selection, edit unread comments, locate passages or browse history. Viewing the timeline leaves comments unread.

Mu checks the note revision and comment versions before sending. If you cancel, the draft or queue stays available for retry. After the host acknowledges the message, that card leaves the sent versions out of the next batch. Reopening the same card preserves this selection. Loading a fresh card queues all unresolved comments again. Acknowledgment alone leaves comments unresolved.

**提问** asks about the selected passage. Sending a question or requesting edits uses `ui/message` and leaves the note unchanged. The host may ask for approval to send messages or run write tools. Without text messaging support the send shortcut saves the comment in Mu. On supporting hosts, `updateModelContext` carries a short status update independently of message delivery.

Upgrade the Go server and the stdio helper together, then reconnect. The editor uses five tools marked for app visibility, `mu_save`, `mu_activity`, `mu_comment`, `mu_reveal_quote` and `mu_accept_edit`. The host controls tool forwarding and enforces visibility. These tools use the same notebook credentials as the other tools. They do not grant a separate access scope. A host without forwarding can still show snapshots and edit temporary drafts.

**Review one passage per chat card.** Use `propose_edit` with `path`, the original `revision`, a short `summary`, exact `quote`, optional `quote_start`, a `replacement` and optional `comments` refs (`id` and `version`) when that single diff addresses pending user comments. Send separate calls for independent changes. Explain each change in the conversation between calls. Only the changed passage is returned. An empty replacement deletes it. Linked `comments` are validated read-only without marking them read and are settled atomically inside `mu_accept_edit` only when the reader clicks **接受** and the comment versions still match. **拒绝**, **请重改**, and conflicting edits leave both the note and comments unchanged. **接受** applies that passage and records an undoable update in Mu. **请重改** sends the selected proposal and feedback on hosts that support messages.

Cards for disjoint passages from the same revision can be accepted in any order. The server maps offsets through consecutive accepted edits in the retained history, checking the exact original text and both snapshots in the write transaction. Overlap, intervening manual edits or missing history require fresh proposals. A lost response requires reading the note again before determining whether the edit was saved. When inspecting specific pending comments via `get_timeline`, pass a nonempty `comments` list so unselected comments remain unread and editable. Omitting the filter reads the timeline. An explicit empty selection returns an error.

**Review the whole document together.** Pass `content` instead of a passage. Both complete snapshots appear in Mu’s two-column view. Switch to **源码** to inspect literal Markdown, including link destinations. **取消** dismisses the proposal. **确认写入** submits the reviewed version through `write_note` with the original revision. Hosts without tool forwarding can display the diff but cannot apply it in the view.

A proposal is read-only. Let the reader decide each proposal. Mu marks matching linked comments as addressed when the reader accepts the change. Direct `write_note` calls still save immediately when authorized. The Go server and stdio helper embed the app after `python3 scripts/build-web.py`. Reconnect after upgrading. The helper previews drafts offline and prepares reviews locally using the remote `read_note`. Text clients and builds without the web bundle receive Markdown or a text diff. The Cloudflare Worker does not directly expose these two tools.

**For direct edits without review**, call `get_timeline`, make the requested changes directly in the article with `write_note` when needed, then call `settle_comments` once. Give the reader one short summary of the outcome. Leave unresolved comments out and avoid individual replies. Reserve `post_comment` for a separate question or a single direct reply.

```json
{
  "path": "draft.md",
  "revision": "<revision returned by write_note>",
  "comments": [{"id": "first", "version": 0}, {"id": "third", "version": 2}],
  "body": "Updated the scope and retry policy.\nThe rollout date is still open."
}
```

Use the latest note revision (from `get_timeline` if unchanged) and each selected user's comment ID and version (0 if omitted). Reading alone never marks feedback handled. Empty, duplicate, missing, unread, already handled or outdated selections fail as a whole. Retry a lost response with the same selection and summary to recover the original reply. On conflict, reread and review before choosing again. Upgrade the server and stdio helper and reconnect to discover the tool.

Open **事件流** and choose **查看改动** to compare the complete Markdown snapshots. The two columns scroll together. Removed blocks have a light gray background and a − sign. Added blocks have a pale blue background and a + sign. Use ↑ and ↓ to move between changes and Escape to return to the editor. On the standalone site, use a matching Go sync server to load agent updates. Opening the timeline reads only that note’s updates and leaves comments unread. Browser undo syncs the restored text and keeps the undo indicator local.

For a rendered `mu-html` diagram or component, click the speech bubble **评论整个 HTML 块** below the source button on its right. This quotes the full Markdown fence and its position without changing the note. Click the bubble again to edit an unread, unanswered comment. Click its timeline entry to locate the block. If the source no longer matches at that position, Mu reports a missing target instead of jumping to another copy.

Select text and choose **评论**. Press Enter for a new line, then ⌘Enter or Ctrl+Enter to send. Select the same passage again to edit your comment until an agent reads it or replies to it. You can also choose **编辑** beside an unread, unanswered comment in the timeline. Save with **保存**, ⌘Enter or Ctrl+Enter. Escape cancels the draft.

Click a comment or its linked reply to highlight the passage. Drag across a comment to select and copy its text. Comments without a source position can still be edited. Older comments without positions reopen only when the quoted text is unique.

Upgrade the server and connected clients together for comment editing. Sync and ordinary note reads leave comments editable. If an agent reads a comment or another device changes it before an offline edit reaches the server, Mu keeps the original server version and queues the local text as a separate comment. Standalone browser comments stay in that browser.

To stop comment webhooks on an existing installation, upgrade and restart `mu-server`. It ignores stored bindings. No database migration or manual unbinding is needed. If you use the stdio bridge, update `mu-workspace` and reconnect the MCP client to refresh its tool list.

Create new notes at the library root or in one top-level folder (for example, `Plans/Today.md`). Existing deeper notes still sync and can be read and edited in place.

Read a note before updating or deleting it. A stale revision returns an error, allowing the client to read and reconcile the latest edit. MCP changes reach connected folders on their next sync.

## Keyboard shortcuts

| Action | macOS / iPad keyboard | Windows / Linux |
| --- | --- | --- |
| Open the command palette | `⌘K` | `Ctrl+K` |
| Toggle the outline sidebar | `⌘⇧O` | `Ctrl+Shift+O` |
| Create a note | `⌘N` | `Ctrl+N` |
| Open another window on the same library (Mac desktop) | `⌘⌥N` | — |
| Save now | `⌘S` | `Ctrl+S` |
| Return to the library | `⌘[` | `Ctrl+[` |
| Toggle the event timeline | `⌘\` | `Ctrl+\` |
| Zoom out | `⌘−` | `Ctrl+-` |
| Zoom in | `⌘+` or `⌘=` | `Ctrl++` or `Ctrl+=` |
| Reset zoom to 100% | `⌘0` | `Ctrl+0` |
| Bold / italic | `⌘B` / `⌘I` | `Ctrl+B` / `Ctrl+I` |
| Inline code | `⌘E` | `Ctrl+E` |
| Continue a quote or the current list item on the next line | `Shift+Enter` | `Shift+Enter` |
| Nest / lift list items | `Tab` / `Shift+Tab` | `Tab` / `Shift+Tab` |
| Strikethrough | `⌘⇧S` | `Ctrl+Shift+S` |
| Underline | `⌘U` | `Ctrl+U` |

On macOS, right-click Mu’s Dock icon while Mu is running and choose **New Window**, or press `⌘⌥N` in Mu. The new window opens the library and leaves the original window in place.

The palette searches note titles and commands. Use the arrow keys to choose a result, Enter to open it, and Esc to dismiss. Zoom ranges from 75% to 200% and applies to the whole interface. Underline is saved as `<u>…</u>`.

## Previous iPad client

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
- At the top of the library, pull down and release to rescan the notes folder. Use this after adding or editing Markdown files in Files.
- Touch and hold a note card to open its Rename and Delete menu. Deletion asks for confirmation.

## Development checks

The desktop and standalone clients share the CodeMirror editor in `internal/webeditor`. Electron hosts the maintained Mac app. The separate MyGo WebView targets also load this JavaScript client. Go uses the pinned MyGo module for those windows, system credentials and Markdown parsing.

Use the Go module directly. If an older checkout has a generated `go.work` pointing to `.mygo-patched`, move that workspace file aside or set `GOWORK=off`. Preserve any custom workspace entries. The web build installs the locked client dependencies, bundles the editor and PNG renderer and stages the fonts for the local workspace server.

```sh
python3 scripts/build-web.py
node --test internal/webeditor/*.test.js
go vet ./...
go test ./...
go build -o bin/mdnote ./cmd/app
```

On the Mac, the packaged editor check uses an isolated notebook and a hidden window. It covers typing, IME, Markdown saves, navigation, card previews and the command palette.

```sh
npm --prefix desktop ci
npm --prefix desktop run package
```

To check the standalone browser and desktop sync protocol together, build with
`python3 scripts/build-web.py --standalone`, set up Chromium and `playwright-core`
as described in the [browser benchmark setup](scripts/bench-web/README.md), then run
`node scripts/test-web-sync.cjs /path/to/chromium`. The test uses a temporary notebook and sync token. It checks the card layout on desktop and touch screens, migration of old preferences, search, offline sync, MCP writes and the resulting Markdown on disk.

See [browser benchmarks](scripts/bench-web/README.md) for input timing and frame-by-frame outline checks.

### Automatically update the development Mac

From the Linux development checkout, run `scripts/mac-sync install` once. The installer adds local Git hooks and enables the `mu-mac-sync` systemd user timer. It uses the configured `origin` for pushes and the SSH host alias `mac` for the Apple silicon build. The Mac needs Git access to this repository, Node.js 22.12 or later, Go, Xcode command line tools, and write access to `/Applications`.

Each task-branch commit queues a normal push to the same branch on `origin`. The latest queued revision is tested, built, signed and installed as `/Applications/Mu.app`. Open windows keep their session until the next launch. Offline updates retry every two minutes while the Linux user service is running. Uncommitted changes, detached HEAD, `main` and `master` are excluded.

Use `journalctl --user -u mu-mac-sync.service -n 40` for recent activity. To queue the current task-branch commit manually, run `scripts/mac-sync enqueue`. Run the installer again after editing the automation scripts.
