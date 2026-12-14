import {McpServer} from '@modelcontextprotocol/sdk/server/mcp.js';
import {WebStandardStreamableHTTPServerTransport} from '@modelcontextprotocol/sdk/server/webStandardStreamableHttp.js';
import {CfWorkerJsonSchemaValidator} from '@modelcontextprotocol/sdk/validation/cfworker-provider.js';
import {createTwoFilesPatch} from 'diff';
import {z} from 'zod';
import guide from './guide.generated.js';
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

const skillHint = ' For Mu HTML components, reports, timelines or UML, call read_mu_html_guide before writing. Skip for ordinary Markdown.';

// This Worker SDK supports the pre-Skills protocol. Publish standard resources
// and a read-only fallback within the existing authenticated notes:read scope.
function registerGuide(server) {
  const types = {md:'text/markdown', yaml:'application/yaml', cjs:'text/javascript'};
  for (const [file, text] of guide) {
    const uri = 'skill://mu-html/' + file;
    const mimeType = types[file.split('.').at(-1)];
    const main = file === 'SKILL.md';
    server.registerResource(main ? 'mu-html' : file, uri, {
      mimeType, description:main ? 'Mu HTML authoring guide for reports, timelines and UML' : file,
    }, () => ({contents:[{uri, mimeType, text}]}));
  }
  server.registerTool('read_mu_html_guide', {
    description:'Read one built-in mu-html file for static Mu reports, comparisons, timelines and UML. Start with no arguments.',
    inputSchema:{file:z.enum([...guide.keys()]).optional().describe('Default SKILL.md. For layouts use references/blocks.md. For UML use references/mail-delivery.md.')},
    annotations:annotations(true),
  }, ({file = 'SKILL.md'}) => ({content:[{type:'text', text:guide.get(file)}]}));
}

function newNotePath(path) {
  if (path.split('/').length > 2) throw new Error('Create notes at the root or in one top-level folder.');
  return path;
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
  registerGuide(server);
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
  register(server, 'create_note', 'Create a new Markdown note at the root or in one top-level folder. Fails if the path already exists.' + skillHint,
    {path:filePath, content: z.string()}, annotations(false), async ({path, content}) =>
      ({revision: await book.changeNote(newNotePath(path), '', content)}));
  register(server, 'edit_note', 'Append verbatim, replace unique text, or replace a named ATX heading’s body. Preview returns a unified diff without writing.' + skillHint,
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
    register(server, 'write_note', 'Create at the root or in one top-level folder, or replace a whole note. Replacement requires its exact current revision.' + skillHint,
      {path, content: z.string(), revision: revision.optional()}, annotations(false, true),
      async ({path, content, revision = ''}) => {
        if (!revision && path.includes('://')) throw new Error('Read the linked note first and supply its current revision.');
        return {revision: await book.changeNote(revision ? resolve(path) : newNotePath(path), revision, content)};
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
