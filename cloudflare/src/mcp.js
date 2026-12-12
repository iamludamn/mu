import {McpServer} from '@modelcontextprotocol/sdk/server/mcp.js';
import {WebStandardStreamableHTTPServerTransport} from '@modelcontextprotocol/sdk/server/webStandardStreamableHttp.js';
import {CfWorkerJsonSchemaValidator} from '@modelcontextprotocol/sdk/validation/cfworker-provider.js';
import {createTwoFilesPatch} from 'diff';
import {z} from 'zod';
import aguiSpec from '../../internal/backend/agui.json' with {type: 'json'};
import {appendOpenUI, editMarkdown, sectionRange} from './markdown.js';

const path = z.string().min(1).describe('Workspace-relative Markdown path');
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

function toolsFor(book, scopes) {
  const server = new McpServer({name: 'mu', version: '1.0.0'}, {jsonSchemaValidator: new CfWorkerJsonSchemaValidator()});
  register(server, 'get_agui_spec', "Get Mu's OpenUI component catalog and examples for write_openui or fenced Markdown.",
    {}, annotations(true), () => aguiSpec);
  register(server, 'list_notes', 'List a page of Markdown paths and revisions.', page, annotations(true),
    ({prefix = '', cursor = '', limit = 50}) => book.listNotes(prefix, cursor, limit));
  register(server, 'search_notes', 'Search note paths and content for literal text. Returns snippets, revisions, and a cursor.',
    {...page, query: z.string().trim().min(1).max(1024)}, annotations(true),
    ({query, prefix = '', cursor = '', limit = 20}) => book.searchNotes(query, prefix, cursor, limit));
  register(server, 'read_note', 'Read a note or an ATX heading section. Large results are paged by UTF-16 offset.',
    {path, section: z.string().min(1).optional(), offset: z.number().int().min(0).optional(),
      limit: z.number().int().min(1).max(131072).optional()}, annotations(true),
    async ({path, section, offset = 0, limit = 32768}) => {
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
  register(server, 'write_openui', 'Create a note with an OpenUI block or append one at the current revision. Call get_agui_spec first. Supply raw OpenUI Lang without Markdown fences.',
    {path, source: z.string().describe('One OpenUI Lang program with a root assignment and no fences (max 16384 UTF-16 units).'),
      title: z.string().optional().describe('Optional single-line heading for a new note only.'),
      revision: revision.optional().describe('Omit to create. To append supply the current revision from read_note.')},
    annotations(false), async ({path, source, title = '', revision = ''}) => {
      if (/[\r\n\0]/.test(title) || (revision && title)) throw new Error('Title must be a single line and is only for new notes.');
      let text = title.trim() ? '# ' + title.trim() : '';
      if (revision) {
        const note = await book.readNote(path);
        if (note.revision !== revision) throw new Error('Revision changed. Read the current note before editing.');
        text = note.content;
      }
      return {revision: await book.changeNote(path, revision, appendOpenUI(text, source))};
    });
  register(server, 'create_note', 'Create a new Markdown note. Fails if the path already exists. For AGUI, call get_agui_spec and include the fenced OpenUI source.',
    {path, content: z.string()}, annotations(false), async ({path, content}) =>
      ({revision: await book.changeNote(path, '', content)}));
  register(server, 'edit_note', 'Append verbatim, replace unique text, or replace a named ATX heading’s body. Preview returns a unified diff without writing. Call get_agui_spec to insert interactive OpenUI blocks.',
    {path, revision, operation: z.enum(['append', 'replace_text', 'replace_section']), content: z.string(),
      find: z.string().min(1).optional(), section: z.string().min(1).optional(), preview: z.boolean().optional()},
    annotations(false, true), async edit => {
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
    register(server, 'write_note', 'Create or replace a whole note. Replacement requires its exact current revision. Call get_agui_spec for interactive OpenUI blocks.',
      {path, content: z.string(), revision: revision.optional()}, annotations(false, true),
      async ({path, content, revision = ''}) => ({revision: await book.changeNote(path, revision, content)}));
    register(server, 'delete_note', 'Delete the supplied revision of a note.', {path, revision}, annotations(false, true),
      async ({path, revision}) => { await book.changeNote(path, revision, null); return {}; });
  }
  return server;
}

export async function handleMcp(request, book, scopes) {
  if (request.method !== 'POST') return new Response(null, {status: 405, headers: {Allow: 'POST'}});
  const server = toolsFor(book, scopes);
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
