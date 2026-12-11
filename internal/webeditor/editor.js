import {EditorState} from '@codemirror/state';
import {EditorView, keymap} from '@codemirror/view';
import {defaultKeymap, history, historyKeymap} from '@codemirror/commands';
import {ensureSyntaxTree} from '@codemirror/language';
import {markdownExtensions} from './markdown.js';
import {LineEndings, imageURL, rpc} from './workspace.js';
import {playSound} from './sound.js';
import {pastedParts, savePastedImages} from './pictures.js';

export class NoteEditor {
  constructor(parent, path, raw, hooks, selection) {
    this.path = path;
    this.baseline = raw;
    this.endings = new LineEndings(raw);
    this.pastes = new Set();
    this.hooks = hooks;
    const caret = selection ?? (/^#\s/.test(raw) ? 2 : 0);
    this.view = new EditorView({parent, state: EditorState.create({
      doc: raw, selection: {anchor: caret},
      extensions: [
        EditorView.contentAttributes.of({'aria-label': 'Note body', spellcheck: 'false'}),
        EditorView.lineWrapping, history(),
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
