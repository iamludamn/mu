const month = new Intl.DateTimeFormat("en", {month: "long"});
const shortDate = new Intl.DateTimeFormat("en", {month: "short", day: "numeric"});
const longDate = new Intl.DateTimeFormat("en", {month: "short", day: "numeric", year: "numeric"});

export function dateInfo(raw, now = new Date()) {
  const date = new Date(raw);
  if (!Number.isFinite(+date)) return { group: "", stamp: "" };
  // Count calendar days, including 23/25-hour days at a DST change.
  const day = d => Date.UTC(d.getFullYear(), d.getMonth(), d.getDate());
  const days = (day(now) - day(date)) / 86400000;
  const time = [date.getHours(), date.getMinutes()].map(x => String(x).padStart(2, "0")).join(":");
  const sameYear = date.getFullYear() === now.getFullYear();
  const stamp = days === 0 ? time : (sameYear ? shortDate : longDate).format(date);
  return {
    group: days < 0 ? "Future dates" : days === 0 ? "Today" : days === 1 ? "Yesterday" :
      days <= 7 ? "Previous 7 days" : days <= 30 ? "Previous 30 days" :
      sameYear ? month.format(date) : String(date.getFullYear()),
    time,
    menuStamp: stamp,
    stamp: days === 1 ? "Yesterday, " + time : stamp,
  };
}

// Catalog entries are replaced on change. Scan the existing index only once per
// note, even if search or sort changes, without parsing every note into a tree.
const infoByEntry = new WeakMap();
export function noteInfo(entry) {
  if (infoByEntry.has(entry)) return infoByEntry.get(entry);
  const text = entry.SearchText ?? entry.Preview ?? "";
  let openui = false, checklist = false, fence = "", lang = "";
  const markers = /^ {0,3}(?:(`{3,}|~{3,})([^\r\n]*)|(?:[-*+]|\d{1,9}[.)])[ \t]+\[[ xX]\](?=[ \t]|$))/gm;
  for (const [, mark, info] of text.matchAll(markers)) {
    if (fence) {
      if (mark?.startsWith(fence) && !info.trim()) {
        if (lang === "openui") openui = true;
        fence = "";
      }
    } else if (!mark) checklist = true;
    else if (mark[0] !== "`" || !info.includes("`")) { fence = mark; lang = info.trim().toLowerCase(); }
    if (checklist && openui) break;
  }
  const preview = entry.Preview?.slice(0, 280) || "";
  const type = openui ? "openui" : checklist && /\[[ xX]\]/.test(preview) ? "checklist" :
    /^\|? *:?-{3,}:? *\|/m.test(preview) ? "table" : /^(`{3,}|~{3,})/m.test(preview) ? "code" : "document";
  const result = {openui, checklist, type, folder:entry.Path.slice(0, Math.max(0, entry.Path.lastIndexOf("/")))};
  infoByEntry.set(entry, result);
  return result;
}

export function libraryCounts(entries) {
  const counts = {all:entries.length, openui:0, checklist:0, folders:new Map()};
  for (const entry of entries) {
    const {openui, checklist, folder} = noteInfo(entry);
    if (openui) counts.openui++;
    if (checklist) counts.checklist++;
    for (let path = folder; path; path = path.slice(0, Math.max(0, path.lastIndexOf("/")))) {
      counts.folders.set(path, (counts.folders.get(path) || 0) + 1);
    }
  }
  return counts;
}

export function visibleNotes({allEntries, folder, collection, query, session}) {
  const term = query.trim().toLowerCase();
  const matches = allEntries.filter(entry =>
    (!folder || entry.Path.startsWith(folder + "/")) &&
    (collection === "all" || noteInfo(entry)[collection]) &&
    (!term || entry.Path.toLowerCase().includes(term) || entry.SearchText.includes(term)));
  return matches.sort((a, b) => (session.order ? b.Modified.localeCompare(a.Modified) : 0) || a.Path.localeCompare(b.Path));
}
