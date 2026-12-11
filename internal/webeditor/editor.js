import {EditorSelection, EditorState} from '@codemirror/state';
import {drawSelection, EditorView, keymap, layer, placeholder, RectangleMarker, ViewPlugin} from '@codemirror/view';
import {defaultKeymap, history, historyKeymap} from '@codemirror/commands';
import {ensureSyntaxTree} from '@codemirror/language';
import {markdownExtensions} from './markdown.js';
import {LineEndings, imageURL, rpc} from './workspace.js';
import {playSound} from './sound.js';
import {pastedParts, savePastedImages} from './pictures.js';

// MyGo paints the selected text on each line, including a small mark for an
// empty line. Use CodeMirror's bidi/viewport geometry so the same selection
// also stays visible while the comment field owns keyboard focus.
const textSelection = layer({
  above: false,
  class: 'mu-text-selection',
  markers(view) {
    const markers = [];
    const {doc} = view.state;
    for (const range of view.state.selection.ranges) {
      if (range.empty) continue;
      for (const visible of view.visibleRanges) {
        const start = Math.max(range.from, visible.from), end = Math.min(range.to, visible.to);
        if (start > end) continue;
        const last = doc.lineAt(end).number;
        for (let n = doc.lineAt(start).number; n <= last; n++) {
          const line = doc.line(n), from = Math.max(start, line.from), to = Math.min(end, line.to);
          if (from === to && to === range.to) continue;
          const pieces = RectangleMarker.forRange(view, 'mu-selected-text', EditorSelection.range(from, to));
          for (const piece of pieces) {
            markers.push(piece.width == null ? new RectangleMarker(piece.className, piece.left, piece.top, 3, piece.height) : piece);
          }
        }
      }
    }
    return markers;
  },
  update: update => update.selectionSet || update.geometryChanged || update.viewportChanged || update.docChanged,
});

// AppKit keeps a steady insertion point when the writing window loses activation.
const windowCaret = ViewPlugin.fromClass(class {
  constructor(view) {
    this.win = view.dom.ownerDocument.defaultView;
    this.activationChanged = () => {
      const doc = view.dom.ownerDocument;
      view.dom.classList.toggle('mu-inactive-caret', !doc.hasFocus() && doc.activeElement === view.contentDOM);
    };
    this.win.addEventListener('blur', this.activationChanged);
    this.win.addEventListener('focus', this.activationChanged);
    this.activationChanged();
  }
  update(update) { if (update.focusChanged) this.activationChanged(); }
  destroy() {
    this.win.removeEventListener('blur', this.activationChanged);
    this.win.removeEventListener('focus', this.activationChanged);
  }
});

class NoteEditorView extends EditorView {
  moveByChar(start, forward, by) {
    const next = super.moveByChar(start, forward, by);
    if (next.assoc >= 0 || next.head === start.head) return next;
    const line = this.state.doc.lineAt(next.head);
    if (next.head === line.from || next.head === line.to) return next;

    // MyGo places the caret at the start of the following visual row when
    // either arrow reaches a soft wrap. Keep CodeMirror's grapheme and bidi move.
    const before = this.coordsAtPos(next.head, -1);
    const after = this.coordsAtPos(next.head, 1);
    if (before && after && before.bottom <= after.top) {
      return EditorSelection.cursor(next.head, 1, next.bidiLevel, next.goalColumn);
    }
    return next;
  }
}

export class NoteEditor {
  constructor(parent, path, raw, hooks, selection) {
    this.path = path;
    this.baseline = raw;
    this.endings = new LineEndings(raw);
    this.pastes = new Set();
    this.hooks = hooks;
    const caret = selection ?? (/^#\s/.test(raw) ? 2 : 0);
    this.view = new NoteEditorView({parent, state: EditorState.create({
      doc: raw, selection: {anchor: caret},
      extensions: [
        EditorView.contentAttributes.of({'aria-label': 'Note body', spellcheck: 'false'}),
        EditorView.lineWrapping, history(), drawSelection({cursorBlinkRate: 1000, drawRangeCursor: true}),
        windowCaret, textSelection, placeholder('Write your first line…'),
        EditorView.scrollMargins.of(view => {
          const margin = Math.max(0, Math.min(84, (view.scrollDOM.clientHeight - 28) / 2));
          return {top: margin, bottom: margin};
        }),
        markdownExtensions({
          openLink: hooks.openLink, resolveImage: ref => imageURL(this.path, ref),
          openImage: hooks.openImage,
        }),
        keymap.of([...historyKeymap, ...defaultKeymap]),
        EditorView.domEventHandlers({
          paste: event => this.paste(event),
          keydown: event => {
            if (!event.metaKey && !event.ctrlKey && !event.altKey) {
              const kind = {Enter:'enter', ' ':'space', Tab:'space', Backspace:'backspace', Delete:'backspace'}[event.key];
              if (kind || event.key.length === 1) playSound(hooks.sound(), kind || 'normal');
            }
            return false;
          },
        }),
        EditorView.updateListener.of(update => {
          if (!update.docChanged) return;
          this.endings.apply(update);
          for (const marker of this.pastes) {
            marker.from = update.changes.mapPos(marker.from, -1);
            marker.to = update.changes.mapPos(marker.to, marker.empty ? -1 : 1);
          }
          hooks.changed(this);
        }),
      ],
    })});
    this.clean = this.view.state.doc;
  }
  get dirty() { return this.view.state.doc !== this.clean; }
  text() { return this.endings.stringify(this.view.state.doc); }
  restoreSnapshot(raw) {
    this.view.dispatch({changes:{from:0, to:this.view.state.doc.length, insert:raw},
      selection:{anchor:0}, userEvent:'input'});
    this.endings = new LineEndings(raw);
  }
  headings() {
    const {state} = this.view;
    const tree = ensureSyntaxTree(state, state.doc.length, 20);
    const result = [];
    tree?.iterate({enter(node) {
      const match = /^(?:ATX|Setext)Heading(\d)$/.exec(node.name);
      if (match) {
        const line = state.doc.lineAt(node.from);
        result.push({line: line.number, level: Number(match[1]),
          title: line.text.replace(/^\s*#{1,6}\s+|\s+#+\s*$/g, '')});
        return false;
      }
    }});
    return result;
  }
  paste(event) {
    const parts = pastedParts(event.clipboardData);
    if (!parts.length) return false;
    event.preventDefault();
    const {from, to, empty} = this.view.state.selection.main;
    const marker = {from, to, empty};
    this.pastes.add(marker);
    marker.done = this.insertImages(parts, marker).catch(this.hooks.report).finally(() => this.pastes.delete(marker));
    return true;
  }
  async insertImages(parts, marker) {
    const markdown = await savePastedImages(rpc, this.path, parts);
    const {from, to} = marker;
    const {doc} = this.view.state;
    const prefix = from && doc.lineAt(from).from !== from ? '\n\n' : '';
    const suffix = to < doc.length && doc.lineAt(to).to !== to ? '\n\n' : '';
    const insert = prefix + markdown + suffix;
    this.view.dispatch({changes:{from,to,insert}, selection:{anchor:from+insert.length}, userEvent:'input.paste'});
  }
  async flush() {
    await Promise.all(Array.from(this.pastes, marker => marker.done));
    while (this.dirty) {
      this.saving ||= this.saveChanges().finally(() => { this.saving = null; });
      await this.saving;
    }
  }
  async saveChanges() {
    while (this.dirty) {
      const doc = this.view.state.doc, raw = this.endings.stringify(doc);
      if (raw !== this.baseline) await rpc('store.save', {path:this.path, previous:this.baseline, text:raw});
      this.baseline = raw;
      this.clean = doc;
    }
  }
}
