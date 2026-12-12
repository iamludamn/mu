# Cloudflare notebook

Mu can run its sync API and remote MCP endpoint on a Cloudflare Worker. One SQLite-backed Durable Object stores the notebook. Each write checks the current revision and commits the metadata and Markdown chunks in one transaction. Workers KV holds OAuth registrations and grants.

## Deploy

From `cloudflare/`, run `npm ci`. Select the Cloudflare account with `CLOUDFLARE_ACCOUNT_ID`. Choose a unique Worker name and its canonical HTTPS origin. Give staging its own Worker and KV namespace. Wrangler provisions bindings on first deployment. Preserve the same bindings, Worker name and Durable Object migration history on updates.

Place two independent random secrets in a private JSON file outside the repository, using the keys `MU_SYNC_TOKEN` and `MU_OWNER_KEY`. The app uses the sync token. The owner uses the separate key to approve MCP clients. Choose a stable workspace ID on first deployment. For an existing notebook, copy the exact ID returned by its authenticated `GET /v1/notes`.

```sh
npx wrangler deploy --name "$WORKER_NAME" \
  --var "MU_PUBLIC_URL:$MU_PUBLIC_URL" --var "WORKSPACE_ID:$WORKSPACE_ID" \
  --secrets-file "$PRIVATE_SECRETS_FILE"
```

Connect Mu to the HTTPS origin. Connect MCP clients to its `/mcp` path using OAuth. Read access exposes list, search, read and the OpenUI catalog (`get_agui_spec`). Owners can grant edit access for creation, targeted edits and `write_openui`, and separately enable the legacy whole-note write and delete tools. Read the current revision before editing. A stale revision fails so the client can retrieve the latest note.

To add a rendered block, pass the Markdown path and raw OpenUI Lang source to `write_openui`. Omit `revision` to create a new note with an optional single-line `title`. Supply the current `revision` to append the block to existing Markdown. Mu adds the code fences and returns the new revision.

## Cut over an existing notebook

1. Deploy an isolated staging notebook. Run the SDK verification below, and sync a separate Mu workspace to confirm upload and download.
2. Pause old writers, including MCP, and keep a backup. With the Linux user service stopped, copy its database to a private directory. Start a temporary `mu-server` on loopback against the copy to serve as the migration source. Keep user devices off the destination until verification finishes.
3. Deploy the production Worker with the source workspace ID. From the repository root, copy and read back every note. The script compares both manifests and checks each SHA-256. It can resume after interruption when the target contains an unchanged subset of the source.
4. Import the endpoint migration profile on existing clients as described in the README. Keep the old writable service retired so older installations cannot split the notebook. If a rollback is needed after new writes, reconcile those writes before restoring service.

```sh
python3 scripts/migrate-notebook.py \
  --source "$SOURCE_URL" --source-token-file "$SOURCE_TOKEN_FILE" \
  --target "$MU_PUBLIC_URL" --target-token-file "$MU_SYNC_TOKEN_FILE"
```

## Verification

Run `npm test` from `cloudflare/` to exercise local workerd storage. To verify a deployed test notebook, set `MU_PUBLIC_URL`, `MU_OWNER_KEY_FILE` and `MU_SYNC_TOKEN_FILE` and run `node test/mcp-live.mjs`. The check negotiates OAuth, registers clients, exercises scoped tools and checks both directions between MCP and the sync API.
