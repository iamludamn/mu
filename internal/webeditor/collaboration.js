import { StateEffect, StateField } from '@codemirror/state'
import { Decoration, EditorView } from '@codemirror/view'
import { icon, trackComposition } from './controls.js'
import { htmlPreviewRange } from './markdown-html.js'
import { createSelectionState, isPendingComment, lfToRawRange } from './mcp-handoff.js'
import { reviewView } from './review-view.js'
import './collaboration.css'

const setMarks = StateEffect.define()
// Keep mapped source ranges only. Injecting a mark into the content DOM
// can split a flex cell or wrap a Markdown widget and change its layout.
export const commentRanges = StateField.define({
  create: () => Decoration.none,
  update(value, tr) {
    const effect = tr.effects.find(effect => effect.is(setMarks))
    return effect ? effect.value : value.map(tr.changes)
  },
})
const highlight = Decoration.mark({})
const located = Decoration.mark({located:true})

// A block comment quotes the actual Markdown, including its line endings,
// so an MCP reader can slice the returned text at the supplied UTF-16 offset.
// The CodeMirror view represents every line break as one character.
const htmlQuote = quote => /^ {0,3}(`{3,}|~{3,})mu-html\s/.test(quote) &&
  /[\r\n] *(`{3,}|~{3,})[ \t]*$/.test(quote)

function blockSource(raw, doc, from, to) {
  const first = doc.lineAt(from).number, last = doc.lineAt(to).number
  const lines = raw.split(/(?<=\n)|(?<=\r)(?!\n)/)
  const start = lines.slice(0, first - 1).join('').length
  return {quoteStart:start + 1, quote:lines.slice(first - 1, last).join('').replace(/(?:\r\n?|\n)$/, '')}
}

function quoteOffset(text, event) {
  if (!event.quote) return -1
  const at = event.quoteStart - 1
  if (at >= 0 && text.startsWith(event.quote, at)) return at
  // A changed duplicate must never inherit another block's discussion.
  if (at >= 0 && htmlQuote(event.quote)) return -1
  const first = text.indexOf(event.quote)
  return first === text.lastIndexOf(event.quote) ? first : -1
}

const openComment = e => e.kind === 'comment' && e.author === 'user' && !e.read && !e.addressed

function tag(name, text, className) {
  const node = document.createElement(name)
  if (text != null) node.textContent = text
  if (className) node.className = className
  return node
}

function button(label, run) {
  const node = tag('button', label)
  node.type = 'button'
  node.onclick = run
  return node
}

// Let the IME own preedit keys. Plain Enter always belongs to the textarea.
// The MCP Apps sandbox disallows native form submission. Both the keyboard
// shortcut and a pointer activate the same button without navigating.
function commentKeys(field, submit) {
  const composing = trackComposition(field)
  field.onkeydown = e => {
    if (composing(e)) return
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
      e.preventDefault()
      if (!e.repeat) submit.click()
    }
  }
  return composing
}

function dialog(parent, label) {
  const el = tag('dialog', null, 'mu-collab-dialog')
  el.setAttribute('aria-label', label)
  el.addEventListener('close', () => el.remove(), { once: true })
  parent.append(el)
  return el
}

export function positionSelectionAction(root, view, node, blockButton, preferBelow = false) {
  const {from, to} = view.state.selection.main
  const bounds = view.scrollDOM.getBoundingClientRect()
  const column = view.contentDOM.getBoundingClientRect()
  const scale = parseFloat(getComputedStyle(root).getPropertyValue('--mu-zoom')) || 1
  const button = blockButton?.getBoundingClientRect()
  const starts = button ?? view.coordsAtPos(from), ends = button ?? view.coordsAtPos(to)
  const visible = r => r && r.bottom > bounds.top && r.top < bounds.bottom
  const first = visible(starts) ? starts : ends
  if (!visible(first)) return false
  const center = visible(ends) && first.top === ends.top ? (first.left + ends.left) / 2 : first.left
  node.style.maxWidth = column.width / scale + 'px'
  const {width, height} = node.getBoundingClientRect()
  const gap = 5 * scale
  const frame = blockButton?.parentElement?.querySelector('iframe')
  const top = (frame?.getBoundingClientRect().top ?? first.top) - height - gap
  // A wrapped selection can extend below the first row on a narrow sheet.
  const bottom = visible(ends) ? Math.max(first.bottom, ends.bottom) : first.bottom
  const lastTop = bounds.bottom - height - 2 * scale
  const above = top >= bounds.top + 2 * scale && (!preferBelow || bottom + gap > lastTop)
  node.style.left = Math.max(column.left, Math.min(center - width / 2, column.right - width)) / scale + 'px'
  node.style.top = (above ? top : Math.min(bottom + gap, lastTop)) / scale + 'px'
  // Show shortcut hints on the side away from the selected passage.
  if (node.classList.contains('mu-mcp-comment-box')) node.classList.toggle('mu-hint-below', !above)
  return true
}

export function createCollaboration({
  rpc, refreshWorkspace, path, editor, rawText, editorParent, flush, restoreSnapshot,
  report, freeze, onToggle, onUnread, signal, canComment,
  commentLabel, allowUnfocusedSelection, onQueueChange, quickComment, handoff,
}) {
  const root = editorParent.closest('.mu-app')
  const panel = tag('aside', null, 'mu-timeline')
  panel.hidden = true
  panel.setAttribute('aria-label', '事件流')
  const labelText = commentLabel || '评论'
  const trigger = button(labelText, () => comment())
  trigger.className = 'mu-comment-trigger'
  trigger.hidden = true
  trigger.onpointerdown = event => event.preventDefault()
  root.append(trigger)
  let events = [], commentsByID = new Map(), revision, generation = 0, cloud = {}
  const seenAgents = new Map()
  const selectionState = handoff ? createSelectionState() : null
  let handoffBar, handoffNote, handoffStatus, handoffToggle, handoffSubmit, handoffBusy = false, handoffMessage = ''
  if (handoff) {
    handoffBar = tag('section', null, 'mu-handoff')
    handoffBar.setAttribute('aria-label', '批量提交批注')
    handoffBar.hidden = true
    handoffNote = tag('input', null, 'mu-handoff-note')
    handoffNote.type = 'text'
    handoffNote.placeholder = '补充说明（可选）'
    handoffNote.setAttribute('aria-label', '给 Agent 的补充说明')
    handoffNote.maxLength = 1000
    const noteComposing = trackComposition(handoffNote)
    handoffNote.onkeydown = e => {
      if (noteComposing(e) || e.repeat) return
      if (e.key === 'Enter' && !handoffSubmit.disabled) {
        e.preventDefault()
        handoffSubmit.click()
      }
    }
    handoffStatus = tag('small', '', 'mu-handoff-status')
    handoffStatus.setAttribute('role', 'status')
    handoffToggle = button('全选', () => {
      if (handoffBusy) return
      const pending = events.filter(isPendingComment)
      const allSelected = pending.length > 0 && pending.every(e => selectionState.isSelected(e.id))
      selectionState.setAll(pending, !allSelected)
      handoff.onSelection?.()
      handoffMessage = ''
      renderEvents()
      renderHandoff()
    })
    handoffToggle.className = 'mu-handoff-toggle'
    handoffSubmit = button('将 0 条批注交给 Agent', submitHandoff)
    handoffSubmit.className = 'mu-handoff-submit'
    const actionsRow = tag('div', null, 'mu-handoff-actions')
    actionsRow.append(handoffToggle, handoffSubmit)
    handoffBar.append(handoffNote, handoffStatus, actionsRow)
  }
  let blockButton, commentAnchor, commentBusy = false
  let editing, commentBox, review, cloudBox, cloudStatus, dismissed, pulse, pulseTimer, scrollToNewest = false

  const attempt = fn => async () => {
    try { await fn() } catch (error) { report(error) }
  }

  function selection() {
    const view = editor()
    if (!view || view.composing) return ''
    const { from, to } = view.state.selection.main
    return view.state.sliceDoc(from, to)
  }

  function positionComment(node) {
    const view = editor()
    if (!view || view.composing || review || (!blockButton && view.state.selection.main.empty)) return false
    // Keep the MCP prompt below the passage as the draft grows. HTML block
    // controls anchor to the top of their preview instead.
    return positionSelectionAction(root, view, node, blockButton, !!quickComment && !blockButton)
  }

  function positionTrigger() {
    if (commentBox) { positionComment(commentBox); return }
    const view = editor()
    if (dismissed && !view?.state.selection.main.eq(dismissed)) dismissed = undefined
    const active = view && (view.hasFocus || (allowUnfocusedSelection &&
      !document.activeElement?.closest('input, textarea, select, dialog, .mu-timeline, .mu-handoff, .mu-outline, .mu-comment-box') &&
      !root.querySelector('.mu-document')?.hidden))
    trigger.hidden = !!editing || !view || !active || view.state.selection.main.empty || view.composing ||
      (dismissed && view.state.selection.main.eq(dismissed)) ||
      !!document.querySelector('dialog[open], .mu-menu') || !selection().trim()
    if (!trigger.hidden) trigger.hidden = !positionComment(trigger)
  }
  document.addEventListener('selectionchange', positionTrigger, {signal})
  window.addEventListener('resize', positionTrigger, {signal})
  document.addEventListener('scroll', positionTrigger, {capture:true, signal})

  function markQuotes() {
    const view = editor()
    if (!view) return
    const ranges = []
    const text = view.state.doc.toString()
    const seen = new Set()
    for (const event of events) {
      if (!openComment(event)) continue
      const at = quoteOffset(text, event)
      const key = at + ':' + event.quote?.length
      if (at < 0 || seen.has(key)) continue
      seen.add(key)
      ranges.push(highlight.range(at, at + event.quote.length))
    }
    if (pulse && text.startsWith(pulse.quote, pulse.at)) {
      ranges.push(located.range(pulse.at, pulse.at + pulse.quote.length))
    }
    if (!view.state.field(commentRanges, false)) {
      if (!ranges.length) return
      view.dispatch({ effects: StateEffect.appendConfig.of(commentRanges) })
    }
    view.dispatch({ effects: setMarks.of(Decoration.set(ranges, true)) })
  }

  function locate(target, item) {
    const view = editor()
    if (!view || !target?.quote) return
    const text = view.state.doc.toString()
    const at = quoteOffset(text, target)
    // Never redirect an obsolete position to another occurrence of the same text.
    if (at < 0 || target.quoteStart && target.quoteStart !== at + 1) {
      if (!item.querySelector(':scope > [role=status]')) {
        const status = tag('small', '找不到对应原文')
        status.setAttribute('role', 'status')
        item.append(status)
      }
      return
    }
    item.querySelector(':scope > [role=status]')?.remove()
    closeReview()
    if (root.classList.contains('mu-slide-over') && !editing) toggle(false)
    reveal(at, target.quote.length)
  }

  function reveal(at, length) {
    const view = editor()
    if (!view || editing || review || !Number.isInteger(at) || !Number.isInteger(length) ||
        at < 0 || length < 1 || at + length > view.state.doc.length) return false
    pulse = {at, quote:view.state.sliceDoc(at, at + length)}
    markQuotes()
    clearTimeout(pulseTimer)
    pulseTimer = setTimeout(() => { pulse = undefined; markQuotes() }, 1800)
    view.dispatch({effects:EditorView.scrollIntoView(at, {y:'center'})})
    return true
  }

  function notifyQueue() {
    if (!onQueueChange) return
    const pending = events.filter(isPendingComment)
    const queued = selectionState ? selectionState.selectedItems(events) : pending
    onQueueChange({
      pendingCount:pending.length,
      queuedCount:queued.length,
      busy:handoffBusy,
      message:handoffMessage,
    })
  }

  function renderHandoff() {
    notifyQueue()
    if (!handoffBar) return
    const pending = events.filter(isPendingComment)
    const canSend = !!handoff.canSend()
    handoffBar.hidden = !pending.length && !handoffMessage
    if (handoffBar.hidden) return
    handoffNote.hidden = !canSend || !pending.length
    handoffNote.disabled = handoffBusy
    handoffToggle.parentElement.hidden = !canSend
    if (!canSend) {
      handoffStatus.textContent = pending.length ? '当前对话不支持直接交给 Agent，批注已保存在 Mu 中' : ''
      return
    }
    const chosen = selectionState.selectedItems(events)
    handoffToggle.hidden = pending.length < 2
    handoffToggle.disabled = handoffBusy
    handoffToggle.textContent = chosen.length === pending.length ? '全不选' : '全选'
    handoffSubmit.disabled = handoffBusy || (!chosen.length && !handoff.includeDocument)
    handoffSubmit.textContent = handoffBusy ? '发送中…' : `交给 Agent（${chosen.length}）`
    handoffStatus.textContent = handoffMessage
  }

  async function submitHandoff() {
    if (!handoff || handoffBusy || commentBusy || !handoff.canSend()) return
    if (editing || handoff.includeDocument && commentBox) {
      handoffMessage = '请先保存或取消正在编辑的批注'
      if (panel.hidden) handoff.onError?.(handoffMessage)
      renderHandoff()
      return
    }
    const chosen = selectionState.selectedItems(events)
    if (!chosen.length && !handoff.includeDocument) return
    const noteText = handoffNote.value.trim()
    handoffBusy = true
    handoffMessage = '正在发送到对话…'
    renderEvents()
    renderHandoff()
    try {
      const result = await handoff.submit(chosen, noteText)
      handoffBusy = false
      if (result?.ok) {
        const sent = result.sent || chosen.map(e => ({id:e.id, version:e.version || 0}))
        selectionState.markSent(sent)
        handoffNote.value = ''
        handoffMessage = handoff.includeDocument ? '' : `已发给对话（${sent.length} 条），等待助手返回修改建议`
        handoff.onSent?.(sent)
      } else {
        handoffMessage = result?.message || '未能发送，已保留待发批注'
        if (panel.hidden) handoff.onError?.(handoffMessage)
      }
    } catch (error) {
      handoffBusy = false
      handoffMessage = error?.message || '未能发送，已保留待发批注'
      if (panel.hidden) handoff.onError?.(handoffMessage)
    }
    renderEvents()
    renderHandoff()
  }

  function renderComment(item, event, time) {
    // A batch has no single destination. Its originals remain individually clickable.
    const parent = event.replyTo || (event.settles?.length === 1 && event.settles[0].id)
    const target = event.author === 'user' ? event : commentsByID.get(parent)
    const head = tag('header')
    if (handoff && handoff.canSend() && isPendingComment(event)) {
      const pick = tag('label', null, 'mu-comment-select')
      const box = tag('input')
      box.type = 'checkbox'
      box.checked = selectionState.isSelected(event.id)
      box.disabled = handoffBusy
      const snippet = (event.quote || event.body || '').replace(/\s+/g, ' ').slice(0, 24)
      box.setAttribute('aria-label', '选择批注：' + snippet)
      box.onchange = () => {
        selectionState.toggle(event.id, box.checked)
        handoff.onSelection?.()
        handoffMessage = ''
        renderHandoff()
      }
      pick.append(box, time)
      head.append(pick)
    } else {
      head.append(time)
    }
    if (event.author === 'user' && event.addressed) head.append(tag('small', '已处理'))
    else if (handoff && isPendingComment(event) && selectionState.isSent(event)) head.append(tag('small', '已发送', 'mu-comment-sent'))
    else if (handoff && isPendingComment(event) && event.read) head.append(tag('small', '已读'))
    if (event.author === 'agent' && event.settles?.length) head.append(tag('small', `已处理 ${event.settles.length} 条评论`))
    item.append(head)
    item.classList.toggle('author-user', event.author === 'user')
    if (openComment(event)) {
      const edit = button('编辑', () => editComment(event, item))
      edit.disabled = !!editing || handoffBusy
      head.append(edit)
    }
    const body = tag('p', event.body)
    if (target?.quote) {
      const jump = () => locate(target, item)
      const label = target.blockLine ? 'HTML 组件 · 第 ' + target.blockLine + ' 行' : target.quote
      const quote = button('「' + label + '」', jump)
      quote.title = '定位原文'
      item.append(quote)
      body.title = '定位原文'
      body.className = 'mu-comment-link'
      // Chromium can retain the previous selection until after click.
      // A drag should copy text, but a subsequent stationary click still jumps.
      let start
      body.onpointerdown = e => { start = [e.clientX, e.clientY] }
      body.onclick = e => {
        if (e.detail > 1 || start && Math.hypot(e.clientX - start[0], e.clientY - start[1]) > 3) return
        jump()
      }
    }
    item.append(body)
  }

  function editComment(event, item) {
    if (editing || !openComment(event)) return
    closeComment()
    const form = tag('form', null, 'mu-timeline-edit')
    const field = tag('textarea')
    field.setAttribute('aria-label', '编辑评论')
    field.value = event.body
    field.rows = 2
    const actions = tag('footer')
    const cancel = button('取消', () => draft.cancel())
    const save = tag('button', '保存')
    save.type = 'submit'
    save.title = '⌘ / Ctrl + Enter'
    const status = tag('small')
    status.setAttribute('role', 'status')
    const draft = {
      event, item, composing:commentKeys(field, save), saving:false,
      update(current) {
        const stale = !openComment(current) || (current.version || 0) !== (event.version || 0)
        status.textContent = stale ? '评论已更新或已读，请复制草稿后取消。' : ''
        field.readOnly = stale || draft.saving
        save.disabled = field.readOnly || !field.value.trim()
        cancel.disabled = draft.saving
      },
      cancel() {
        if (draft.saving || editing !== draft) return
        editing = undefined
        renderEvents()
        const row = [...panel.children].find(el => el.dataset.id === event.id)
        row?.querySelector('header button')?.focus({preventScroll:true})
      },
    }
    editing = draft
    field.oninput = () => {
      save.disabled = field.readOnly || !field.value.trim()
      field.style.height = 'auto'
      field.style.height = field.scrollHeight + 2 + 'px'
    }
    save.onclick = async e => {
      e.preventDefault()
      if (editing !== draft || draft.composing() || draft.saving || save.disabled) return
      draft.saving = true
      draft.update(event)
      try {
        const saved = await rpc('timeline.comment', {Path:path(), Event:{
          id:event.id, version:event.version, quote:event.rawQuote ?? event.quote, body:field.value.trim(),
          ...(quickComment?.rawOffsets ? {quoteStart:event.rawQuoteStart ?? event.quoteStart} : {}),
        }})
        if (editing === draft) editing = undefined
        await refresh()
        handoff?.onSelection?.(saved)
        await rpc('cloud.sync')
      } catch (error) {
        draft.saving = false
        draft.update(event)
        report(error)
        void attempt(refresh)()
      }
    }
    actions.append(cancel, save)
    form.append(field, status, actions)
    item.querySelector('header button').remove()
    item.querySelector('p').replaceWith(form)
    renderEvents()
    field.oninput()
    field.focus({preventScroll:true})
    field.setSelectionRange(field.value.length, field.value.length)
    form.scrollIntoView({block:'nearest'})
  }

  function renderEvents() {
    const scroll = panel.scrollTop
    // Keep the live textarea attached during sync, including IME preedit,
    // caret position and the exact version on which this draft was based.
    const before = document.createDocumentFragment(), after = document.createDocumentFragment()
    let list = before
    if (editing && !events.some(e => e.id === editing.event.id)) editing = undefined
    if (!events.length) list.append(tag('p', '划词即可添加' + labelText, 'mu-timeline-empty'))
    for (const event of events) {
      if (event.id === editing?.event.id) {
        editing.update(event)
        list = after
        continue
      }
      const item = tag('article')
      item.dataset.id = event.id
      const active = event.id === review?.id
      item.classList.toggle('muted', !!review && !active)
      item.classList.toggle('active', active)
      const when = new Date(event.createdAt)
      const stamp = [when.getHours(), when.getMinutes()].map(n => String(n).padStart(2, '0')).join(':')
      const suffix = event.reverted ? ' · 已撤销' : active ? ' · 正在查看改动' : event.kind === 'update' ? ' · 查看改动 →' : ''
      const time = tag('time', stamp + suffix)
      if (event.kind === 'update') {
        const open = button('', () => openDiff(event))
        open.append(time, tag('span', event.summary || '查看改动'))
        item.append(open)
      } else {
        renderComment(item, event, time)
      }
      list.append(item)
    }
    if (editing) {
      for (const child of [...panel.children]) if (child !== editing.item) child.remove()
      panel.prepend(before)
      panel.append(after)
    } else panel.replaceChildren(before)
    panel.scrollTop = scroll
  }

  async function refresh(updates) {
    const current = path()
    const request = ++generation
    if (!current) return
    const result = await rpc('timeline.events', { Path: current, Updates:updates })
    // A comment or a send may have started during a background read.
    if (updates === 'passive' && (editing || commentBox || handoffBusy || commentBusy || review)) return
    if (request !== generation || current !== path()) {
      if (updates === 'verify') throw Error('改动记录已更新，请重新打开审阅。')
      return
    }
    const atBottom = panel.scrollTop >= panel.scrollHeight - panel.clientHeight - 1
    const previous = events.length
    events = (result || []).filter(e => e.author === 'agent' && e.kind === 'update' ||
      e.kind === 'comment' && (e.author === 'agent' || e.author === 'user'))
    let raw
    for (const event of events) {
      if (!event.quoteStart || !event.quote || !quickComment?.rawOffsets && !htmlQuote(event.quote)) continue
      raw ??= rawText()
      const prefix = raw.slice(0, event.quoteStart - 1).replace(/\r\n?/g, '\n')
      if (htmlQuote(event.quote)) event.blockLine = prefix.split('\n').length
      event.rawQuote = event.quote
      event.rawQuoteStart = event.quoteStart
      event.quote = event.quote.replace(/\r\n?/g, '\n')
      event.quoteStart = prefix.length + 1
    }
    commentsByID = new Map(events.filter(e => e.author === 'user').map(e => [e.id, e]))
    for (const reply of events) {
      if (reply.author !== 'agent' || reply.kind !== 'comment') continue
      for (const {id} of reply.settles || [{id:reply.replyTo}]) {
        const parent = commentsByID.get(id)
        if (parent) parent.addressed = true
      }
    }
    if (selectionState) selectionState.sync(events)
    const agents = events.filter(e => e.author === 'agent').map(e => e.id)
    if (!seenAgents.has(current) || !panel.hidden) seenAgents.set(current, new Set(agents))
    onUnread(agents.some(id => !seenAgents.get(current).has(id)))
    markQuotes()
    renderEvents()
    renderHandoff()
    if (!editing && !panel.hidden && (scrollToNewest || previous < events.length && atBottom)) {
      panel.scrollTop = panel.scrollHeight
      scrollToNewest = false
    }
  }

  function toggle(open = panel.hidden) {
    if (open !== panel.hidden) return open
    if (open) { closeComment(); scrollToNewest = true }
    else {
      if (editing) { editing = undefined; renderEvents() }
      closeReview()
    }
    panel.hidden = !open
    onToggle?.(open)
    if (open) void attempt(() => refresh('open'))()
    return open
  }

  function closeComment(refocus = false) {
    if (!commentBox) return
    dismissed = editor()?.state.selection.main
    commentBox.remove()
    commentBox = commentAnchor = undefined
    const anchor = blockButton
    blockButton = undefined
    anchor?.removeAttribute('aria-expanded')
    if (refocus) {
      if (anchor) anchor.focus({preventScroll:true})
      else editor()?.focus()
    }
    trigger.hidden = true
  }

  document.addEventListener('pointerdown', event => {
    if (trigger.contains(event.target) || commentBox?.contains(event.target) || event.target.closest?.('.mu-keep-selection')) return
    if (commentBox) {
      if (!commentBusy) closeComment()
    } else if (!trigger.hidden) {
      dismissed = editor()?.state.selection.main
      trigger.hidden = true
    }
  }, {capture:true, signal})

  editorParent.addEventListener('click', event => {
    const button = event.target.closest('.mu-html-comment')
    const view = editor()
    if (!button || !view?.contentDOM.contains(button)) return
    const range = htmlPreviewRange(view, button.closest('.mu-html-preview'))
    if (range) comment(range, button)
  }, {signal})

  function comment(range, anchor) {
    if (commentBox || review || editing || canComment?.() === false) return
    const view = editor(), note = path()
    const quote = range ? view.state.sliceDoc(range.from, range.to) : selection()
    if (!note || !quote.trim()) return
    const unified = !!quickComment
    const form = tag('form', null, unified ? 'mu-comment-box mu-mcp-comment-box' : 'mu-comment-box')
    form.setAttribute('aria-label', labelText)
    const start = range?.from ?? view.state.selection.main.from, doc = view.state.doc.toString()
    const targetRange = {from:start, to:start + quote.length}
    const original = events.findLast(e => openComment(e) && e.quote === quote && quoteOffset(doc, e) === start)
    const body = tag('textarea')
    body.rows = 1
    body.required = true
    body.value = original?.body || ''
    body.setAttribute('aria-label', '写下' + labelText)
    const send = tag('button')
    send.type = 'submit'
    let sendNow, statusNode
    let saving = false
    let composing
    if (unified) {
      const apple = /Mac|iPhone|iPad/.test(navigator.platform)
      const canSendNow = !!quickComment.canSend?.()
      body.maxLength = 2000
      body.placeholder = '写下批注…'
      body.setAttribute('aria-description', 'Enter 保存，Shift+Enter 换行')
      send.className = 'mu-comment-save'
      send.setAttribute('aria-label', '保存批注')
      send.setAttribute('aria-keyshortcuts', 'Enter')
      send.dataset.hint = '保存批注  ↵'
      send.append(icon('check'))
      composing = trackComposition(body)
      body.onkeydown = e => {
        if (composing(e) || e.key !== 'Enter') return
        if (e.shiftKey) return
        const immediate = (apple ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey) && !e.altKey
        if (immediate) {
          e.preventDefault()
          if (e.repeat) return
          if (canSendNow) sendNow.click()
          else send.click()
          return
        }
        if (!e.metaKey && !e.ctrlKey && !e.altKey) {
          e.preventDefault()
          if (!e.repeat) send.click()
        }
      }
      statusNode = tag('small', '', 'mu-comment-box-status')
      statusNode.setAttribute('role', 'status')
      const actions = tag('div', null, 'mu-comment-actions')
      if (canSendNow) {
        sendNow = tag('button', null, 'mu-comment-send-now')
        sendNow.type = 'button'
        sendNow.setAttribute('aria-label', '立即交给 Agent 改写')
        sendNow.setAttribute('aria-keyshortcuts', apple ? 'Meta+Enter' : 'Control+Enter')
        sendNow.dataset.hint = '交给 Agent 改写  ' + (apple ? '⌘↵' : 'Ctrl+Enter')
        sendNow.append(icon('send'))
        sendNow.onclick = async () => {
          const text = body.value.trim()
          if (!text || composing() || saving || sendNow.disabled || editor() !== view) return
          const {from, to} = targetRange
          if (view.state.sliceDoc(from, to) !== quote) {
            closeComment()
            report(new Error('选区已改变，请重新选择。'))
            return
          }
          saving = commentBusy = body.readOnly = true
          send.disabled = sendNow.disabled = true
          statusNode.textContent = '正在发送到对话…'
          positionComment(form)
          try {
            const rawTarget = range ? blockSource(rawText(), view.state.doc, from, to) : null
            const res = await quickComment.send({from, to, quote, rawTarget, body:text})
            saving = commentBusy = false
            if (res?.ok) {
              if (commentBox === form) closeComment(true)
              return
            }
            if (commentBox !== form) return
            body.readOnly = false
            statusNode.textContent = res?.message || '未能发送，可重试或按 Enter 先存为批注'
            send.disabled = sendNow.disabled = !body.value.trim()
            positionComment(form)
          } catch (error) {
            saving = commentBusy = false
            if (commentBox !== form) return
            body.readOnly = false
            statusNode.textContent = error?.message || '未能发送，可重试或按 Enter 先存为批注'
            send.disabled = sendNow.disabled = !body.value.trim()
            positionComment(form)
          }
        }
        actions.append(sendNow)
      }
      actions.append(send)
      form.append(body, actions, statusNode)
    } else {
      body.placeholder = '写下评论，⌘ / Ctrl + Enter 发送'
      send.textContent = original ? '保存' : '发送'
      composing = commentKeys(body, send)
      form.append(body, send)
    }
    body.oninput = () => {
      const empty = !body.value.trim()
      send.disabled = saving || empty
      if (sendNow) sendNow.disabled = saving || empty
      if (statusNode && !saving) statusNode.textContent = ''
      body.style.height = 'auto'
      body.style.height = body.scrollHeight + 'px'
      positionComment(form)
    }
    send.onclick = async event => {
      event.preventDefault()
      const text = body.value.trim()
      if (!text || composing() || saving || send.disabled || editor() !== view) return
      saving = commentBusy = body.readOnly = true
      send.disabled = true
      if (sendNow) sendNow.disabled = true
      try {
        await flush()
        // Saving an untitled note may finalize its filename without replacing the editor.
        if (!path() || editor() !== view || commentBox !== form) return
        const {from, to} = targetRange
        if (view.state.sliceDoc(from, to) !== quote) throw new Error('选区已改变，请重新选择。')
        let target = range ? blockSource(rawText(), view.state.doc, from, to) : {quoteStart:from + 1, quote}
        if (!range && quickComment?.rawOffsets) {
          const mapped = lfToRawRange(rawText(), from, to)
          target = {quoteStart:mapped.start + 1, quote:mapped.text}
        }
        const saved = await rpc('timeline.comment', { Path: path(), Event: {
          id: original?.id, version: original?.version, ...target, body: text,
        } })
        saving = commentBusy = false
        if (commentBox === form) closeComment(true)
        await refresh()
        handoff?.onSelection?.(saved)
        await rpc('cloud.sync')
      } catch (error) {
        if (statusNode && commentBox === form) {
          statusNode.textContent = error?.message || '保存批注失败'
          positionComment(form)
        }
        report(error)
      } finally {
        saving = commentBusy = false
        body.readOnly = false
        const empty = !body.value.trim()
        send.disabled = empty
        if (sendNow) sendNow.disabled = empty
      }
    }
    trigger.hidden = true
    blockButton = anchor
    anchor?.setAttribute('aria-expanded', 'true')
    commentAnchor = targetRange
    commentBox = form
    root.append(form)
    if (!positionComment(form)) { closeComment(); return }
    body.oninput()
    body.focus({preventScroll:true})
    body.setSelectionRange(body.value.length, body.value.length)
  }

  function closeReview(refocus = false) {
    if (!review) return
    const top = review.top
    review.box.remove()
    review = undefined
    editorParent.hidden = false
    freeze('')
    renderEvents()
    if (refocus && editor()) {
      editor().focus()
      editor().scrollDOM.scrollTop = top
    }
  }

  function openDiff(event) {
    const note = path()
    if (!note) return
    if (review?.id === event.id) { closeReview(true); return }
    closeReview()
    closeComment()
    trigger.hidden = true
    const {box, jump, actions} = reviewView(event, restoreSnapshot ? note : null)
    const latest = () => events.findLast(e => e.kind === 'update' && e.author === 'agent')?.id === event.id
    const undo = latest() && !event.reverted
    const restore = button(undo ? '撤销此次改动' : '恢复到此版', attempt(async () => {
      restore.disabled = true
      try {
        await flush()
        if (path() !== note || review?.box !== box) return
        if (undo) {
          await refresh('verify')
          if (!latest() || events.find(e => e.id === event.id)?.reverted) throw Error('改动记录已更新，请重新打开审阅。')
        }
        if (!editor() || review?.box !== box || path() !== note) return
        restoreSnapshot((undo ? event.before : event.after) || '')
        await flush()
        if (undo || event.reverted) await rpc('timeline.revert', { Path: note, ID: event.id, Reverted: undo })
        if (review?.box === box) closeReview(true)
        await refresh()
        await rpc('cloud.sync')
      } finally { restore.disabled = false }
    }))
    restore.disabled = !event.before && !event.after
    actions.append(button('关闭', () => closeReview(true)))
    if (restoreSnapshot) actions.append(restore)
    review = {id:event.id, box, jump, top:editor().scrollDOM.scrollTop}
    editorParent.hidden = true
    editorParent.after(box)
    freeze(event.id)
    renderEvents()
    box.focus({preventScroll:true})
    jump(0)
  }

  document.addEventListener('keydown', e => {
    if (e.isComposing || e.keyCode === 229 || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey ||
        document.querySelector('dialog[open], .mu-menu') || e.defaultPrevented) return
    if (editing && (editing.item.contains(e.target) || !review)) {
      if (e.key !== 'Escape' || editing.composing()) return
      editing.cancel()
    } else if (e.key === 'Escape' && commentBox) { if (!commentBusy) closeComment(true) }
    else if (e.key === 'Escape' && review) closeReview(true)
    else if (review && ['ArrowUp','ArrowDown'].includes(e.key)) review.jump(e.key === 'ArrowUp' ? -1 : 1)
    else return
    e.preventDefault()
  }, {capture:true, signal})

  async function openCloud() {
    if (cloudBox?.isConnected) return
    closeComment()
    const box = dialog(root, 'Cloud sync')
    cloudBox = box
    function draw(message = '') {
      const form = tag('form')
      const actions = tag('footer')
      const url = tag('input'), token = tag('input')
      cloudStatus = tag('p', cloud.Status || '', 'mu-cloud-status')
      cloudStatus.setAttribute('role', 'status')
      form.append(tag('h2', 'Cloud sync'))
      if (cloud.Profile || cloud.Connected) {
        form.append(tag('p', cloud.Profile || cloud.URL))
        if (cloud.Profile) form.append(tag('p', 'Configured by Mu/sync.json. Restart Mu after changing it.'))
        form.append(cloudStatus)
      } else {
        form.append(tag('p', 'Use the same server URL and token on each device to sync your Markdown notes.'))
        url.type = 'url'
        const hosted = document.documentElement.hasAttribute('data-mu-browser') && location.pathname.startsWith('/app/')
        url.value = cloud.URL || (hosted ? location.origin : '')
        url.placeholder = 'https://notes.example.com'
        token.type = 'password'; token.autocomplete = 'off'; token.placeholder = 'Bearer token'
        for (const [name, input] of [['Server URL', url], ['Bearer token', token]]) {
          input.required = true
          input.setAttribute('aria-label', name)
          const label = tag('label', name)
          label.append(input)
          form.append(label)
        }
      }
      const error = tag('p', message, 'mu-cloud-message')
      error.setAttribute('role', 'alert')
      let busy = false
      const change = async operation => {
        if (busy) return
        busy = true
        try {
          await flush()
          const warning = await operation()
          // Make newly synced notes and folders available before the dialog reports completion.
          await refreshWorkspace()
          if (box.open) draw(warning || '')
        } catch (e) { error.textContent = e.message }
        finally { busy = false }
      }
      if (!cloud.Profile && cloud.URL) actions.append(button('Disconnect', () => change(() => rpc('cloud.disconnect'))))
      actions.append(button('Close', () => box.close()))
      if (cloud.Connected) {
        const sync = button('Sync now', () => change(() => rpc('cloud.sync')))
        sync.className = 'primary'
        actions.append(sync)
      }
      else if (!cloud.Profile) {
        const connect = tag('button', 'Connect')
        connect.type = 'submit'
        connect.className = 'primary'
        connect.disabled = true
        form.oninput = () => { connect.disabled = !url.value.trim() || !token.value }
        actions.append(connect)
      }
      form.onsubmit = e => {
        e.preventDefault()
        void change(() => rpc('cloud.connect', { URL: url.value.trim(), Token: token.value }))
      }
      form.append(error, actions)
      box.replaceChildren(form)
    }
    try {
      cloud = (await rpc('workspace.poll')).Cloud || {}
      draw()
      box.showModal()
    } catch (error) { box.remove(); report(error) }
  }

  function noteUpdated(changes) {
    if (commentAnchor) {
      commentAnchor.from = changes.mapPos(commentAnchor.from, 1)
      commentAnchor.to = changes.mapPos(commentAnchor.to, -1)
    }
    requestAnimationFrame(positionTrigger)
    void attempt(refresh)()
  }

  function noteChanged() {
    generation++
    editing = undefined
    commentsByID.clear()
    events = []
    selectionState?.reset()
    handoffMessage = ''
    if (handoffNote) handoffNote.value = ''
    renderEvents()
    renderHandoff()
    closeReview()
    closeComment()
    clearTimeout(pulseTimer)
    pulse = dismissed = undefined
    onUnread(false)
    trigger.hidden = true
    if (!path()) toggle(false)
    else void attempt(refresh)()
  }

  function update(state) {
    cloud = state.Cloud || {}
    if (cloudBox?.open && cloudStatus) cloudStatus.textContent = cloud.Status
    if (state.Timeline !== revision) {
      revision = state.Timeline
      void attempt(refresh)()
    }
  }

  signal?.addEventListener('abort', () => {
    generation++
    clearTimeout(pulseTimer)
    trigger.remove()
    closeComment()
    review?.box.remove()
    panel.remove()
    handoffBar?.remove()
  }, {once:true})

  return {
    panel, handoffBar, toggle, reveal, openCloud, comment, closeComment, submitHandoff,
    dismissTrigger: () => { trigger.hidden = true },
    positionTrigger,
    isEditing: () => !!editing,
    hasDraft: () => !!(editing || commentBox || handoffNote?.value || handoffBusy || commentBusy),
    pendingRefs: () => (selectionState?.selectedItems(events) || []).map(e => ({id:e.id, version:e.version || 0})),
    update, noteChanged, noteUpdated, refresh:attempt(refresh),
    refreshActivity:attempt(() => refresh('passive')),
  }
}
