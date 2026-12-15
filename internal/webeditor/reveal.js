// Follow only a saved revision of the note already on screen. An acknowledgement
// on the next wait means the editor, not just the transport, located the quote.
export function followCitations(rpc, active, reveal) {
  let reader
  const hash = async value => {
    const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(value))
    return Array.from(new Uint8Array(bytes), b => b.toString(16).padStart(2,'0')).join('')
  }
  const current = () => !document.hidden && active()
  async function listen(session) {
    const {path, text, controller} = session
    const key = await hash(path + '\0' + await hash(text))
    let ack
    while (!controller.signal.aborted) {
      const target = await rpc('workspace.reveal', {key, ack}, controller.signal)
      const note = current()
      if (reader !== session || !note || note.path !== path || note.baseline !== text) return
      ack = target.id && reveal(target.from, target.length) ? target.id : undefined
    }
  }
  function refresh() {
    const note = current()
    if (note && reader?.path === note.path && reader.text === note.baseline) return
    reader?.controller.abort()
    reader = undefined
    if (!note) return
    const session = reader = {path:note.path, text:note.baseline, controller:new AbortController()}
    listen(session).catch(async () => {
      // Old/offline servers still support ordinary manual navigation.
      if (!session.controller.signal.aborted) await new Promise(resolve => setTimeout(resolve, 60000))
    }).finally(() => { if (reader === session) reader = undefined })
  }
  document.addEventListener('visibilitychange', refresh)
  window.addEventListener('pagehide', () => reader?.controller.abort())
  return refresh
}
