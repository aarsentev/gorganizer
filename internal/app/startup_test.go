package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go-organizer/internal/gcal"
	"go-organizer/internal/store"
	"go-organizer/internal/tg"
)

func TestCreateAfterRestartWithoutCalendar(t *testing.T) {
	ctx := context.Background()
	cal := &fakeCalendar{}
	a, send, st := newTestApp(t, cal, nil)
	now := at(t, "2026-09-29 10:00")
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/add 30.09 9:00-10:00 Meeting"})
	before, err := st.PendingFor(ctx, 42)
	if err != nil {
		t.Fatal(err)
	}

	off, err := New(ctx, st, send, nil, a.cfg, discard)
	if err != nil {
		t.Fatal(err)
	}
	cb := tg.Callback{ChatID: 42, MessageID: 1, Data: buttonData("evt", before.ID, "create")}
	if notice := off.HandleCallback(ctx, now.Add(time.Minute), cb); notice != "" {
		t.Fatalf("notice = %q", notice)
	}
	ed := lastEdit(t, send)
	if ed.text != "Календарь не подключён" || !sameRows(dataOf(ed.keyboard), [][]string{{"✕ Отмена=" + buttonData("evt", before.ID, "cancel")}}) {
		t.Fatalf("disconnected card = %q, %v", ed.text, ed.keyboard)
	}
	after, err := st.PendingFor(ctx, 42)
	if err != nil || string(after.IntentRaw) != string(before.IntentRaw) || !after.Updated.Equal(before.Updated) || len(cal.created) != 0 {
		t.Fatalf("draft changed while disconnected: %+v, %v", after, err)
	}

	// Reconnecting allows the same persisted draft to be created once.
	back, err := New(ctx, st, send, cal, a.cfg, discard)
	if err != nil {
		t.Fatal(err)
	}
	if notice := back.HandleCallback(ctx, now.Add(2*time.Minute), cb); notice != "" || len(cal.created) != 1 || cal.created[0].ID != eventID(before) {
		t.Fatalf("reconnected create: notice %q, events %+v", notice, cal.created)
	}
}

func TestCalendarPlansWaitForInitialSync(t *testing.T) {
	for _, tc := range []struct{ name, clock, eventDay, prefix string }{
		{"digest", "07:30", "2026-09-29", "☀️"},
		{"evening", "20:00", "2026-09-30", "📅"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			now := at(t, "2026-09-29 "+tc.clock)
			start := at(t, tc.eventDay+" 12:00")
			cal := &fakeCalendar{replies: []calendarReply{
				{err: errors.New("offline")},
				{changes: gcal.Changes{SyncToken: "new", Events: []gcal.Event{{ID: "event", Title: "Fresh", Start: start}}}},
			}}
			a, send, st := newTestApp(t, cal, nil)
			put(t, st, store.Event{ID: "event", Title: "Stale", Start: start})
			if err := st.SetSyncToken(ctx, "old"); err != nil {
				t.Fatal(err)
			}

			a.Tick(ctx, now)
			a.Sync(ctx, now)
			a.Tick(ctx, now.Add(time.Minute))
			if len(send.sent) != 0 {
				t.Fatalf("sent before a successful sync: %q", send.sent)
			}
			a.Sync(ctx, now.Add(2*time.Minute))
			a.Tick(ctx, now.Add(2*time.Minute))
			a.Tick(ctx, now.Add(3*time.Minute))
			if len(send.sent) != 1 || !strings.HasPrefix(send.sent[0], tc.prefix) || !strings.Contains(send.sent[0], "Fresh") || strings.Contains(send.sent[0], "Stale") {
				t.Fatalf("want one fresh plan after sync, got %q", send.sent)
			}
		})
	}
}

func TestCalendarRemindersWaitForInitialSync(t *testing.T) {
	ctx := context.Background()
	now := at(t, "2026-09-29 09:00")
	cal := &fakeCalendar{replies: []calendarReply{
		{err: errors.New("offline")},
		{changes: gcal.Changes{SyncToken: "new", Events: []gcal.Event{{ID: "event", Title: "Fresh", Start: now.Add(2 * time.Hour)}}}},
		{err: errors.New("offline again")},
	}}
	a, send, st := newTestApp(t, cal, nil)
	skipJobs(t, st, "2026-09-29", jobDigest)
	put(t, st, store.Event{ID: "event", Title: "Stale", Start: now.Add(30 * time.Minute)})

	a.Tick(ctx, now)
	a.Sync(ctx, now)
	a.Tick(ctx, now.Add(time.Minute))
	a.Sync(ctx, now.Add(2*time.Minute))
	a.Tick(ctx, now.Add(2*time.Minute))
	if len(send.sent) != 0 {
		t.Fatalf("reminded from stale cache or before the new due time: %q", send.sent)
	}
	// A later sync failure keeps the successfully loaded cache usable.
	a.Sync(ctx, now.Add(3*time.Minute))
	a.Tick(ctx, now.Add(time.Hour))
	a.Tick(ctx, now.Add(time.Hour+time.Minute))
	if !sameStrings(send.sent, []string{"⏰ Fresh через 60 мин — 11:00"}) {
		t.Fatalf("reminders after a successful sync: %q", send.sent)
	}
}

func TestLocalJobsDoNotWaitForCalendar(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, withCalendar(), nil)
	now := at(t, "2026-09-29 18:00")
	if _, err := st.CreateTask(ctx, "Call mom", now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreatePresetTracker(ctx, moodPreset, "Mood", store.TrackerRating, "", now); err != nil {
		t.Fatal(err)
	}
	a.Tick(ctx, now)
	a.Tick(ctx, at(t, "2026-09-29 21:00"))
	if len(send.sent) != 3 || send.sent[0] != "⏰ Call mom" ||
		!strings.Contains(send.sent[1], "Итог дня") || !strings.Contains(send.sent[2], "Какое у тебя сегодня настроение?") {
		t.Fatalf("local jobs while calendar is unavailable: %q", send.sent)
	}
}

type cancellingSender struct {
	Sender
	cancel context.CancelFunc
}

func (s cancellingSender) Send(ctx context.Context, _ int64, _ string) (int64, error) {
	s.cancel()
	return 0, ctx.Err()
}

func TestDailyJobRetriesAfterCancelledSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, send, st := newTestApp(t, nil, nil)
	a.send = cancellingSender{Sender: send, cancel: cancel}
	now := at(t, "2026-09-29 07:30")
	a.Tick(ctx, now)
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("send did not cancel the job context")
	}

	// The failed job's delivery mark must not survive the process restart.
	restarted, err := New(context.Background(), st, send, nil, a.cfg, discard)
	if err != nil {
		t.Fatal(err)
	}
	restarted.Tick(context.Background(), now.Add(time.Minute))
	restarted.Tick(context.Background(), now.Add(2*time.Minute))
	if !sameStrings(send.sent, []string{"☀️ Сегодня, вт, 29 сен, задач нет"}) {
		t.Fatalf("retry after cancellation: %q", send.sent)
	}
}
