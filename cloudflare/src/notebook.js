import { DurableObject } from "cloudflare:workers";

const MAX_NOTE = 16 * 1024 * 1024;
const CHUNK = 512 * 1024;
const encoder = new TextEncoder();
const utf8 = () => new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });

class NoteError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}
function stale() {
  return new NoteError(412, "Note or workspace changed; read the current revision and retry.");
}
function shapeConflict() {
  return new NoteError(409, "Destination conflicts with an existing note or folder.");
}
function validatePath(path) {
  if (typeof path !== "string" || !path.isWellFormed() || /[\\:\0]/u.test(path) ||
      !path.toLowerCase().endsWith(".md") || path.split("/").some(part => !part || part.startsWith("."))) {
    throw new NoteError(400, "Invalid Markdown note path.");
  }
}

// Match the Go client's Unicode simple-fold equivalence. Full case mapping can
// expand individual characters (for example ß -> SS); path lengths must survive.
function foldPath(path) {
  const special = { "ı": "ı", "İ": "İ", "ΐ": "ΐ", "ΰ": "ΰ", "ﬅ": "ﬆ" };
  return Array.from(path, char => {
    if (Object.hasOwn(special, char)) return special[char];
    const lower = char.toLowerCase();
    const upper = lower.toUpperCase();
    return Array.from(upper).length === 1 ? upper.toLowerCase() : lower;
  }).join("");
}

function checkRenameShape(current, moves) {
  const paths = new Set();
  const spellings = new Map();
  const ambiguous = new Set();
  for (const [path, revision] of current) {
    const move = moves.get(path);
    if (move && move.revision !== revision) throw stale();
    const finalPath = move ? move.to : path;
    if (paths.has(finalPath)) throw shapeConflict();
    paths.add(finalPath);
    let prefix = "";
    const parts = finalPath.split("/");
    for (const [i, part] of parts.entries()) {
      prefix += "/" + foldPath(part);
      const spelling = i === parts.length - 1 ? part : part + "/";
      if (spellings.has(prefix) && spellings.get(prefix) !== spelling) ambiguous.add(prefix);
      spellings.set(prefix, spelling);
    }
  }
  for (const [from, { to }] of moves) {
    const original = from.split("/");
    let prefix = "";
    for (const [i, part] of to.split("/").entries()) {
      prefix += "/" + foldPath(part);
      if (original[i] !== part && ambiguous.has(prefix)) throw shapeConflict();
    }
    if (!current.has(from) || current.has(to)) throw stale();
  }
}

async function bodyBytes(request, max, status = 413) {
  const length = Number(request.headers.get("content-length"));
  const tooLarge = () => new NoteError(status, "Request body exceeds the allowed size.");
  if (length > max) throw tooLarge();
  if (!request.body) return new Uint8Array();
  const reader = request.body.getReader();
  let total = 0;
  const chunks = [];
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > max) {
      await reader.cancel();
      throw tooLarge();
    }
    chunks.push(value);
  }
  if (chunks.length === 1) return chunks[0];
  const bytes = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    bytes.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return bytes;
}

function casBase(request) {
  const match = request.headers.get("if-match");
  const none = request.headers.get("if-none-match");
  if (match && !none && /^"[^"]{64}"$/u.test(match)) return match.slice(1, -1);
  if (!match && none === "*" && request.method === "PUT") return "";
  throw new NoteError(428, "A note revision is required.");
}

function validatePage(prefix, after, limit) {
  if (typeof prefix !== "string" || typeof after !== "string" ||
      !Number.isInteger(limit) || limit < 1 || limit > 100) {
    throw new NoteError(400, "Invalid page parameters.");
  }
}

export class Notebook extends DurableObject {
  constructor(ctx, env) {
    super(ctx, env);
    this.sql = ctx.storage.sql;
    this.sql.exec(`
      CREATE TABLE IF NOT EXISTS metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
      CREATE TABLE IF NOT EXISTS notes (
        id INTEGER PRIMARY KEY,
        path TEXT NOT NULL UNIQUE,
        revision TEXT NOT NULL,
        size INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS chunks (
        note_id INTEGER NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
        part INTEGER NOT NULL,
        data BLOB NOT NULL,
        PRIMARY KEY (note_id, part)
      ) WITHOUT ROWID;
    `);
    this.sql.exec("INSERT OR IGNORE INTO metadata VALUES ('workspace', ?)",
      env.WORKSPACE_ID || crypto.randomUUID());
    this.workspace = this.sql.exec("SELECT value FROM metadata WHERE key='workspace'").one().value;
  }

  manifest() {
    const notes = Object.fromEntries(this.sql.exec("SELECT path, revision FROM notes ORDER BY path").raw());
    return { workspace: this.workspace, notes };
  }

  listNotes(prefix = "", after = "", limit = 50) {
    validatePage(prefix, after, limit);
    const notes = this.sql.exec(`SELECT path, revision FROM notes
      WHERE path > ? AND instr(path, ?) = 1 ORDER BY path LIMIT ?`, after, prefix, limit + 1).toArray();
    const more = notes.length > limit;
    if (more) notes.pop();
    return { notes, nextCursor: more ? notes.at(-1).path : null };
  }

  searchNotes(query, prefix = "", after = "", limit = 20) {
    validatePage(prefix, after, limit);
    if (typeof query !== "string" || !query.trim() || query.length > 1024) {
      throw new NoteError(400, "Search requires between 1 and 1024 characters.");
    }
    const needle = query.toLowerCase();
    const notes = [];
    let scannedBytes = 0;
    let last = after;
    // A sparse search must yield a continuation even when the page contains
    // no matches. Bound both elapsed work and bytes decoded in one invocation.
    const rows = this.sql.exec(`SELECT id, path, revision, size FROM notes
      WHERE path > ? AND instr(path, ?) = 1 ORDER BY path LIMIT 129`, after, prefix).toArray();
    for (const [i, row] of rows.entries()) {
      if (i === 128 || scannedBytes >= MAX_NOTE || notes.length === limit) {
        return { notes, nextCursor: last };
      }
      last = row.path;
      const body = utf8().decode(this.#bytes(row));
      scannedBytes += row.size;
      const hit = body.toLowerCase().indexOf(needle);
      if (hit !== -1 || row.path.toLowerCase().includes(needle)) {
        const start = Math.max(0, hit - 64);
        notes.push({ path: row.path, revision: row.revision, snippet: body.slice(start, start + 240) });
      }
    }
    return { notes, nextCursor: null };
  }

  #row(path) {
    validatePath(path);
    return this.sql.exec("SELECT id, revision, size FROM notes WHERE path = ?", path).next().value;
  }

  #bytes(row) {
    const bytes = new Uint8Array(row.size);
    for (const { part, data } of this.sql.exec(
      "SELECT part, data FROM chunks WHERE note_id = ? ORDER BY part", row.id)) {
      bytes.set(new Uint8Array(data), part * CHUNK);
    }
    return bytes;
  }

  #read(path) {
    const row = this.#row(path);
    if (!row) throw new NoteError(404, "Note not found.");
    return { bytes: this.#bytes(row), revision: row.revision };
  }

  readNote(path) {
    const { bytes, revision } = this.#read(path);
    return { content: utf8().decode(bytes), revision };
  }

  #checkShape(path) {
    let i = path.indexOf("/");
    while (i !== -1) {
      if (this.sql.exec("SELECT 1 FROM notes WHERE path = ?", path.slice(0, i)).next().value) {
        throw shapeConflict();
      }
      i = path.indexOf("/", i + 1);
    }
    // Binary UTF-8 ordering makes [path + '/', path + '0') exactly the subtree.
    if (this.sql.exec("SELECT 1 FROM notes WHERE path >= ? AND path < ? LIMIT 1",
      path + "/", path + "0").next().value) throw shapeConflict();
  }

  async #changeBytes(path, base, bytes) {
    validatePath(path);
    const revision = bytes === null ? "" : Array.from(
      new Uint8Array(await crypto.subtle.digest("SHA-256", bytes)),
      byte => byte.toString(16).padStart(2, "0")).join("");
    // Hashing and request I/O may interleave with other clients. The precondition
    // and every row mutation belong to the same synchronous transaction.
    return this.ctx.storage.transactionSync(() => {
      const row = this.#row(path);
      if ((row?.revision ?? "") !== base || (!row && bytes === null)) throw stale();
      if (bytes === null) {
        this.sql.exec("DELETE FROM notes WHERE id = ?", row.id);
        return "";
      }
      if (!row) this.#checkShape(path);
      const { id } = this.sql.exec(`INSERT INTO notes(path, revision, size) VALUES (?, ?, ?)
        ON CONFLICT(path) DO UPDATE SET revision=excluded.revision, size=excluded.size
        RETURNING id`, path, revision, bytes.length).one();
      this.sql.exec("DELETE FROM chunks WHERE note_id = ?", id);
      for (let offset = 0; offset < bytes.length; offset += CHUNK) {
        this.sql.exec("INSERT INTO chunks VALUES (?, ?, ?)",
          id, offset / CHUNK, bytes.subarray(offset, offset + CHUNK));
      }
      return revision;
    });
  }

  changeNote(path, base, content) {
    if (content === null) return this.#changeBytes(path, base, null);
    if (typeof content !== "string" || !content.isWellFormed()) throw new NoteError(400, "Invalid text.");
    const bytes = encoder.encode(content);
    if (bytes.length > MAX_NOTE) throw new NoteError(413, "Note exceeds 16 MiB.");
    return this.#changeBytes(path, base, bytes);
  }

  #rename(data) {
    if (!data || typeof data !== "object" || Array.isArray(data)) throw new NoteError(400, "Invalid renames.");
    const moves = new Map(Object.entries(data));
    if (!moves.size) throw new NoteError(400, "A case rename is required.");
    for (const [from, move] of moves) {
      validatePath(from);
      validatePath(move?.to);
      if (from === move.to || foldPath(from) !== foldPath(move.to)) {
        throw new NoteError(400, "Expected a case-only rename.");
      }
    }
    this.ctx.storage.transactionSync(() => {
      const current = new Map(this.sql.exec("SELECT path, revision FROM notes").raw());
      checkRenameShape(current, moves);
      for (const [from, { to }] of moves) {
        this.sql.exec("UPDATE notes SET path = ? WHERE path = ?", to, from);
      }
    });
  }

  async fetch(request) {
    const url = new URL(request.url);
    const workspace = request.headers.get("mu-workspace");
    try {
      if (url.pathname === "/v1/notes" && (request.method === "GET" || request.method === "HEAD")) {
        return Response.json(this.manifest());
      }
      if (url.pathname === "/v1/rename" && request.method === "POST") {
        if (workspace !== this.workspace) throw stale();
        const bytes = await bodyBytes(request, 32 * 1024 * 1024, 400);
        let moves;
        try { moves = JSON.parse(utf8().decode(bytes)); }
        catch { throw new NoteError(400, "Invalid rename request."); }
        this.#rename(moves);
        return new Response(null, { status: 204 });
      }
      if (url.pathname !== "/v1/note") return new Response("Not found", { status: 404 });
      if (workspace && workspace !== this.workspace) throw stale();
      const path = url.searchParams.get("path");
      if (request.method === "GET") {
        const { bytes, revision } = this.#read(path);
        return new Response(bytes, { headers: { "Content-Type": "text/markdown; charset=utf-8", ETag: '"' + revision + '"' } });
      }
      if (request.method !== "PUT" && request.method !== "DELETE") {
        return new Response("Method not allowed", { status: 405, headers: { Allow: "GET, PUT, DELETE" } });
      }
      const base = casBase(request);
      let bytes = null;
      if (request.method === "PUT") {
        bytes = await bodyBytes(request, MAX_NOTE);
        try { utf8().decode(bytes); }
        catch { throw new NoteError(400, "Invalid UTF-8."); }
      }
      const revision = await this.#changeBytes(path, base, bytes);
      return new Response(null, { status: 204, headers: revision ? { ETag: '"' + revision + '"' } : {} });
    } catch (error) {
      if (!(error instanceof NoteError)) throw error;
      return new Response(error.message, { status: error.status });
    }
  }
}
