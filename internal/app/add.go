package app

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go-organizer/internal/intent"
)

// handleAdd turns /add into a draft and shows its card, or asks about what is missing.
func (a *App) handleAdd(ctx context.Context, now time.Time, chatID int64, args string) {
	if a.cal == nil {
		a.replyBlock(ctx, chatID, "add_no_calendar", nil)
		return
	}
	title, location, s, err := parseAdd(args)
	if err != nil {
		a.replyBlock(ctx, chatID, "add_usage", nil)
		return
	}
	start, day := a.moment(s, now)
	if start != nil && !start.After(now) {
		a.replyBlock(ctx, chatID, "add_past", start.In(a.Loc()))
		return
	}
	duration, err := s.durationFrom(start)
	if err != nil {
		a.replyBlock(ctx, chatID, "add_usage", nil)
		return
	}
	in := intent.Intent{
		Action: "create", Kind: "event", Title: title, Start: start, When: day, DurationMin: duration, Location: location,
	}
	id, err := a.newDraft(ctx, chatID, in, in.Missing(), now)
	if err != nil {
		a.log.Error("add", "err", err)
		return
	}
	text, keyboard, err := a.draftMessage(in, id, now)
	if err != nil {
		a.log.Error("render", "err", err)
		return
	}
	if _, err := a.send.SendButtons(ctx, chatID, text, keyboard); err != nil {
		a.log.Error("send draft", "err", err)
	}
}

// What /add understands at either end of the title, in any order: a date, and a time
// or a time range. Only forms without a language: words like "tomorrow", "Monday" or
// units like "1h" would need a dictionary per language, they come with the model at stage 5.
var (
	dateRe  = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})(?:\.(\d{4}|\d{2}))?$`)
	rangeRe = regexp.MustCompile(`^(\d{1,2}:\d{2})[-–—](\d{1,2}:\d{2})$`)
)

var (
	errBadDate  = errors.New("no such date")
	errBadRange = errors.New("no such time range")
	errNotWhen  = errors.New("not a date or a time")
)

// said is what was said about when and how long; empty fields were not said.
type said struct {
	date     string // 29.09[.2026]
	clock    string // H:MM, the start
	duration int    // wall-clock minutes; durationFrom resolves elapsed time once the date is known
}

// durationFrom resolves both ends in the start's zone before subtracting them.
// Adding wall-clock minutes directly to start would shift the end across DST.
func (s said) durationFrom(start *time.Time) (int, error) {
	if s.duration == 0 {
		return 0, nil
	}
	if start == nil || minuteOfDay(*start) != clockMinutes(s.clock) {
		return 0, errBadRange
	}
	endMinutes := clockMinutes(s.clock) + s.duration
	end := time.Date(start.Year(), start.Month(), start.Day(), 0, endMinutes, 0, 0, start.Location())
	// time.Date normalizes a nonexistent clock time in a DST gap. Reject that
	// range instead of silently changing the end the user explicitly supplied.
	if minuteOfDay(end) != endMinutes%(24*60) || !end.After(*start) {
		return 0, errBadRange
	}
	return int(end.Sub(*start) / time.Minute), nil
}

// parseAdd splits /add arguments into the title, the place after " @" and what was
// said about when and how long. A bare number is part of the title: "2 ящика пива".
func parseAdd(args string) (title, location string, s said, err error) {
	rest, location, _ := strings.Cut(" "+args, " @")
	location = strings.TrimSpace(location)
	words := strings.Fields(rest)
	from, to := 0, len(words)
	for from < to {
		ok, err := s.take(words[from])
		if err != nil {
			return "", "", said{}, err
		}
		if !ok {
			break
		}
		from++
	}
	for from < to {
		ok, err := s.take(words[to-1])
		if err != nil {
			return "", "", said{}, err
		}
		if !ok {
			break
		}
		to--
	}
	if from == to {
		return "", "", said{}, errNoTitle
	}
	return capitalize(strings.Join(words[from:to], " ")), location, s, nil
}

// parseWhen reads an answer to the bot's question that holds nothing but
// a date and a time or a range, in any combination: "30.09 9:00", "10:30".
func parseWhen(text string) (said, error) {
	var s said
	for _, word := range strings.Fields(text) {
		ok, err := s.take(word)
		if err != nil {
			return said{}, err
		}
		if !ok {
			return said{}, errNotWhen
		}
	}
	if s == (said{}) {
		return said{}, errNotWhen
	}
	return s, nil
}

// take files the word as a date, or a time or a range, not said yet. A second date
// or time is not taken: it stays in the title.
func (s *said) take(w string) (bool, error) {
	switch {
	case s.date == "" && dateRe.MatchString(w):
		if !validDate(dateRe.FindStringSubmatch(w)) {
			return false, errBadDate
		}
		s.date = w
	case s.clock == "" && clockRe.MatchString(w):
		s.clock = w
	case s.clock == "" && rangeRe.MatchString(w):
		m := rangeRe.FindStringSubmatch(w)
		minutes := rangeMinutes(m[1], m[2])
		if minutes == 0 {
			return false, errBadRange
		}
		s.clock, s.duration = m[1], minutes
	default:
		return false, nil
	}
	return true, nil
}

// rangeMinutes is the wall-clock difference, 0 if either clock is invalid or they
// are equal. An earlier end is on the next day; durationFrom accounts for DST.
func rangeMinutes(start, end string) int {
	if !clockRe.MatchString(start) || !clockRe.MatchString(end) {
		return 0
	}
	const day = 24 * 60
	return (clockMinutes(end) - clockMinutes(start) + day) % day
}

// validDate checks a matched 29.09[.2026]. Without a year 29.02 is fine:
// some year has it, the nearest such year is picked later.
func validDate(m []string) bool {
	d, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	y := 2024 // a leap year
	if m[3] != "" {
		y = fullYear(m[3])
	}
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	return t.Day() == d && int(t.Month()) == mo
}

func fullYear(s string) int {
	y, _ := strconv.Atoi(s)
	if y < 100 {
		y += 2000
	}
	return y
}

// moment turns what was said into the event's start, or, when only the date is
// known, into that date (2026-09-29) so the time can be asked. A time alone is today,
// or tomorrow if it has passed, as in /task. A start in the past is returned as is:
// the dialog asks again.
func (a *App) moment(s said, now time.Time) (*time.Time, string) {
	if s.date == "" {
		if s.clock == "" {
			return nil, ""
		}
		start := a.nextAt(now, s.clock, false)
		return &start, ""
	}
	day := a.resolveDay(s.date, now)
	if s.clock == "" {
		return nil, day.Format(time.DateOnly)
	}
	start := atClock(day, s.clock)
	return &start, ""
}

// resolveDay is the local midnight of 29.09[.2026]. Without a year it is
// the nearest such date from today on.
func (a *App) resolveDay(date string, now time.Time) time.Time {
	today := midnight(now.In(a.Loc()))
	m := dateRe.FindStringSubmatch(date)
	d, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	if m[3] != "" {
		return time.Date(fullYear(m[3]), time.Month(mo), d, 0, 0, 0, 0, today.Location())
	}
	for y := today.Year(); ; y++ {
		// t.Day() differs when the year has no such date: 29.02 rolls over to March.
		t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, today.Location())
		if t.Day() == d && !t.Before(today) {
			return t
		}
	}
}
