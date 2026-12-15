import test from 'node:test';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {browserSpaceAccess, createBrowserSync} from './browser-sync.js';

const hash = text => createHash('sha256').update(text).digest('hex');

function notebook(t) {
  const path = '测试.md', checkpoint = new Map(), files = new Map([[path, 'local']]);
  const remote = new Map([[path, 'cloud']]);
  let workspace = 'notebook-a', writes = 0, drop = false, outdated;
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
    if (url.pathname === '/v1/notes') {
      const snapshot = outdated || remote;
      outdated = undefined;
      return Response.json({workspace, notes:Object.fromEntries([...snapshot].map(([p, text]) => [p, hash(text)]))});
    }
    assert.equal(options.headers['Mu-Workspace'], workspace);
    if (options.method === 'GET') return new Response(remote.get(name));
    if (remote.has(name) && options.headers['If-Match'] !== '"' + hash(remote.get(name)) + '"') {
      return new Response(null, {status:412});
    }
    if (remote.has(name)) assert.ok(options.headers['If-Match']);
    else assert.equal(options.headers['If-None-Match'], '*');
    if (options.method === 'DELETE') remote.delete(name);
    else remote.set(name, new TextDecoder().decode(options.body));
    writes++;
    if (drop) { drop = false; throw Error('Lost write response'); }
    return new Response(null, {status:204});
  });
  // Node releases before 24 lack Web Locks. These calls use one isolated client.
  if (!navigator.locks) t.mock.getter(globalThis, 'navigator', () => ({locks:{request:(_key, fn) => fn()}}));
  return {files, remote, localRPC, get writes() { return writes; },
    staleManifest(snapshot) { outdated = snapshot; }, dropResponse() { drop = true; }, changeWorkspace() { workspace = 'different-notebook'; }};
}

for (const scenario of ['continue', 'undo', 'late commit', 'delete and recreate', 'other writer']) {
  test('lost response and reload • ' + scenario, async t => {
    const fixture = notebook(t), {files, remote, localRPC} = fixture;
    const path = '测试.md';
    files.set(path, 'cloud');
    const sync = createBrowserSync(localRPC);
    await sync.connect({URL:'https://mu.test', Token:'test'});
    const original = new Map(remote);
    if (scenario === 'delete and recreate') files.delete(path);
    else files.set(path, 'cloud 一');
    fixture.dropResponse();
    await assert.rejects(sync.sync(), /Lost write response/);
    const latest = ['undo', 'delete and recreate'].includes(scenario) ? 'cloud' : 'cloud 一二';
    files.set(path, latest);
    if (scenario === 'late commit') {
      fixture.staleManifest(original);
      await assert.rejects(createBrowserSync(localRPC).sync(), /412/);
    }
    if (scenario === 'other writer') remote.set(path, 'external');
    await createBrowserSync(localRPC).sync();
    if (scenario === 'other writer') {
      assert.equal(files.get(path), 'external');
      assert.deepEqual([...files.values()].sort(), [latest, 'external']);
    } else assert.deepEqual([...files], [[path, latest]]);
    assert.deepEqual([...remote], [...files]);
  });
}

test('sync preserves both concurrent edits and rejects a changed cloud workspace', async t => {
  const path = '测试.md', fixture = notebook(t), {files, remote, localRPC} = fixture;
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
  const before = fixture.writes;
  fixture.changeWorkspace();
  files.delete(path);
  await assert.rejects(reloaded.sync(), /different notebook/);
  assert.match((await reloaded.status()).Notice, /different notebook/);
  assert.equal(fixture.writes, before);
  assert.equal(remote.get(path), '新内容\r\n');
});

function webSpace(t, fetch, target = {spaceId:'one'}) {
  globalThis.location = new URL('https://mu.test/app/#space=one&url=https://untrusted.invalid&token=ignored');
  t.after(() => { delete globalThis.location; });
  t.mock.method(globalThis, 'fetch', fetch);
  const config = {URL:'https://mu.test', Workspace:'book', Token:'test-secret'};
  const access = browserSpaceAccess(async (op, data) => {
    assert.equal(op, 'sync.get');
    assert.deepEqual(data, {key:'connection'});
    return config;
  }, target);
  return {access, config};
}

test('web space reads only the active same-origin connection and stops on disconnect', async t => {
  let calls = 0;
  const {access, config} = webSpace(t, async (url, options) => {
    calls++;
    assert.equal(url, 'https://mu.test/v1/space?space_id=one&known_revision=r1');
    assert.equal(options.method, 'GET');
    assert.equal(options.headers.Authorization, 'Bearer test-secret');
    assert.equal(options.headers['Mu-Workspace'], 'book');
    assert.equal(options.redirect, 'error');
    assert.equal(options.cache, 'no-store');
    return Response.json({spaceId:'one',revision:'r1',unchanged:true});
  });
  assert.equal((await access.read('r1')).unchanged, true);
  config.URL = 'https://mu.test.example';
  await assert.rejects(access.read(), /Cloud sync/);
  config.URL = 'https://mu.test';
  delete config.Workspace;
  await assert.rejects(access.read(), /Cloud sync/);
  config.Workspace = 'book';
  delete config.Token;
  await assert.rejects(access.comment('r1', {}), /Cloud sync/);
  assert.equal(calls, 1);
});

test('web space rejects mismatched documents, missing bodies and unverified revisions', async t => {
  const data = {spaceId:'one', revision:'r2', markdown:'新正文', events:[]};
  const results = [{...data,spaceId:'other'}, {...data,markdown:null}, {...data,unchanged:true}, data];
  const {access} = webSpace(t, async () => Response.json(results.shift()));
  for (let i = 0; i < 3; i++) await assert.rejects(access.read('r1'), /Invalid document/);
  assert.deepEqual(await access.read('r1'), data);
});

test('web space comments preserve the exact version and passage without submitting the document', async t => {
  const event = {id:'c',version:1,quote:'石桥',quoteStart:11,body:'改成木桥'};
  let denied = true;
  const {access} = webSpace(t, async (url, options) => {
    assert.equal(url, 'https://mu.test/v1/space/comment');
    assert.equal(options.method, 'POST');
    assert.equal(options.headers['Content-Type'], 'application/json');
    assert.equal(options.headers['Mu-Workspace'], 'book');
    assert.deepEqual(JSON.parse(options.body), {...event, spaceId:'one',revision:'r1'});
    return denied ? new Response(null, {status:412}) : Response.json({revision:'r2',event:{...event,version:2}});
  });
  const send = () => access.comment('r1', {...event,spaceId:'other',revision:'stale',markdown:'private'});
  await assert.rejects(send(), {status:412});
  denied = false;
  assert.equal((await send()).event.version, 2);
});

test('shared note comments use the server path and independent timeline version', async t => {
  const path = '随笔/路线 #1 + 石桥&书店.md';
  const event = {id:'c',version:1,quote:'桥',quoteStart:3,body:'木桥'};
  const data = {path,revision:'r1',eventsRevision:'e2',markdown:'🌦桥',events:[event]};
  let posted = false;
  const {access} = webSpace(t, async (url, options) => {
    if (options.method === 'POST') {
      assert.deepEqual(JSON.parse(options.body), {path,revision:'r1',...event});
      posted = true;
      return Response.json({revision:'r1',event});
    }
    const query = new URL(url).searchParams;
    assert.equal(query.get('path'), path);
    assert.equal(query.has('space_id'), false);
    assert.equal(query.get('known_revision'), 'r1');
    return Response.json(query.get('known_events_revision') === 'e1' ? data
      : {path,revision:'r1',eventsRevision:'e2',unchanged:true});
  }, {path});
  await access.comment('r1',event);
  assert.equal(posted, true);
  assert.deepEqual(await access.read('r1','e1'), data);
  assert.equal((await access.read('r1','e2')).unchanged, true);
  await assert.rejects(access.read('r1','stale'), /Invalid document version/);
});
