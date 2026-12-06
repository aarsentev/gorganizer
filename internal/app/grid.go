package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"go-organizer/internal/moodgrid"
	"go-organizer/internal/store"
)

func (a *App) handleGrid(ctx context.Context, now time.Time, chatID int64, args string) {
	today := now.In(a.Loc())
	year, ok := parseGridYear(args, today.Year())
	if !ok {
		a.replyBlock(ctx, chatID, "grid_usage", nil)
		return
	}
	if err := a.sendMoodGrid(ctx, today, year, chatID); err != nil {
		a.log.Error("mood grid", "err", err)
		a.replyBlock(ctx, chatID, "grid_failed", nil)
	}
}

// /grid and /grid mood use the local current year; /grid mood YYYY selects history.
func parseGridYear(args string, currentYear int) (int, bool) {
	fields := strings.Fields(args)
	if len(fields) == 0 {
		return currentYear, true
	}
	if len(fields) > 2 || !strings.EqualFold(fields[0], moodPreset) {
		return 0, false
	}
	if len(fields) == 1 {
		return currentYear, true
	}
	raw := fields[1]
	year, err := strconv.Atoi(raw)
	// Four digits avoid interpreting a shortened year as an ancient one. The
	// renderer stops at 9998 so the exclusive range end stays a four-digit year.
	return year, err == nil && len(raw) == 4 && raw[0] >= '0' && year >= 1 && year <= min(currentYear, 9998)
}

func (a *App) sendMoodGrid(ctx context.Context, today time.Time, year int, chatID int64) error {
	t, err := a.store.TrackerForPreset(ctx, moodPreset)
	if errors.Is(err, store.ErrNotFound) {
		a.replyBlock(ctx, chatID, "grid_empty", year)
		return nil
	}
	if err != nil {
		return err
	}
	// Dates belong to the original check-ins. A timezone change can leave a
	// saved answer ahead of today's local date; show it once that date arrives.
	first := time.Date(year, 1, 1, 0, 0, 0, 0, today.Location())
	until := first.AddDate(1, 0, 0)
	if year == today.Year() {
		until = today.AddDate(0, 0, 1)
	}
	entries, err := a.store.TrackerEntries(ctx, t.ID, first.Format(time.DateOnly), until.Format(time.DateOnly))
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		a.replyBlock(ctx, chatID, "grid_empty", year)
		return nil
	}
	ratings := make(map[string]int, len(entries))
	for _, entry := range entries {
		ratings[entry.Day] = entry.Value
	}
	data, err := moodgrid.Render(year, today, ratings, a.Lang())
	if err != nil {
		return err
	}
	caption, err := a.render("grid_caption", year)
	if err != nil {
		return err
	}
	_, err = a.send.SendPNG(ctx, chatID, data, caption)
	return err
}
