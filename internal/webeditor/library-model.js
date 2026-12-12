const month = new Intl.DateTimeFormat("en", {month: "long"});

export function dateInfo(raw, now = new Date()) {
  const date = new Date(raw);
  if (!Number.isFinite(+date)) return { group: "", stamp: "" };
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
    stamp: days === 1 ? "Yesterday " + time : stamp,
  };
}

export function visibleNotes({allEntries, folder, query, session}) {
  const term = query.trim().toLowerCase();
  const matches = allEntries.filter(entry =>
    (!folder || entry.Path.startsWith(folder + "/")) &&
    (!term || entry.Path.toLowerCase().includes(term) || entry.SearchText.includes(term)));
  return matches.sort((a, b) => (session.order ? b.Modified.localeCompare(a.Modified) : 0) || a.Path.localeCompare(b.Path));
}

// The first group always hosts the + tile, even when no notes match.
// For future-dated notes, keep it in an untitled group above the dates.
export function noteGroups(entries, byDate, now = new Date()) {
  const first = byDate && (!entries.length || dateInfo(entries[0].Modified, now).group !== "Future dates") ? "Today" : "";
  const groups = new Map([[first, []]]);
  for (const entry of entries) {
    const date = dateInfo(entry.Modified, now);
    const group = byDate ? date.group : "";
    if (!groups.has(group)) groups.set(group, []);
    groups.get(group).push({entry, stamp:date.stamp});
  }
  return groups;
}
