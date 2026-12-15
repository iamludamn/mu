# Run a Mu notebook on Linux

One `mu-server` process serves a notebook's sync API and MCP endpoint on the same port. The server keeps notes and their current revisions in a local database. All devices and MCP clients sharing its bearer token can read, write and delete notes.

## Install the user service

Use a Linux account with a systemd user manager that supports `LoadCredential`, OpenSSL and GNU coreutils. Download the Linux amd64 or arm64 cloud archive and the same release's `SHA256SUMS` into an empty directory. Run `sha256sum --check --ignore-missing SHA256SUMS` there and confirm the cloud archive reports `OK`. Extract the archive and run the installer from its top-level directory. [Mu releases](https://github.com/iamludamn/mu/releases)

```sh
./deploy/install-user.sh ./mu-server
systemctl --user daemon-reload
systemctl --user enable --now mu-server.service
systemctl --user status mu-server.service
```

For a source installation, build with the Go version in `go.mod` and substitute `go build -o bin/mu-server ./cmd/mu-server && ./deploy/install-user.sh bin/mu-server` for the installer command.

To start the service at boot and keep it running after logout, an administrator can enable lingering once for this account.

```sh
sudo loginctl enable-linger "$(id -un)"
```

| File | Default location |
| --- | --- |
| Executable | `~/.local/bin/mu-server` |
| User unit | `~/.config/systemd/user/mu-server.service` |
| Bearer token | `~/.config/mu-server/token` |
| Optional settings | `~/.config/mu-server/server.env` |
| Database | `~/.local/state/mu-server/mu.db` |

The installer generates a random 256-bit token on first install and preserves it on upgrade. Only the service account can read the token file (mode `0600`). Systemd passes a private copy to Mu through `LoadCredential`. Transfer the token to authorized devices through a password manager. Custom `XDG_CONFIG_HOME` and `XDG_STATE_HOME` settings change the configuration and database roots respectively. On some systems the state directory is a compatibility symlink to the configuration directory. Use `realpath "${XDG_STATE_HOME:-$HOME/.local/state}/mu-server/mu.db"` to locate the database, and back up or restore that individual file so the token and settings stay in place. [Systemd service credentials and state directories](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html)

## Connect over HTTPS

Mu listens on `127.0.0.1:8787` by default. To reach it from other devices, choose one HTTPS address for the notebook. Set `MU_PUBLIC_URL` to that exact address, including its port when using a nonstandard port. This lets the MCP endpoint accept requests with that public Host header.

### Private access with Tailscale Serve

Connect the Linux host and client devices to your tailnet and enable HTTPS certificates for the tailnet. Check the machine's existing Serve configuration, then assign an available HTTPS port to Mu. This example uses port 8443.

```sh
tailscale serve status
tailscale serve --bg --https=8443 http://127.0.0.1:8787
```

Copy the HTTPS address printed by Serve. Add the following line to `${XDG_CONFIG_HOME:-$HOME/.config}/mu-server/server.env`, substituting the exact name of your machine and tailnet, then run `systemctl --user restart mu-server.service`.

```ini
MU_PUBLIC_URL=https://notes.your-tailnet.ts.net:8443
```

Allow the intended devices to reach this host on TCP 8443 in your tailnet access rules. Serve keeps the endpoint private to the tailnet and resumes after reboot. To withdraw this mapping, run `tailscale serve --https=8443 off`. [Tailscale Serve](https://tailscale.com/docs/reference/tailscale-cli/serve)

### Public domain behind an existing reverse proxy

Point a dedicated hostname at your HTTPS reverse proxy. For Caddy on the same machine, add this site block to its existing configuration, validate it and reload Caddy. It forwards the original hostname, paths and authorization header to Mu.

```caddyfile
notes.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

Set `MU_PUBLIC_URL=https://notes.example.com` in `server.env` and restart the Mu service. The same arrangement works with another HTTPS proxy that preserves the original Host header. To select a different local port, also set `MU_LISTEN=127.0.0.1:8788` and change the proxy's upstream to that address. [Caddy reverse_proxy](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy)

## Serve the browser app at the notebook URL

Build the standalone client with `python3 scripts/build-web.py --standalone`. Install the contents of `dist/web/` in a dedicated directory readable by the service. Set `MU_WEB_DIR` in `server.env` to its absolute path and restart `mu-server.service`. The service serves the editor at `/app/` on the existing HTTPS origin. Open **Settings → Cloud sync** in the library and enter the notebook's bearer token to connect. Static assets can load before signing in. Requests for notes still require the bearer token.

### Review links from an agent

Use the existing notebook service for both web and MCP. After upgrading `mu-server`, replace the web files with the matching standalone build, update any stdio helper and reconnect the MCP client. Refresh the browser to pick up the web build.

| Installation | What `mu_web_link` can return |
|---|---|
| `-web-dir` (`MU_WEB_DIR`) and `-public-url` (`MU_PUBLIC_URL`) set to a dedicated HTTPS origin such as `https://notes.example.com` | The configured origin plus `/app/` and the document fragment. A browser on another machine needs network access to that origin, including any required tailnet access. |
| Web directory enabled, no public URL, direct loopback connection to the server | A same-machine URL with `localOnly: true`. The browser and server must run on the same machine, even when the agent runs elsewhere. |
| Sync alone, a separately hosted static site, or only the desktop helper’s private browser session | Enable the standalone client on the notebook service to issue links. Until then use the chat card. |

For a reverse proxy, set the HTTPS origin explicitly and forward `/app/`, `/v1/` and `/mcp` at the root. Review links cannot use a path prefix. Mu does not infer the public origin from forwarding headers.

Connect the browser profile that will display the preview through **Settings → Cloud sync** at this origin. Use the same server URL, including the port. The browser supplies its own bearer token and workspace ID on each document request. The link contains a relative note path (`#note=…&review=1`) or a chat document ID (`#space=…`). Treat those identifiers as private. The link grants no access. Chat documents stay outside the synced library. Both review pages show server text and let the reader annotate it. Return to the matching chat card to send selected comments to the agent.

## Check both protocols

Run these commands in one shell on the Linux server. Use the HTTPS address you configured to check the proxy and the backend together. The first request should return `401`, the second `200`, and the MCP request should list `list_notes`, `read_note`, `write_note` and `delete_note`. The helper reads the credential into curl through standard input.

```sh
url=https://notes.your-tailnet.ts.net:8443
token_file=${XDG_CONFIG_HOME:-"$HOME/.config"}/mu-server/token
mu_request() {
    { printf 'Authorization: Bearer '; cat "$token_file"; printf '\n'; } |
        curl --silent --show-error --fail --header @- "$@"
}

curl --silent --show-error -o /dev/null -w '%{http_code}\n' "$url/v1/notes"
mu_request -o /dev/null -w '%{http_code}\n' "$url/v1/notes"
mu_request -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
    --data '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}' "$url/mcp"
```

Follow the [device setup instructions](../README.md#connect-a-folder) to use automatic desktop and CLI configuration or import a setup file on iPad. Configure an MCP client to use **Streamable HTTP** at `<base URL>/mcp` with `Authorization: Bearer <token>` in its secret settings. [Sync behavior and MCP tools](../README.md#cloud-sync-and-mcp)

## Back up, upgrade and rotate credentials

- **Backup**. Stop Mu with `systemctl --user stop mu-server.service`. Copy `${XDG_STATE_HOME:-$HOME/.local/state}/mu-server/mu.db` to private backup storage, then run `systemctl --user start mu-server.service`. Keep the token in a password manager as a separate recovery item.
- **Restore**. With the service stopped, save any current database first. Copy the backup to the database path above, owned by the service account with mode `0600`, then start Mu and check both protocols.
- **Upgrade**. Back up the database. From the newly extracted Linux cloud archive, run `./deploy/install-user.sh ./mu-server`, then run `systemctl --user daemon-reload` and `systemctl --user restart mu-server.service`. The unit keeps its database, token and settings across upgrades and restarts. Inspect service logs with `journalctl --user -u mu-server.service -n 50`.
- **Rotate the token**. Create a fresh token and replace its file atomically using the commands below. Restart Mu, update each client's stored bearer token, and reconnect.

```sh
(
    set -eu
    umask 077
    dir=${XDG_CONFIG_HOME:-"$HOME/.config"}/mu-server
    new_token=$(mktemp "$dir/.token.XXXXXX")
    trap 'rm -f "$new_token"' EXIT
    openssl rand -hex 32 > "$new_token"
    mv -f "$new_token" "$dir/token"
)
systemctl --user restart mu-server.service
```
