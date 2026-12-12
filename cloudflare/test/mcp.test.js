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
  assert.deepEqual(writes, [[name, revision, 'AB']]);
});
