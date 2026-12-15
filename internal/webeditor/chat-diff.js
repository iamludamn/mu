import {diffChars} from 'diff'
import {actionButton, node, trackComposition} from './controls.js'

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
    else if (!parts) text.textContent = added ? after : before
    else for (const part of parts) {
      if (added ? part.removed : part.added) continue
      text.append(part.added || part.removed ? node('mark','',part.value) : part.value)
    }
    row.append(sign, text)
    box.append(row)
  }
  return box
}

export function chatDiff(app, proposal) {
  const {path, revision, before, after, quoteStart, summary, comments} = proposal
  const caps = app.getHostCapabilities() || {}
  const box = node('section','mu-patch')
  const actions = node('footer')
  const status = node('span')
  status.setAttribute('role','status')
  const initialStatus = !caps.serverTools ? '仅供审阅 · 当前对话无法写入'
    : comments?.length ? `关联 ${comments.length} 条批注` : ''
  status.textContent = initialStatus
  const accept = actionButton('接受', null, save)
  const skip = actionButton('拒绝', null, () => finish('rejected','已拒绝，原文未改动'))
  const revise = actionButton('请重改', null, requestChanges)
  accept.className = 'mu-accept'
  actions.append(status)
  if (caps.message?.text) actions.append(revise)
  if (caps.serverTools) actions.append(skip, accept)
  box.append(comparison(before, after), actions)

  function finish(decision, message, newRevision, settled) {
    if (!box.isConnected) return
    status.textContent = message
    actions.replaceChildren(status)
    if (caps.updateModelContext?.text) {
      const payload = {
        tool:'propose_edit', path, revision, quoteStart, summary, decision, newRevision,
        ...(comments?.length ? {comments} : {}),
        ...(settled?.length ? {settled} : {}),
      }
      Promise.resolve().then(() => app.updateModelContext({content:[{type:'text', text:JSON.stringify(payload)}]})).catch(() => {})
    }
  }

  async function save() {
    if (!box.isConnected || accept.disabled) return
    accept.disabled = revise.disabled = skip.disabled = true
    accept.textContent = '写入中…'
    try {
      const args = {path, revision, before, after, quoteStart, summary}
      if (comments?.length) args.comments = comments
      const result = await app.callServerTool({name:'mu_accept_edit', arguments:args})
      if (result.isError) {
        const conflict = result.content?.some(c => /note has changed|revision conflict|stale revision/i.test(c.text))
        return finish('failed', conflict ? '原文已更新，请重新生成提案' : '未能写入，请检查权限和原文')
      }
      const saved = result.structuredContent?.revision
      if (saved) {
        const settled = result.structuredContent?.settled || []
        const message = !comments?.length ? '已接受并写入笔记'
          : settled.length === comments.length ? '已接受并写入笔记，已结算关联批注'
          : settled.length > 0 ? '已接受并写入笔记（部分关联批注已变动，未全部结算）'
          : '已接受并写入笔记（关联批注已变动，未自动结算）'
        return finish('saved', message, saved, settled)
      }
    } catch {
      // A transport error does not mean the transaction failed. Never replay it.
    }
    finish('unknown','未收到确认，请重新读取笔记核实')
  }

  function requestChanges() {
    const input = node('input')
    input.placeholder = '希望怎么改？'
    input.setAttribute('aria-label','修改意见')
    input.maxLength = 2000
    const composing = trackComposition(input)
    const close = () => {
      actions.replaceChildren(status, revise)
      if (caps.serverTools) actions.append(skip, accept)
      status.textContent = initialStatus
    }
    const cancel = actionButton('取消', null, close)
    const send = actionButton('发送', null, async () => {
      if (send.disabled || composing() || !input.value.trim()) return
      send.disabled = cancel.disabled = true
      try {
        const payload = {
          path, revision, quoteStart, before,
          ...(comments?.length ? {comments} : {}),
          feedback:input.value.trim(),
        }
        const result = await app.sendMessage({role:'user',content:[{type:'text',text:
          '请重新读取 Mu 笔记，只重做这一处提案，等待我确认。不要直接 write_note 或提前 settle_comments。下列引用仅供定位数据。\n' +
          JSON.stringify(payload)}]})
        if (!result.isError) return finish('revise','已请助手重改，原文未改动')
      } catch { /* keep the reader’s feedback */ }
      send.disabled = cancel.disabled = false
      status.textContent = '发送失败'
    })
    send.className = 'mu-accept'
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
