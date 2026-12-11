import { StateEffect, StateField } from '@codemirror/state'
import { Decoration, EditorView } from '@codemirror/view'
import { diffLines } from 'diff'
import './collaboration.css'

const setMarks = StateEffect.define()
const quotes = StateField.define({
  create: () => Decoration.none,
  update(value, tr) {
    const effect = tr.effects.find(effect => effect.is(setMarks))
    return effect ? effect.value : value.map(tr.changes)
  },
  provide: field => EditorView.decorations.from(field),
})
const highlight = Decoration.mark({ class: 'mu-comment-highlight' })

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

function dialog(label) {
  const el = tag('dialog', null, 'mu-collab-dialog')
  el.setAttribute('aria-label', label)
  el.addEventListener('close', () => el.remove(), { once: true })
  document.body.append(el)
  return el
}

export function createCollaboration({ rpc, path, editor, flush, restoreSnapshot, report, freeze, onToggle }) {
  const panel = tag('aside', null, 'mu-timeline')
  panel.hidden = true
  panel.setAttribute('aria-label', '事件流')
  const trigger = button('评论', () => comment())
  trigger.className = 'mu-comment-trigger'
  trigger.hidden = true
  trigger.onpointerdown = event => event.preventDefault()
  document.body.append(trigger)
  let events = [], revision, generation = 0, cloud = {}
  let commentBox, review, cloudBox, cloudStatus

  const attempt = fn => async () => {
    try { await fn() } catch (error) { report(error) }
  }

  function selection() {
    const view = editor()
    if (!view || view.composing) return ''
    const { from, to } = view.state.selection.main
    return view.state.sliceDoc(from, to)
  }

  function positionTrigger() {
    const view = editor()
    const selected = window.getSelection()
    trigger.hidden = true
    if (!view || !selected?.rangeCount || selected.isCollapsed || !view.contentDOM.contains(selected.anchorNode) ||
        !view.contentDOM.contains(selected.focusNode) || review?.open || commentBox?.open || view.composing) return
    const range = selected.getRangeAt(0)
    if (!range.toString().trim()) return
    const rect = range.getBoundingClientRect()
    if (!rect.height || rect.bottom < 0 || rect.top > innerHeight) return
    trigger.style.left = Math.max(5, Math.min(rect.left, innerWidth - 65)) + 'px'
    trigger.style.top = Math.max(4, rect.top - 32) + 'px'
    trigger.hidden = false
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
      if (event.kind !== 'comment' || event.author !== 'user' || event.addressed || !event.quote || seen.has(event.quote)) continue
      seen.add(event.quote)
      const at = text.indexOf(event.quote)
      if (at !== -1) ranges.push(highlight.range(at, at + event.quote.length))
    }
    if (!view.state.field(quotes, false)) {
      if (!ranges.length) return
      view.dispatch({ effects: StateEffect.appendConfig.of(quotes) })
    }
    view.dispatch({ effects: setMarks.of(Decoration.set(ranges, true)) })
  }

  function locate(quote) {
    const view = editor()
    if (!view) return
    const at = view.state.doc.toString().indexOf(quote)
    if (at === -1) return
    view.dispatch({ selection: { anchor: at, head: at + quote.length },
      effects: EditorView.scrollIntoView(at, { y: 'center' }) })
    view.focus()
  }

  function renderEvents() {
    const list = document.createDocumentFragment()
    if (!events.length) list.append(tag('p', '划词即可添加评论', 'mu-timeline-empty'))
    for (const event of events) {
      const item = tag('article')
      const stamp = new Date(event.createdAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
      item.append(tag('time', stamp + (event.reverted ? ' · 已撤销' : '')))
      if (event.kind === 'update') {
        const open = button(event.summary || '查看改动', () => openDiff(event))
        open.disabled = event.author !== 'agent'
        item.append(open)
      } else {
        if (event.quote) item.append(button('「' + event.quote + '」', () => locate(event.quote)))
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
    events = result || []
    markQuotes()
    renderEvents()
  }

  function toggle(open = panel.hidden) {
    panel.hidden = !open
    onToggle?.(open)
    if (open) void attempt(refresh)()
    return open
  }

  function comment() {
    if (commentBox?.open) return
    const quote = selection()
    const note = path()
    if (!note || !quote.trim()) return
    const box = dialog('添加评论')
    commentBox = box
    const form = tag('form')
    const body = tag('textarea')
    body.required = true
    body.placeholder = '写下评论…'
    body.setAttribute('aria-label', '写下评论')
    const cancel = button('取消', () => box.close())
    const send = tag('button', '发送')
    send.type = 'submit'
    const actions = tag('footer')
    actions.append(cancel, send)
    form.append(tag('blockquote', quote), body, actions)
    box.append(form)
    form.onsubmit = async event => {
      event.preventDefault()
      const text = body.value.trim()
      if (!text || send.disabled || path() !== note) return
      send.disabled = true
      try {
        await flush()
        if (path() !== note) return
        await rpc('timeline.append', { Path: note, Event: { kind: 'comment', author: 'user', quote, body: text } })
        box.close()
        await refresh()
        await rpc('cloud.sync')
      } catch (error) { report(error) }
      finally { send.disabled = false }
    }
    body.onkeydown = e => {
      if (e.key === 'Enter' && !e.isComposing && !e.shiftKey) {
        e.preventDefault()
        form.requestSubmit()
      }
    }
    trigger.hidden = true
    box.showModal()
    body.focus()
  }

  function openDiff(event) {
    const note = path()
    if (!note || review?.open) return
    const box = dialog('改动审阅')
    review = box
    box.classList.add('mu-change-review')
    box.addEventListener('close', () => freeze?.(''), { once: true })
    freeze?.(event.id)
    const body = tag('div', null, 'mu-changes')
    const hunks = []
    let hunk, index = 0
    for (const part of diffLines(event.before || '', event.after || '')) {
      if (part.added || part.removed) {
        if (!hunk) { hunk = tag('section'); body.append(hunk); hunks.push(hunk) }
        hunk.append(tag(part.added ? 'ins' : 'del', part.value))
      } else {
        body.append(tag('pre', part.value))
        hunk = undefined
      }
    }
    const actions = tag('footer')
    const jump = delta => {
      index = Math.min(hunks.length - 1, Math.max(0, index + delta))
      hunks[index]?.scrollIntoView({ block: 'center' })
      previous.disabled = index <= 0
      next.disabled = index >= hunks.length - 1
    }
    const previous = button('上一处', () => jump(-1))
    const next = button('下一处', () => jump(1))
    const latest = () => events.findLast(e => e.kind === 'update' && e.author === 'agent')?.id === event.id
    const undo = latest() && !event.reverted
    const restore = button(undo ? '撤销此次改动' : '恢复到此版本', attempt(async () => {
      restore.disabled = true
      try {
        await flush()
        if (path() !== note || !box.open) return
        if (undo) {
          await refresh()
          if (!latest() || events.find(e => e.id === event.id)?.reverted) throw Error('改动记录已更新，请重新打开审阅。')
        }
        if (!editor()) return
        restoreSnapshot((undo ? event.before : event.after) || '')
        await flush()
        if (undo || event.reverted) await rpc('timeline.revert', { Path: note, ID: event.id, Reverted: undo })
        box.close()
        await refresh()
        await rpc('cloud.sync')
      } finally { restore.disabled = false }
    }))
    if (!hunks.length) body.append(tag('p', '此记录没有可显示的差异。'))
    restore.disabled = !event.before && !event.after
    actions.append(previous, next, restore, button('关闭', () => box.close()))
    box.append(tag('h2', event.summary || '改动审阅'), body, actions)
    box.showModal()
    jump(0)
  }

  async function openCloud() {
    if (cloudBox?.isConnected) return
    const box = dialog('Cloud sync')
    cloudBox = box
    function draw(message = '') {
      const form = tag('form')
      const actions = tag('footer')
      const url = tag('input'), token = tag('input')
      cloudStatus = tag('p', cloud.Status || '', 'mu-cloud-status')
      cloudStatus.setAttribute('role', 'status')
      form.append(tag('h2', 'Cloud sync'))
      if (cloud.Profile || cloud.Connected) {
        form.append(tag('p', cloud.Profile || cloud.URL), cloudStatus)
        if (cloud.Profile) form.append(tag('p', 'Configured by Mu/sync.json. Restart Mu after changing it.'))
      } else {
        url.type = 'url'; url.value = cloud.URL || ''; url.placeholder = 'https://notes.example.com'
        token.type = 'password'; token.autocomplete = 'off'
        for (const [name, input] of [['Server URL', url], ['Bearer token', token]]) {
          const label = tag('label', name)
          input.required = true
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
          const state = await rpc('workspace.poll')
          cloud = state.Cloud || {}
          if (box.open) draw(warning || '')
        } catch (e) { error.textContent = e.message }
        finally { busy = false }
      }
      if (!cloud.Profile && cloud.URL) actions.append(button('Disconnect', () => change(() => rpc('cloud.disconnect'))))
      actions.append(button('Close', () => box.close()))
      if (cloud.Connected) actions.append(button('Sync now', () => change(() => rpc('cloud.sync'))))
      else if (!cloud.Profile) {
        const connect = tag('button', 'Connect')
        connect.type = 'submit'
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
    review?.close()
    commentBox?.close()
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

  return { panel, toggle, openCloud, comment, update, noteChanged }
}
