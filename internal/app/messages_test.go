package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"go-organizer/internal/store"
	"go-organizer/internal/tg"
)

func assertMessageSize(t *testing.T, text string) {
	t.Helper()
	if !utf8.ValidString(text) || strings.TrimSpace(text) == "" || len(utf16.Encode([]rune(text))) > 4096 {
		t.Fatalf("invalid message: %d bytes, %d UTF-16 units", len(text), len(utf16.Encode([]rune(text))))
	}
}

func TestSplitMessageUnicodeAndLines(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		parts      int
	}{
		{"ASCII at limit", strings.Repeat("a", 4096), 1},
		{"ASCII over limit", strings.Repeat("a", 4097), 2},
		{"emoji at limit", strings.Repeat("😀", 2048), 1},
		{"emoji over limit", "a" + strings.Repeat("😀", 2048), 2},
		{"Cyrillic", strings.Repeat("я", 5000), 2},
		{"whole lines", strings.Repeat("a", 4000) + "\n" + strings.Repeat("b", 200), 2},
		{"blank", " \n\t", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts := splitMessage(tc.text)
			if len(parts) != tc.parts {
				t.Fatalf("got %d parts, want %d", len(parts), tc.parts)
			}
			for _, part := range parts {
				assertMessageSize(t, part)
			}
			want := strings.ReplaceAll(strings.TrimSpace(tc.text), "\n", "")
			if strings.Join(parts, "") != want {
				t.Fatal("splitting lost or changed content")
			}
			if tc.name == "whole lines" && parts[0] != strings.Repeat("a", 4000) {
				t.Fatal("split inside a line that fits")
			}
		})
	}
}

func TestLargePlansKeepEveryItem(t *testing.T) {
	for _, lang := range []string{"ru", "en", "fr"} {
		for _, mode := range []string{"digest", "today", "evening"} {
			t.Run(lang+"/"+mode, func(t *testing.T) {
				ctx := context.Background()
				a, send, st := newTestApp(t, withCalendar(), nil)
				if err := a.SetLang(ctx, lang); err != nil {
					t.Fatal(err)
				}
				now := at(t, "2026-09-29 07:30")
				day := midnight(now)
				if mode == "evening" {
					day = day.AddDate(0, 0, 1)
				}
				var titles []string
				for i := range 30 {
					title := fmt.Sprintf("Event-%02d ", i) + strings.Repeat("я", 150)
					put(t, st, store.Event{ID: fmt.Sprint(i), Title: title, Start: day.Add(12 * time.Hour)})
					titles = append(titles, title)
					if mode != "evening" {
						title = fmt.Sprintf("Task-%02d ", i) + strings.Repeat("😀", 150)
						if _, err := st.CreateTask(ctx, title, day.Add(18*time.Hour), now); err != nil {
							t.Fatal(err)
						}
						titles = append(titles, title)
					}
				}
				var err error
				switch mode {
				case "digest":
					_, err = a.digest(ctx, now)
				case "today":
					a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/today"})
				case "evening":
					_, err = a.evening(ctx, now)
				}
				if err != nil || len(send.sent) < 2 {
					t.Fatalf("want multiple messages, got %d, err %v", len(send.sent), err)
				}
				for _, message := range send.sent {
					assertMessageSize(t, message)
				}
				all := strings.Join(send.sent, "\n")
				for _, title := range titles {
					if n := strings.Count(all, title); n != 1 {
						t.Errorf("item %q appears %d times", title[:9], n)
					}
				}
			})
		}
	}
}

func TestEveningPagesSurviveRestartAndCleanup(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, withCalendar(), nil)
	now := at(t, "2026-09-29 20:00")
	for i := range 30 {
		put(t, st, store.Event{ID: fmt.Sprint(i), Title: strings.Repeat("😀", 190), Start: at(t, "2026-09-30 12:00")})
	}
	if _, err := a.evening(ctx, now); err != nil {
		t.Fatal(err)
	}
	ids, err := st.EveningMessageIDs(ctx)
	if err != nil || len(ids) < 2 || len(ids) != len(send.sent) {
		t.Fatalf("evening pages = %v, err %v, sends %d", ids, err, len(send.sent))
	}
	restarted, err := New(ctx, st, send, nil, a.cfg, discard)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.digest(ctx, at(t, "2026-09-30 07:30")); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(send.deleted, ids) {
		t.Fatalf("deleted %v, want every evening page %v", send.deleted, ids)
	}
	if got, err := st.EveningMessageIDs(ctx); err != nil || len(got) != 0 {
		t.Fatalf("evening pages not cleared: %v, %v", got, err)
	}
	if send.ops[len(ids)] != fmt.Sprintf("send:%d", len(ids)+1) {
		t.Fatalf("cleanup ran before the replacement digest: %v", send.ops)
	}
}

func TestLargeCheckinPagesKeepTheirButtons(t *testing.T) {
	for _, lang := range []string{"ru", "en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			ctx := context.Background()
			a, send, st := newTestApp(t, nil, nil)
			if err := a.SetLang(ctx, lang); err != nil {
				t.Fatal(err)
			}
			now := at(t, "2026-09-29 21:00")
			const total = 19
			for i := 1; i <= total; i++ {
				title := fmt.Sprintf("Task-%02d ", i) + strings.Repeat("😀", 200)
				if _, err := st.CreateTask(ctx, title, now, now); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := a.checkin(ctx, now); err != nil {
				t.Fatal(err)
			}
			if len(send.sent) != 3 {
				t.Fatalf("want three review pages, got %d", len(send.sent))
			}
			seen := make(map[int64]bool)
			for page, keyboard := range send.keyboards {
				assertMessageSize(t, send.sent[page])
				for row, buttons := range keyboard {
					if len(buttons) != 3 {
						t.Fatalf("page %d row %d: %v", page, row, buttons)
					}
					kind, id, action, ok := parseData(buttons[0].Data)
					if !ok || kind != "chk" || action != "done" || seen[id] ||
						!strings.Contains(send.sent[page], fmt.Sprintf("%d. ☐ Task-%02d ", row+1, id)) {
						t.Fatalf("button does not match its visible task: page %d, row %d, %+v", page, row, buttons)
					}
					seen[id] = true
					press(a, send, now, int64(page+1), buttons[1].Data)
					ed := lastEdit(t, send)
					assertMessageSize(t, ed.text) // Includes added date/time labels.
					if ed.messageID != int64(page+1) || ed.keyboard[row][0].Data != buttonData("chk", id, "noop") {
						t.Fatalf("edited the wrong page or row: %+v", ed)
					}
					task, err := st.Task(ctx, id)
					if err != nil || !task.Remind.Equal(now.AddDate(0, 0, 1)) || task.Reminded {
						t.Fatalf("moved task = %+v, err %v", task, err)
					}
				}
			}
			if len(seen) != total {
				t.Fatalf("review contains %d unique tasks, want %d", len(seen), total)
			}
		})
	}
}

type failingPageSender struct {
	Sender
	calls, failAt int
	cancel        context.CancelFunc
	deleteActive  bool
}

func (s *failingPageSender) SendButtons(ctx context.Context, chatID int64, text string, keyboard [][]tg.Button) (int64, error) {
	s.calls++
	if s.calls == s.failAt {
		s.cancel()
		return 0, ctx.Err()
	}
	return s.Sender.SendButtons(ctx, chatID, text, keyboard)
}

func (s *failingPageSender) Delete(ctx context.Context, chatID, messageID int64) error {
	_, bounded := ctx.Deadline()
	s.deleteActive = ctx.Err() == nil && bounded
	return s.Sender.Delete(ctx, chatID, messageID)
}

func TestPartialCheckinFailureCanRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, send, st := newTestApp(t, nil, nil)
	failure := &failingPageSender{Sender: send, failAt: 2, cancel: cancel}
	a.send = failure
	now := at(t, "2026-09-29 21:00")
	for range 9 {
		if _, err := st.CreateTask(ctx, "Task", now, now); err != nil {
			t.Fatal(err)
		}
	}
	a.fire(ctx, jobCheckin, now, now, a.checkin)
	if !errors.Is(ctx.Err(), context.Canceled) || !failure.deleteActive || !slices.Equal(send.deleted, []int64{1}) {
		t.Fatalf("partial-send cleanup: cancelled %v, active cleanup %v, deleted %v", ctx.Err(), failure.deleteActive, send.deleted)
	}
	fresh := context.Background()
	due, err := st.DueTasks(fresh, now)
	if err != nil || len(due) != 9 {
		t.Fatalf("partial send disarmed tasks: %d due, %v", len(due), err)
	}
	a.send = send
	a.fire(fresh, jobCheckin, now, now, a.checkin)
	a.fire(fresh, jobCheckin, now, now, a.checkin)
	if len(send.sent) != 3 { // One discarded page, then two successful pages once.
		t.Fatalf("unexpected retries: %d messages", len(send.sent))
	}
	if due, err := st.DueTasks(fresh, now); err != nil || len(due) != 0 {
		t.Fatalf("successful review left reminders armed: %v, %v", due, err)
	}
}

func TestLongCardsPreserveFullStoredContent(t *testing.T) {
	ctx := context.Background()
	cal := &fakeCalendar{}
	a, send, st := newTestApp(t, cal, nil)
	now := at(t, "2026-09-29 10:00")
	title := strings.Repeat("😀", 1500)
	location := strings.Repeat("я", 500)

	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/task " + title})
	task, err := st.Task(ctx, 1)
	if err != nil || task.Title != title {
		t.Fatalf("stored task title changed: %v", err)
	}
	a.taskReminders(ctx, at(t, "2026-09-29 18:00"))
	press(a, send, now, 2, "rem:1:done")

	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/add 30.09 9:00-10:00 " + title + " @ " + location})
	p, err := st.PendingFor(ctx, 42)
	if err != nil {
		t.Fatal(err)
	}
	in, err := decodeDraft(p)
	if err != nil || in.Title != title || in.Location != location {
		t.Fatalf("stored event content changed: %v", err)
	}
	press(a, send, now, 3, buttonData("evt", p.ID, "create"))
	if len(cal.created) != 1 || cal.created[0].Title != title || cal.created[0].Location != location {
		t.Fatal("shortened display changed the event sent to the calendar")
	}
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/add " + title})
	if len(send.sent) != 4 || len(send.edits) != 2 {
		t.Fatalf("missing cards or confirmations: %d sends, %d edits", len(send.sent), len(send.edits))
	}
	for _, text := range send.sent {
		assertMessageSize(t, text)
	}
	for _, ed := range send.edits {
		assertMessageSize(t, ed.text)
	}

	// Imported calendar fields can be much longer than Telegram input.
	put(t, st, store.Event{ID: "imported", Title: strings.Repeat("😀", 5000), Location: strings.Repeat("я", 5000), Start: now.Add(30 * time.Minute)})
	a.eventReminders(ctx, now)
	if len(send.sent) != 5 {
		t.Fatalf("long imported event did not produce a reminder: %d sends", len(send.sent))
	}
	assertMessageSize(t, send.sent[4])
}
