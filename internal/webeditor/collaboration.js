import { StateEffect, StateField } from '@codemirror/state'
import { Decoration, EditorView } from '@codemirror/view'
import { htmlPreviewRange } from './markdown-html.js'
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
  let composing = false
  field.oncompositionstart = () => { composing = true }
  field.oncompositionend = () => { composing = false }
  field.onkeydown = e => {
    if (e.isComposing || composing || e.keyCode === 229) return
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
      e.preventDefault()
      if (!e.repeat) submit.click()
    }
  }
  return () => composing
}

function dialog(parent, label) {
  const el = tag('dialog', null, 'mu-collab-dialog')
  el.setAttribute('aria-label', label)
  el.addEventListener('close', () => el.remove(), { once: true })
  parent.append(el)
  return el
}

export function positionSelectionAction(root, view, node, blockButton) {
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
  node.style.left = Math.max(column.left, Math.min(center - width / 2, column.right - width)) / scale + 'px'
  node.style.top = (top >= bounds.top + 2 * scale ? top :
    Math.min(first.bottom + gap, bounds.bottom - height - 2 * scale)) / scale + 'px'
  return true
}

export function createCollaboration({ rpc, refreshWorkspace, path, editor, rawText, editorParent, flush, restoreSnapshot, report, freeze, onToggle, onUnread, signal, canComment }) {
  const root = editorParent.closest('.mu-app')
  const panel = tag('aside', null, 'mu-timeline')
  panel.hidden = true
  panel.setAttribute('aria-label', '事件流')
  const trigger = button('评论', () => comment())
  trigger.className = 'mu-comment-trigger'
  trigger.hidden = true
  trigger.onpointerdown = event => event.preventDefault()
  root.append(trigger)
  let events = [], commentsByID = new Map(), revision, generation = 0, cloud = {}
  const seenAgents = new Map()
  let blockButton, commentAnchor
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
    return positionSelectionAction(root, view, node, blockButton)
  }

  function positionTrigger() {
    if (commentBox) { positionComment(commentBox); return }
    const view = editor()
    if (dismissed && !view?.state.selection.main.eq(dismissed)) dismissed = undefined
    trigger.hidden = !!editing || !view || !view.hasFocus || view.state.selection.main.empty || view.composing ||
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

  function renderComment(item, event, time) {
    // A batch has no single destination. Its originals remain individually clickable.
    const parent = event.replyTo || (event.settles?.length === 1 && event.settles[0].id)
    const target = event.author === 'user' ? event : commentsByID.get(parent)
    const head = tag('header')
    head.append(time)
    if (event.author === 'user' && event.addressed) head.append(tag('small', '已处理'))
    if (event.author === 'agent' && event.settles?.length) head.append(tag('small', `已处理 ${event.settles.length} 条评论`))
    item.append(head)
    item.classList.toggle('author-user', event.author === 'user')
    if (openComment(event)) {
      const edit = button('编辑', () => editComment(event, item))
      edit.disabled = !!editing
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
        await rpc('timeline.comment', {Path:path(), Event:{
          id:event.id, version:event.version, quote:event.rawQuote ?? event.quote, body:field.value.trim(),
        }})
        if (editing === draft) editing = undefined
        await refresh()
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
    if (!events.length) list.append(tag('p', '划词即可添加评论', 'mu-timeline-empty'))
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
      if (!event.quoteStart || !htmlQuote(event.quote)) continue
      raw ??= rawText()
      const prefix = raw.slice(0, event.quoteStart - 1).replace(/\r\n?/g, '\n')
      event.blockLine = prefix.split('\n').length
      event.rawQuote = event.quote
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
    const agents = events.filter(e => e.author === 'agent').map(e => e.id)
    if (!seenAgents.has(current) || !panel.hidden) seenAgents.set(current, new Set(agents))
    onUnread(agents.some(id => !seenAgents.get(current).has(id)))
    markQuotes()
    renderEvents()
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
    if (event.target === trigger || commentBox?.contains(event.target)) return
    if (commentBox) closeComment()
    else if (!trigger.hidden) {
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
    const form = tag('form', null, 'mu-comment-box')
    form.setAttribute('aria-label', '评论')
    const start = range?.from ?? view.state.selection.main.from, doc = view.state.doc.toString()
    const targetRange = {from:start, to:start + quote.length}
    const original = events.findLast(e => openComment(e) && e.quote === quote && quoteOffset(doc, e) === start)
    const body = tag('textarea')
    body.rows = 1
    body.required = true
    body.value = original?.body || ''
    body.placeholder = '写下评论，⌘ / Ctrl + Enter 发送'
    body.setAttribute('aria-label', '写下评论')
    const send = tag('button', original ? '保存' : '发送')
    send.type = 'submit'
    let saving = false
    const composing = commentKeys(body, send)
    body.oninput = () => {
      send.disabled = saving || !body.value.trim()
      body.style.height = 'auto'
      body.style.height = body.scrollHeight + 'px'
      positionComment(form)
    }
    form.append(body, send)
    send.onclick = async event => {
      event.preventDefault()
      const text = body.value.trim()
      if (!text || composing() || saving || send.disabled || editor() !== view) return
      saving = body.readOnly = true
      send.disabled = true
      try {
        await flush()
        // Saving an untitled note may finalize its filename without replacing the editor.
        if (!path() || editor() !== view || commentBox !== form) return
        const {from, to} = targetRange
        if (view.state.sliceDoc(from, to) !== quote) throw new Error('选区已改变，请重新选择。')
        const target = range ? blockSource(rawText(), view.state.doc, from, to) : {quoteStart:from + 1, quote}
        await rpc('timeline.comment', { Path: path(), Event: {
          id: original?.id, version: original?.version, ...target, body: text,
        } })
        if (commentBox === form) closeComment(true)
        await refresh()
        await rpc('cloud.sync')
      } catch (error) { report(error) }
      finally { saving = body.readOnly = false; send.disabled = !body.value.trim() }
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
    } else if (e.key === 'Escape' && commentBox) closeComment(true)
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
    renderEvents()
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
  }, {once:true})

  return { panel, toggle, reveal, openCloud, comment, update, noteChanged, noteUpdated, refresh:attempt(refresh) }
}
