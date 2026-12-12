import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { Miniflare } from "miniflare";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";
import { handleMcp } from "../src/mcp.js";

const sha = bytes => createHash("sha256").update(bytes).digest("hex");

describe("Mu notebook protocol on workerd SQLite", () => {
  let runtime;
  let workspace;
  const call = (path, options) => runtime.dispatchFetch("http://mu.test" + path, options);
  const api = (path, method, headers = {}, body) => call("/v1/note?path=" + encodeURIComponent(path),
    { method, headers: { "Mu-Workspace": workspace, ...headers }, body });
  const put = (path, body, base) => api(path, "PUT",
    base ? { "If-Match": '"' + base + '"' } : { "If-None-Match": "*" }, body);
  const rename = moves => call("/v1/rename", {
    method: "POST", headers: { "Mu-Workspace": workspace }, body: JSON.stringify(moves),
  });
  const manifest = async () => (await (await call("/v1/notes")).json()).notes;
  const rpc = async (method, args) => (await call("/rpc", {
    method: "POST", body: JSON.stringify({ method, args }),
  })).json();

  before(async () => {
    const testWorker = `
      export { Notebook } from "./notebook.js";
      export default { async fetch(r, env) {
        const stub = env.NOTEBOOKS.getByName("default");
        if (new URL(r.url).pathname !== "/rpc") return stub.fetch(r);
        const {method, args} = await r.json();
        return Response.json(await stub[method](...args));
      } };
    `;
    runtime = new Miniflare({
      workers: [{config: {
        name: "test-notebook",
        compatibilityDate: "2026-07-01",
        manifest: {
          mainModule: "worker.js",
          modules: {
            "worker.js": { type: "esm", contents: testWorker },
            "notebook.js": { type: "esm", contents: await readFile(new URL("../src/notebook.js", import.meta.url), "utf8") },
          },
        },
        exports: { Notebook: { type: "durable-object", storage: "sqlite" } },
        env: {
          NOTEBOOKS: { type: "durable-object", worker: "test-notebook", exportName: "Notebook" },
          WORKSPACE_ID: { type: "text", value: "imported-workspace" },
        },
      }}],
    });
    workspace = (await (await call("/v1/notes")).json()).workspace;
    assert.equal(workspace, "imported-workspace");
  });

  after(async () => { await runtime.dispose(); });

  it("preserves byte revisions, shape and concurrent CAS", async () => {
    const path = "résumé/note.MD";
    const bytes = Buffer.from("\ufeff\0 hello 世界\r\n");
    assert.equal((await api(path, "PUT", {}, bytes)).status, 428);
    assert.equal((await api(path, "PUT", { "If-None-Match": "*", "Mu-Workspace": "wrong" }, bytes)).status, 412);
    const written = await put(path, bytes);
    assert.equal(written.status, 204);
    assert.equal(written.headers.get("etag"), '"' + sha(bytes) + '"');
    assert.equal((await put(path, bytes)).status, 412);
    assert.equal((await put(path + "/child.md", "")).status, 409);
    assert.equal((await put("folder.md/leaf.md", "")).status, 204);
    assert.equal((await put("folder.md", "")).status, 409);
    assert.deepEqual(Buffer.from(await (await api(path, "GET")).arrayBuffer()), bytes);
    assert.equal((await rpc("readNote", [path])).content, bytes.toString("utf8"));
    assert.deepEqual((await Promise.all(["a", "b"].map(text => put(path, text, sha(bytes)))))
      .map(res => res.status).sort(), [204, 412]);
    assert.equal((await put("bad.md", new Uint8Array([0xff]))).status, 400);
    assert.equal((await put("../bad.md", "")).status, 400);
    assert.equal((await put("not-a-note.txt", "")).status, 400);
    assert.equal((await api("folder.md/leaf.md", "DELETE", { "If-Match": '"' + sha("") + '"' })).status, 204);
    assert.equal((await put("folder.md/leaf.md", "replacement")).status, 204);
  });

  it("stores the maximum note in chunks and rejects oversized writes without mutation", async () => {
    const body = Buffer.alloc(16 * 1024 * 1024, 97);
    // Split a multibyte character across chunk boundaries.
    Buffer.from("中").copy(body, 512 * 1024 - 1);
    const response = await put("max.md", body);
    assert.equal(response.status, 204, await response.text());
    assert.equal(sha(Buffer.from(await (await api("max.md", "GET")).arrayBuffer())), sha(body));
    assert.equal((await put("max.md", Buffer.alloc(body.length + 1), sha(body))).status, 413);
    assert.equal((await manifest())["max.md"], sha(body));
    assert.equal((await put("max.md", "small", sha(body))).status, 204);
    assert.equal(await (await api("max.md", "GET")).text(), "small");
  });

  it("validates the final spelling of an entire rename batch before committing", async () => {
    const rev = sha("original");
    for (const p of ["dir/a.md", "dir/b.md", "Kelvin.md", "solo/Note.md", "solo/note.md"]) {
      assert.equal((await put(p, "original")).status, 204);
    }
    const a = { to: "DIR/a.md", revision: rev };
    const b = { to: "DIR/b.md", revision: rev };
    assert.equal((await rename({ "dir/a.md": a })).status, 409);
    assert.equal((await rename({ "dir/a.md": a, "dir/b.md": { ...b, revision: sha("stale") } })).status, 412);
    assert.equal((await manifest())["dir/a.md"], rev);
    assert.equal((await rename({ "dir/a.md": a, "dir/b.md": b, "Kelvin.md": { to: "Kelvin.md", revision: rev } })).status, 204);
    const notes = await manifest();
    assert.equal(notes["dir/a.md"], undefined);
    for (const p of ["DIR/a.md", "DIR/b.md", "Kelvin.md", "solo/Note.md", "solo/note.md"]) assert.equal(notes[p], rev);
    assert.equal(await (await api("DIR/a.md", "GET")).text(), "original");
  });

  it("paginates search and preserves MCP and sync CAS across transports", async () => {
    const target = "rpc/a.md";
    const rev = await rpc("changeNote", [target, "", "Meeting\nDiscuss 中文检索。"]);
    assert.equal((await manifest())[target], rev);
    assert.equal((await put("rpc/b.md", "中文检索 第二篇")).status, 204);
    const first = await rpc("searchNotes", ["中文检索", "rpc/", "", 1]);
    assert.equal(first.notes[0].path, target);
    assert.match(first.notes[0].snippet, /中文检索/);
    const last = await rpc("searchNotes", ["中文检索", "rpc/", first.nextCursor, 1]);
    assert.equal(last.notes[0].path, "rpc/b.md");
    assert.equal(last.nextCursor, null);
    assert.deepEqual((await rpc("listNotes", ["rpc/", first.nextCursor, 1])).notes,
      [{ path: "rpc/b.md", revision: sha("中文检索 第二篇") }]);
  });

  it("restricts OpenUI writes to editors and appends at the exact revision", async t => {
    const notebook = {
      readNote: path => rpc("readNote", [path]),
      changeNote: (...args) => rpc("changeNote", args),
    };
    async function connect(scopes) {
      const client = new Client({name: "test", version: "1"});
      await client.connect(new StreamableHTTPClientTransport(new URL("http://mu.test/mcp"), {
        fetch: (url, init) => handleMcp(new Request(url, init), notebook, scopes),
      }));
      t.after(() => client.close());
      return client;
    }
    const reader = await connect(["notes:read"]);
    const editor = await connect(["notes:read", "notes:write"]);
    const path = "plans/launch.md", source = 'root = Card([step])\nstep = Heading("Review")';
    const write = (client, input) => client.callTool({name: "write_openui", arguments: {path, source, ...input}});
    const exposed = async client => (await client.listTools()).tools.some(t => t.name === "write_openui");
    assert.equal(await exposed(reader), false);
    assert.equal(await exposed(editor), true);
    assert.equal((await write(reader)).isError, true);
    assert.equal((await write(editor, {title: "Line\nbreak"})).isError, true);

    const block = "```openui\n" + source + "\n```";
    const first = "# 进度\n\n" + block;
    const created = await write(editor, {title: "进度", source: source.replace("\n", "\r\n")});
    assert.deepEqual(created.structuredContent, {revision: sha(first)});
    const appended = await write(editor, created.structuredContent);
    const revision = sha(first + "\n\n" + block);
    assert.deepEqual(appended.structuredContent, {revision});
    assert.equal((await write(editor, created.structuredContent)).isError, true);
    assert.equal((await write(editor, {revision, title: "Cannot rename"})).isError, true);
    for (const bad of ["", "text = Heading(\"No root\")", block, source + "\r  ````\r# Escaped", source + "🌐".repeat(8192)]) {
      assert.equal((await write(editor, {revision, source: bad})).isError, true);
    }
    const synced = await api(path, "GET");
    assert.equal(synced.headers.get("etag"), '"' + revision + '"');
    assert.equal(await synced.text(), first + "\n\n" + block);
  });
});
