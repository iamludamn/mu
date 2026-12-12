import {GFM, parser} from "@lezer/markdown";
import wordmark from "../../assets/wordmark.svg";
import {actionButton, icon, node, noteTitle, shortcut} from "./controls.js";
import {dateInfo, libraryCounts, noteInfo, visibleNotes} from "./library-model.js";
import {openUIExcerpt, renderOpenUIPreview} from "./agui-render.js";
import "./library.css";

const markdown = parser.configure(GFM);

const previewTags = { Paragraph: "p", Emphasis: "em", StrongEmphasis: "strong", Strikethrough: "del",
  InlineCode: "code", BulletList: "ul", OrderedList: "ol", ListItem: "li", Blockquote: "blockquote",
  Table: "table", TableHeader: "tr", TableRow: "tr", TableCell: "td", HorizontalRule: "hr", HardBreak: "br" };

function isOpenUI(part, source) {
  const info = part.getChild("CodeInfo");
  return part.parent?.name === "Document" && info && source.slice(info.from, info.to).toLowerCase() === "openui";
}

function openUISummary(source) {
  const block = markdown.parse(source).topNode.getChildren("FencedCode").find(part => isOpenUI(part, source));
  if (!block) return source;
  const code = block.getChild("CodeText");
  return source.slice(0, block.from).trim() || (code && openUIExcerpt(source.slice(code.from, code.to))) || "OpenUI";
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

const collections = [
  {name:"All notes", key:"all", image:"notebook"},
  {name:"Checklists", key:"checklist", image:"checklist"},
  {name:"OpenUI", key:"openui", image:"openui"},
];

export function createLibrary({actions, run, menu, pathForm, openPalette, settingsMenu, importFiles}) {
  let model, previous, counts;
  const element = node("section", "mu-library");
  element.setAttribute("aria-label", "Note library");
  const frame = node("div", "mu-library-frame");
  const layout = node("div", "mu-library-layout");
  const side = node("aside", "mu-library-side");
  const brand = node("div", "mu-brand mu-drag");
  const logo = node("img", "mu-wordmark");
  logo.src = wordmark; logo.alt = "Mu";
  brand.append(logo);
  const nav = node("nav", "mu-collections");
  nav.setAttribute("aria-label", "Browse notes");
  const utilities = node("div", "mu-library-utilities");
  function utility(label, image, handler) {
    const button = actionButton(label, image, handler);
    button.append(node("span", "", label));
    utilities.append(button);
    return button;
  }
  const commands = utility("Command palette", "command", openPalette);
  commands.querySelector("span").textContent = "Commands";
  commands.append(node("kbd", "", shortcut("K")));
  const cloud = utility("Cloud sync", "cloud", () => run("cloud"));
  cloud.hidden = !actions.cloud;
  const settings = utility("Settings", "settings", e => settingsMenu(e.currentTarget));
  settings.setAttribute("aria-haspopup", "menu");
  side.append(brand, nav, utilities);

  const header = node("header", "mu-library-header mu-drag");
  const searchLabel = node("div", "mu-search");
  searchLabel.setAttribute("role", "search");
  const search = node("input");
  search.type = "search"; search.placeholder = "Search notes"; search.setAttribute("aria-label", "Search names or text");
  search.autocomplete = "off";
  const updateQuery = () => run("search", search.value, model.folder, model.collection);
  search.addEventListener("input", updateQuery);
  function clearQuery() {
    search.value = ""; updateQuery(); search.focus();
  }
  const clear = actionButton("Clear search text", "close", clearQuery);
  searchLabel.append(icon("search"), search, node("kbd", "", "/"), clear);
  searchLabel.addEventListener("click", () => search.focus());
  const create = node("div", "mu-create");
  const newNote = actionButton("New note", "plus", () => run("newNote"));
  newNote.className = "mu-new-note";
  newNote.title += " (" + shortcut("N") + ")";
  newNote.append(node("span", "", "New note"));
  const example = () => run("newNote", {example:true});
  const addFolder = () => pathForm("newFolder", model.folder);
  const createMore = actionButton("More creation options", "down", () => {
    const rows = [["New OpenUI example", example], ["New folder", addFolder]];
    if (actions.importMarkdown) rows.push(null, ["Import Markdown…", importFiles]);
    menu(createMore, rows);
  });
  createMore.className = "mu-create-more";
  createMore.setAttribute("aria-haspopup","menu");
  create.append(newNote, createMore);
  header.append(searchLabel, node("span", "mu-spacer"), create);

  const toolbar = node("div", "mu-filters");
  const heading = node("h1");
  const folder = actionButton("Filter by folder", null, () => folderMenu(folder));
  const label = node("span");
  folder.replaceChildren(label, icon("down"));
  folder.setAttribute("aria-haspopup","menu");
  heading.append(folder);
  const count = node("span", "mu-count");
  count.setAttribute("role","status");
  const sort = actionButton("Sort notes", "sort", () => menu(sort, [
    ["Last modified", () => run("setSession", {order:1}), model.session.order === 1],
    ["File name", () => run("setSession", {order:0}), !model.session.order],
  ]));
  sort.classList.add("mu-sort");
  sort.setAttribute("aria-haspopup","menu");
  const sortLabel = node("span");
  sort.append(sortLabel, icon("down"));
  const switcher = node("div", "mu-layout-switch");
  switcher.setAttribute("role", "group"); switcher.setAttribute("aria-label", "Library view");
  const cards = actionButton("Cards", "grid", () => run("setSession", {list:false}));
  const list = actionButton("List", "list", () => run("setSession", {list:true}));
  switcher.append(cards, list);
  toolbar.append(heading, count, node("span", "mu-spacer"), sort, switcher);

  const notes = node("div", "mu-notes");
  notes.setAttribute("aria-label", "Notes");
  layout.append(side, header, toolbar, notes);
  frame.append(layout); element.append(frame);

  const select = (path = "", collection = "all") => run("search", search.value, path, collection);
  const selected = key => !model.folder && model.collection === key;
  function folderActions(path) {
    return [["Rename folder", () => pathForm("rename", path, true)], ["Delete folder…", () => pathForm("remove", path, true)]];
  }
  function folderMenu(anchor) {
    const rows = collections.map(({name, key}) => [name, () => select("", key), selected(key), String(counts[key])]);
    if (model.folders.length) rows.push(null);
    for (const path of model.folders) rows.push([path, () => select(path), path === model.folder, String(counts.folders.get(path) || 0)]);
    rows.push(null, ["New folder", addFolder]);
    if (model.folder) rows.push(...folderActions(model.folder));
    menu(anchor, rows);
  }
  function renderNav() {
    const content = document.createDocumentFragment();
    for (const {name, key, image} of collections) {
      const button = actionButton(name, image, () => select("", key));
      button.className = "mu-collection";
      button.dataset.collection = key;
      button.append(node("span", "", name), node("small", "", String(counts[key])));
      content.append(button);
    }
    const title = node("div", "mu-folders-title", "Folders");
    title.append(actionButton("New folder", "plus", addFolder));
    content.append(title);
    for (const path of model.folders) {
      const row = node("div", "mu-folder-row");
      const parts = path.split("/");
      const button = actionButton(path, "folder", () => select(path));
      button.className = "mu-collection";
      button.dataset.folder = path;
      button.style.setProperty("--level", Math.min(4, parts.length - 1));
      button.append(node("span", "", parts.at(-1)), node("small", "", String(counts.folders.get(path) || 0)));
      const more = actionButton(path + " folder actions", "more", () => menu(more, folderActions(path)));
      more.setAttribute("aria-haspopup", "menu");
      row.addEventListener("contextmenu", e => { e.preventDefault(); menu(more, folderActions(path), {x:e.clientX,y:e.clientY}); });
      row.append(button, more); content.append(row);
    }
    nav.replaceChildren(content);
  }
  function updateCloud(state = {}) {
    const description = state.Status || (state.Connected ? "Cloud sync connected" : "Cloud sync");
    if (cloud.title !== description) cloud.title = description;
    cloud.classList.toggle("mu-connected", !!state.Connected);
    cloud.classList.toggle("mu-syncing", state.Status === "Syncing…");
    cloud.classList.toggle("mu-sync-warning", !!state.Notice);
  }

  const pending = new WeakMap();
  const observer = new IntersectionObserver(changes => {
    for (const {target, isIntersecting} of changes) {
      if (!isIntersecting) continue;
      observer.unobserve(target);
      const entry = pending.get(target);
      if (target.isConnected && entry) {
        if (target.classList.contains("mu-excerpt")) target.textContent = openUISummary(entry.Preview);
        else renderPreview(target, entry, actions.imageURL);
      }
      pending.delete(target);
    }
  }, {root:notes, rootMargin:"160px"});
  function noteCard(entry, listMode, byDate, date) {
    const card = node("article", "mu-card");
    const button = actionButton(entry.Path, null, () => run("open", entry.Path));
    button.className = "mu-card-open";
    const info = noteInfo(entry);
    const mark = node("span", "mu-note-icon");
    mark.dataset.type = info.type; mark.append(icon(info.type));
    const title = node("strong", "mu-card-title", noteTitle(entry));
    const stamp = node("time", "mu-card-stamp", byDate && date.group === "Yesterday" ? date.time : date.stamp);
    stamp.dateTime = entry.Modified;
    const location = node("span", "mu-card-folder");
    if (info.folder) location.append(icon("folder"), node("span", "", info.folder));
    if (listMode) {
      const body = node("span", "mu-card-body");
      const excerpt = node("span", "mu-excerpt", info.openui ? "OpenUI" : (entry.Excerpt || "").replace(/\s+/g, " "));
      if (info.folder && info.folder !== model.folder) excerpt.dataset.folder = info.folder;
      if (info.openui && entry.Preview) { pending.set(excerpt, entry); observer.observe(excerpt); }
      body.append(title, excerpt);
      button.replaceChildren(mark, body, location, stamp);
    } else {
      const preview = node("span", "mu-preview");
      if (entry.Preview) { pending.set(preview, entry); observer.observe(preview); }
      else preview.textContent = entry.Excerpt || "";
      const meta = node("span", "mu-card-meta");
      meta.append(location, stamp);
      button.replaceChildren(mark, title, preview, meta);
    }
    const rows = [["Rename", () => pathForm("rename", entry.Path), undefined, "", "compose"]];
    if (actions.exportMarkdown) rows.push(["Export Markdown", () => run("exportMarkdown", entry.Path), undefined, "", "export"]);
    rows.push(null, ["Delete…", () => pathForm("remove", entry.Path), undefined, "", "trash"]);
    const extra = actionButton(entry.Path + " actions", "more", () => menu(extra, rows));
    extra.setAttribute("aria-haspopup", "menu");
    extra.classList.add("mu-card-more");
    card.addEventListener("contextmenu", e => { e.preventDefault(); menu(extra, rows, {x:e.clientX, y:e.clientY}); });
    card.append(button, extra);
    return card;
  }

  function emptyState() {
    const searching = !!model.query.trim();
    const ui = selected("openui"), tasks = selected("checklist");
    const heading = searching ? "No matching notes" : ui ? "No OpenUI notes yet" :
      tasks ? "No checklists yet" : model.folder ? "This folder is empty" : "Your first note starts here";
    const message = searching ? "Try a different name or phrase." : ui ?
      "Ask a connected agent to use write_openui, or open a working example." :
      tasks ? "Type [] and a space in a note to start a checklist." :
      model.folder ? "New notes will be saved in this folder." : "Write a note, or connect to an existing notebook.";
    const panel = node("section", "mu-library-empty");
    const illus = node("div", "mu-empty-mark");
    illus.append(icon(searching ? "search" : ui ? "openui" : tasks ? "checklist" : model.folder ? "folder" : "compose"));
    panel.append(illus, node("h2", "", heading), node("p", "", message));
    if (searching) panel.append(actionButton("Clear search", null, clearQuery));
    else if (ui) panel.append(actionButton("Try an example", null, example));
    else if (tasks) panel.append(actionButton("View all notes", null, () => select()));
    else {
      panel.append(actionButton("Start writing", null, () => newNote.click()));
      if (actions.importMarkdown) panel.append(actionButton("Import Markdown…", null, importFiles));
    }
    return panel;
  }
  function render(next) {
    model = next;
    updateCloud(model.cloud);
    const listing = !!model.session.list;
    const byDate = model.session.order === 1;
    const scope = [model.folder, model.collection, listing, byDate];
    const changedScope = !previous || scope.some((v, i) => v !== previous.scope[i]);
    const catalogChanged = !previous || previous.allEntries !== model.allEntries;
    if (!changedScope && !catalogChanged && model.query === previous.query) return;
    if (catalogChanged) {
      counts = libraryCounts(model.allEntries);
      renderNav();
    }
    if (changedScope || catalogChanged) {
      for (const button of nav.querySelectorAll(".mu-collection")) {
        const active = button.dataset.folder ? button.dataset.folder === model.folder : selected(button.dataset.collection);
        if (active) button.setAttribute("aria-current", "page");
        else button.removeAttribute("aria-current");
      }
    }
    if (changedScope || previous.query !== model.query) { notes.scrollTop = 0; frame.scrollTop = 0; }
    if (search.value !== model.query) search.value = model.query;
    clear.hidden = !model.query;
    const entries = visibleNotes(model);
    const sameResults = !changedScope && !catalogChanged && entries.length > 0 &&
      entries.length === previous.entries.length && entries.every((entry, i) => entry === previous.entries[i]);
    previous = {allEntries:model.allEntries, scope, query:model.query, entries};
    if (sameResults) return;
    list.setAttribute("aria-pressed", String(listing)); cards.setAttribute("aria-pressed", String(!listing));
    sortLabel.textContent = byDate ? "Last modified" : "File name";
    label.textContent = model.folder?.split("/").at(-1) || collections.find(c => selected(c.key)).name;
    heading.setAttribute("aria-label", model.folder || label.textContent);
    folder.title = model.folder || "Filter by folder";
    count.textContent = String(entries.length);
    count.setAttribute("aria-label", entries.length + (entries.length === 1 ? " note" : " notes"));
    notes.classList.toggle("mu-list", listing);
    observer.disconnect();
    const content = document.createDocumentFragment();
    if (!entries.length) content.append(emptyState());
    const groups = new Map(), now = new Date();
    for (const entry of entries) {
      const date = dateInfo(entry.Modified, now);
      const group = byDate ? date.group : "";
      if (!groups.has(group)) {
        const grid = node("div", "mu-card-grid");
        if (group) content.append(node("h2", "mu-date-heading", group));
        content.append(grid);
        groups.set(group, grid);
      }
      groups.get(group).append(noteCard(entry, listing, byDate, date));
    }
    notes.replaceChildren(content);
    if (changedScope && !matchMedia("(prefers-reduced-motion: reduce)").matches) {
      notes.animate([{opacity:.45, transform:"translateY(5px)"}, {opacity:1, transform:"none"}],
        {duration:180, easing:"cubic-bezier(.2,.75,.25,1)"});
    }
  }

  // Match the rendered rows, including short rows at the end of a date group.
  function moveResult(button, key) {
    const items = [...notes.querySelectorAll(".mu-card")];
    const current = button.parentElement;
    const index = items.indexOf(current);
    let next = index;
    if (key === "Home") next = 0;
    else if (key === "End") next = items.length - 1;
    else if (key === "ArrowLeft" || key === "ArrowRight") next += key === "ArrowLeft" ? -1 : 1;
    else {
      const step = key === "ArrowUp" ? -1 : 1;
      while (items[next]?.offsetTop === current.offsetTop) next += step;
      if (next < 0) { search.focus(); return; }
      if (next >= items.length) return;
      const distance = item => Math.abs(item.offsetLeft - current.offsetLeft);
      while (items[next + step]?.offsetTop === items[next].offsetTop &&
             distance(items[next + step]) < distance(items[next])) next += step;
    }
    items[next]?.querySelector(".mu-card-open").focus();
  }
  function keydown(e) {
    if (element.hidden || e.defaultPrevented || e.isComposing || e.metaKey || e.ctrlKey || e.altKey ||
        document.querySelector("dialog[open], .mu-menu")) return;
    if (e.target === search) {
      if (e.key === "Escape") { if (search.value) clearQuery(); else search.blur(); }
      else if (e.key === "ArrowDown") notes.querySelector(".mu-card-open")?.focus();
      else if (e.key === "Enter") notes.querySelector(".mu-card-open")?.click();
      else return;
    } else if (e.key === "/" && !e.target.closest("input, textarea, [contenteditable]")) {
      search.focus(); search.select();
    } else if (e.target.matches(".mu-card-open")) {
      if (e.key === "Escape") search.focus();
      else if (["ArrowDown","ArrowUp","ArrowLeft","ArrowRight","Home","End"].includes(e.key)) moveResult(e.target, e.key);
      else return;
    } else return;
    e.preventDefault();
  }
  document.addEventListener("keydown", keydown);
  return {element, render, updateCloud, destroy() {
    observer.disconnect();
    document.removeEventListener("keydown", keydown);
  }};
}
