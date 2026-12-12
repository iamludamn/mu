import test from 'node:test';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {createBrowserSync} from './browser-sync.js';

const hash = text => createHash('sha256').update(text).digest('hex');

test('sync preserves both concurrent edits and rejects a changed cloud workspace', async t => {
  const path = '测试.md', checkpoint = new Map(), files = new Map([[path, 'local']]);
  const remote = new Map([[path, 'cloud']]);
  let workspace = 'notebook-a', writes = 0;
  // The test represents independent browser and server stores. Compare-and-swap
  // checks on both sides catch unguarded writes from the reconciler.
  async function localRPC(op, data = {}) {
    switch (op) {
      case 'sync.get': return checkpoint.get(data.key);
      case 'sync.set':
        if (data.value == null) checkpoint.delete(data.key); else checkpoint.set(data.key, data.value);
        return;
      case 'sync.list':
        return Object.fromEntries([...checkpoint].filter(([k]) => k.startsWith(data.prefix))
          .map(([k, v]) => [k.slice(data.prefix.length), v]));
      case 'sync.files': return [...files].map(([Path,text]) => ({Path, Modified:hash(text)}));
      case 'store.read':
        if (!files.has(data.path)) throw Object.assign(new Error('missing'), {code:'missing'});
        return files.get(data.path);
      case 'sync.apply':
        assert.equal(files.get(data.path) ?? null, data.previous);
        if (data.text == null) files.delete(data.path); else files.set(data.path, data.text);
        return;
      default: assert.fail('Unexpected local operation ' + op);
    }
  }
  t.mock.method(globalThis, 'fetch', async (target, options) => {
    const url = new URL(target), name = url.searchParams.get('path');
    assert.equal(options.headers.Authorization, 'Bearer test');
    assert.equal(options.redirect, 'error');
    if (url.pathname === '/v1/notes') return Response.json({workspace,
      notes:Object.fromEntries([...remote].map(([p, text]) => [p, hash(text)]))});
    assert.equal(options.headers['Mu-Workspace'], workspace);
    if (options.method === 'GET') return new Response(remote.get(name));
    if (remote.has(name)) assert.equal(options.headers['If-Match'], '"' + hash(remote.get(name)) + '"');
    else assert.equal(options.headers['If-None-Match'], '*');
    if (options.method === 'DELETE') remote.delete(name);
    else remote.set(name, new TextDecoder().decode(options.body));
    writes++;
    return new Response(null, {status:204});
  });
  // Node releases before 24 lack Web Locks. These calls use one isolated client.
  if (!navigator.locks) t.mock.getter(globalThis, 'navigator', () => ({locks:{request:(_key, fn) => fn()}}));
  const sync = createBrowserSync(localRPC);
  await sync.connect({URL:'https://mu.test', Token:'test'});
  const copy = '测试 (local conflict ' + hash('local').slice(0,10) + ').md';
  assert.equal(files.get(path), 'cloud');
  assert.equal(files.get(copy), 'local');
  assert.deepEqual([...files].sort(), [...remote].sort());

  files.set(path, '新内容\r\n');
  await sync.sync();
  assert.equal(remote.get(path), '新内容\r\n');
  remote.delete(copy);
  await sync.sync();
  assert.equal(files.has(copy), false);

  const reloaded = createBrowserSync(localRPC);
  await reloaded.sync();
  const before = writes;
  workspace = 'different-notebook';
  files.delete(path);
  await assert.rejects(reloaded.sync(), /different notebook/);
  assert.match((await reloaded.status()).Notice, /different notebook/);
  assert.equal(writes, before);
  assert.equal(remote.get(path), '新内容\r\n');
});
