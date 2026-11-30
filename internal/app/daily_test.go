package app

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"go-organizer/internal/config"
	"go-organizer/internal/store"
	"go-organizer/internal/tg"
)

func allDay(id, title string, y int, m time.Month, d int) store.Event {
	start := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return store.Event{ID: id, Title: title, AllDay: true, Start: start, End: start.AddDate(0, 0, 1)}
}

func TestEveningMessageIsReplacedByMorningDigest(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, withCalendar(), nil)
	assumeCalendarSynced(t, a)
	put(t, st,
		allDay("birthday", "Birthday", 2026, 9, 30),
		store.Event{ID: "seminar", Title: "Seminar", Start: at(t, "2026-09-30 10:00")},
	)

	a.Tick(ctx, at(t, "2026-09-29 07:29"))
	if len(send.sent) != 0 {
		t.Fatalf("sent before the digest time: %q", send.sent)
	}

	// Tuesday morning: nothing today.
	for _, s := range []string{"2026-09-29 07:30", "2026-09-29 12:00", "2026-09-29 19:59"} {
		a.Tick(ctx, at(t, s))
	}
	// Tuesday evening: tomorrow's plan, once.
	for _, s := range []string{"2026-09-29 20:00", "2026-09-29 20:01", "2026-09-29 23:59"} {
		a.Tick(ctx, at(t, s))
	}
	// Wednesday morning: today's digest, then the evening message goes away.
	for _, s := range []string{"2026-09-30 07:00", "2026-09-30 07:30", "2026-09-30 07:31"} {
		a.Tick(ctx, at(t, s))
	}

	want := []string{
		"☀️ Сегодня, вт, 29 сен, событий нет",
		"📅 Завтра, ср, 30 сен:\n• весь день Birthday\n• 10:00 Seminar",
		"☀️ Сегодня, ср, 30 сен — 2 события:\n• весь день Birthday\n• 10:00 Seminar",
	}
	if !sameStrings(send.sent, want) {
		t.Fatalf("sent\n%q\nwant\n%q", send.sent, want)
	}
	// Send the digest first, then delete the evening message (id 2).
	if !sameStrings(send.ops, []string{"send:1", "send:2", "send:3", "delete:2"}) {
		t.Fatalf("ops = %v", send.ops)
	}
	if id, _ := st.EveningMessageID(ctx); id != 0 {
		t.Fatalf("evening message id = %d after the digest, want cleared", id)
	}
}

func TestEveningWithNothingTomorrow(t *testing.T) {
	a, send, _ := newTestApp(t, nil, nil)
	if _, err := a.evening(context.Background(), at(t, "2026-09-29 20:00")); err != nil {
		t.Fatal(err)
	}

	if !sameStrings(send.sent, []string{"📅 На завтра ничего нет, отдыхайте"}) {
		t.Fatalf("sent %q", send.sent)
	}
}

func TestNoMorningDigestInTheEvening(t *testing.T) {
	ctx := context.Background()
	a, send, _ := newTestApp(t, withCalendar(), nil)
	assumeCalendarSynced(t, a)

	// The bot was down all day and comes back at 20:30: only the evening message makes sense.
	a.Tick(ctx, at(t, "2026-09-29 20:30"))

	if len(send.sent) != 1 || send.sent[0] != "📅 На завтра ничего нет, отдыхайте" {
		t.Fatalf("sent %q, want only the evening message", send.sent)
	}
}

// Without a calendar the event cache can only be stale: the bot never reads it.
func TestWithoutCalendarOnlyTasks(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, nil)
	put(t, st, store.Event{ID: "stale", Title: "Stale", Start: at(t, "2026-09-29 10:00")})
	if _, err := st.CreateTask(ctx, "Pick up the part", at(t, "2026-09-29 18:00"), at(t, "2026-09-28 12:00")); err != nil {
		t.Fatal(err)
	}

	// The digest, the stale event's reminder time, the evening message time.
	for _, s := range []string{"2026-09-29 07:30", "2026-09-29 09:00", "2026-09-29 20:00"} {
		a.Tick(ctx, at(t, s))
	}

	want := []string{
		"☀️ Сегодня, вт, 29 сен\nЗадачи:\n☐ Pick up the part",
		"⏰ Pick up the part",
	}
	if !sameStrings(send.sent, want) {
		t.Fatalf("sent\n%q\nwant\n%q", send.sent, want)
	}
}

// The log tells what every daily job did, also when it had nothing to send.
func TestDailyJobsAreLogged(t *testing.T) {
	ctx := context.Background()
	var out bytes.Buffer
	a, err := New(ctx, openStore(t), &fakeSender{}, withCalendar(), testConfig(), slog.New(slog.NewTextHandler(&out, nil)))
	if err != nil {
		t.Fatal(err)
	}
	assumeCalendarSynced(t, a)

	a.Tick(ctx, at(t, "2026-09-29 07:30"))
	a.Tick(ctx, at(t, "2026-09-29 21:00"))

	for _, want := range []string{
		`msg="daily job" job=digest day=2026-09-29 events=0 tasks=0`,
		`msg="daily job" job=evening day=2026-09-29 events=0`,
		`msg="daily job" job=checkin day=2026-09-29 tasks=0`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("log has no %s\n%s", want, out.String())
		}
	}
}

func TestDailyJobSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, nil)
	a.Tick(ctx, at(t, "2026-09-29 07:30"))

	// Same database, new process.
	restarted, err := New(ctx, st, send, nil, a.cfg, discard)
	if err != nil {
		t.Fatal(err)
	}
	restarted.Tick(ctx, at(t, "2026-09-29 07:45"))

	if len(send.sent) != 1 {
		t.Fatalf("sent %q, want the digest once", send.sent)
	}
}

func TestFailedDigestIsRetried(t *testing.T) {
	ctx := context.Background()
	a, send, _ := newTestApp(t, nil, nil)
	send.failSends = 1

	a.Tick(ctx, at(t, "2026-09-29 07:30"))
	a.Tick(ctx, at(t, "2026-09-29 07:31"))
	a.Tick(ctx, at(t, "2026-09-29 07:32"))

	if len(send.sent) != 1 {
		t.Fatalf("sent %q, want the digest once after one failure", send.sent)
	}
}

func TestStaleEveningMessageIsDeletedByTheNextEvening(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, nil)
	if _, err := a.evening(ctx, at(t, "2026-09-29 20:00")); err != nil {
		t.Fatal(err)
	}
	// No morning digest (downtime), next evening comes.
	if _, err := a.evening(ctx, at(t, "2026-09-30 20:00")); err != nil {
		t.Fatal(err)
	}

	if !sameStrings(send.ops, []string{"send:1", "send:2", "delete:1"}) {
		t.Fatalf("ops = %v", send.ops)
	}
	if id, _ := st.EveningMessageID(ctx); id != 2 {
		t.Fatalf("evening message id = %d, want 2", id)
	}
}

func TestCleanupDeletesYesterdaysReminders(t *testing.T) {
	for _, cleanup := range []bool{false, true} {
		ctx := context.Background()
		a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Reminders.Cleanup = cleanup })
		yesterday := at(t, "2026-09-28 09:00")
		if err := st.MarkSent(ctx, "seminar", yesterday.Add(time.Hour), "60m", 555, yesterday); err != nil {
			t.Fatal(err)
		}

		if _, err := a.digest(ctx, at(t, "2026-09-29 07:30")); err != nil {
			t.Fatal(err)
		}

		var want []int64
		if cleanup {
			want = []int64{555}
		}
		if len(send.deleted) != len(want) || (cleanup && send.deleted[0] != 555) {
			t.Errorf("cleanup=%v: deleted %v, want %v", cleanup, send.deleted, want)
		}
	}
}

// askToday sends /today at the given local time. The server's clock is UTC:
// the day must come from the bot's zone.
func askToday(t *testing.T, a *App, now string) {
	t.Helper()
	a.HandleText(context.Background(), at(t, now).UTC(), tg.Message{ChatID: 42, Text: "/today"})
}

func TestToday(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, withCalendar(), nil)
	put(t, st,
		store.Event{ID: "past", Title: "Seminar", Start: at(t, "2026-09-29 09:00")},
		store.Event{ID: "coming", Title: "Doctor", Start: at(t, "2026-09-29 18:00")},
		store.Event{ID: "flight", Title: "Flight", Start: at(t, "2026-09-30 10:00")},
	)
	for _, task := range []struct{ title, remind string }{
		{"Overdue", "2026-09-28 18:00"},
		{"Pick up the part", "2026-09-29 18:00"},
		{"Next week", "2026-10-05 18:00"},
	} {
		if _, err := st.CreateTask(ctx, task.title, at(t, task.remind), at(t, "2026-09-28 12:00")); err != nil {
			t.Fatal(err)
		}
	}

	askToday(t, a, "2026-09-29 15:00")
	askToday(t, a, "2026-09-30 00:30") // already the 30th in Warsaw, still the 29th in UTC

	want := []string{
		"☀️ Сегодня, вт, 29 сен — 2 события:\n• 09:00 Seminar\n• 18:00 Doctor\n\nЗадачи:\n☐ Overdue\n☐ Pick up the part",
		"☀️ Сегодня, ср, 30 сен — 1 событие:\n• 10:00 Flight\n\nЗадачи:\n☐ Overdue\n☐ Pick up the part",
	}
	if !sameStrings(send.sent, want) {
		t.Fatalf("sent\n%q\nwant\n%q", send.sent, want)
	}
}

func TestTodayWithoutCalendar(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, nil)
	put(t, st, store.Event{ID: "stale", Title: "Stale", Start: at(t, "2026-09-29 10:00")})

	askToday(t, a, "2026-09-29 15:00")
	if _, err := st.CreateTask(ctx, "Pick up the part", at(t, "2026-09-29 18:00"), at(t, "2026-09-29 15:00")); err != nil {
		t.Fatal(err)
	}
	askToday(t, a, "2026-09-29 15:01")

	want := []string{
		"☀️ Сегодня, вт, 29 сен, задач нет",
		"☀️ Сегодня, вт, 29 сен\nЗадачи:\n☐ Pick up the part",
	}
	if !sameStrings(send.sent, want) {
		t.Fatalf("sent\n%q\nwant\n%q", send.sent, want)
	}
}

// A pause and quiet hours silence what the bot starts itself, not an answer to a question.
func TestTodayDuringPauseAndQuietHours(t *testing.T) {
	a, send, st := newTestApp(t, withCalendar(), nil)
	if err := st.SetPausedUntil(context.Background(), at(t, "2026-09-30 10:00")); err != nil {
		t.Fatal(err)
	}

	askToday(t, a, "2026-09-29 03:00")

	if !sameStrings(send.sent, []string{"☀️ Сегодня, вт, 29 сен, событий нет"}) {
		t.Fatalf("sent %q", send.sent)
	}
}

// /today is not the digest job: the evening message stays and the digest still comes.
func TestTodayDoesNotReplaceDigest(t *testing.T) {
	ctx := context.Background()
	a, send, _ := newTestApp(t, withCalendar(), nil)
	assumeCalendarSynced(t, a)

	a.Tick(ctx, at(t, "2026-09-29 20:00"))
	askToday(t, a, "2026-09-30 07:10")
	a.Tick(ctx, at(t, "2026-09-30 07:30"))

	if !sameStrings(send.ops, []string{"send:1", "send:2", "send:3", "delete:1"}) {
		t.Fatalf("ops = %v", send.ops)
	}
}
