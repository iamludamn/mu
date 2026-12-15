import assert from 'node:assert/strict'
import test from 'node:test'
import {createSpaceSession, spaceMessage} from './mcp-space-session.js'

const original = {spaceId:'one', revision:'r1', markdown:'大纲'}
const ok = structuredContent => ({structuredContent})
const latest = {...original, revision:'r2', markdown:'新大纲'}
const stale = {isError:true, content:[{text:'draft changed'}]}

function editor(...responses) {
  const calls = [], lifetime = new AbortController()
  const app = {
    callServerTool(req) {
      calls.push(req)
      return responses.shift()
    },
  }
  const doc = {value:original.markdown}
  const note = {
    clean:doc, baseline:doc.value, view:{state:{doc}},
    get dirty() { return this.view.state.doc !== this.clean },
    get canReload() { return !this.dirty && !this.view.compositionStarted },
    text() { return this.view.state.doc.value },
    type(value) { this.view.state.doc = {value} },
    applyRemote(value) {
      this.type(value)
      this.clean = this.view.state.doc
      this.baseline = value
    },
  }
  const session = createSpaceSession({app, note, data:original, signal:lifetime.signal, updated() {}})
  return {session, calls, note, lifetime}
}

test('hydrate private comments first and check the revision for subsequent reads', async () => {
  const events = [{kind:'comment', author:'user', id:'private'}]
  const {calls, session, note} = editor(ok({...original, events}), ok(latest))
  await session.refresh()
  assert.deepEqual(session.events, events)
  assert.deepEqual(calls[0].arguments, {spaceId:'one'})
  await session.refresh()
  assert.deepEqual(calls[1].arguments, {spaceId:'one',knownRevision:'r1'})
  assert.equal(note.text(), '新大纲')
})

test('a slow read cannot overwrite typing, IME composition or a newer read', async () => {
  const slow = Promise.withResolvers()
  const {session, note} = editor(ok(latest), ok(latest), slow.promise, ok({...latest, revision:'r3', markdown:'第三版'}))
  const first = session.refresh()
  note.view.compositionStarted = true
  await first
  assert.equal(note.text(), '大纲')
  note.view.compositionStarted = false
  const second = session.refresh()
  note.type('用户输入')
  await second
  assert.equal(note.text(), '用户输入')
  note.applyRemote('大纲')
  const third = session.refresh()
  await session.refresh()
  slow.resolve(ok(latest))
  await third
  assert.equal(note.text(), '第三版')
})

test('delayed approval only syncs the chosen snapshot and leaves subsequent edits local', async () => {
  const slow = Promise.withResolvers()
  const {note, calls, session} = editor(slow.promise, ok({...latest,revision:'r3',markdown:'续写'}))
  note.type('新大纲')
  const first = session.flush()
  note.type('续写')
  const second = session.flush()
  assert.equal(calls.length,1)
  slow.resolve(ok(latest))
  await Promise.all([first, second])
  assert.equal(calls.length,1)
  assert.equal(note.text(),'续写')
  assert.equal(note.dirty,true)
  await session.flush()
  assert.deepEqual(calls, [
    {name:'mu_space_save', arguments:{spaceId:'one',revision:'r1',markdown:'新大纲'}},
    {name:'mu_space_save', arguments:{spaceId:'one',revision:'r2',markdown:'续写'}},
  ])
  assert.equal(note.baseline, '续写')
  assert.equal(note.dirty, false)
})

test('a denied pending sync blocks publishing and retains all later typing without retry', async () => {
  const slow = Promise.withResolvers()
  const {note, calls, session} = editor(slow.promise)
  note.type('待批准')
  const pending = session.publish('副本.md')
  assert.equal(session.writing,true)
  note.type('审批时继续输入')
  slow.resolve({isError:true,content:[{text:'denied'}]})
  await assert.rejects(pending,/已取消/)
  assert.equal(session.writing,false)
  assert.equal(note.dirty,true)
  assert.equal(note.text(),'审批时继续输入')
  await session.refresh()
  await assert.rejects(session.flush())
  assert.deepEqual(calls.map(c=>c.name),['mu_space_save'])
})

test('conflicts retain local text and block handoff and publishing until resolved', async () => {
  const {note, calls, session} = editor(stale, ok(latest))
  note.type('本地编辑')
  await assert.rejects(session.flush())
  assert.equal(session.conflict.markdown,'新大纲')
  await assert.rejects(session.verify())
  await assert.rejects(session.publish('副本.md'))
  assert.equal(note.text(),'本地编辑')
  assert.equal(calls.length,2)
  session.discard()
  assert.equal(note.text(),'新大纲')
  assert.equal(note.dirty,false)
})

test('a lost save acknowledgment requires an explicit retry and a read before writing', async () => {
  const {note, calls, session} = editor({isError:true}, ok(latest))
  note.type('新大纲')
  await assert.rejects(session.flush())
  await assert.rejects(session.flush())
  assert.equal(calls.length,1)
  await session.retry()
  assert.equal(note.dirty,false)
  assert.deepEqual(calls.map(c => c.name), ['mu_space_save','mu_space_read'])
})

test('handoff checks for concurrent changes, even if typing starts during verification', async () => {
  const slow = Promise.withResolvers()
  const {session, note} = editor(ok(latest), slow.promise)
  await assert.rejects(session.verify(), /新版/)
  assert.equal(note.text(),'新大纲')
  const request = session.verify()
  await Promise.resolve()
  note.type('修改')
  slow.resolve(ok({...latest, unchanged:true}))
  await assert.rejects(request, /变化/)
})

test('a comment advances the space revision, publishing a copy never changes the save target', async () => {
  const event = {id:'c', kind:'comment', author:'user', version:1, body:'补充'}
  const {session, calls, note} = editor(ok({revision:'r2', event}), ok({...original, revision:'r2',events:[event]}),
    ok({path:'副本.md',revision:'note'}), ok({...latest,revision:'r3'}))
  await session.comment({quote:'大纲',quoteStart:1,body:'补充'})
  assert.deepEqual(session.events,[event])
  await session.publish('副本.md')
  assert.deepEqual(calls[2], {name:'mu_space_publish',arguments:{spaceId:'one',revision:'r2',path:'副本.md',confirmed:true}})
  note.type('新大纲')
  await session.flush()
  assert.deepEqual(calls[3], {name:'mu_space_save',arguments:{spaceId:'one',revision:'r2',markdown:'新大纲'}})
})

test('handoff sends only selected refs, immediate rewrite sends exact raw positions', () => {
  const payload = value => JSON.parse(spaceMessage(value).split('\n').at(-1))
  const {spaceId,revision} = original
  assert.deepEqual(payload({...original,comments:[{id:'c',body:'private',quote:'one'}]}),
    {space_id:spaceId,revision,comments:[{id:'c',version:0}]})
  const passage = {quote:'🌦\r\n桥', quoteStart:7, body:'扩写'}
  assert.deepEqual(payload({...original,passage}),
    {space_id:spaceId,revision,quote:passage.quote,quote_start:7,feedback:'扩写'})
})
