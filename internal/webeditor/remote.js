import {diff} from '@codemirror/merge';
import {Transaction} from '@codemirror/state';

// Diff normalized editor text, not the on-disk line endings. Separate edits
// must leave intervening selections, history and comment anchors intact.
export function remoteUpdate(state, raw) {
  const text = raw.replace(/\r\n?/g, '\n');
  const changes = state.changes(diff(state.doc.toString(), text, {scanLimit: 1000, timeout: 30})
    .map(({fromA, toA, fromB, toB}) => ({from: fromA, to: toA, insert: text.slice(fromB, toB)})));
  return {changes, annotations: [Transaction.remote.of(true), Transaction.addToHistory.of(false)]};
}
