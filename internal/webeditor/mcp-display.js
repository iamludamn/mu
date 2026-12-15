import {applyDocumentTheme, applyHostStyleVariables} from '@modelcontextprotocol/ext-apps'
import {actionButton, icon, node} from './controls.js'

export const availableDisplayModes = ['inline', 'fullscreen', 'pip']

// The host can initiate a transition itself, decline a request, or only
// support inline cards. Keep in-card expansion separate from host state.
export function createDisplay(app, root, changed) {
  // A host approval may return the reader to the inline card. Reopening
  // the document must not dismiss a still-pending comment composer.
  const controls = node('div', 'mu-display-controls mu-keep-selection')
  const expand = actionButton('展开', 'expand', () => switchMode(expanded() ? 'inline' : 'fullscreen'))
  const pip = actionButton('画中画', 'pip', () => switchMode(mode === 'pip' ? 'inline' : 'pip'))
  controls.append(pip, expand)
  let mode = 'inline', supported = [], local = false, pending = false, hostChange = 0
  const expanded = () => local || mode === 'fullscreen'

  function render() {
    const open = expanded()
    const previous = root.dataset.mode
    root.dataset.mode = local ? 'expanded' : mode
    pip.hidden = open || (mode !== 'pip' && !supported.includes('pip'))
    pip.title = mode === 'pip' ? '返回对话' : '画中画'
    pip.setAttribute('aria-label', pip.title)
    expand.hidden = mode === 'pip'
    expand.title = open ? '收起' : '展开'
    expand.setAttribute('aria-label', expand.title)
    expand.setAttribute('aria-expanded', String(open))
    expand.disabled = pip.disabled = pending
    if (root.dataset.mode !== previous) {
      expand.replaceChildren(icon(open ? 'collapse' : 'expand'))
      changed(open)
    }
  }

  function context(ctx) {
    if (ctx.theme) applyDocumentTheme(ctx.theme)
    if (ctx.styles?.variables) applyHostStyleVariables(ctx.styles.variables)
    if (ctx.safeAreaInsets) {
      for (const edge of ['top','right','bottom','left']) {
        root.style.setProperty('--inset-' + edge, Math.max(0,ctx.safeAreaInsets[edge] || 0) + 'px')
      }
    }
    if (ctx.availableDisplayModes) supported = ctx.availableDisplayModes
    if (ctx.displayMode && ctx.displayMode !== mode) {
      hostChange++
      mode = ctx.displayMode
      local = false
    }
    render()
  }

  async function switchMode(target) {
    if (pending || target === 'pip' && !supported.includes('pip')) return
    if (local || (target === 'fullscreen' && !supported.includes(target))) {
      local = target === 'fullscreen'
      render()
      return
    }
    pending = true
    render()
    const initial = hostChange
    try {
      const result = await app.requestDisplayMode({mode:target})
      // A later host-initiated collapse wins over a delayed response.
      if (initial === hostChange) mode = result.mode
    } catch {
      // A rejected fullscreen request can still open the in-card editor.
    } finally {
      local = initial === hostChange && target === 'fullscreen' && mode === 'inline'
      pending = false
      render()
    }
  }

  render()
  app.addEventListener('hostcontextchanged', context)
  function open(target = 'fullscreen') {
    if (mode === 'inline' && !local && (target === 'fullscreen' || target === 'pip')) return switchMode(target)
  }
  return {controls, expanded, context, open}
}
