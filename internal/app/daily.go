package app

import (
	"context"
	"time"

	"go-organizer/internal/store"
)

const (
	jobDigest  = "digest"
	jobEvening = "evening"
	jobCheckin = "checkin"
	jobMood    = "mood_checkin"
)

// dailyJobs: "local time >= X and not done today", never "exactly X", so a restart
// does not lose a job and a flight west does not repeat it. The digest window ends
// at the evening time: a morning digest at 23:00 after a long downtime is useless.
func (a *App) dailyJobs(ctx context.Context, now time.Time) {
	// Read readiness before the zone: the first sync may update both. Pending
	// calendar jobs stay unclaimed so a later tick can send the complete plan.
	calendarReady := a.calendarReady()
	local := now.In(a.Loc())
	m := minuteOfDay(local)
	digestAt := clockMinutes(a.cfg.Digest.At)
	eveningAt := clockMinutes(a.cfg.Reminders.EveningAt)

	classroomReady := !a.cfg.Classroom.Enabled || a.classroomAttempted.Load()
	if (a.cal == nil || calendarReady) && classroomReady && m >= digestAt && m < eveningAt {
		a.fire(ctx, jobDigest, local, now, a.digest)
	}
	// Without a calendar the evening message would say "nothing tomorrow" every day.
	if calendarReady && m >= eveningAt {
		a.fire(ctx, jobEvening, local, now, a.evening)
	}
	if m >= clockMinutes(a.cfg.Anchors["eod"]) {
		a.fire(ctx, jobCheckin, local, now, a.checkin)
		a.fire(ctx, jobMood, local, now, a.moodCheckin)
	}
}

// dailyJob does the job for the local day and returns what it did as log key-value pairs.
type dailyJob func(ctx context.Context, local time.Time) (details []any, err error)

const jobCleanupTimeout = 5 * time.Second

func (a *App) fire(ctx context.Context, job string, local, now time.Time, run dailyJob) {
	day := local.Format(time.DateOnly)
	ok, err := a.store.TryFire(ctx, job, day, now)
	if err != nil {
		a.log.Error("daily job", "job", job, "err", err)
		return
	}
	if !ok {
		return
	}
	details, err := run(ctx, local)
	if err != nil {
		a.log.Error("daily job", "job", job, "err", err)
		// Shutdown may have cancelled the send. Clear its mark independently so
		// the next tick or restart can retry, while keeping shutdown bounded.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), jobCleanupTimeout)
		defer cancel()
		if err := a.store.Unfire(cleanupCtx, job, day); err != nil {
			a.log.Error("daily job", "job", job, "err", err)
		}
		return
	}
	// One line per job and day, also when there was nothing to send:
	// a silent day review shows up in the log as tasks=0, not as nothing.
	a.log.Info("daily job", append([]any{"job", job, "day", day}, details...)...)
}

// evening sends tomorrow's events. Its message ids are kept for morning cleanup.
func (a *App) evening(ctx context.Context, local time.Time) ([]any, error) {
	tomorrow := midnight(local).AddDate(0, 0, 1)
	events, err := a.dayEvents(ctx, tomorrow)
	if err != nil {
		return nil, err
	}
	block := "evening"
	if len(events) == 0 {
		block = "evening_empty"
	}
	text, err := a.render(block, struct {
		Day    time.Time
		Events []eventView
	}{tomorrow, events})
	if err != nil {
		return nil, err
	}
	ids, err := a.sendText(ctx, a.cfg.ChatID, text)
	if err != nil {
		return nil, err
	}
	// The morning never ran (downtime), so yesterday's evening message is still there.
	a.deleteEvening(ctx)
	if err := a.store.SetEveningMessageIDs(ctx, ids); err != nil {
		a.discardMessages(ctx, a.cfg.ChatID, ids)
		return nil, err
	}
	return []any{"events", len(events)}, nil
}

// dayPlan is what the morning digest and /today show.
type dayPlan struct {
	Day         time.Time
	Events      []eventView
	Tasks       []store.Task
	Assignments []assignmentView
	NoCalendar  bool
}

func (a *App) dayPlan(ctx context.Context, local time.Time) (dayPlan, error) {
	today := midnight(local)
	plan := dayPlan{Day: today, NoCalendar: a.cal == nil}
	var err error
	// Without a calendar the events are unknown, not absent: the plan shows tasks only.
	if a.cal != nil {
		if plan.Events, err = a.dayEvents(ctx, today); err != nil {
			return dayPlan{}, err
		}
	}
	if plan.Tasks, err = a.store.OpenTasksBefore(ctx, today.AddDate(0, 0, 1)); err != nil {
		return dayPlan{}, err
	}
	if plan.Assignments, err = a.classroomPlan(ctx, local); err != nil {
		return dayPlan{}, err
	}
	return plan, nil
}

// digest sends today's plan, then removes the evening message it replaces.
// Send first: if sending fails, last evening's message stays.
func (a *App) digest(ctx context.Context, local time.Time) ([]any, error) {
	today := midnight(local)
	plan, err := a.dayPlan(ctx, local)
	if err != nil {
		return nil, err
	}
	text, err := a.render("digest", plan)
	if err != nil {
		return nil, err
	}
	if _, err := a.sendText(ctx, a.cfg.ChatID, text); err != nil {
		return nil, err
	}
	a.deleteEvening(ctx)
	if a.cfg.Reminders.Cleanup {
		a.cleanupReminders(ctx, today)
	}
	return []any{"events", len(plan.Events), "tasks", len(plan.Tasks), "assignments", len(plan.Assignments)}, nil
}

// handleToday shows today's plan on request. It is not the digest job: the morning
// digest still comes and the evening message stays.
func (a *App) handleToday(ctx context.Context, now time.Time, chatID int64) {
	plan, err := a.dayPlan(ctx, now.In(a.Loc()))
	if err != nil {
		a.log.Error("today", "err", err)
		return
	}
	a.replyBlock(ctx, chatID, "digest", plan)
}

// dayEvents lists all-day events first, then timed ones by start, for a local day.
func (a *App) dayEvents(ctx context.Context, day time.Time) ([]eventView, error) {
	allDay, err := a.store.AllDayEventsOn(ctx, day)
	if err != nil {
		return nil, err
	}
	// AddDate keeps local midnight across DST changes, unlike adding 24 hours.
	timed, err := a.store.TimedEventsBetween(ctx, day, day.AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}
	var out []eventView
	for _, e := range append(allDay, timed...) {
		out = append(out, a.view(e))
	}
	return out, nil
}

// deleteEvening errors are only logged: the message may be gone already
// or older than Telegram's 48-hour limit.
func (a *App) deleteEvening(ctx context.Context) {
	ids, err := a.store.EveningMessageIDs(ctx)
	if err != nil || len(ids) == 0 {
		return
	}
	for _, id := range ids {
		if err := a.send.Delete(ctx, a.cfg.ChatID, id); err != nil {
			a.log.Warn("delete evening message", "message_id", id, "err", err)
		}
	}
	if err := a.store.SetEveningMessageIDs(ctx, nil); err != nil {
		a.log.Error("delete evening message", "err", err)
	}
}

// cleanupReminders deletes yesterday's "in N min" reminders.
func (a *App) cleanupReminders(ctx context.Context, today time.Time) {
	ids, err := a.store.ReminderMessages(ctx, today.AddDate(0, 0, -1), today)
	if err != nil {
		a.log.Error("cleanup reminders", "err", err)
		return
	}
	for _, id := range ids {
		if err := a.send.Delete(ctx, a.cfg.ChatID, id); err != nil {
			a.log.Warn("cleanup reminder", "message_id", id, "err", err)
		}
		if err := a.store.ForgetReminderMessage(ctx, id); err != nil {
			a.log.Error("cleanup reminders", "err", err)
		}
	}
}
