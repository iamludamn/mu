import './pictures.css';

const imageFile = file => /^image\/(png|jpeg|gif|webp)$/i.test(file.type);
function readFile(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve({Format:file.type.slice(6), Data:reader.result.split(',')[1]});
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(file);
  });
}

// Rich clipboard selections can contain text on either side of an image.
// Read inert HTML, and map file placeholders back to the ordered paste items.
export function pastedParts(clipboard) {
  if (!clipboard) return [];
  const files = Array.from(clipboard.files).filter(imageFile);
  const parts = [];
  const html = clipboard.getData('text/html');
  let images = 0, text = '';
  function flushText() { if (text) parts.push(text); text = ''; }
  function visit(node) {
    if (node.nodeType === Node.TEXT_NODE) { text += node.nodeValue; return; }
    if (['SCRIPT','STYLE','HEAD','NOSCRIPT'].includes(node.nodeName)) return;
    if (node.nodeName === 'BR') { text += '\n'; return; }
    if (node.nodeName === 'IMG') {
      const inline = /^data:image\/(png|jpeg|gif|webp);base64,([a-z\d+/=\s]+)$/i.exec(node.getAttribute('src') || '');
      const file = files[images];
      if (file || inline) {
        flushText();
        parts.push(file || {Format:inline[1].toLowerCase(), Data:inline[2]});
        images++;
      } else text += node.getAttribute('alt') || '';
      return;
    }
    const block = ['P','DIV','LI'].includes(node.nodeName);
    if (block && text && !text.endsWith('\n')) text += '\n';
    for (const child of node.childNodes) visit(child);
    if (block && node.nextSibling && text && !text.endsWith('\n')) text += '\n';
  }
  if (html && /<img[\s/>]/i.test(html)) {
    const template = document.createElement('template');
    template.innerHTML = html;
    visit(template.content);
  }
  if (!images) return files;
  flushText();
  return parts.concat(files.slice(images));
}
export async function savePastedImages(rpc, path, parts, embed = false) {
  const images = await Promise.all(parts.filter(part => typeof part !== 'string')
    .map(part => part instanceof File ? readFile(part) : part));
  const refs = embed ? images.map(image => 'data:image/' + image.Format + ';base64,' + image.Data.replace(/\s/g, ''))
    : await rpc('store.paste', {path, images});
  let index = 0, result = '', lastImage = false;
  for (const part of parts) {
    const isImage = typeof part !== 'string';
    const next = isImage ? '![Image](' + refs[index++] + ')' : part;
    if (result && (isImage || lastImage)) {
      const breaks = (result.match(/\n*$/)[0] + next.match(/^\n*/)[0]).length;
      result += '\n'.repeat(Math.max(0, 2 - breaks));
    }
    result += next; lastImage = isImage;
  }
  return result;
}

export function previewImage(src, location, view) {
  const dialog = document.createElement('dialog');
  dialog.className = 'mu-picture'; dialog.setAttribute('aria-label', 'Image preview');
  const image = document.createElement('img');
  image.alt = location?.alt || 'Image preview';
  image.onload = () => {
    // The native preview enlarges small images up to double their intrinsic size.
    image.style.width = image.naturalWidth * 2 + 'px';
    image.style.setProperty('--mu-image-ratio', image.naturalWidth / image.naturalHeight);
  };
  image.src = src;
  const close = document.createElement('button');
  close.className = 'mu-picture-close'; close.setAttribute('aria-label', 'Close image preview');
  close.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18"/></svg>';
  const original = view?.state.doc;
  const edit = document.createElement('button');
  edit.textContent = 'Edit Markdown'; edit.className = 'mu-picture-edit';
  edit.hidden = !location;
  edit.onclick = () => {
    dialog.close();
    if (view && view.state.doc === original) {
      view.dispatch({selection:{anchor:location.to}, scrollIntoView:true}); view.focus();
    }
  };
  close.onclick = () => dialog.close();
  const bar = document.createElement('div');
  bar.className = 'mu-picture-caption';
  const caption = document.createElement('span');
  caption.textContent = image.alt;
  bar.append(caption, edit);
  dialog.append(image, close, bar); document.body.append(dialog); dialog.showModal();
  dialog.addEventListener('click', event => { if (event.target === dialog) dialog.close(); });
  dialog.addEventListener('keydown', e => { if (e.key === ' ') e.preventDefault(); });
  dialog.addEventListener('keyup', e => { if (e.key === ' ') { e.preventDefault(); dialog.close(); } });
  dialog.addEventListener('close', () => dialog.remove(), {once:true});
}
