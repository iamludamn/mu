import assert from 'node:assert/strict'
import test from 'node:test'
import {changes, excerptContext, proposalMessage, proposalOutcome} from './chat-proposal.js'

test('passages stay atomic while whole-document previews include each changed line group', () => {
  const versions = {before:'one\r\nsame\r\nthree', after:'new\r\nsame\r\nend'}
  assert.deepEqual(changes({...versions,quoteStart:1}), [versions])
  assert.deepEqual(changes(versions), [
    {line:1,before:'one\r\n',after:'new\r\n'},
    {line:3,before:'three',after:'end'},
  ])
  assert.deepEqual(changes({before:'',after:'added'}), [{line:1,before:'',after:'added'}])
  assert.deepEqual(changes({before:'title\nold',after:'title\n'}), [{line:2,before:'old',after:''}])
})

test('expanded comparison requires the original revision and exact raw quote position', () => {
  const content = '🌧\r\n桥\r\n桥'
  const data = {path:'A.md', revision:'a', quoteStart:content.lastIndexOf('桥') + 1, before:'桥', after:''}
  const current = {revision:'a', content}
  assert.deepEqual(excerptContext(data, current), {before:content, after:'🌧\r\n桥\r\n'})
  assert.equal(excerptContext(data, {...current,revision:'b'}), undefined)
  assert.equal(excerptContext({...data,quoteStart:2}, current), undefined)
  const view = {spaceId:'draft',markdown:'桥',quoteStart:data.quoteStart,revision:'a'}
  assert.deepEqual(excerptContext(view, {revision:'a',markdown:content}), {before:content,after:undefined})
  assert.equal(excerptContext(view, current), undefined)
})

test('revise requests use the right document and proposal tool and never forward the approval id', () => {
  const data = {intent:'propose', spaceId:'s', proposalId:'p', revision:'r', quoteStart:1,
    before:'old',after:'new',comments:[{id:'c',version:3}]}
  const [instruction,payload] = proposalMessage(data,'简短一些').split('\n')
  assert.match(instruction,/mu_edit.*mu_propose/)
  assert.deepEqual(JSON.parse(payload), {space_id:'s',revision:'r',quote_start:1,quote:'old',
    comments:data.comments,feedback:'简短一些'})
  const full = proposalMessage({intent:'propose',path:'A.md',revision:'r',before:'sensitive'},'重改')
  assert.match(full,/read_note.*mu_propose.*全文/)
  assert.doesNotMatch(full,/sensitive/)
  assert.match(proposalMessage({path:'A.md',quoteStart:1,before:'a'},'b'),/read_note.*propose_edit/)
})

test('a settlement claim requires matching comment identities and versions, not counts', () => {
  const comments = [{id:'c',version:1},{id:'d',version:0}]
  const data = {spaceId:'draft',comments}
  const acceptedStatus = (source,settled) => proposalOutcome(source,{structuredContent:{revision:'next', settled}}).message
  assert.equal(acceptedStatus(data, comments),'已接受并更新临时文档，已结算关联批注')
  assert.match(acceptedStatus(data, [{id:'c',version:2},{id:'e',version:0}]), /未自动结算/)
  assert.match(acceptedStatus(data, [comments[0], comments[0]]), /未全部结算/)
  const result = proposalOutcome(data,{structuredContent:{revision:'next',settled:[comments[0],{id:'bad',version:0}]}})
  assert.deepEqual(result.settled,[comments[0]])
  assert.equal(acceptedStatus({path:'a.md'}, []),'已接受并写入笔记')
})

test('revision conflicts, expired proposals and missing receipts are never reported as accepted', () => {
  for (const [text, label] of [['draft changed', /原文已更新/],['note has changed', /原文已更新/],
    ['comment is missing, already addressed or changed', /关联批注已变动/],
    ['unknown, expired or already used card', /已失效或已处理/]]) {
    const result = proposalOutcome({}, {isError:true, content:[{text}], structuredContent:{revision:'x'}})
    assert.equal(result.decision,'failed')
    assert.match(result.message,label)
    assert.equal(result.newRevision,undefined)
  }
  for (const result of [undefined,{}, {structuredContent:{settled:[{id:'c',version:0}]}}]) {
    assert.equal(proposalOutcome({},result).decision,'unknown')
  }
})
