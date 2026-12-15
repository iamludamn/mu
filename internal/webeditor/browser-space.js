import {browserRPC} from './browser-store.js';
import {browserSpaceAccess} from './browser-sync.js';
import {createCollaboration} from './collaboration.js';
import {actionButton, node} from './controls.js';
import {NoteEditor} from './editor.js';
import {createNoteSheet} from './note-sheet.js';
import {previewImage} from './pictures.js';

// The website can annotate a space. Only the host's chat card can send it.
export function openBrowserSpace(target) {
  const access = browserSpaceAccess(browserRPC, target);
  const {path, spaceId} = target;
  const title = path ? '笔记' : '聊天文档';
  const root = document.getElementById('mu');
  root.classList.add('mu-web-space');
  document.title = (path || title) + ' · Mu';
  const {workspace, sheet, editorParent} = createNoteSheet(root);
  const nav = node('nav', 'mu-note-nav');
  const status = node('span', '', '正在读取' + title + '…');
  status.setAttribute('role', 'status');
  const comments = actionButton('查看批注', 'comment', () => collaboration.toggle());
  comments.hidden = true;
  const panel = node('div', 'mu-timeline-parent');
  panel.inert = true;
  const close = actionButton('关闭批注', null, () => collaboration.toggle(false));
  close.className = 'mu-timeline-scrim';
  close.textContent = '';
  const warning = node('div', 'mu-save-conflict');
  warning.setAttribute('role', 'alert');
  warning.hidden = true;
  nav.append(status, node('span','mu-spacer'), comments);
  sheet.prepend(nav, warning);
  workspace.append(panel, close);

  let note, collaboration, revision, eventsRevision, events, loading, writing, generation = 0;
  function layout() { root.classList.toggle('mu-slide-over', root.clientWidth < 820); }
  layout();
  window.addEventListener('resize', layout);
  window.addEventListener('hashchange', () => location.reload());
  document.addEventListener('keydown', event => {
    if (event.key === 'Escape' && !event.defaultPrevented && !event.isComposing) collaboration?.toggle(false);
  });

  function report(error) {
    const text = error.status === 401 ? '请在此浏览器通过 Cloud sync 连接当前 Mu 服务，再重试。'
      : error.status === 404 ? '找不到此' + title + '。'
      : error.status === 412 ? '文档或工作区已更改，请核对后重试。'
      : '暂时无法读取' + title + '，请稍后重试。';
    warning.hidden = false;
    warning.replaceChildren(node('p','',text), actionButton('重试', null, refresh));
    if (!note || [401,403,404,412].includes(error.status)) {
      collaboration?.toggle(false);
      collaboration?.dismissTrigger();
      editorParent.hidden = comments.hidden = true;
      status.textContent = title;
      warning.append(actionButton('打开 Mu', null, () => { location.hash = 'library'; }));
    }
  }

  async function comment(input) {
    if (writing) throw Error('正在保存批注。');
    writing = true;
    generation++;
    const {view} = note;
    const selected = view.state.selection.main;
    try {
      // Editing a note comment reuses its original LF position. The ordinary
      // editor omits that field for existing comments, but review requires it.
      const quoteStart = input.quoteStart ?? events.find(e => e.id === input.id)?.quoteStart;
      const result = await access.comment(revision, {...input, quoteStart});
      revision = result.revision;
      const saved = result.event;
      const index = events.findIndex(event => event.id === saved.id);
      if (index < 0) events.push(saved);
      else events[index] = saved;
      // Don't let a later diff map the just-annotated selection onto new words.
      if (!selected.empty && selected.eq(view.state.selection.main) && input.quoteStart &&
          view.state.sliceDoc(selected.from, selected.to) === input.quote.replace(/\r\n?/g, '\n')) {
        view.dispatch({selection:{anchor:selected.head}});
      }
      warning.hidden = true;
      status.textContent = '批注已保存，回到聊天卡片发送给 Agent。';
      return saved;
    } catch (error) {
      if ([409,412].includes(error.status)) throw Error('文档或批注已更新，请先复制意见，再关闭批注并核对新版。');
      throw Error('批注未确认保存，请核对连接后重试。');
    } finally { writing = false; }
  }

  function mount(markdown) {
    note = new NoteEditor(editorParent, '', markdown, {
      readOnly:true, embedded:true, openImage:src => previewImage(src),
    });
    collaboration = createCollaboration({
      editorParent, path:() => path || spaceId, editor:() => note.view, rawText:() => note.text(),
      commentLabel:'批注', allowUnfocusedSelection:true, quickComment:{rawOffsets:!!spaceId},
      onUnread:() => {}, flush:async () => {},
      rpc:async (method, params) => {
        if (method === 'timeline.events') return events.map(event => ({...event}));
        if (method === 'timeline.comment') return comment(params.Event);
      },
      onToggle:open => {
        panel.inert = !open;
        comments.setAttribute('aria-expanded', String(open));
        workspace.classList.toggle('mu-timeline-open', open);
      },
      report:error => { status.textContent = error.message; },
    });
    panel.append(collaboration.panel);
    collaboration.noteChanged();
  }

  async function refresh() {
    if (loading || writing || collaboration?.hasDraft() || document.hidden) return;
    loading = true;
    const current = generation;
    try {
      const value = await access.read(revision, eventsRevision);
      if (current !== generation || collaboration?.hasDraft()) return;
      warning.hidden = true;
      if (editorParent.hidden || !note || value.markdown !== undefined && value.markdown !== note.baseline) {
        status.textContent = path ? '笔记 · 批注会同步到 Mu' : '聊天文档 · 可划词批注';
      }
      editorParent.hidden = comments.hidden = false;
      if (value.unchanged) return;
      revision = value.revision;
      eventsRevision = value.eventsRevision;
      events = value.events.filter(event => event.kind === 'comment');
      if (!note) mount(value.markdown);
      else if (value.markdown !== note.baseline) collaboration.noteUpdated(note.applyRemote(value.markdown));
      else await collaboration.refresh();
    } catch (error) {
      if (current === generation) report(error);
    } finally { loading = false; }
  }

  window.addEventListener('focus', refresh);
  document.addEventListener('visibilitychange', refresh);
  setInterval(refresh, 3500);
  return refresh();
}
