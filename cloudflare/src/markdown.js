// Root ATX headings delimit a section. Keep positions in the original document
// so targeted edits preserve untouched line endings and nested subheadings.
export function sectionRange(source, title) {
  let fence = '', section, level, end;
  const lines = /[^\r\n]*(?:\r\n|\n|\r|$)/g;
  for (const match of source.matchAll(lines)) {
    const line = match[0].replace(/[\r\n]+$/, '');
    const marker = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line);
    if (marker) {
      if (!fence && (marker[1][0] === '~' || !marker[2].includes('`'))) fence = marker[1];
      else if (fence && marker[1][0] === fence[0] && marker[1].length >= fence.length && !marker[2].trim()) fence = '';
      continue;
    }
    if (fence) continue;
    const heading = /^ {0,3}(#{1,6})(?:[ \t]+(.*)|$)/.exec(line);
    if (!heading) continue;
    const depth = heading[1].length;
    if (section && end === undefined && depth <= level) end = match.index;
    const label = (heading[2] || '').replace(/[ \t]+#+[ \t]*$/, '').trim();
    if (label !== title) continue;
    if (section) throw new Error('Heading is ambiguous. Use a unique heading or a unique text replacement.');
    section = {start: match.index, body: match.index + match[0].length};
    level = depth;
  }
  if (!section) throw new Error('Heading not found');
  return {...section, end: end ?? source.length};
}

export function editMarkdown(source, edit) {
  if (edit.operation === 'append') return source + edit.content;
  if (edit.operation === 'replace_text') {
    if (!edit.find) throw new Error('Supply nonempty text to find');
    const index = source.indexOf(edit.find);
    if (index < 0 || source.indexOf(edit.find, index + 1) !== -1) throw new Error('Text must match exactly once');
    return source.slice(0, index) + edit.content + source.slice(index + edit.find.length);
  }
  if (!edit.section) throw new Error('Supply a heading to replace its section body');
  const {body, end} = sectionRange(source, edit.section);
  const newline = source.includes('\r\n') ? '\r\n' : '\n';
  const heading = source.slice(0, body);
  const prefix = edit.content && !/[\r\n]$/.test(heading) ? newline : '';
  const separator = edit.content && end < source.length && !/[\r\n]$/.test(edit.content) ? newline : '';
  return heading + prefix + edit.content + separator + source.slice(end);
}
