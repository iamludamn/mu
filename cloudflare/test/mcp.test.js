import assert from 'node:assert/strict';
import {test} from 'node:test';
import {handleMcp} from '../src/mcp.js';

test('MCP uses same-notebook share links for reads and versioned edits', async () => {
  const name = '文稿/设计 + #1.md', revision = 'a'.repeat(64);
  const path = 'https://mu.test/app/#note=文稿/设计%20%2B%20%231.md';
  const writes = [];
  const book = {
    async readNote(key) {
      assert.equal(key, name);
      return {revision, content:'A'};
    },
    async changeNote(...args) { writes.push(args); return 'b'.repeat(64); },
  };
  async function call(name, args) {
    const req = new Request('https://mu.test/mcp', {
      method:'POST', headers:{'Content-Type':'application/json', Accept:'application/json, text/event-stream'},
      body:JSON.stringify({jsonrpc:'2.0', id:1, method:'tools/call', params:{name, arguments:args}}),
    });
    const response = await handleMcp(req, book, ['notes:read', 'notes:write', 'notes:legacy']);
    return (await response.json()).result;
  }
  assert.equal((await call('read_note', {path})).structuredContent.path, name);
  assert.ok((await call('read_note', {path:path.replace('mu.test', 'other.test')})).isError);
  assert.ok((await call('write_note', {path, content:'B'})).isError);
  const result = await call('edit_note', {path, revision, operation:'append', content:'B'});
  assert.ok(!result.isError);
  const deep = 'archive/old/deep.md';
  for (const name of ['create_note', 'write_note']) {
    assert.ok((await call(name, {path:deep, content:'denied'})).isError);
  }
  assert.ok(!(await call('write_note', {path:deep, revision, content:'updated'})).isError);
  assert.ok(!(await call('create_note', {path:'archive/new.md', content:'new'})).isError);
  assert.deepEqual(writes, [[name, revision, 'AB'], [deep, revision, 'updated'], ['archive/new.md', '', 'new']]);
});

test('read scope serves only embedded guide files, without notebook calls', async () => {
  const {readFile} = await import('node:fs/promises');
  async function rpc(method, params = {}) {
    const req = new Request('https://mu.test/mcp', {
      method:'POST', headers:{'Content-Type':'application/json', Accept:'application/json, text/event-stream'},
      body:JSON.stringify({jsonrpc:'2.0', id:1, method, params}),
    });
    return (await handleMcp(req, null, ['notes:read'])).json();
  }
  const guide = file => rpc('tools/call', {name:'read_mu_html_guide', arguments:file ? {file} : {}});
  const {tools} = (await rpc('tools/list')).result;
  assert.deepEqual(tools.map(t => t.name).sort(), ['list_notes', 'read_mu_html_guide', 'read_note', 'search_notes']);
  assert.ok(tools.find(t => t.name === 'read_mu_html_guide').annotations.readOnlyHint);
  const {resources} = (await rpc('resources/list')).result;
  assert.equal(resources.length, 5);
  for (const {uri} of resources) {
    assert.ok(uri.startsWith('skill://mu-html/'));
    const file = uri.slice('skill://mu-html/'.length);
    const expected = await readFile(new URL('../../skills/mu-html/' + file, import.meta.url), 'utf8');
    assert.equal((await rpc('resources/read', {uri})).result.contents[0].text, expected);
    assert.equal((await guide(file === 'SKILL.md' ? undefined : file)).result.content[0].text, expected);
  }
  for (const file of ['../go.mod', '%2e%2e/secret', '/etc/passwd', 'constructor', 'SKILL.md?x']) {
    assert.ok((await rpc('resources/read', {uri:'skill://mu-html/' + file})).error);
    assert.ok((await guide(file)).result.isError);
  }
});
