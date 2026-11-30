package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go-organizer/internal/store"
	"go-organizer/internal/tg"
)

func TestEventRangesAcrossDST(t *testing.T) {
	for _, tc := range []struct {
		name, date, clocks, end string
		minutes                 int
	}{
		{"spring", "29.03.2026", "1:30-3:30", "2026-03-29 03:30", 60},
		{"autumn", "25.10.2026", "1:30-3:30", "2026-10-25 03:30", 180},
		{"spring overnight", "28.03.2026", "23:00-7:00", "2026-03-29 07:00", 420},
		{"autumn overnight", "24.10.2026", "23:00-7:00", "2026-10-25 07:00", 540},
		{"ordinary day", "30.09.2026", "1:30-3:30", "2026-09-30 03:30", 120},
	} {
		for _, path := range []string{"command", "when answer", "time answer", "end answer"} {
			t.Run(tc.name+"/"+path, func(t *testing.T) {
				ctx := context.Background()
				cal := &fakeCalendar{}
				a, send, st := newTestApp(t, cal, nil)
				now := at(t, "2026-01-01 12:00")
				say := func(text string) {
					a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: text})
				}
				switch path {
				case "command":
					say("/add " + tc.date + " " + tc.clocks + " Meeting")
				case "when answer":
					say("/add Meeting")
					say(tc.date + " " + tc.clocks)
				case "time answer":
					say("/add " + tc.date + " Meeting")
					say(tc.clocks)
				case "end answer":
					start, end, _ := strings.Cut(tc.clocks, "-")
					say("/add " + tc.date + " " + start + " Meeting")
					say(end)
				}
				p, err := st.PendingFor(ctx, 42)
				if err != nil {
					t.Fatal(err)
				}
				in, err := decodeDraft(p)
				if err != nil || p.Asking != "" || in.DurationMin != tc.minutes {
					t.Fatalf("draft = %+v, asking %q, err %v; want %d elapsed minutes", in, p.Asking, err, tc.minutes)
				}
				wantEnd := at(t, tc.end)
				if card := a.eventCard(in, now); !card.End.Equal(wantEnd) {
					t.Fatalf("card ends at %s, want %s", card.End, wantEnd)
				}
				cb := tg.Callback{ChatID: 42, MessageID: int64(len(send.sent)), Data: buttonData("evt", p.ID, "create")}
				if notice := a.HandleCallback(ctx, now, cb); notice != "" || len(cal.created) != 1 || !cal.created[0].End.Equal(wantEnd) {
					t.Fatalf("calendar create: notice %q, events %+v; want end %s", notice, cal.created, wantEnd)
				}
			})
		}
	}
}

func TestEventRangeRejectsNonexistentClockTimes(t *testing.T) {
	for _, args := range []string{
		"29.03.2026 2:30-4:00 Meeting",
		"29.03.2026 1:30-2:30 Meeting",
		"28.03.2026 23:00-2:30 Meeting",
	} {
		t.Run(args, func(t *testing.T) {
			ctx := context.Background()
			a, send, st := newTestApp(t, withCalendar(), nil)
			a.HandleText(ctx, at(t, "2026-01-01 12:00"), tg.Message{ChatID: 42, Text: "/add " + args})
			if len(send.sent) != 1 || !strings.HasPrefix(send.sent[0], "Пример: /add") {
				t.Fatalf("invalid range response: %q", send.sent)
			}
			if _, err := st.PendingFor(ctx, 42); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("nonexistent time left a draft: %v", err)
			}
		})
	}
}
