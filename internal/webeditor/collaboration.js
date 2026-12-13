import { StateEffect, StateField } from '@codemirror/state'
import { Decoration, EditorView } from '@codemirror/view'
import { reviewBlocks } from './review.js'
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

function quoteOffset(text, event) {
  if (!event.quote) return -1
  const at = event.quoteStart - 1
  if (at >= 0 && text.startsWith(event.quote, at)) return at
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
function commentKeys(field, form) {
  let composing = false
  field.oncompositionstart = () => { composing = true }
  field.oncompositionend = () => { composing = false }
  field.onkeydown = e => {
    if (e.isComposing || composing || e.keyCode === 229) return
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
      e.preventDefault()
      if (!e.repeat) form.requestSubmit()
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

export function createCollaboration({ rpc, refreshWorkspace, path, editor, editorParent, flush, restoreSnapshot, report, freeze, onToggle, onUnread }) {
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
    if (!view || view.composing || review || view.state.selection.main.empty) return false
    const {from, to} = view.state.selection.main
    const bounds = view.scrollDOM.getBoundingClientRect()
    const column = view.contentDOM.getBoundingClientRect()
    const scale = parseFloat(getComputedStyle(root).getPropertyValue('--mu-zoom')) || 1
    const starts = view.coordsAtPos(from), ends = view.coordsAtPos(to)
    const visible = r => r && r.bottom > bounds.top && r.top < bounds.bottom
    const first = visible(starts) ? starts : ends
    if (!visible(first)) return false
    const center = visible(ends) && first.top === ends.top ? (first.left + ends.left) / 2 : first.left
    node.style.maxWidth = column.width / scale + 'px'
    const {width, height} = node.getBoundingClientRect()
    const gap = 5 * scale
    const top = first.top - height - gap
    node.style.left = Math.max(column.left, Math.min(center - width / 2, column.right - width)) / scale + 'px'
    node.style.top = (top >= bounds.top + 2 * scale ? top :
      Math.min(first.bottom + gap, bounds.bottom - height - 2 * scale)) / scale + 'px'
    return true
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
  document.addEventListener('selectionchange', positionTrigger)
  window.addEventListener('resize', positionTrigger)
  document.addEventListener('scroll', positionTrigger, true)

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
    pulse = {at, quote:target.quote}
    markQuotes()
    clearTimeout(pulseTimer)
    pulseTimer = setTimeout(() => { pulse = undefined; markQuotes() }, 1800)
    view.dispatch({effects:EditorView.scrollIntoView(at, {y:'center'})})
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
      const quote = button('「' + target.quote + '」', jump)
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
      event, item, composing:commentKeys(field, form), saving:false,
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
    form.onsubmit = async e => {
      e.preventDefault()
      if (editing !== draft || draft.composing() || draft.saving || save.disabled) return
      draft.saving = true
      draft.update(event)
      try {
        await rpc('timeline.comment', {Path:path(), Event:{
          id:event.id, version:event.version, quote:event.quote, body:field.value.trim(),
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

  async function refresh() {
    const current = path()
    const request = ++generation
    if (!current) return
    const result = await rpc('timeline.events', { Path: current })
    if (request !== generation || current !== path()) return
    const atBottom = panel.scrollTop >= panel.scrollHeight - panel.clientHeight - 1
    const previous = events.length
    events = (result || []).filter(e => e.author === 'agent' && e.kind === 'update' ||
      e.kind === 'comment' && (e.author === 'agent' || e.author === 'user'))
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
    if (open) void attempt(refresh)()
    return open
  }

  function closeComment(refocus = false) {
    if (!commentBox) return
    dismissed = editor()?.state.selection.main
    commentBox.remove()
    commentBox = undefined
    if (refocus) editor()?.focus()
    trigger.hidden = true
  }

  document.addEventListener('pointerdown', event => {
    if (event.target === trigger || commentBox?.contains(event.target)) return
    if (commentBox) closeComment()
    else if (!trigger.hidden) {
      dismissed = editor()?.state.selection.main
      trigger.hidden = true
    }
  }, true)

  function comment() {
    if (commentBox || review || editing) return
    const quote = selection(), note = path()
    if (!note || !quote.trim()) return
    const form = tag('form', null, 'mu-comment-box')
    form.setAttribute('aria-label', '评论')
    const view = editor(), start = view.state.selection.main.from, doc = view.state.doc.toString()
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
    const composing = commentKeys(body, form)
    body.oninput = () => {
      send.disabled = saving || !body.value.trim()
      body.style.height = 'auto'
      body.style.height = body.scrollHeight + 'px'
      positionComment(form)
    }
    form.append(body, send)
    form.onsubmit = async event => {
      event.preventDefault()
      const text = body.value.trim()
      if (!text || composing() || saving || send.disabled || editor() !== view) return
      saving = body.readOnly = true
      send.disabled = true
      try {
        await flush()
        // Saving an untitled note may finalize its filename without replacing the editor.
        if (!path() || editor() !== view || commentBox !== form) return
        if (view.state.sliceDoc(start, start + quote.length) !== quote) throw new Error('选区已改变，请重新选择。')
        await rpc('timeline.comment', { Path: path(), Event: {
          id: original?.id, version: original?.version, quoteStart: start + 1, quote, body: text,
        } })
        if (commentBox === form) closeComment(true)
        await refresh()
        await rpc('cloud.sync')
      } catch (error) { report(error) }
      finally { saving = body.readOnly = false; send.disabled = !body.value.trim() }
    }
    trigger.hidden = true
    commentBox = form
    root.append(form)
    if (!positionComment(form)) { closeComment(); return }
    body.oninput()
    body.focus({preventScroll:true})
    body.setSelectionRange(body.value.length, body.value.length)
  }

  function closeReview(refocus = false) {
    if (!review) return
    cancelAnimationFrame(review.animation)
    review.box.remove()
    review = undefined
    editorParent.hidden = false
    freeze('')
    renderEvents()
    if (refocus) editor()?.focus()
  }

  function openDiff(event) {
    const note = path()
    if (!note) return
    if (review?.id === event.id) { closeReview(true); return }
    closeReview()
    closeComment()
    trigger.hidden = true
    const box = tag('section', null, 'mu-change-review')
    box.setAttribute('aria-label', '改动审阅')
    box.tabIndex = -1
    const scroll = tag('div', null, 'mu-change-scroll')
    const body = tag('div', null, 'mu-changes')
    scroll.append(body)
    const hunks = []
    for (const block of reviewBlocks(event.before || '', event.after || '')) {
      if (block.common !== undefined) { body.append(tag('pre', block.common)); continue }
      const hunk = tag('section')
      for (const text of block.before) hunk.append(tag('del', text))
      for (const text of block.after) hunk.append(tag('ins', text))
      hunks.push(hunk)
      body.append(hunk)
    }
    const actions = tag('footer'), counter = tag('span')
    let index = 0
    const jump = delta => {
      const at = Math.max(0, Math.min(hunks.length - 1, index + delta))
      hunks[index]?.classList.remove('active')
      index = at
      counter.textContent = (hunks.length ? at + 1 : 0) + ' / ' + hunks.length
      previous.disabled = at <= 0
      next.disabled = at >= hunks.length - 1
      const target = hunks[at]
      if (!target) return
      target.classList.add('active')
      const start = scroll.scrollTop
      const top = start + target.getBoundingClientRect().top - scroll.getBoundingClientRect().top +
        (target.offsetHeight - scroll.clientHeight) / 2
      const end = Math.max(0, Math.min(scroll.scrollHeight - scroll.clientHeight, top))
      cancelAnimationFrame(review.animation)
      if (matchMedia('(prefers-reduced-motion: reduce)').matches || start === end) { scroll.scrollTop = end; return }
      const began = performance.now()
      const move = time => {
        const t = Math.min(1, (time - began) / 220)
        scroll.scrollTop = start + (end - start) * (1 - (1 - t) ** 3)
        if (t < 1) review.animation = requestAnimationFrame(move)
      }
      review.animation = requestAnimationFrame(move)
    }
    const previous = button('∧', () => jump(-1)), next = button('∨', () => jump(1))
    previous.setAttribute('aria-label', '上一处')
    next.setAttribute('aria-label', '下一处')
    const latest = () => events.findLast(e => e.kind === 'update' && e.author === 'agent')?.id === event.id
    const undo = latest() && !event.reverted
    const restore = button(undo ? '撤销此次改动' : '恢复到此版', attempt(async () => {
      restore.disabled = true
      try {
        await flush()
        if (path() !== note || review?.box !== box) return
        if (undo) {
          await refresh()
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
    actions.append(counter, previous, next, button('关闭', () => closeReview(true)), restore)
    box.append(scroll, actions)
    review = {id:event.id, box, jump}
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
  }, true)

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

  return { panel, toggle, openCloud, comment, update, noteChanged, noteRenamed: attempt(refresh) }
}
