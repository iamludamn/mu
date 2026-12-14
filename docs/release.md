# Package a Mu release

## macOS Electron client

Use an Apple silicon Mac with Xcode Command Line Tools and a Node distribution that includes its Node-API headers. The build compiles a small AppKit module for native title bar double-clicks. Install the locked Node dependencies and build the desktop client.

```sh
npm --prefix desktop ci
npm --prefix desktop run package
```

The output in `dist/electron/` includes a runnable app directory and an archive. Both contain Chromium, the local Go service, the shared editor and its fonts. Keep the full application directory together when distributing it. Use an Apple silicon Mac to produce the locally signed macOS app. For a public macOS release, sign and notarize it with the publisher’s credentials.

The packager starts the signed app in the background and verifies typing, line breaks, composition, selection, Markdown persistence and toolbar navigation. The development Mac installer repeats this check after stamping the commit and re-signing the bundle, before replacing the installed app.

On macOS, double-clicking blank title bar space fills the current display’s work area. Double-clicking again restores the previous position and size. AppKit handles both actions. The green button, menu and keyboard shortcut remain available for native full screen. Double-clicking the title bar in full screen leaves that mode unchanged.

The hidden startup check exercises the native double-click handler, compares the filled frame with the display work area and verifies exact restoration. It also checks the drag threshold and excludes window controls, toolbar buttons, resize edges and editor content. It does not send desktop input or switch Spaces.

## Previous multi-platform release procedure

The instructions below describe the earlier System WebView release. Current desktop maintenance and release verification target macOS.

Use the same source revision on both builders. Set the release number in
`mygo.json`. The Git tag uses that number with a `v` prefix.
The packaging script selects the MyGo CLI version from `go.mod`.

Use the Go toolchain specified in `go.mod` and Python 3.8 or later. First run
`go vet ./...` and `go test ./...`. On a desktop builder, run:

```sh
python3 scripts/package-release.py desktop
python3 scripts/package-release.py cloud
```

The packaging command builds and embeds the browser client for each host. The desktop build produces a GTK 3 / WebKitGTK Linux x86-64 archive containing `mu`
and a Windows x86-64 portable ZIP containing `Mu.exe`. Extract the archive
and run the executable inside it. Each cloud archive contains `mu-server`
and `mu-sync` for one OS and architecture. See the
[server and client setup](../README.md#cloud-sync-and-mcp).

On an Apple silicon Mac with Xcode and an iOS simulator SDK, run:

```sh
python3 scripts/package-release.py apple
```

The universal macOS DMG supports Intel and Apple silicon. The separate
arm64 iPad simulator ZIP is for development with Xcode. Packaging checks
that the simulator executable grants Mu access to its own Keychain group,
which Cloud sync uses to restore the connection after relaunch. Install the
extracted `Mu.app` on an iPad simulator and connect, quit, and reopen it
to verify that the notebook still syncs. Physical iPads require an
Apple-provisioned build. The default macOS build uses an ad-hoc
signature. For Developer ID distribution configure MyGo's
`macos.signingIdentity` and `macos.notarize` with the publisher's credentials.

Collect the packages from both builders in the same
`dist/release/v<version>/` directory. Generate and verify the manifest there:

```sh
python3 scripts/package-release.py checksums
(cd dist/release/v0.12.1 && shasum -a 256 -c SHA256SUMS)
```

For a new version, substitute its output directory in the verification command.
Create the GitHub Release as a draft against the tested commit, attach all nine
packages and `SHA256SUMS`, and confirm the tag and inventory before publishing.
