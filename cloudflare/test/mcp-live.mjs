// Run against a staging Worker. Owner and sync secrets are read from private files.
import assert from 'node:assert/strict';
import {createHash, randomBytes, randomUUID} from 'node:crypto';
import {readFile} from 'node:fs/promises';
import {Client} from '@modelcontextprotocol/sdk/client/index.js';
import {StreamableHTTPClientTransport} from '@modelcontextprotocol/sdk/client/streamableHttp.js';

const origin = new URL(process.env.MU_PUBLIC_URL).origin;
const resource = origin + '/mcp';
const ownerKey = (await readFile(process.env.MU_OWNER_KEY_FILE, 'utf8')).trim();
const syncKey = (await readFile(process.env.MU_SYNC_TOKEN_FILE, 'utf8')).trim();
const browserOrigin = 'https://web.example.test';
const preflight = await fetch(origin + '/v1/note', {method: 'OPTIONS', headers: {
  Origin: browserOrigin, 'Access-Control-Request-Method': 'PUT',
  'Access-Control-Request-Headers': 'authorization, content-type, if-match, if-none-match, mu-workspace',
}});
assert.equal(preflight.status, 204);
assert.equal(preflight.headers.get('access-control-allow-origin'), '*');
assert.equal(preflight.headers.get('access-control-allow-credentials'), null);
assert.match(preflight.headers.get('access-control-allow-methods'), /\bPUT\b/);
const allowed = preflight.headers.get('access-control-allow-headers').toLowerCase().split(/,\s*/);
for (const header of ['authorization', 'content-type', 'if-match', 'if-none-match', 'mu-workspace']) {
  assert.ok(allowed.includes(header));
}
const anonymous = await fetch(origin + '/v1/notes', {headers: {Origin: browserOrigin}});
assert.equal(anonymous.status, 401);
assert.equal(anonymous.headers.get('access-control-allow-origin'), '*');
const crossMcp = await fetch(resource, {method: 'POST', headers: {Origin: browserOrigin}});
assert.equal(crossMcp.status, 403);
assert.equal(crossMcp.headers.get('access-control-allow-origin'), null);
const protectedInfo = await fetch(resource, {method: 'POST'});
assert.equal(protectedInfo.status, 401);
assert.match(protectedInfo.headers.get('WWW-Authenticate'), /resource_metadata/);
const metadata = await (await fetch(origin + '/.well-known/oauth-protected-resource/mcp')).json();
assert.equal(metadata.resource, resource);
const issuer = await (await fetch(origin + '/.well-known/oauth-authorization-server')).json();
assert.equal(issuer.issuer, origin);
const redirectUri = 'http://127.0.0.1:49157/callback';
const revoke = [];

async function grant(scopes, checkDeny = false) {
  const registration = await fetch(issuer.registration_endpoint, {
    method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({
      client_name: 'Mu MCP integration test', token_endpoint_auth_method: 'none', redirect_uris: [redirectUri],
    }),
  });
  assert.equal(registration.status, 201);
  const {client_id} = await registration.json();
  const verifier = randomBytes(48).toString('base64url');
  const challenge = createHash('sha256').update(verifier).digest('base64url');
  const state = randomUUID();
  const url = new URL(issuer.authorization_endpoint);
  url.search = new URLSearchParams({
    response_type: 'code', client_id, redirect_uri: redirectUri, resource, scope: scopes.join(' '),
    code_challenge_method: 'S256', code_challenge: challenge, state,
  });
  const page = await fetch(url);
  assert.equal(page.status, 200);
  const html = await page.text();
  assert(html.includes('Mu MCP integration test') && html.includes('127.0.0.1'));
  const handle = /name="handle" value="([^"]+)"/.exec(html)?.[1];
  assert.ok(handle);
  const cookie = page.headers.getSetCookie().map(s => s.split(';')[0]).join('; ');
  async function submit(key, decision) {
    const form = new URLSearchParams({handle, decision, owner_key: key});
    for (const scope of scopes.filter(s => s !== 'notes:read')) form.append('scope', scope);
    return fetch(issuer.authorization_endpoint, {method: 'POST', headers: {Cookie: cookie, Origin: origin}, body: form, redirect: 'manual'});
  }
  if (checkDeny) {
    assert.equal((await submit('invalid', 'allow')).status, 403);
    const denied = await submit('', 'deny');
    assert.equal(denied.status, 303);
    assert.equal(new URL(denied.headers.get('Location')).searchParams.get('error'), 'access_denied');
    return;
  }
  const redirect = await submit(ownerKey, 'allow');
  assert.equal(redirect.status, 303);
  const callback = new URL(redirect.headers.get('Location'));
  assert.equal(callback.searchParams.get('state'), state);
  const tokens = await fetch(issuer.token_endpoint, {
    method: 'POST', body: new URLSearchParams({grant_type: 'authorization_code', client_id,
      code: callback.searchParams.get('code'), redirect_uri: redirectUri, code_verifier: verifier, resource}),
  });
  assert.equal(tokens.status, 200);
  let {access_token, refresh_token} = await tokens.json();
  assert.equal(Boolean(refresh_token), scopes.includes('offline_access'));
  if (refresh_token) {
    const renewed = await fetch(issuer.token_endpoint, {
      method: 'POST', body: new URLSearchParams({client_id, resource, grant_type: 'refresh_token', refresh_token}),
    });
    assert.equal(renewed.status, 200);
    ({access_token, refresh_token} = await renewed.json());
  }
  assert.ok(access_token);
  revoke.push(async () => {
    const response = await fetch(issuer.revocation_endpoint, {method: 'POST', body: new URLSearchParams({
      client_id, token: refresh_token || access_token, token_type_hint: refresh_token ? 'refresh_token' : 'access_token',
    })});
    assert.equal(response.status, 200);
  });
  const client = new Client({name: 'mu-verifier', version: '1.0'});
  const transport = new StreamableHTTPClientTransport(new URL(resource), {
    requestInit: {headers: {Authorization: 'Bearer ' + access_token}},
  });
  await client.connect(transport);
  return client;
}

await grant(['notes:read'], true);
const readonly = await grant(['notes:read']);
const readerTools = (await readonly.listTools()).tools.map(t => t.name).sort();
assert.deepEqual(readerTools, ['get_agui_spec', 'list_notes', 'read_note', 'search_notes']);
assert.equal((await fetch(resource, {method: 'POST', headers: {Authorization: 'Bearer ' + syncKey}})).status, 401);

const editor = await grant(['notes:read', 'notes:write']);
assert.deepEqual((await editor.listTools()).tools.map(t => t.name).sort(),
  ['create_note', 'edit_note', 'get_agui_spec', 'list_notes', 'read_note', 'search_notes', 'write_openui']);
const legacy = await grant(['notes:read', 'notes:write', 'notes:legacy', 'offline_access']);
const path = 'mu-e2e-' + randomUUID() + '.md';
const payload = '# Date\nTomorrow\n## Time\nNoon\n# Place\nPark\n';
const call = (client, name, args) => client.callTool({name, arguments: args});
async function ok(client, name, args) {
  const output = await call(client, name, args);
  if (output.isError) throw new Error('MCP tool failed: ' + name + ' ' + output.content[0]?.text);
  return output.structuredContent;
}
async function mustFail(client, name, args) {
  try {
    const output = await call(client, name, args);
    if (output.isError) return;
  } catch (error) {
    if (error.code === -32602) return;
    throw error;
  }
  assert.fail('Unexpected tool success: ' + name);
}
const read = () => ok(readonly, 'read_note', {path});
let created = false;
try {
  await mustFail(readonly, 'create_note', {path, content: 'forbidden'});
  const {revision} = await ok(editor, 'create_note', {path, content: payload});
  created = true;
  await mustFail(editor, 'create_note', {path, content: 'duplicate'});
  const page = await ok(readonly, 'list_notes', {prefix: path});
  assert.equal(page.notes[0].revision, revision);
  const section = await ok(readonly, 'read_note', {path, section: 'Date'});
  assert.equal(section.content, '# Date\nTomorrow\n## Time\nNoon\n');
  const search = await ok(readonly, 'search_notes', {query: 'Noon', prefix: path});
  assert.equal(search.notes[0].path, path);
  const edit = {path, revision, operation: 'replace_text', find: 'Noon', content: 'Evening'};
  const preview = await ok(editor, 'edit_note', {...edit, preview: true});
  assert.match(preview.diff, /\+Evening/);
  assert.equal((await read()).revision, revision);
  const edited = await ok(editor, 'edit_note', edit);
  assert.notEqual(edited.revision, revision);
  assert.equal((await read()).content, payload.replace('Noon', 'Evening'));
  const url = new URL('/v1/note', origin);
  url.searchParams.set('path', path);
  const headers = {Authorization: 'Bearer ' + syncKey, Origin: browserOrigin};
  const synced = await fetch(url, {headers});
  assert.equal(synced.status, 200);
  assert.equal(synced.headers.get('access-control-expose-headers'), 'ETag');
  assert.equal(synced.headers.get('etag'), '"' + edited.revision + '"');
  assert.equal(await synced.text(), payload.replace('Noon', 'Evening'));
  const external = await fetch(url, {method: 'PUT', headers: {...headers, 'If-Match': synced.headers.get('etag')}, body: 'From sync'});
  assert.equal(external.status, 204);
  assert.equal(external.headers.get('access-control-allow-origin'), '*');
  await mustFail(editor, 'edit_note', {...edit, revision: edited.revision});
  assert.equal((await read()).content, 'From sync');
  const {sourceExample} = await ok(readonly, 'get_agui_spec', {});
  const ui = {path, revision: (await read()).revision, source: sourceExample};
  await mustFail(readonly, 'write_openui', ui);
  const appended = await ok(editor, 'write_openui', ui);
  await mustFail(editor, 'write_openui', ui);
  assert.equal((await read()).revision, appended.revision);
  assert.equal(await (await fetch(url, {headers})).text(), 'From sync\n\n```openui\n' + ui.source + '\n```');
  await mustFail(editor, 'delete_note', {path, revision: (await read()).revision});
  const replacement = await ok(legacy, 'write_note', {path, revision: (await read()).revision, content: 'Legacy write'});
  await ok(legacy, 'delete_note', {path, revision: replacement.revision});
  created = false;
  await mustFail(readonly, 'read_note', {path});
} finally {
  if (created) await ok(legacy, 'delete_note', {path, revision: (await read()).revision});
  await Promise.all([readonly.close(), editor.close(), legacy.close()]);
  await Promise.all(revoke.map(fn => fn()));
}
console.log('PASS OAuth PKCE, owner consent, read/write/legacy scopes, MCP tools, OpenUI, preview, stale revisions and two-way REST visibility.');
