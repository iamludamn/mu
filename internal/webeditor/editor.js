import {EditorSelection, EditorState, Transaction} from '@codemirror/state';
import {drawSelection, EditorView, keymap, layer, placeholder, RectangleMarker, ViewPlugin} from '@codemirror/view';
import {defaultKeymap, history, historyKeymap} from '@codemirror/commands';
import {Outline} from './outline.js';
import {remoteUpdate} from './remote.js';
import {htmlPreviewRange} from './markdown-html.js';
import {commentRanges} from './collaboration.js';
import {cellTextOffset} from './markdown-table.js';
import {markdownExtensions} from './markdown.js';
import {LineEndings, browserNotebook, imageURL, rpc} from './workspace.js';
import {listenForKeySounds, playSound} from './sound.js';
import {pastedParts, savePastedImages} from './pictures.js';

// Measure text above block backgrounds. A table row can have several
// independent wrapping columns, each with its own source offsets.
function textRows(view, from, to, origin, className) {
  const start = view.domAtPos(from), end = view.domAtPos(to);
  const line = (start.node.nodeType === 1 ? start.node : start.node.parentElement)?.closest('.cm-line');
  if (!line || line.matches('.mu-image-row, .mu-md-rule')) return null;
  if (line.matches('.mu-table-separator')) return [];
  const doc = line.ownerDocument, range = doc.createRange();
  const block = line.querySelector('.mu-table-cell') ?? line;
  const style = getComputedStyle(block), box = block.getBoundingClientRect();
  const height = parseFloat(style.lineHeight) * view.scaleY;
  const top = box.top + (parseFloat(style.paddingTop) + parseFloat(style.borderTopWidth)) * view.scaleY;
  const runs = [];
  function collect() {
    for (const rect of range.getClientRects()) {
      if (!rect.width || !rect.height) continue;
      const row = Math.floor((rect.top + rect.height / 2 - top) / height);
      runs.push({row, left: rect.left, right: rect.right});
    }
  }
  if (line.matches('.mu-table-row')) {
    for (const cell of line.querySelectorAll('.mu-table-cell')) {
      const walker = doc.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
      for (let text; (text = walker.nextNode());) {
        const base = cellTextOffset(view, text);
        const a = Math.max(0, from - base), b = Math.min(text.length, to - base);
        if (a >= b) continue;
        range.setStart(text, a);
        range.setEnd(text, b);
        collect();
      }
    }
  } else {
    // A preview link replaces its entire source. Map endpoints inside the
    // label back to its text node instead of snapping to the widget edge.
    let a = start, b = end;
    for (const link of line.querySelectorAll('a.mu-link-target, a.mu-footnote')) {
      const node = link.firstChild;
      if (!node) continue;
      const base = view.posAtDOM(link) + (link.classList.contains('mu-footnote') ? 2 : 1);
      if (from >= base && from < base + node.length) a = {node, offset: from - base};
      if (to > base && to <= base + node.length) b = {node, offset: to - base};
    }
    range.setStart(a.node, a.offset);
    range.setEnd(b.node, b.offset);
    collect();
  }
  // Nested inline marks can give overlapping rectangles. Merge touching
  // fragments on one row without filling gaps in bidirectional text.
  runs.sort((a, b) => a.row - b.row || a.left - b.left);
  const merged = [];
  for (const run of runs) {
    const prev = merged.at(-1);
    if (prev?.row === run.row && run.left <= prev.right + 0.5) {
      prev.right = Math.max(prev.right, run.right);
    } else merged.push(run);
  }
  return merged.map(({row, left, right}) => new RectangleMarker(className,
    left - origin.left, top + row * height - origin.top, right - left, height));
}

const textSelection = layer({
  above: true,
  class: 'mu-text-selection',
  markers(view) {
    const markers = [];
    const {doc} = view.state;
    let origin, previews;
    function paint(range, className) {
      if (range.from >= range.to) return;
      if (!origin) {
        // Match CodeMirror's document coordinates even before the first marker is drawn.
        const scroller = view.scrollDOM, bounds = scroller.getBoundingClientRect();
        origin = {
          left: bounds.left - scroller.scrollLeft * view.scaleX,
          top: bounds.top - scroller.scrollTop * view.scaleY,
        };
      }
      // Replaced fences have no visible text rows. Outline the frame in the
      // same non-interactive layer so we never change the widget or its size.
      if (className !== 'mu-selected-text') {
        previews ??= [...view.contentDOM.querySelectorAll('.mu-html-preview')].map(box =>
          ({range:htmlPreviewRange(view, box), frame:box.querySelector('iframe')}));
        for (const block of previews) {
          if (!block.range || range.from > block.range.from || range.to < block.range.to) continue;
          const rect = block.frame.getBoundingClientRect();
          markers.push(new RectangleMarker(className + ' mu-block-highlight',
            rect.left - origin.left, rect.top - origin.top, rect.width, rect.height));
        }
      }
      for (const visible of view.visibleRanges) {
        const start = Math.max(range.from, visible.from), end = Math.min(range.to, visible.to);
        if (start > end) continue;
        const last = doc.lineAt(end).number;
        for (let n = doc.lineAt(start).number; n <= last; n++) {
          const line = doc.line(n), from = Math.max(start, line.from), to = Math.min(end, line.to);
          if (from === to && to === range.to) continue;
          if (from < to) {
            const rows = textRows(view, from, to, origin, className);
            if (rows) {
              for (const row of rows) markers.push(row);
              continue;
            }
          }
          if (className !== 'mu-selected-text') continue;
          const pieces = RectangleMarker.forRange(view, className, EditorSelection.range(from, to));
          for (const piece of pieces) {
            markers.push(piece.width == null ? new RectangleMarker(piece.className, piece.left, piece.top, 3, piece.height) : piece);
          }
        }
      }
    }
    // Paint comments first so the active selection remains visible. Merge
    // overlapping quotes to avoid tinting the same characters twice.
    const comments = view.state.field(commentRanges, false);
    if (comments?.size) {
      let pending, located;
      const cursor = comments.iter(view.viewport.from);
      while (cursor.value && cursor.from < view.viewport.to) {
        if (cursor.value.spec.located) located = {from: cursor.from, to: cursor.to};
        else if (pending && cursor.from < pending.to) pending.to = Math.max(pending.to, cursor.to);
        else {
          if (pending) paint(pending, 'mu-comment-highlight');
          pending = {from: cursor.from, to: cursor.to};
        }
        cursor.next();
      }
      if (pending) paint(pending, 'mu-comment-highlight');
      if (located) paint(located, 'mu-comment-highlight mu-comment-located');
    }
    for (const range of view.state.selection.ranges) paint(range, 'mu-selected-text');
    return markers;
  },
  update: update => update.selectionSet || update.focusChanged || update.geometryChanged ||
    update.viewportChanged || update.docChanged ||
    update.startState.field(commentRanges, false) !== update.state.field(commentRanges, false),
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

export class NoteEditor {
  constructor(parent, path, raw, hooks) {
    this.path = path;
    this.baseline = raw;
    this.endings = new LineEndings(raw);
    this.pastes = new Set();
    this.hooks = hooks;
    const {readOnly = false, embedded = false} = hooks;
    const caret = /^#\s/.test(raw) ? 2 : 0;
    this.view = new EditorView({parent, state: EditorState.create({
      doc: raw, selection: {anchor: caret},
      extensions: [
        EditorView.contentAttributes.of({'aria-label': 'Note body', spellcheck: 'false'}),
        readOnly ? [
          EditorState.readOnly.of(true), EditorView.editable.of(false),
          EditorView.contentAttributes.of({tabindex:'0', 'aria-readonly':'true'}),
          EditorState.changeFilter.of(tr => !!tr.annotation(Transaction.remote)),
        ] : history(),
        EditorView.lineWrapping, drawSelection({cursorBlinkRate: 1000, drawRangeCursor: false}),
        windowCaret, textSelection, placeholder('Write your first line…'),
        markdownExtensions({
          readOnly, embedded, openLink: hooks.openLink,
          resolveImage: ref => {
            const src = imageURL(this.path, ref);
            return !readOnly && !embedded || /^data:/i.test(src) ? src : '';
          },
          openImage: hooks.openImage,
        }),
        readOnly ? [] : [
          ViewPlugin.define(view => this.outline = new Outline(view, rows => hooks.outlineChanged(this, rows))),
          keymap.of([...historyKeymap, ...defaultKeymap]),
          embedded ? [] : EditorView.domEventHandlers({paste: event => this.paste(event)}),
          ViewPlugin.define(view => listenForKeySounds(view.contentDOM, kind => playSound(hooks.sound(), kind))),
          EditorView.updateListener.of(update => {
            if (!update.docChanged || update.transactions.some(tr => tr.annotation(Transaction.remote))) return;
            this.endings.apply(update);
            for (const marker of this.pastes) {
              marker.from = update.changes.mapPos(marker.from, -1);
              marker.to = update.changes.mapPos(marker.to, marker.empty ? -1 : 1);
            }
            hooks.changed(this);
          }),
        ],
      ],
    })});
    this.clean = this.view.state.doc;
  }
  get dirty() { return this.view.state.doc !== this.clean; }
  text() { return this.endings.stringify(this.view.state.doc); }
  get canReload() {
    return !this.dirty && !this.saving && !this.naming && !this.pastes.size && !this.view.compositionStarted;
  }
  applyRemote(raw) {
    const {view} = this;
    const update = remoteUpdate(view.state, raw);
    if (!update.changes.empty) {
      // The reader can be far from the caret. Keep the top line and its
      // intra-line offset, even at the bottom when an agent appends text.
      view.dispatch({...update, effects: view.scrollSnapshot().map(update.changes)});
    }
    this.endings = new LineEndings(raw);
    this.baseline = raw;
    this.clean = view.state.doc;
    return update.changes;
  }
  restoreSnapshot(raw) {
    this.view.dispatch({changes:{from:0, to:this.view.state.doc.length, insert:raw},
      selection:{anchor:0}, userEvent:'input'});
    this.endings = new LineEndings(raw);
  }
  headings() { return this.outline.read(); }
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
    const markdown = await savePastedImages(rpc, this.path, parts, browserNotebook);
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
