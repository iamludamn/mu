import assert from 'node:assert/strict'
import test from 'node:test'
import {createSpaceSession, manualSpaceMessage, spaceMessage} from './mcp-space-session.js'

const original = {spaceId:'one', revision:'r1', markdown:'大纲'}
const ok = structuredContent => ({structuredContent})
const latest = {...original, revision:'r2', markdown:'新大纲'}
const stale = {isError:true, content:[{text:'draft changed'}]}

function editor(...responses) {
  const calls = [], lifetime = new AbortController()
  const messages = []
  const app = {
    getHostCapabilities:() => ({serverTools:{}, message:{text:{}}}),
    async sendMessage(request) {
      messages.push(JSON.parse(request.content[0].text.split('\n').at(-1)))
      return {}
    },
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
  return {app, session, calls, messages, note, lifetime}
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

test('an explicit send submits the clicked snapshot once while further typing stays local', async () => {
  const slow = Promise.withResolvers()
  const {session, calls, messages, note} = editor(slow.promise, ok({...latest,revision:'r3',markdown:'续写'}))
  note.type('新大纲')
  const pending = session.send()
  assert.equal(session.writing, true)
  note.type('续写')
  await assert.rejects(session.send())
  assert.deepEqual(messages, [])
  slow.resolve(ok(latest))
  await pending
  assert.deepEqual(messages, [{space_id:'one',revision:'r2'}])
  assert.equal(note.text(),'续写')
  assert.equal(note.dirty,true)
  await session.send()
  assert.deepEqual(calls, [
    {name:'mu_space_save', arguments:{spaceId:'one',revision:'r1',markdown:'新大纲'}},
    {name:'mu_space_save', arguments:{spaceId:'one',revision:'r2',markdown:'续写'}},
  ])
  assert.equal(messages.at(-1).revision,'r3')
  assert.equal(note.dirty,false)
})

test('a denied submission never sends an older revision or retries without a click', async () => {
  const {session, calls, messages, note} = editor({isError:true}, ok(original), ok(latest))
  note.type('新大纲')
  await assert.rejects(session.send(), /未能提交正文/)
  assert.equal(note.dirty,true)
  await session.refresh()
  assert.deepEqual(messages,[])
  assert.equal(calls.length,1)
  await session.send()
  assert.deepEqual(messages, [{space_id:'one',revision:'r2'}])
  assert.deepEqual(calls.map(c => c.name), ['mu_space_save','mu_space_read','mu_space_save'])
})

test('a lost acknowledgment is reconciled before retry, even after further typing', async () => {
  const {session, calls, messages, note} = editor({isError:true}, ok(latest), ok({...latest, revision:'r3', markdown:'续写'}))
  note.type('新大纲')
  await assert.rejects(session.send())
  note.type('续写')
  await session.send()
  assert.equal(calls.at(-1).arguments.revision, 'r2')
  assert.deepEqual(messages, [{space_id:'one',revision:'r3'}])
})

test('a rejected host message keeps the text, protects it from refresh and retries without another write', async () => {
  const {app, session, calls, messages, note} = editor(ok(latest), ok(latest))
  note.type('新大纲')
  const success = app.sendMessage
  app.sendMessage = async () => ({isError:true})
  await assert.rejects(session.send(), /宿主未接受消息/)
  assert.equal(session.undelivered,true)
  await session.refresh()
  assert.equal(calls.length,1)
  assert.equal(note.text(),'新大纲')
  app.sendMessage = success
  await session.send()
  assert.equal(session.undelivered,false)
  assert.deepEqual(messages, [{space_id:'one',revision:'r2'}])
  assert.deepEqual(calls.map(c => c.name), ['mu_space_save','mu_space_read'])
})

test('a delayed host confirmation gets five minutes, and a timeout never replays the message', async () => {
  const {app, session, calls, note} = editor(ok(latest))
  const confirmation = Promise.withResolvers()
  const attempts = []
  app.sendMessage = (message, options) => {
    attempts.push({message, options})
    return confirmation.promise
  }
  note.type('新大纲')
  const pending = session.send({passage:{quote:'大纲',quoteStart:2,body:'改成目录'}})
  await new Promise(resolve => setImmediate(resolve))
  assert.equal(session.writing, true)
  assert.equal(attempts[0].options.timeout, 300_000)
  assert.match(attempts[0].message.content[0].text, /改成目录/)
  await assert.rejects(session.send())
  confirmation.reject(Error('Request timeout'))
  await assert.rejects(pending, /先查看对话，避免重复发送/)
  await session.refresh()
  assert.equal(session.undelivered, true)
  assert.equal(note.text(), '新大纲')
  assert.equal(attempts.length, 1)
  assert.equal(calls.length, 1)
})

test('hosts lacking either capability require manual handoff without writing', async () => {
  for (const caps of [{serverTools:{}},{message:{text:{}}}]) {
    const {app, session, calls, messages, note} = editor()
    app.getHostCapabilities = () => caps
    note.type('最新正文')
    await assert.rejects(session.send(), /不支持直接发送/)
    assert.deepEqual(calls,[])
    assert.deepEqual(messages,[])
    assert.equal(note.dirty,true)
    assert.match(manualSpaceMessage({spaceId:original.spaceId,markdown:note.text()}), /最新正文/)
  }
})

test('conflicts retain local text and never send the remote version in its place', async () => {
  const {note, calls, messages, session} = editor(stale, ok(latest))
  note.type('本地编辑')
  await assert.rejects(session.send(), /别处更新/)
  assert.equal(session.conflict.markdown,'新大纲')
  await assert.rejects(session.send())
  assert.equal(note.text(),'本地编辑')
  assert.equal(calls.length,2)
  assert.deepEqual(messages,[])
  session.discard()
  assert.equal(note.text(),'新大纲')
  assert.equal(note.dirty,false)
})

test('selection comments cannot submit edits, unchanged body and comments need only a version check', async () => {
  const event = {id:'c', kind:'comment', author:'user', version:1, body:'补充'}
  const {session, calls, messages, note} = editor(ok({revision:'r2', event}), ok({...original, revision:'r2',events:[event]}))
  const input = {quote:'大纲',quoteStart:1,body:'补充'}
  note.type('大纲不提交')
  await assert.rejects(session.comment({...input, quoteStart:3, quote:'不提交'}), /无法单独保存/)
  assert.equal(calls.length,0)
  await session.comment(input)
  assert.equal(note.text(),'大纲不提交')
  assert.deepEqual(calls.map(c=>c.name), ['mu_space_comment'])
  note.type(original.markdown)
  await session.send({comments:[event]})
  assert.deepEqual(calls.map(c=>c.name), ['mu_space_comment','mu_space_read'])
  assert.deepEqual(messages, [{space_id:'one',revision:'r2',comments:[{id:'c',version:1}]}])
})

test('teardown during approval cannot initiate a user message afterwards', async () => {
  const pending = Promise.withResolvers()
  const {session, messages, lifetime, note} = editor(pending.promise)
  note.type('新大纲')
  const sending = session.send()
  lifetime.abort()
  pending.resolve(ok(latest))
  await assert.rejects(sending)
  assert.deepEqual(messages,[])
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
