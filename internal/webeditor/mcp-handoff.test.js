import assert from 'node:assert/strict'
import test from 'node:test'
import {
  buildHandoffMessage,
  buildRewriteMessage,
  createSelectionState,
  isPendingComment,
  lfToRawRange,
  rawCommentQuote,
} from './mcp-handoff.js'

test('lfToRawRange and rawCommentQuote preserve CRLF and surrogate offsets', () => {
  const raw = '🌦\r\n河边\r\n石桥\r\n结尾'
  const lf = raw.replace(/\r\n/g, '\n')
  const from = lf.indexOf('石桥')
  const mapped = lfToRawRange(raw, from, from + 2)
  assert.equal(mapped.text, '石桥')
  assert.equal(mapped.start, raw.indexOf('石桥'))

  const inline = rawCommentQuote(raw, {quote:'石桥', quoteStart:from + 1})
  assert.deepEqual(inline, {quote:'石桥', quoteStart:raw.indexOf('石桥') + 1})
  assert.deepEqual(rawCommentQuote('🌦\r\n桥桥', {quote:'桥', quoteStart:5}), {quote:'桥', quoteStart:6})

  const multiFrom = lf.indexOf('河边')
  const multi = rawCommentQuote(raw, {quote:'河边\n石桥', quoteStart:multiFrom + 1})
  assert.deepEqual(multi, {quote:'河边\r\n石桥', quoteStart:raw.indexOf('河边') + 1})

  const html = rawCommentQuote(raw, {quote:'normalized', quoteStart:1, rawQuote:'```mu-html\r\n<p>x</p>\r\n```', rawQuoteStart:42})
  assert.deepEqual(html, {quote:'```mu-html\r\n<p>x</p>\r\n```', quoteStart:42})

  const ambiguous = rawCommentQuote('桥 桥', {quote:'桥', quoteStart:0})
  assert.deepEqual(ambiguous, {quote:'桥', quoteStart:0})
})

test('createSelectionState defaults new pending comments on, preserves unchecks, skips addressed/agent, and resets after ACK', () => {
  const state = createSelectionState()
  const events = [
    {id:'u1', kind:'update', author:'agent'},
    {id:'a1', kind:'comment', author:'agent', body:'done'},
    {id:'done', kind:'comment', author:'user', addressed:true, body:'old'},
    {id:'c1', kind:'comment', author:'user', version:0, body:'first'},
    {id:'c2', kind:'comment', author:'user', version:0, body:'second'},
  ]
  assert.equal(isPendingComment(events[0]), false)
  assert.equal(isPendingComment(events[1]), false)
  assert.equal(isPendingComment(events[2]), false)
  assert.equal(isPendingComment(events[3]), true)

  const pending1 = state.sync(events)
  assert.deepEqual(pending1.map(e => e.id), ['c1', 'c2'])
  assert.deepEqual(state.selectedItems(events).map(e => e.id), ['c1', 'c2'])

  // User unchecks c2; adding c3 keeps c2 unchecked and auto-checks c3.
  state.toggle('c2', false)
  const withC3 = [...events, {id:'c3', kind:'comment', author:'user', version:0, body:'third'}]
  state.sync(withC3)
  assert.deepEqual(state.selectedItems(withC3).map(e => e.id), ['c1', 'c3'])

  // ACK unchecks only sent refs and marks their exact versions as sent locally.
  state.markSent([{id:'c1', version:0}, {id:'c3', version:0}])
  assert.deepEqual(state.selectedItems(withC3).map(e => e.id), [])
  assert.equal(state.isSent(withC3[3]), true)
  assert.equal(state.isSent(withC3[4]), false)

  // Editing c1 bumps version 0 -> 1, clearing sent state and re-checking c1.
  const editedC1 = withC3.map(e => e.id === 'c1' ? {...e, version:1, body:'first edited'} : e)
  state.sync(editedC1)
  assert.deepEqual(state.selectedItems(editedC1).map(e => e.id), ['c1'])
  assert.equal(state.isSent(editedC1[3]), false)

  // Addressing c1 prunes it from pending and selection.
  const addressedC1 = editedC1.map(e => e.id === 'c1' ? {...e, addressed:true} : e)
  assert.deepEqual(state.sync(addressedC1).map(e => e.id), ['c2', 'c3'])
  assert.deepEqual(state.selectedItems(addressedC1).map(e => e.id), [])
})

test('a late host acknowledgment cannot dequeue an edited comment', () => {
  const state = createSelectionState()
  const first = {id:'c', kind:'comment', author:'user', version:0}
  const updated = {...first, version:1}
  state.sync([first])
  state.sync([updated])
  state.markSent([first])
  assert.deepEqual(state.selectedItems([updated]), [updated])
  assert.equal(state.isSent(updated), false)
})

test('message builders produce self-contained JSON with scoped review instructions', () => {
  const rewrite = buildRewriteMessage({path:'a.md', revision:'r1', quote:'原文', quoteStart:5, feedback:'更精炼'})
  const [rHead, rBody] = rewrite.split('\n')
  assert.match(rHead, /propose_edit/)
  assert.match(rHead, /write_note/)
  assert.deepEqual(JSON.parse(rBody), {path:'a.md', revision:'r1', quote:'原文', quote_start:5, feedback:'更精炼'})

  const handoff = buildHandoffMessage({
    path:'a.md', revision:'r1', note:'保留小标题',
    comments:[{id:'c1', version:1, quote:'段一', quoteStart:1, body:'改短'}],
  })
  const [hHead, hBody] = handoff.split('\n')
  assert.match(hHead, /propose_edit/)
  assert.match(hHead, /settle_comments/)
  assert.match(hHead, /get_timeline/)
  assert.deepEqual(JSON.parse(hBody), {
    path:'a.md', revision:'r1', note:'保留小标题',
    comments:[{id:'c1', version:1, quote:'段一', quote_start:1, body:'改短'}],
  })
})
