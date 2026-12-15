import assert from 'node:assert/strict'
import test from 'node:test'
import {createPickerState} from './mcp-picker-state.js'

const options = [
  {id:'a', label:'路线', path:'散步.md', revision:'rev1'},
  {id:'b', label:'开头', spaceId:'draft', revision:'rev2', quote:'🌧\r\n石桥', quoteStart:8},
  {id:'c', label:'反馈', spaceId:'draft', revision:'rev2', comment:{id:'c1', version:3}},
  {id:'d', label:'未选材料', path:'未选.md', revision:'private'},
]
const caps = {serverTools:{}, message:{text:{}}}
function fixture(data = {}, capabilities = caps) {
  const calls = [], messages = []
  const app = {
    getHostCapabilities:() => capabilities,
    async callServerTool(request) {
      calls.push(request)
      const {selectionId, ids, targetId} = request.arguments
      return {structuredContent:{selectionId, options:ids.map(id => options.find(o => o.id === id)), targetId}}
    },
    async sendMessage(message) {
      messages.push(message)
      return {}
    },
  }
  const state = createPickerState(app, {options, selectionId:'card', ...data})
  return {state, app, calls, messages}
}

test('multiple selection requires an explicit target and only sends ordered, verified options', async () => {
  const {state, calls, messages} = fixture({multiple:true, requireTarget:true})
  state.toggle('a')
  state.toggle('b')
  state.toggle('c')
  state.target('d')
  await state.confirm()
  assert.equal(calls.length, 0)
  state.target('a')
  state.target('b')
  state.toggle('b')
  assert.equal(state.targetId, undefined)
  assert.equal(state.ready(), false)
  state.toggle('b')
  state.target('c')
  state.move('b', -1)
  state.move('a', -1)
  state.move('c', 1)
  await state.confirm()
  assert.deepEqual(calls, [{name:'mu_confirm_selection', arguments:{selectionId:'card', ids:['a','b','c'], targetId:'c'}}])
  assert.equal(messages.length, 1)
  assert.equal(messages[0].role, 'user')
  const [intro, payload] = messages[0].content[0].text.split('\n')
  assert.match(intro, /只读/)
  assert.deepEqual(JSON.parse(payload), {selectionId:'card', options:options.slice(0,3), targetId:'c'})
  assert.equal(state.phase, 'sent')
})

test('single choice replaces the preceding one and assigns a target only when requested', async () => {
  for (const requireTarget of [false, true]) {
    const {state, calls} = fixture({requireTarget})
    state.toggle('a')
    state.toggle('b')
    state.target('b')
    await state.confirm()
    assert.deepEqual(calls[0].arguments, {selectionId:'card', ids:['b'], ...(requireTarget ? {targetId:'b'} : {})})
  }
})

test('empty, duplicate, unknown and cancelled choices cannot be submitted', async () => {
  for (const items of [[], [options[0], options[0]], [null], options]) {
    const {state, calls} = fixture({options:items})
    state.toggle('unknown')
    await state.confirm()
    state.toggle('a')
    if (items !== options) assert.equal(state.ready(), false)
    state.cancel()
    await state.confirm()
    assert.equal(state.phase, 'cancelled')
    assert.deepEqual(calls, [])
  }
})

test('repeated confirmation cannot race checks or replay a sent message', async () => {
  const {state, calls, messages} = fixture()
  state.toggle('a')
  const first = state.confirm()
  assert.equal(state.phase, 'checking')
  state.toggle('b')
  state.cancel()
  const duplicate = state.confirm()
  await Promise.resolve()
  assert.equal(state.phase, 'sending')
  await Promise.all([first, duplicate, state.confirm()])
  await state.confirm()
  assert.equal(calls.length, 1)
  assert.equal(messages.length, 1)
  assert.deepEqual(state.selected, [options[0]])
})

test('a disposed card cannot forward a late validation result', async () => {
  const {state, messages} = fixture()
  state.toggle('a')
  const check = state.confirm()
  state.destroy()
  await check
  assert.deepEqual(messages, [])
  assert.equal(state.phase, 'closed')
})

test('stale, partial and mismatched checks cannot trigger a message', async () => {
  for (const result of [
    {isError:true, content:[{text:'selected document changed'}]},
    {structuredContent:{selectionId:'card', options:[]}},
    {structuredContent:{selectionId:'other', options:[options[0]]}},
    {structuredContent:{selectionId:'card', options:[options[0]], targetId:'a'}},
    {structuredContent:{selectionId:'card', options:[{...options[0], path:'other.md'}]}},
    {structuredContent:{selectionId:'card', options:[{...options[0], revision:'new'}]}},
  ]) {
    const {state, app, messages} = fixture()
    app.callServerTool = async () => result
    state.toggle('a')
    await state.confirm()
    assert.equal(state.phase, 'failed')
    assert.deepEqual(messages, [])
    if (result.isError) assert.equal(state.manual, '')
  }
})

test('manual fallback cannot silently submit or disclose unselected options', async () => {
  for (const capabilities of [{message:{text:{}}}, {serverTools:{}}, {}]) {
    const {state, calls, messages} = fixture({}, {...capabilities, updateModelContext:{text:{}}})
    state.toggle('a')
    await state.confirm()
    await state.confirm()
    assert.equal(state.phase, 'manual')
    assert.equal(calls.length, capabilities.serverTools ? 1 : 0)
    assert.equal(state.manual.includes('版本尚未校验'), !capabilities.serverTools)
    assert.doesNotMatch(state.manual, /未选/)
    assert.deepEqual(messages, [])
    state.toggle('b')
    assert.equal(state.manual, '')
  }
})

test('transport failures preserve choices and only explicit retries revalidate and send', async () => {
  const {state, app, calls, messages} = fixture()
  const check = app.callServerTool, send = app.sendMessage
  state.toggle('a')
  app.callServerTool = async () => { throw Error() }
  await state.confirm()
  assert.match(state.manual, /版本尚未校验/)
  assert.equal(messages.length, 0)
  app.callServerTool = check
  app.sendMessage = async () => ({isError:true})
  await state.confirm()
  assert.match(state.status, /拒绝/)
  assert.doesNotMatch(state.manual, /版本尚未校验/)
  app.sendMessage = async () => { throw Error() }
  await state.confirm()
  assert.match(state.status, /检查对话/)
  assert.deepEqual(state.selected, [options[0]])
  app.sendMessage = send
  await state.confirm()
  assert.equal(calls.length, 3)
  assert.equal(messages.length, 1)
  assert.equal(state.phase, 'sent')
  assert.equal(state.manual, '')
})
