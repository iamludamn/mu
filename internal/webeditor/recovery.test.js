import assert from 'node:assert/strict';
import test from 'node:test';
import {createHash, webcrypto} from 'node:crypto';
import {createRecovery} from './recovery.js';

function workspace() {
  const values = new Map(), files = new Map(), beacons = [];
  const env = {crypto:webcrypto, localStorage:{
    get length() { return values.size; },
    getItem:key => values.get(key) ?? null, setItem:(key, value) => values.set(key, value),
    key:i => [...values.keys()][i], removeItem:key => values.delete(key),
  }, navigator:{sendBeacon:(_url, body) => { beacons.push(body); return true; }}};
  const fail = code => { throw Object.assign(Error(code), {code}); };
  async function rpc(op, data) {
    const {path, previous, text} = data, current = files.get(path);
    if (op === 'store.create') {
      if (files.has(path)) fail('exists');
      files.set(path, text);
    } else if (op === 'store.read') {
      if (!files.has(path)) fail('missing');
      return current;
    } else if (op === 'store.save') {
      if (!files.has(path)) fail('missing');
      if (current !== previous && current !== text) fail('conflict');
      files.set(path, text);
    } else throw Error('Unexpected operation: ' + op);
  }
  return {env, files, values, beacons, rpc};
}
const note = {path:'文件夹/Desk.md', dirty:true, baseline:'编辑🦊\r\nOriginal\r尾。', text:() => '编辑😀\r\nRevised\r尾。'};

test('a staged Unicode edit survives reloading and preserves exact line breaks', async () => {
  const w = workspace();
  w.files.set(note.path,note.baseline);
  const first = await createRecovery('/notes', w.rpc, w.env);
  assert.equal(first.preserve(note), true);
  assert.equal(first.preserve(note), true);
  assert.equal(w.beacons.length, 1);
  const beacon = JSON.parse(await w.beacons[0].text());
  assert.deepEqual(beacon, {Op:'store.save', Data:{path:note.path,previous:note.baseline,text:note.text()}});
  const next = await createRecovery('/notes',w.rpc,w.env);
  assert.deepEqual(await next.restore(), []);
  assert.equal(w.files.get(note.path), note.text()); assert.equal(w.values.size, 0);
});

test('an externally changed or removed note is preserved as a recoverable copy', async () => {
  for (const removed of [true,false]) {
    const w = workspace();
    if (!removed) w.files.set(note.path,'External content');
    const first = await createRecovery('/notes',w.rpc,w.env);
    first.preserve(note);
    const [[key, record]] = w.values;
    const otherWorkspace = await createRecovery('/elsewhere',w.rpc,w.env);
    await otherWorkspace.restore(); assert.equal(w.values.size, 1);
    const next = await createRecovery('/notes',w.rpc,w.env);
    const [notice] = await next.restore();
    assert.match(notice,/Recovered unsaved changes in Desk \(recovered .+\)\.md/);
    const name = notice.slice('Recovered unsaved changes in '.length);
    assert.equal(w.files.get(name),note.text());
    assert.equal(w.files.get(note.path),removed ? undefined : 'External content');
    w.values.set(key,record); await next.restore();
    assert.equal(w.values.size,0); assert.equal(w.files.size,removed ? 1 : 2);
  }
});

test('existing WASM draft uses the original patch operation', async () => {
  const w=workspace(), calls=[];
  const prefix = 'mu-draft-' + createHash('sha256').update('/notes').digest('hex') + '-';
  const edit = {Path:note.path, BaseHash:'base', ResultHash:'result', Start:4, End:8, Insert:'尾'};
  w.values.set(prefix+'OLD42', JSON.stringify({Edit:edit, Text:note.text()}));
  await (await createRecovery('/notes', async (op,data)=>calls.push([op,data]), w.env)).restore();
  assert.deepEqual(calls,[['store.savePatch',edit]]); assert.equal(w.values.size,0);
});

test('large edits use local storage; a rejected write keeps the unload prompt', async () => {
  const w=workspace(), recovery=await createRecovery('/notes',w.rpc,w.env);
  const large={...note, baseline:'a'.repeat(70000), text:()=>'a'.repeat(70000)+'x'};
  assert.equal(recovery.preserve(large),true);
  assert.equal(w.beacons.length,0);
  assert.ok([...w.values.values()][0].length < 71000);
  recovery.clear(large); assert.equal(w.values.size,0);
  w.env.localStorage.setItem=()=>{throw Error('storage full')};
  assert.equal(recovery.preserve(note),false);
});
