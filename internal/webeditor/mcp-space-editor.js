import {createCollaboration} from './collaboration.js'
import {actionButton, icon, node, trackComposition} from './controls.js'
import {NoteEditor} from './editor.js'
import {lfToRawRange} from './mcp-handoff.js'
import {createSpaceSession, manualSpaceMessage} from './mcp-space-session.js'
import {previewImage} from './pictures.js'
import './mcp-space-editor.css'

export function createSpaceEditor({app, sheet, data, controls}) {
  const lifetime = new AbortController()
  const {signal} = lifetime
  const caps = app.getHostCapabilities() || {}
  const surface = node('section', 'mu-space-editor')
  const parent = node('div', 'mu-editor-parent')
  const notice = node('div', 'mu-space-notice')
  notice.setAttribute('role', 'alert')
  const extra = node('div', 'mu-space-extra')
  const thread = node('section', 'mu-space-comments')
  const footer = node('footer', 'mu-space-actions')
  const status = node('span', 'mu-space-state')
  status.setAttribute('role', 'status')
  const comments = actionButton('查看批注', 'comment', () => collaboration.toggle())
  const count = node('span')
  comments.append(count)
  const send = actionButton('发送给 Agent', null, () => {
    if (collaboration) collaboration.submitHandoff()
    else handoff([])
  })
  send.className = 'mu-space-send mu-keep-selection'
  send.prepend(icon('send'))
  footer.append(comments, status, send, controls)
  surface.append(parent, notice, extra, thread, footer)
  sheet.append(surface)
  notice.hidden = extra.hidden = thread.hidden = true
  comments.hidden = !caps.serverTools
  surface.classList.toggle('mu-space-local', !caps.serverTools)

  let collaboration, polling, observer, reading, sending, queued = 0, feedback = ''
  const note = new NoteEditor(parent, '', data.markdown, {
    embedded:true, sound:() => 'Off', outlineChanged:() => {},
    changed:resetFeedback, report, openImage:src => previewImage(src),
  })
  const session = createSpaceSession({app, data, note, signal, updated})
  const composing = trackComposition(note.view.contentDOM)
  const dirty = () => !!(note.dirty || note.view.compositionStarted || session.writing ||
    sending || !extra.hidden || session.undelivered || session.conflict || collaboration?.hasDraft())

  function render() {
    if (signal.aborted) return
    status.textContent = session.conflict ? '版本冲突' : sending ? '发送中…' : feedback
    send.disabled = !!(sending || session.writing || session.conflict)
    const label = '发送给 Agent' + (queued ? '（' + queued + '）' : '')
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
    updateCopy()
  }

  function updated(changes) {
    if (signal.aborted) return
    if (changes !== undefined) {
      if (changes) {
        feedback = '已更新正文'
        collaboration?.noteUpdated(changes)
      } else collaboration?.refresh()
    }
    render()
  }

  function warn(message) {
    if (signal.aborted) return
    notice.hidden = false
    if (session.conflict) {
      const latest = node('details')
      latest.append(node('summary','','查看新版'), node('pre','',session.conflict.markdown))
      notice.replaceChildren(node('span','','正文已在别处更新，本地修改已保留。'), latest,
        actionButton('手动复制', null, showCopy),
        actionButton('放弃本地修改并加载新版', null, () => {
          if (composing()) return
          session.discard()
          notice.hidden = extra.hidden = !session.conflict
          refresh()
        }))
    } else {
      notice.replaceChildren(node('span','',message),
        actionButton('关闭提示', 'close', () => { notice.hidden = true }))
    }
  }

  function report(error) { warn(error.message) }

  async function refresh() {
    if (!caps.serverTools || signal.aborted || dirty() || reading) return
    reading = true
    try {
      await session.refresh(() => !dirty())
      if (feedback === '暂时无法读取新版') feedback = ''
    } catch { feedback = '暂时无法读取新版' }
    finally { reading = false; render() }
  }

  const field = node('textarea')
  field.readOnly = true
  field.rows = 3
  field.setAttribute('aria-label', '手动复制内容')
  const copy = actionButton('复制', null, async () => {
    updateCopy()
    field.select()
    try {
      await navigator.clipboard.writeText(field.value)
      copy.textContent = '已复制'
    } catch { copy.textContent = '请手动复制' }
  })
  extra.append(field, copy, actionButton('关闭', null, () => { extra.hidden = true }))

  function updateCopy() {
    if (extra.hidden) return
    const refs = collaboration?.pendingRefs() || []
    const selected = session.events.filter(e => refs.some(r => r.id === e.id && r.version === (e.version || 0)))
    const message = collaboration?.handoffBar.querySelector('input')?.value.trim()
    field.value = manualSpaceMessage({spaceId:data.spaceId, markdown:note.text(), comments:selected, note:message})
    copy.textContent = '复制'
  }

  function showCopy() {
    extra.hidden = false
    updateCopy()
  }

  async function handoff(selected, noteText, passage) {
    if (sending || composing() || session.writing || session.conflict) return {message:'请先完成当前操作。'}
    sending = true
    notice.hidden = extra.hidden = true
    resetFeedback()
    try {
      if (passage) {
        const {from, to, quote, body} = passage
        if (note.view.state.sliceDoc(from, to) !== quote) throw Error('选段已变化，请重新选择。')
        const range = lfToRawRange(note.text(), from, to)
        passage = {quote:range.text, quoteStart:range.start + 1, body}
      }
      await session.send({comments:selected, note:noteText, passage})
      feedback = note.dirty ? '已发送上一版，新增内容尚未发送' : '已发送给 Agent'
      return {ok:true}
    } catch (error) {
      if (signal.aborted) return {ok:false}
      if (session.conflict) report(error)
      else if (!passage) {
        showCopy()
        if (!collaboration) report(error)
      }
      return {message:error.message}
    } finally { sending = false; render() }
  }

  parent.addEventListener('keydown', e => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') e.preventDefault()
  }, {signal})
  if (caps.serverTools) {
    collaboration = createCollaboration({
      signal, editorParent:parent, path:() => signal.aborted ? null : data.spaceId,
      editor:() => signal.aborted ? null : note.view, rawText:() => note.text(),
      commentLabel:'批注', allowUnfocusedSelection:true, report,
      canComment:() => !session.conflict && !sending && !session.writing,
      flush:async () => {}, onUnread:() => {},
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
        onSelection:resetFeedback, onError:warn,
      },
      onQueueChange:state => {
        // Another reader can add a comment after the last successful handoff.
        if (state.queuedCount > queued) feedback = ''
        queued = state.queuedCount
        render()
      },
      onToggle:open => { thread.hidden = !open; render() },
    })
    thread.append(collaboration.panel, collaboration.handoffBar)
    thread.addEventListener('input', updateCopy, {signal})
    collaboration.noteChanged()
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
