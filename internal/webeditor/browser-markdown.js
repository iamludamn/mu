// Keep imported line endings and any UTF-8 BOM intact for the next export.
const utf8 = new TextDecoder("utf-8", {fatal: true, ignoreBOM: true});

export async function importMarkdownFiles(files, folder, rpc) {
  const notes = [];
  for (const file of files) {
    if (!/\.(md|markdown)$/i.test(file.name)) {
      throw Error("Choose a Markdown (.md or .markdown) file: " + file.name);
    }
    const bytes = await file.arrayBuffer();
    let text;
    try { text = utf8.decode(bytes); }
    catch { throw Error("The file is not valid UTF-8: " + file.name); }
    notes.push({name: file.name.replace(/\.markdown$/i, ".md"), text});
  }
  return notes.length ? rpc("store.importMarkdown", {folder, files: notes}) : [];
}

export function downloadMarkdown(path, text) {
  downloadFile(path, new Blob([text], {type: "text/markdown;charset=utf-8"}));
}

export function downloadFile(path, blob) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = path.split("/").at(-1);
  document.body.append(link);
  link.click();
  link.remove();
  // Some browsers resolve the download after click() returns.
  setTimeout(() => URL.revokeObjectURL(url), 60000);
}
