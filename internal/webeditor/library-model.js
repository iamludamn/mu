const month = new Intl.DateTimeFormat("en", {month: "long"});

export function dateInfo(raw, now = new Date()) {
  const date = new Date(raw);
  if (!Number.isFinite(+date)) return { group: "", stamp: "", menuStamp: "" };
  // Count calendar days, including 23/25-hour days at a DST change.
  const day = d => Date.UTC(d.getFullYear(), d.getMonth(), d.getDate());
  const days = (day(now) - day(date)) / 86400000;
  const pair = n => String(n).padStart(2, "0");
  const time = pair(date.getHours()) + ":" + pair(date.getMinutes());
  const sameYear = date.getFullYear() === now.getFullYear();
  const monthDay = pair(date.getMonth() + 1) + "-" + pair(date.getDate());
  const stamp = days === 0 ? time : sameYear ? monthDay : date.getFullYear() + "-" + monthDay;
  return {
    group: days < 0 ? "Future dates" : days === 0 ? "Today" : days === 1 ? "Yesterday" :
      days <= 7 ? "Previous 7 days" : days <= 30 ? "Previous 30 days" :
      sameYear ? month.format(date) : String(date.getFullYear()),
    menuStamp: stamp,
    stamp: days === 1 ? time : stamp,
  };
}

export function visibleNotes({allEntries, folder, query, session}) {
  const term = query.trim().toLowerCase();
  const matches = allEntries.filter(entry =>
    (!folder || entry.Path.startsWith(folder + "/")) &&
    (!term || entry.Path.toLowerCase().includes(term) || entry.SearchText.includes(term)));
  return matches.sort((a, b) => (session.order ? b.Modified.localeCompare(a.Modified) : 0) || a.Path.localeCompare(b.Path));
}

// Keep the new-note tile in the first visible grid without reserving an empty day.
export function noteGroups(entries, byDate, now = new Date(), pinned = new Set()) {
  const groups = new Map();
  if (entries.some(e => pinned.has(e.Path))) groups.set("Pinned", []);
  if (!entries.length) groups.set(byDate ? "Today" : "", []);
  for (const entry of entries) {
    const date = dateInfo(entry.Modified, now);
    const group = pinned.has(entry.Path) ? "Pinned" : byDate ? date.group : "";
    if (!groups.has(group)) groups.set(group, []);
    groups.get(group).push({entry, stamp:byDate && group !== "Pinned" ? date.stamp : date.menuStamp});
  }
  return groups;
}

export const parentFolder = path => path.slice(0, Math.max(0, path.lastIndexOf("/")));

export function remapPins(pins, from, to) {
  const matches = path => path === from || path.startsWith(from + "/");
  if (!pins?.some(matches)) return pins;
  return pins.flatMap(path => {
    if (!matches(path)) return [path];
    return to ? [to + path.slice(from.length)] : [];
  });
}

// A folder's count matches its recursive note view, including nested folders.
export function childFolders({folders, folder, allEntries}, pinned) {
  const prefix = folder ? folder + "/" : "";
  const counts = new Map();
  for (const {Path} of allEntries) {
    if (!Path.startsWith(prefix)) continue;
    const index = Path.indexOf("/", prefix.length);
    if (index < 0) continue;
    const path = Path.slice(0, index);
    counts.set(path, (counts.get(path) || 0) + 1);
  }
  return folders.filter(path => parentFolder(path) === folder)
    .map(path => ({path, name:path.slice(prefix.length), count:counts.get(path) || 0}))
    .sort((a, b) => Number(pinned.has(b.path)) - Number(pinned.has(a.path)));
}

// Check both inline Markdown destinations and reference definitions.
export function hasRelativeLinks(text) {
  for (const match of text.matchAll(/(?:\]\(|^ {0,3}\[[^\]\n]+\]:)[ \t]*<?([^\s>)]+)/gm)) {
    if (!/^(?:[a-z][\w+.-]*:|#|\/)/i.test(match[1])) return true;
  }
  return false;
}
