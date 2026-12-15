import {diffChars} from 'diff'
import {actionButton, node, trackComposition} from './controls.js'
import {changes, proposalMessage, proposalOutcome} from './chat-proposal.js'

function comparison(before, after) {
  const box = node('div', 'mu-patch-lines')
  const parts = before.length + after.length <= 8192 && diffChars(before, after, {maxEditLength:512})
  for (const added of [false, true]) {
    const row = node('div', added ? 'mu-added' : 'mu-removed')
    const sign = node('span', '', added ? '+' : '−')
    sign.setAttribute('aria-hidden','true')
    const text = node('div')
    row.setAttribute('aria-label', added ? '修改后' : '原文')
    if (added && !after) text.append(node('em','','删除此段'))
    else if (!added && !before) text.append(node('em','','新增段落'))
    else if (!parts) text.textContent = added ? after : before
    else for (const part of parts) {
      if (added ? part.removed : part.added) continue
      if (!part.added && !part.removed) {
        text.append(part.value)
        continue
      }
      const mark = node('mark','',part.value)
      // Make changes to line endings visible without altering copied text.
      if (/^[\r\n]+$/.test(part.value)) mark.dataset.ending = part.value.replace(/\r/g, '␍').replace(/\n/g, '↵')
      text.append(mark)
    }
    row.append(sign, text)
    box.append(row)
  }
  return box
}

export function chatDiff(app, proposal, manualMessage) {
  const modern = proposal.intent === 'propose'
  const {spaceId, proposalId} = proposal
  const {path, revision, before, after, quoteStart, summary, comments} = proposal
  const caps = app.getHostCapabilities() || {}
  const box = node('section','mu-patch')
  const actions = node('footer')
  const status = node('span')
  status.setAttribute('role','status')
  const initialStatus = !caps.serverTools ? '仅供审阅 · 当前对话无法写入'
    : comments?.length ? `关联 ${comments.length} 条批注` : ''
  const accept = actionButton(quoteStart ? '接受' : '接受全文', null, save)
  const skip = actionButton('拒绝', null, () => finish({decision:'rejected', message:'已拒绝，原文未改动'}))
  const revise = actionButton('请重改', null, requestChanges)
  accept.className = 'mu-accept'
  function showActions() {
    actions.replaceChildren(status)
    if (caps.message?.text || manualMessage) actions.append(revise)
    if (modern || caps.serverTools) actions.append(skip)
    if (caps.serverTools) actions.append(accept)
    status.textContent = initialStatus
  }
  showActions()
  const rows = changes(proposal)
  const content = node('div','mu-patch-content')
  for (const row of rows) {
    if (row.line) content.append(node('div','mu-patch-location', `全文 · 第 ${row.line} 行`))
    content.append(comparison(row.before, row.after))
  }
  box.append(content, actions)

  function finish({decision, message, newRevision, settled}) {
    if (!box.isConnected) return
    manualMessage?.('')
    status.textContent = message
    actions.replaceChildren(status)
    box.removeAttribute('aria-busy')
    if (caps.updateModelContext?.text) {
      const payload = {
        tool:modern ? 'mu_propose' : 'propose_edit', path, spaceId, proposalId, revision, quoteStart, summary, decision, newRevision,
        ...(comments?.length ? {comments} : {}),
        ...(settled?.length ? {settled} : {}),
      }
      Promise.resolve().then(() => app.updateModelContext({content:[{type:'text', text:JSON.stringify(payload)}]})).catch(() => {})
    }
  }

  async function save() {
    if (!accept.isConnected || accept.disabled) return
    accept.disabled = revise.disabled = skip.disabled = true
    box.setAttribute('aria-busy','true')
    accept.textContent = '写入中…'
    let result
    try {
      const args = {path, revision, before, after, quoteStart, summary}
      if (comments?.length) args.comments = comments
      result = await app.callServerTool(modern
        ? {name:'mu_apply_proposal', arguments:{proposalId, confirmed:true}}
        : {name:'mu_accept_edit', arguments:args})
    } catch {
      // A transport error does not mean the transaction failed. Never replay it.
    }
    finish(proposalOutcome(proposal, result))
  }

  function requestChanges() {
    const input = node('input')
    input.placeholder = '希望怎么改？'
    input.setAttribute('aria-label','修改意见')
    input.maxLength = 2000
    const composing = trackComposition(input)
    const close = () => {
      showActions()
      manualMessage?.('')
      revise.focus()
    }
    const cancel = actionButton('取消', null, close)
    const send = actionButton(caps.message?.text ? '发送' : '生成消息', null, async () => {
      if (!send.isConnected || send.disabled || composing() || !input.value.trim()) return
      const text = proposalMessage(proposal, input.value.trim())
      if (!caps.message?.text) return manualMessage(text)
      input.disabled = send.disabled = cancel.disabled = true
      try {
        const result = await app.sendMessage({role:'user',content:[{type:'text',text}]})
        if (!result.isError) return finish({decision:'revise', message:'已请助手重改，原文未改动'})
      } catch { /* keep the reader’s feedback */ }
      if (!input.isConnected) return
      input.disabled = send.disabled = cancel.disabled = false
      status.textContent = '发送失败'
      manualMessage?.(text)
    })
    send.className = 'mu-accept'
    input.oninput = () => manualMessage?.('')
    input.onkeydown = e => {
      if (composing(e) || e.repeat) return
      if (e.key === 'Enter') send.click()
      else if (e.key === 'Escape' && !cancel.disabled) close()
    }
    status.textContent = ''
    actions.replaceChildren(input, status, cancel, send)
    input.focus()
  }
  return box
}
