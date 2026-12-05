package ui

import (
	"time"

	"github.com/iamludamn/mu/internal/store"
)

type noteDates struct {
	tomorrow, today, yesterday, week, month time.Time
}

func datesAt(now time.Time) noteDates {
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	return noteDates{
		tomorrow: today.AddDate(0, 0, 1), today: today, yesterday: today.AddDate(0, 0, -1),
		week: today.AddDate(0, 0, -7), month: today.AddDate(0, 0, -30),
	}
}

func (d noteDates) group(at time.Time) string {
	switch {
	case !at.Before(d.tomorrow):
		return "Future dates"
	case !at.Before(d.today):
		return "Today"
	case !at.Before(d.yesterday):
		return "Yesterday"
	case !at.Before(d.week):
		return "Previous 7 days"
	case !at.Before(d.month):
		return "Previous 30 days"
	}
	local := at.In(d.today.Location())
	if local.Year() == d.today.Year() {
		return local.Format("January")
	}
	return local.Format("2006")
}

func (d noteDates) stamp(at time.Time) string {
	if !at.Before(d.yesterday) && at.Before(d.today) {
		return "Yesterday " + at.In(d.today.Location()).Format("15:04")
	}
	return d.menuStamp(at)
}

func (d noteDates) menuStamp(at time.Time) string {
	local := at.In(d.today.Location())
	if !at.Before(d.today) && at.Before(d.tomorrow) {
		return local.Format("15:04")
	}
	if local.Year() == d.today.Year() {
		return local.Format("01-02")
	}
	return local.Format("2006-01-02")
}

type libraryRow struct {
	heading    string
	start, end int
}

type libraryGrid struct {
	day     time.Time
	columns int
	rows    []libraryRow
}

// Index -1 is the blank note. Each date starts a fresh row even in a wide grid.
func (g *libraryGrid) arrange(notes []store.Entry, columns int, order store.Order, dates noteDates) []libraryRow {
	if g.day == dates.today && g.columns == columns {
		return g.rows
	}
	g.day, g.columns, g.rows = dates.today, columns, g.rows[:0]
	add := func(heading string, start, end int) {
		for i := start; i < end; i += columns {
			g.rows = append(g.rows, libraryRow{heading, i, min(i+columns, end)})
			heading = ""
		}
	}
	start, heading := -1, ""
	if order == store.ByModified {
		heading = "Today"
		if len(notes) > 0 && !notes[0].Modified.Before(dates.tomorrow) {
			heading = ""
		}
		for i, note := range notes {
			if next := dates.group(note.Modified); next != heading {
				add(heading, start, i)
				start, heading = i, next
			}
		}
	}
	add(heading, start, len(notes))
	return g.rows
}
