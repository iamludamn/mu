import {createCollaboration} from './collaboration.js'
import {actionButton, icon, node, shortcut, trackComposition} from './controls.js'
import {NoteEditor} from './editor.js'
import {lfToRawRange} from './mcp-handoff.js'
import {createSpaceSession, spaceMessage} from './mcp-space-session.js'
import {previewImage} from './pictures.js'
import './mcp-space-editor.css'

export function createSpaceEditor({app, sheet, data, controls}) {
  const lifetime = new AbortController()
  const {signal} = lifetime
  const caps = app.getHostCapabilities() || {}
  const readOnly = !caps.serverTools
  const surface = node('section', 'mu-space-editor')
  const parent = node('div', 'mu-editor-parent')
  const notice = node('div', 'mu-space-notice')
  notice.setAttribute('role', 'alert')
  const extra = node('div', 'mu-space-extra')
  const thread = node('section', 'mu-space-comments')
  const footer = node('footer', 'mu-space-actions')
  const status = node('span')
  status.setAttribute('role', 'status')
  const sync = actionButton('同步草稿', null, syncDraft)
  sync.title = '同步到临时空间（' + shortcut('S') + '）'
  sync.setAttribute('aria-keyshortcuts', 'Meta+S Control+S')
  const state = node('div', 'mu-space-state')
  state.append(status, sync)
  const comments = actionButton('查看批注', 'comment', () => collaboration.toggle())
  const count = node('span')
  comments.append(count)
  const publish = actionButton('保存到 Mu', null, nameCopy)
  const sendLabel = caps.message?.text ? '交给 Agent' : '复制给 Agent'
  const send = actionButton(sendLabel, null, () => collaboration.submitHandoff())
  send.className = 'mu-space-send mu-keep-selection'
  send.prepend(icon('send'))
  footer.append(state, comments, publish, send, controls)
  surface.append(parent, thread, notice, extra, footer)
  sheet.append(surface)
  notice.hidden = extra.hidden = thread.hidden = true
  publish.hidden = send.hidden = comments.hidden = readOnly
  surface.classList.toggle('mu-space-readonly', readOnly)

  let collaboration, polling, observer, reading, busy, naming, queued = 0, feedback = ''
  const note = new NoteEditor(parent, '', data.markdown, {
    embedded:true, readOnly, sound:() => 'Off', outlineChanged:() => {},
    changed:resetFeedback, report, openImage:src => previewImage(src),
  })
  const session = createSpaceSession({app, data, note, signal, updated})
  const composing = trackComposition(note.view.contentDOM)
  const dirty = () => !!(note.dirty || note.view.compositionStarted || session.writing ||
    busy || naming || collaboration?.hasDraft())
  const blocked = () => !!(session.conflict || session.failure)

  function render() {
    if (signal.aborted) return
    status.textContent = readOnly ? '只读快照 · 当前对话无法同步'
      : session.conflict ? '版本冲突' : session.failure ? '未同步'
      : session.writing ? '等待同步确认…' : note.dirty ? '未同步' : feedback || '临时草稿'
    status.title = readOnly ? status.textContent : '临时草稿，只有选择「保存到 Mu」并确认后才会新建笔记'
    sync.hidden = !note.dirty || blocked()
    sync.disabled = publish.disabled = send.disabled = !!busy || !!naming || blocked() || session.writing
    const label = sendLabel + (queued ? '（' + queued + '）' : '')
    if (send.title !== label) {
      send.title = label
      send.setAttribute('aria-label', label)
      send.replaceChildren(icon('send'), label)
    }
    count.textContent = session.events.length || ''
    comments.setAttribute('aria-expanded', String(!thread.hidden))
  }

  function resetFeedback() {
    feedback = ''
    render()
  }

  function updated(changes) {
    if (signal.aborted) return
    if (changes !== undefined) {
      if (changes) {
        feedback = '已更新草稿'
        collaboration?.noteUpdated(changes)
      } else collaboration?.refresh()
    }
    render()
  }

  function warn(message, ...actions) {
    if (signal.aborted) return
    if (blocked() && !actions.length) return report(session.failure || Error(message))
    notice.hidden = false
    notice.replaceChildren(node('span','',message), ...actions)
    if (!blocked()) notice.append(actionButton('关闭提示', 'close', () => { notice.hidden = true }))
  }

  function report(error) {
    if (signal.aborted) return
    if (session.conflict) {
      const latest = node('details')
      latest.append(node('summary','','查看新版'), node('pre','',session.conflict.markdown))
      warn('草稿已在别处更新。本地修改仍在编辑器中，请先复制保留。', latest,
        actionButton('复制本地正文', null, () => showCopy(note.text())),
        actionButton('放弃本地修改并加载新版', null, () => {
          if (composing()) return
          session.discard()
          notice.hidden = !blocked()
          refresh()
        }))
      return
    }
    if (session.failure) {
      warn(error.message, actionButton('重新同步', null, async () => {
        try { await session.retry(); notice.hidden = !blocked() } catch (error) { report(error) }
      }), actionButton('复制正文', null, () => showCopy(note.text())))
      return
    }
    warn(error.message)
  }

  async function syncDraft() {
    if (sync.hidden || sync.disabled || composing() || note.view.compositionStarted || signal.aborted) return
    try {
      await session.flush()
      if (!note.dirty) feedback = '草稿已同步'
      render()
    } catch (error) { report(error) }
  }

  async function refresh() {
    if (readOnly || signal.aborted || dirty() || reading) return
    reading = true
    try {
      await session.refresh(() => !dirty())
      if (feedback === '同步中断') feedback = ''
    } catch { feedback = '同步中断' }
    finally { reading = false; render() }
  }

  function closeExtra() {
    extra.hidden = true
    extra.replaceChildren()
    naming = false
    render()
  }

  function showCopy(text) {
    naming = false
    const field = node('textarea')
    field.readOnly = true
    field.rows = 3
    field.value = text
    field.setAttribute('aria-label', '手动复制内容')
    const copy = actionButton('复制', null, async () => {
      field.select()
      try {
        await navigator.clipboard.writeText(text)
        copy.textContent = '已复制'
      } catch { copy.textContent = '请手动复制' }
    })
    extra.hidden = false
    extra.replaceChildren(field, copy, actionButton('关闭', null, closeExtra))
    field.select()
  }

  // Publishing is a one-time copy. Keep this card on its original space and
  // revision so later edits cannot write to the new notebook path.
  function nameCopy() {
    if (publish.disabled || collaboration.hasDraft()) return warn('请先完成或取消批注。')
    naming = true
    render()
    const input = node('input')
    input.placeholder = '文件夹/笔记.md'
    input.setAttribute('aria-label', '新笔记路径')
    const editing = trackComposition(input)
    const cancel = actionButton('取消', null, closeExtra)
    const submit = actionButton('新建笔记', null, async () => {
      const name = input.value.trim()
      if (!name || editing() || busy || blocked()) return
      busy = input.disabled = submit.disabled = cancel.disabled = true
      render()
      try {
        const path = await session.publish(/\.md$/i.test(name) ? name : name + '.md')
        closeExtra()
        warn('已新建 ' + path + '，后续修改仍保留在临时草稿中。')
      } catch (error) { report(error) }
      finally { busy = input.disabled = submit.disabled = cancel.disabled = false; render() }
    })
    submit.disabled = true
    input.oninput = () => { submit.disabled = !input.value.trim() }
    input.onkeydown = e => {
      if (editing(e) || e.repeat) return
      if (e.key === 'Enter') submit.click()
      if (e.key === 'Escape') cancel.click()
    }
    extra.hidden = false
    extra.replaceChildren(node('span','','只复制当前正文，不含批注'), input, cancel, submit)
    input.focus()
  }

  async function handoff(selected, noteText, passage) {
    if (busy || naming || blocked() || composing()) return {message:'请先完成当前操作。'}
    busy = true
    resetFeedback()
    let text
    try {
      const revision = await session.verify()
      signal.throwIfAborted()
      for (const item of selected) {
        if (!session.events.some(e => e.id === item.id && !e.addressed && (e.version || 0) === (item.version || 0))) {
          throw Error('所选批注已变化，请核对后再发送。')
        }
      }
      if (passage) {
        const {from, to, quote, body} = passage
        if (note.view.state.sliceDoc(from, to) !== quote) throw Error('选段已变化，请重新选择。')
        const range = lfToRawRange(note.text(), from, to)
        passage = {quote:range.text, quoteStart:range.start + 1, body}
      }
      text = spaceMessage({spaceId:data.spaceId, revision, comments:selected, note:noteText, passage})
      if (!caps.message?.text) {
        showCopy(text)
        return {message:'请复制到对话中发送。'}
      }
      const result = await app.sendMessage({role:'user', content:[{type:'text', text}]})
      if (result?.isError) throw Error()
      notice.hidden = true
      closeExtra()
      feedback = '已交给 Agent'
      return {ok:true}
    } catch (error) {
      if (!text) {
        if (blocked()) report(error)
        return {message:error.message}
      }
      if (!signal.aborted && !passage) showCopy(text)
      return {message:passage ? '发送已取消或失败，可重试或按 Enter 保存批注。'
        : '未确认发送，请核对对话后重试或手动复制。'}
    } finally { busy = false; render() }
  }

  if (!readOnly) {
    collaboration = createCollaboration({
      signal, editorParent:parent, path:() => signal.aborted ? null : data.spaceId,
      editor:() => signal.aborted ? null : note.view, rawText:() => note.text(),
      commentLabel:'批注', allowUnfocusedSelection:true, report,
      canComment:() => !blocked() && !busy && !naming && !session.writing,
      flush:async () => {
        await session.flush()
        if (note.dirty) throw Error('正文已变化，请核对后再保存批注。')
      },
      onUnread:() => {},
      rpc:async (method, params) => {
        if (method === 'timeline.events') return session.events.filter(e => e.kind === 'comment').map(e => ({...e}))
        if (method === 'timeline.comment') return session.comment(params.Event)
      },
      quickComment:{
        rawOffsets:true, canSend:() => !!caps.message?.text,
        send:passage => handoff([], '', passage),
      },
      handoff:{
        includeDocument:true, canSend:() => true, submit:handoff,
        onSelection:resetFeedback,
        onError:message => { if (!blocked()) warn(message) },
      },
      onQueueChange:state => { queued = state.queuedCount; render() },
      onToggle:open => { thread.hidden = !open; render() },
    })
    thread.append(collaboration.panel, collaboration.handoffBar)
    collaboration.noteChanged()
    parent.addEventListener('keydown', e => {
      if (composing(e) || !(e.metaKey || e.ctrlKey) || e.key.toLowerCase() !== 's') return
      e.preventDefault()
      if (!e.repeat) syncDraft()
    }, {signal})
    document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh() }, {signal})
    window.addEventListener('focus', refresh, {signal})
    // Cards can stay mounted far above the conversation. Poll only visible
    // editors, requesting just a revision check after the first private read.
    observer = new IntersectionObserver(([entry]) => {
      clearInterval(polling)
      if (!entry.isIntersecting || signal.aborted) return
      refresh()
      polling = setInterval(() => { if (!document.hidden) refresh() }, 3500)
    })
    observer.observe(surface)
  }
  render()

  function changeMode() {
    note.view.requestMeasure()
    requestAnimationFrame(() => { if (!signal.aborted) collaboration?.positionTrigger() })
  }

  function destroy() {
    lifetime.abort()
    observer?.disconnect()
    clearInterval(polling)
    note.view.destroy()
    surface.remove()
  }

  return {changeMode, refresh, dirty, warn, destroy}
}
