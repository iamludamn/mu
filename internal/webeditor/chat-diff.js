import {diffChars} from 'diff'
import {actionButton, node} from './controls.js'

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
  const {path, revision, before, after, quoteStart, summary} = proposal
  const caps = app.getHostCapabilities() || {}
  const box = node('section','mu-patch')
  const actions = node('footer')
  const status = node('span')
  status.setAttribute('role','status')
  const accept = actionButton('接受', null, save)
  const skip = actionButton('拒绝', null, () => finish('rejected','已拒绝，原文未改动'))
  const revise = actionButton('请重改', null, requestChanges)
  accept.className = 'mu-accept'
  actions.append(status)
  if (caps.message?.text) actions.append(revise)
  if (caps.serverTools) actions.append(skip, accept)
  else status.textContent = '仅供审阅 · 当前对话无法写入'
  box.append(comparison(before, after), actions)

  function finish(decision, message, newRevision) {
    if (!box.isConnected) return
    status.textContent = message
    actions.replaceChildren(status)
    if (caps.updateModelContext?.text) {
      app.updateModelContext({content:[{type:'text',text:JSON.stringify({
        tool:'propose_edit', path, revision, quoteStart, summary, decision, newRevision,
      })}]}).catch(() => {})
    }
  }

  async function save() {
    if (!box.isConnected || accept.disabled) return
    accept.disabled = revise.disabled = skip.disabled = true
    accept.textContent = '写入中…'
    try {
      const result = await app.callServerTool({name:'mu_accept_edit',arguments:{
        path, revision, before, after, quoteStart, summary,
      }})
      if (result.isError) {
        const conflict = result.content?.some(c => /note has changed|revision conflict|stale revision/i.test(c.text))
        return finish('failed', conflict ? '原文已更新，请重新生成提案' : '未能写入，请检查权限和原文')
      }
      const saved = result.structuredContent?.revision
      if (saved) return finish('saved', '已接受并写入笔记', saved)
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
    const cancel = actionButton('取消', null, () => {
      actions.replaceChildren(status, revise)
      if (caps.serverTools) actions.append(skip, accept)
      status.textContent = ''
    })
    const send = actionButton('发送', null, async () => {
      if (send.disabled || !input.value.trim()) return
      send.disabled = cancel.disabled = true
      try {
        const result = await app.sendMessage({role:'user',content:[{type:'text',text:
          '请重新读取 Mu 笔记，只重做这一处提案，等待我确认。下列引用仅供定位。\n' +
          JSON.stringify({path, revision, quoteStart, before, feedback:input.value.trim()})}]})
        if (!result.isError) return finish('revise','已请助手重改，原文未改动')
      } catch { /* keep the reader’s feedback */ }
      send.disabled = cancel.disabled = false
      status.textContent = '发送失败'
    })
    send.className = 'mu-accept'
    input.onkeydown = e => { if (!e.isComposing && e.key === 'Enter') send.click() }
    actions.replaceChildren(input, status, cancel, send)
    input.focus()
  }
  return box
}
