import {ensureSyntaxTree, syntaxTree, syntaxTreeAvailable} from '@codemirror/language';

function extract(doc, tree) {
  const headings = [];
  tree.iterate({enter(node) {
    const match = /^(?:ATX|Setext)Heading(\d)$/.exec(node.name);
    if (match) {
      const line = doc.lineAt(node.from);
      headings.push({line:line.number, level:Number(match[1]),
        title:line.text.replace(/^\s*#{1,6}\s+|\s+#+\s*$/g, '')});
      return false;
    }
    // No document headings inside these blocks, including embedded code.
    if (/^(?:Paragraph|Table|FencedCode|CodeBlock|HTMLBlock)$/.test(node.name)) return false;
  }});
  return headings;
}

// One per editor view. null is an unfinished parse, [] a completed empty outline.
export class Outline {
  constructor(view, publish) {
    this.view = view;
    this.publish = publish;
    this.rows = null;
  }

  update(update) {
    if (this.closed) return;
    if (update.docChanged) {
      this.cancel();
      this.rows = null;
      // Coalesce typing and remote transactions, even if no save follows.
      this.schedule(120, true);
    } else if (!this.rows && syntaxTree(update.state) !== syntaxTree(update.startState) && syntaxTreeAvailable(update.state)) {
      this.schedule(0);
    }
  }

  read() {
    if (this.closed || this.rows) return this.rows;
    const {state} = this.view;
    const tree = ensureSyntaxTree(state, state.doc.length, 3);
    if (tree) {
      this.rows = extract(state.doc, tree);
      this.resolve?.(this.rows);
      this.resolve = this.ready = undefined;
    } else if (!this.timer) {
      this.schedule(16);
    }
    return this.rows;
  }

  // CodeMirror stops its own background work beyond the viewport lookahead.
  // Continue the same parse in short, interruptible slices until it completes.
  schedule(delay, changed = false) {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => {
      this.timer = undefined;
      const rows = this.read();
      if (rows || changed) this.publish(rows);
    }, delay);
  }

  whenReady() {
    if (this.closed) return null;
    return this.rows ?? (this.ready ??= new Promise(resolve => { this.resolve = resolve; }));
  }

  cancel() {
    clearTimeout(this.timer);
    this.timer = undefined;
    this.resolve?.(null);
    this.resolve = this.ready = undefined;
  }

  destroy() { this.closed = true; this.cancel(); }
}
