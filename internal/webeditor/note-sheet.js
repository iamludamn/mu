import {node} from './controls.js';
import './shell.css';

// The note surface can be mounted without a library, a sync session or a
// desktop window. The full shell adds its navigation and side panels here.
export function createNoteSheet(root) {
  root.classList.add('mu-app');
  const workspace = node('section', 'mu-workspace');
  const sheet = node('section', 'mu-sheet');
  sheet.setAttribute('aria-label', 'Note sheet');
  const editorParent = node('div', 'mu-editor-parent');
  sheet.append(editorParent);
  workspace.append(sheet);
  root.replaceChildren(workspace);
  return {workspace, sheet, editorParent};
}
