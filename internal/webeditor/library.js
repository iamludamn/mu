import {GFM, parser} from "@lezer/markdown";
import wordmark from "../../assets/wordmark.svg";
import {actionButton, icon, node, noteTitle, shortcut} from "./controls.js";
import {noteGroups, visibleNotes} from "./library-model.js";
import {renderOpenUIPreview} from "./agui-render.js";
import "./library.css";

const markdown = parser.configure(GFM);

const previewTags = { Paragraph: "p", Emphasis: "em", StrongEmphasis: "strong", Strikethrough: "del",
  InlineCode: "code", BulletList: "ul", OrderedList: "ol", ListItem: "li", Blockquote: "blockquote",
  Table: "table", TableHeader: "tr", TableRow: "tr", TableCell: "td", HorizontalRule: "hr", HardBreak: "br" };

function isOpenUI(part, source) {
  const info = part.getChild("CodeInfo");
  return part.parent?.name === "Document" && info && source.slice(info.from, info.to).toLowerCase() === "openui";
}

function renderPreview(parent, entry, imageURL) {
  const source = entry.Preview;
  function append(container, part) {
    const text = source.slice(part.from, part.to);
    if (part.name === "Image") {
      const label = text.match(/^!\[([^\]]*)\]/)?.[1] || "";
      const url = part.getChild("URL");
      const dest = url && source.slice(url.from, url.to);
      if (imageURL && dest && !/^(?:[a-z]+:|\/|\\)/i.test(dest)) {
        const picture = node("img");
        picture.alt = label;
        container.append(picture);
        Promise.resolve().then(() => imageURL(entry.Path, dest)).then(src => {
          if (src && picture.isConnected) picture.src = src;
        }).catch(() => {});
      } else container.append(label);
      return;
    }
    if (part.name === "FencedCode" || part.name === "CodeBlock") {
      const code = part.getChild("CodeText");
      if (isOpenUI(part, source)) {
        const preview = code && renderOpenUIPreview(document, source.slice(code.from, code.to));
        container.append(preview || node("span", "mu-preview-fallback", "OpenUI block"));
        return;
      }
      container.append(node("pre", "", code ? source.slice(code.from, code.to) : text.replace(/^```[^\n]*|\n?```$/g, "")));
      return;
    }
    if (part.name === "TaskMarker") {
      const marker = node("span", "mu-preview-check");
      container.classList.add("mu-preview-task");
      if (text.toLowerCase() === "[x]") marker.append(icon("check"));
      container.append(marker);
      return;
    }
    if (/Mark$|^URL$|^LinkTitle$|^TableDelimiter$|^HTML/.test(part.name)) return;
    const tag = /^ATXHeading|^SetextHeading/.test(part.name) ? "h4" : previewTags[part.name];
    const element = tag ? node(tag) : container;
    if (tag) container.append(element);
    if (tag === "hr" || tag === "br") return;
    let pos = part.from;
    for (let child = part.firstChild; child; child = child.nextSibling) {
      if (child.from > pos) element.append(source.slice(pos, child.from));
      append(element, child);
      pos = child.to;
    }
    if (pos < part.to) element.append(source.slice(pos, part.to));
  }
  append(parent, markdown.parse(source).topNode);
}

export function createLibrary({actions, run, menu, pathForm, settingsMenu}) {
  let model, previous;
  const element = node("section", "mu-library");
  element.setAttribute("aria-label", "Note library");
  const body = node("div", "mu-library-body");
  const header = node("header", "mu-library-header mu-drag");
  const logo = node("img", "mu-wordmark");
  logo.src = wordmark;
  logo.alt = "Mu";
  const cloud = actionButton("Cloud sync", "cloud", () => run("cloud"));
  const settings = actionButton("Settings", "settings", () => settingsMenu(settings));
  settings.setAttribute("aria-haspopup", "menu");
  header.append(logo, node("span", "mu-spacer"));
  if (actions.cloud) header.append(cloud);
  header.append(settings);

  const filters = node("div", "mu-filters");
  const searchLabel = node("label", "mu-search");
  const search = node("input");
  search.type = "search";
  search.placeholder = "Search names or text";
  search.setAttribute("aria-label", search.placeholder);
  search.autocomplete = "off";
  const filterBy = path => run("search", search.value, path);
  search.addEventListener("input", () => filterBy(model.folder));
  searchLabel.append(icon("search"), search);
  const folder = actionButton("Filter by folder", "filter", () => {
    const current = model.folder;
    const rows = ["", ...model.folders].map(path => [path || "All folders", () => filterBy(path), path === current]);
    rows.push(null, ["New folder", () => pathForm("newFolder", current)]);
    if (current) rows.push(["Rename folder", () => pathForm("rename", current, true)],
      ["Delete folder…", () => pathForm("remove", current, true)]);
    menu(folder, rows);
  });
  const sort = actionButton("Sort notes", "sort", () => menu(sort, [
    ["Last modified", () => run("setSession", {order:1}), model.session.order === 1],
    ["File name", () => run("setSession", {order:0}), !model.session.order],
  ]));
  folder.setAttribute("aria-haspopup", "menu");
  sort.setAttribute("aria-haspopup", "menu");
  filters.append(searchLabel, folder, sort);
  const folderChip = actionButton("Clear folder filter", null, () => filterBy(""));
  folderChip.className = "mu-folder-chip";
  const notes = node("div", "mu-notes");
  notes.setAttribute("aria-label", "Notes");
  const newNote = actionButton("New note", "plus", () => run("newNote"));
  newNote.className = "mu-new-note";
  newNote.title += " (" + shortcut("N") + ")";
  body.append(header, filters, folderChip, notes);
  element.append(node("div", "mu-library-top mu-drag"), body);

  function updateCloud(state = {}) {
    cloud.title = state.Status || (state.Connected ? "Cloud sync connected" : "Cloud sync");
    cloud.classList.toggle("mu-sync-warning", !!state.Notice);
  }

  const pending = new WeakMap();
  const observer = new IntersectionObserver(changes => {
    for (const {target, isIntersecting} of changes) {
      if (!isIntersecting) continue;
      observer.unobserve(target);
      const entry = pending.get(target);
      pending.delete(target);
      if (!target.isConnected || !entry) continue;
      renderPreview(target, entry, actions.imageURL);
    }
  }, {root:notes, rootMargin:"160px"});

  function noteCard(entry, stamp, detail) {
    const card = node("article", "mu-card");
    const button = actionButton(entry.Path, null, () => run("open", entry.Path));
    button.className = "mu-card-open";
    const title = node("strong", "mu-card-title", noteTitle(entry));
    const time = node("time", "mu-card-stamp", "Updated " + stamp + (detail ? " · " + detail : ""));
    time.dateTime = entry.Modified;
    const preview = node("span", "mu-preview");
    if (entry.Preview) {
      pending.set(preview, entry);
      observer.observe(preview);
    } else preview.textContent = entry.Excerpt || "";
    button.replaceChildren(icon("file"), title, time, preview);

    function showActions(position) {
      const rows = [["Rename", () => pathForm("rename", entry.Path), undefined, "", "compose"]];
      if (actions.exportMarkdown) rows.push(["Export Markdown", () => run("exportMarkdown", entry.Path), undefined, "", "export"]);
      rows.push(["Delete…", () => pathForm("remove", entry.Path), undefined, "", "trash"]);
      menu(extra, rows, position);
    }
    const extra = actionButton(entry.Path + " actions", "more", () => showActions());
    extra.setAttribute("aria-haspopup", "menu");
    extra.classList.add("mu-card-more");
    card.addEventListener("contextmenu", e => { e.preventDefault(); showActions({x:e.clientX, y:e.clientY}); });
    card.append(button, extra);
    return card;
  }

  function render(next) {
    model = next;
    updateCloud(model.cloud);
    const byDate = model.session.order === 1;
    const changedView = !previous || previous.folder !== model.folder || previous.byDate !== byDate;
    if (!changedView && previous.allEntries === model.allEntries && previous.query === model.query) return;
    if (changedView || previous.query !== model.query) { notes.scrollTop = 0; body.scrollTop = 0; }
    if (search.value !== model.query) search.value = model.query;
    const entries = visibleNotes(model);
    const sameResults = !changedView && entries.length > 0 && entries.length === previous.entries.length &&
      entries.every((entry, i) => entry === previous.entries[i]);
    previous = {allEntries:model.allEntries, folder:model.folder, byDate, query:model.query, entries};
    if (sameResults) return;
    folderChip.hidden = !model.folder;
    folderChip.textContent = model.folder ? model.folder + " ×" : "";
    observer.disconnect();
    const content = document.createDocumentFragment();
    if (!entries.length && model.query.trim()) content.append(node("p", "mu-empty", "No matching notes"));
    const names = new Set(), duplicates = new Set();
    for (const entry of entries) {
      const title = noteTitle(entry);
      if (names.has(title)) duplicates.add(title);
      names.add(title);
    }
    let first = true;
    for (const [heading, members] of noteGroups(entries, byDate)) {
      if (heading) content.append(node("h2", "mu-date-heading", heading));
      const grid = node("div", "mu-card-grid");
      if (first) { grid.append(newNote); first = false; }
      for (const {entry, stamp} of members) {
        let detail = "";
        if (duplicates.has(noteTitle(entry))) {
          const path = entry.Path.split("/");
          const base = path.pop().replace(/\.md$/i, "");
          detail = base === noteTitle(entry) ? path.join("/") : entry.Path;
        }
        grid.append(noteCard(entry, stamp, detail));
      }
      content.append(grid);
    }
    notes.replaceChildren(content);
    if (changedView && !matchMedia("(prefers-reduced-motion: reduce)").matches) {
      notes.animate([{opacity:.55}, {opacity:1}], {duration:150, easing:"ease-out"});
    }
  }
  return {element, render, updateCloud, destroy:() => observer.disconnect()};
}
