# Mu

Mu is a local-first Markdown notebook for desktop and iPad. The page typesets as you write. Every note is a UTF-8 `.md` file in a folder you choose, ready to open in another editor or keep in Git.

## Run on desktop

Mu uses Go 1.27.3 and MyGo v0.10.0 with native GPU rendering. On Linux, you need GTK 3 and a graphical session.

```sh
git clone https://github.com/iamludamn/mu.git
cd mu
go build -o bin/mdnote ./cmd/app
./bin/mdnote
```

The window opens in A4 portrait proportions and can be resized. The command-line default is `./notes`. Opening the app from Finder on macOS uses `~/notes`. To open an existing collection, pass its folder when you launch Mu.

```sh
./bin/mdnote -dir "$HOME/Documents/Notes"
```

An empty workspace opens with two linked field notes, [Rain on Three Roofs](internal/store/examples/Rain%20on%20Three%20Roofs.md) and [Sound Archive](internal/store/examples/Methods/Sound%20Archive.md). Mu adds them on the first visit. If you delete them, the folder stays empty.

Paper uses a fine sandpaper grain in the library and editor in both light and dark mode.

## Write and browse

- Click the **+** tile or the blank first row to start writing. The first line becomes the display title. On disk, Mu uses `Untitled.md`, `Untitled 2.md`, and so on until you rename the file.
- The library groups notes by their last edit, starting with today and yesterday. Switch between cards and a compact list, search filenames and text, filter by folder, or sort by filename.
- The back arrow returns to the library. Click the current note title to create a note in the same folder or switch to a recent note. Short marks in the left writing margin show the outline. Hover over them on desktop or tap on a touch screen to see the headings. Choose a heading to scroll there while keeping your selection.
- Headings, emphasis, quotes, links, tables, and line-numbered code blocks take shape on the page as you type. Type `[]` and a space to start a task, then click the checkbox to mark it complete. Enter continues a list or quote. Press Enter on an empty item to start a paragraph. Tables use compact serif type, a fine square grid, and columns sized to their contents. Click a cell to edit its Markdown row.
- The writing surface is at most 700 px wide, with 16 px type on a 28 px line. Text uses Satoshi where available and PingFang SC for Chinese on Apple devices. Other systems use their installed sans-serif faces, with Source Han Serif as a bundled fallback for Chinese. Code uses a monospace face. [Source Han Serif font license](internal/theme/fonts/SourceHanSerif-OFL.txt)
- Choose a palette from the library or press `⌘K` / `Ctrl+K` and type its name. **Paper** (the default) pairs warm ivory with charcoal. **Stone** uses a limestone canvas (`#DAD6CD`) with dark brown ink. **Slate** uses a cool gray canvas (`#6B6F76`) with white ink. **Classic** uses neutral grays with blue accents. The sun or moon switches each palette to its light or dark variant. Mu remembers both choices for each workspace.
- The library and the editor share the same canvas. Cards, grouped list rows, the search field, and menus use the palette’s secondary surface. The selected library view uses its contrasting ink color.
- Link to another note by relative path or to a heading by its anchor. Images can reference a workspace file or an HTTP(S) URL.
- Create folders from the folder filter. Right-click a note or open its **…** menu to rename, move, or delete it. Moving a note accepts a workspace-relative path. Deleting a folder that also contains attachments or hidden files asks you to move those items first.

For app-only Satoshi on macOS, download [Satoshi from Fontshare](https://www.fontshare.com/fonts/satoshi) and place the original Regular, Italic, Bold, and BoldItalic OTF files in `~/Library/Application Support/Mu/fonts`. Restart Mu after adding the files. An existing system installation of Satoshi also works.

Mu saves 500 ms after the last edit, and immediately when you switch notes, leave the editor, or close the window. If another program changes the file, you can save a separate copy, retry, or discard your draft and reload. Each workspace remembers the last note, library layout, sort order, theme, and zoom.

## Keyboard shortcuts

| Action | macOS / iPad keyboard | Windows / Linux |
| --- | --- | --- |
| Open the command palette | `⌘K` | `Ctrl+K` |
| Open the document outline | `⌘⇧O` | `Ctrl+Shift+O` |
| Create a note | `⌘N` | `Ctrl+N` |
| Save now | `⌘S` | `Ctrl+S` |
| Return to the library | `⌘\` | `Ctrl+\` |
| Zoom out | `⌘−` | `Ctrl+-` |
| Zoom in | `⌘+` or `⌘=` | `Ctrl++` or `Ctrl+=` |
| Reset zoom to 100% | `⌘0` | `Ctrl+0` |
| Bold / italic | `⌘B` / `⌘I` | `Ctrl+B` / `Ctrl+I` |
| Inline code | `⌘E` | `Ctrl+E` |
| Strikethrough | `⌘⇧S` | `Ctrl+Shift+S` |
| Underline | `⌘U` | `Ctrl+U` |

The palette searches note titles and commands. Use the arrow keys to choose a result, Enter to open it, and Esc to dismiss. Zoom ranges from 75% to 200% and applies to the whole interface. Underline is saved as `<u>…</u>`.

## Run on iPad

On an Apple silicon Mac with Xcode and an iPadOS simulator installed, run these commands from the repository root. Use the name or UDID reported by `mygo devices`.

```sh
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
export PATH="$(go env GOPATH)/bin:$PATH"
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

```sh
go mod tidy
go vet ./...
go test ./...
go build -o bin/mdnote ./cmd/app
```

### Automatically update the development Mac

From the Linux development checkout, run `scripts/mac-sync install` once. The installer adds local Git hooks and enables the `mu-mac-sync` systemd user timer. It uses the configured `origin` for pushes and the SSH host alias `mac` for the Apple silicon build. The Mac needs Git access to this repository, Go, Xcode command line tools, and write access to `/Applications`.

Each task-branch commit queues a normal push to the same branch on `origin`. The latest queued revision is tested, built, signed and installed as `/Applications/Mu.app`. Open windows keep their session until the next launch. Offline updates retry every two minutes while the Linux user service is running. Uncommitted changes, detached HEAD, `main` and `master` are excluded.

Use `journalctl --user -u mu-mac-sync.service -n 40` for recent activity. To queue the current task-branch commit manually, run `scripts/mac-sync enqueue`. Run the installer again after editing the automation scripts.
