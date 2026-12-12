import {McpServer} from '@modelcontextprotocol/sdk/server/mcp.js';
import {WebStandardStreamableHTTPServerTransport} from '@modelcontextprotocol/sdk/server/webStandardStreamableHttp.js';
import {CfWorkerJsonSchemaValidator} from '@modelcontextprotocol/sdk/validation/cfworker-provider.js';
import {createTwoFilesPatch} from 'diff';
import {z} from 'zod';
import {editMarkdown, sectionRange} from './markdown.js';

const filePath = z.string().min(1).describe('Workspace-relative Markdown path');
const path = filePath.describe('Workspace-relative Markdown path or full Mu share URL');
const revision = z.string().regex(/^[a-f0-9]{64}$/).describe('SHA-256 revision from read_note');
const page = {
  prefix: z.string().optional().describe('Path prefix, e.g. projects/'),
  cursor: z.string().optional().describe('nextCursor from the preceding page'),
  limit: z.number().int().min(1).max(100).optional(),
};
const annotations = (readOnlyHint, destructiveHint = false) => ({readOnlyHint, destructiveHint, openWorldHint: false});

function register(server, name, description, inputSchema, hints, fn) {
  server.registerTool(name, {description, inputSchema, annotations: hints}, async input => {
    const result = await fn(input);
    return {content: [{type: 'text', text: JSON.stringify(result)}], structuredContent: result};
  });
}

function toolsFor(book, scopes, origin) {
  const prefix = origin + '/app/#note=';
  function resolve(value) {
    if (!value.includes('://')) return value;
    const encoded = value.slice(prefix.length);
    if (!value.startsWith(prefix) || /[&#]/.test(encoded)) {
      throw new Error('Expected a Mu note link for the connected notebook.');
    }
    return decodeURIComponent(encoded.replaceAll('+', ' '));
  }
  const server = new McpServer({name: 'mu', version: '1.0.0'}, {jsonSchemaValidator: new CfWorkerJsonSchemaValidator()});
  register(server, 'list_notes', 'List a page of Markdown paths and revisions.', page, annotations(true),
    ({prefix = '', cursor = '', limit = 50}) => book.listNotes(prefix, cursor, limit));
  register(server, 'search_notes', 'Search note paths and content for literal text. Returns snippets, revisions, and a cursor.',
    {...page, query: z.string().trim().min(1).max(1024)}, annotations(true),
    ({query, prefix = '', cursor = '', limit = 20}) => book.searchNotes(query, prefix, cursor, limit));
  register(server, 'read_note', 'Read a note or an ATX heading section. Large results are paged by UTF-16 offset.',
    {path, section: z.string().min(1).optional(), offset: z.number().int().min(0).optional(),
      limit: z.number().int().min(1).max(131072).optional()}, annotations(true),
    async ({path, section, offset = 0, limit = 32768}) => {
      path = resolve(path);
      const note = await book.readNote(path);
      let content = note.content;
      if (section) {
        const range = sectionRange(content, section);
        content = content.slice(range.start, range.end);
      }
      const end = Math.min(content.length, offset + limit);
      return {path, revision: note.revision, content: content.slice(offset, end), nextOffset: end < content.length ? end : null};
    });

  if (!scopes.includes('notes:write')) return server;
  register(server, 'create_note', 'Create a new Markdown note. Fails if the path already exists.',
    {path:filePath, content: z.string()}, annotations(false), async ({path, content}) =>
      ({revision: await book.changeNote(path, '', content)}));
  register(server, 'edit_note', 'Append verbatim, replace unique text, or replace a named ATX heading’s body. Preview returns a unified diff without writing.',
    {path, revision, operation: z.enum(['append', 'replace_text', 'replace_section']), content: z.string(),
      find: z.string().min(1).optional(), section: z.string().min(1).optional(), preview: z.boolean().optional()},
    annotations(false, true), async edit => {
      edit.path = resolve(edit.path);
      const note = await book.readNote(edit.path);
      if (note.revision !== edit.revision) throw new Error('Revision changed. Read the current note before editing.');
      const next = editMarkdown(note.content, edit);
      if (edit.preview) {
        if (note.content.length + next.length > 2000000) throw new Error('Note is too large for a diff preview');
        const diff = createTwoFilesPatch(edit.path, edit.path, note.content, next, '', '', {context: 2, maxEditLength: 1000});
        if (diff === undefined || diff.length > 131072) throw new Error('Change is too large for a diff preview');
        return {revision: note.revision, diff};
      }
      return {revision: await book.changeNote(edit.path, edit.revision, next)};
    });

  if (scopes.includes('notes:legacy')) {
    register(server, 'write_note', 'Create or replace a whole note. Replacement requires its exact current revision.',
      {path, content: z.string(), revision: revision.optional()}, annotations(false, true),
      async ({path, content, revision = ''}) => {
        if (!revision && path.includes('://')) throw new Error('Read the linked note first and supply its current revision.');
        return {revision: await book.changeNote(resolve(path), revision, content)};
      });
    register(server, 'delete_note', 'Delete the supplied revision of a note.', {path, revision}, annotations(false, true),
      async ({path, revision}) => { await book.changeNote(resolve(path), revision, null); return {}; });
  }
  return server;
}

export async function handleMcp(request, book, scopes) {
  if (request.method !== 'POST') return new Response(null, {status: 405, headers: {Allow: 'POST'}});
  const server = toolsFor(book, scopes, new URL(request.url).origin);
  const transport = new WebStandardStreamableHTTPServerTransport({
    enableJsonResponse: true, sessionIdGenerator: undefined, maxRequestBodySize: 6 * (16 << 20) + 65536,
  });
  await server.connect(transport);
  try {
    return await transport.handleRequest(request);
  } finally {
    await server.close();
  }
}
