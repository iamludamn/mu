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
  let events = [], revision, generation = 0, cloud = {}
  const seenAgents = new Map()
  let commentBox, review, cloudBox, cloudStatus, dismissed, pulse, pulseTimer, scrollToNewest = false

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
    trigger.hidden = !view || !view.hasFocus || view.state.selection.main.empty || view.composing ||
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
    for (const event of pulse ? [...events, pulse] : events) {
      if (event !== pulse && !openComment(event)) continue
      const at = quoteOffset(text, event)
      const key = at + ':' + event.quote?.length
      if (at < 0 || seen.has(key)) continue
      seen.add(key)
      ranges.push(highlight.range(at, at + event.quote.length))
    }
    if (!view.state.field(commentRanges, false)) {
      if (!ranges.length) return
      view.dispatch({ effects: StateEffect.appendConfig.of(commentRanges) })
    }
    view.dispatch({ effects: setMarks.of(Decoration.set(ranges, true)) })
  }

  function locate(event) {
    const view = editor()
    if (!view) return
    const at = quoteOffset(view.state.doc.toString(), event)
    if (at === -1) return
    closeReview()
    pulse = event
    markQuotes()
    clearTimeout(pulseTimer)
    pulseTimer = setTimeout(() => { pulse = ''; markQuotes() }, 950)
    view.dispatch({effects: EditorView.scrollIntoView(at, {y:'start'})})
  }

  function renderEvents() {
    const list = document.createDocumentFragment()
    if (!events.length) list.append(tag('p', '划词即可添加评论', 'mu-timeline-empty'))
    for (const event of events) {
      const item = tag('article')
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
        item.append(time)
        item.classList.toggle('author-user', event.author === 'user')
        if (event.quote && event.author === 'user') item.append(button('「' + event.quote + '」', () => locate(event)))
        item.append(tag('p', event.body))
      }
      list.append(item)
    }
    panel.replaceChildren(list)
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
    const agents = events.filter(e => e.author === 'agent').map(e => e.id)
    if (!seenAgents.has(current) || !panel.hidden) seenAgents.set(current, new Set(agents))
    onUnread(agents.some(id => !seenAgents.get(current).has(id)))
    markQuotes()
    renderEvents()
    if (!panel.hidden && (scrollToNewest || previous < events.length && atBottom)) {
      panel.scrollTop = panel.scrollHeight
      scrollToNewest = false
    }
  }

  function toggle(open = panel.hidden) {
    if (open !== panel.hidden) return open
    if (open) { closeComment(); scrollToNewest = true }
    else closeReview()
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
    if (commentBox || review) return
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
    let composing = false, saving = false
    body.oncompositionstart = () => { composing = true }
    body.oncompositionend = () => { composing = false }
    body.oninput = () => {
      send.disabled = saving || !body.value.trim()
      body.style.height = 'auto'
      body.style.height = body.scrollHeight + 'px'
      positionComment(form)
    }
    body.onkeydown = e => {
      if (e.isComposing || composing || e.keyCode === 229) return
      if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
        e.preventDefault()
        if (!e.repeat) form.requestSubmit()
      }
    }
    form.append(body, send)
    form.onsubmit = async event => {
      event.preventDefault()
      const text = body.value.trim()
      if (!text || composing || saving || send.disabled || editor() !== view) return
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
    if (e.key === 'Escape' && commentBox) closeComment(true)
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
