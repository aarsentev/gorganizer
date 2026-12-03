package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go-organizer/internal/config"
	"go-organizer/internal/store"
	"go-organizer/internal/tg"
)

func TestTasksUsesLocalTimeAndLanguage(t *testing.T) {
	for _, tc := range []struct{ lang, text string }{
		{"en", "☐ Open tasks: 1\nReminders · Europe/Paris\n\n1. Call mum\n⏰ Fri, Jan 1 2027, 01:30"},
		{"ru", "☐ Открытые задачи: 1\nНапоминания · Europe/Paris\n\n1. Call mum\n⏰ пт, 1 янв 2027, 01:30"},
		{"fr", "☐ Tâches en cours : 1\nRappels · Europe/Paris\n\n1. Call mum\n⏰ ven. 1 janv. 2027, 01:30"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			ctx := context.Background()
			a, send, st := newTestApp(t, nil, func(c *config.Config) { c.TZ, c.Lang = "Europe/Paris", tc.lang })
			now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
			if _, err := st.CreateTask(ctx, "Call mum", now.Add(12*time.Hour+30*time.Minute), now); err != nil {
				t.Fatal(err)
			}
			a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/tasks@organizer"})
			if !sameStrings(send.sent, []string{tc.text}) || len(send.keyboards[0]) != 1 || len(send.keyboards[0][0]) != 3 {
				t.Fatalf("list = %q, keyboards = %v", send.sent, send.keyboards)
			}
			wantTomorrow := map[string]string{"en": "1 → tomorrow", "ru": "1 → завтра", "fr": "1 → demain"}
			row := send.keyboards[0][0]
			if row[0].Text != "1 ✓" || row[1].Text != wantTomorrow[tc.lang] || row[2].Text != "1 ✕" {
				t.Fatalf("action labels = %v", row)
			}
		})
	}
}

func TestTasksPagination(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Lang = "en" })
	now := at(t, "2026-12-03 10:00")
	ids := make(map[int]int64)
	// Create out of reminder order, with long Unicode titles to exercise page size.
	for i := 11; i >= 1; i-- {
		id, err := st.CreateTask(ctx, fmt.Sprintf("Task-%02d ", i)+strings.Repeat("😀", 250), now.AddDate(0, 0, i), now)
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
	}
	before, err := st.OpenTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/tasks"})
	if len(send.sent) != 1 || !strings.Contains(send.sent[0], "page 1/3") ||
		!strings.Contains(send.sent[0], "1. Task-01") || strings.Contains(send.sent[0], "Task-06") ||
		len(send.keyboards[0]) != 6 || !sameRows(dataOf(send.keyboards[0][5:]), [][]string{{"›=tasks:2:page", "»=tasks:3:page"}}) {
		t.Fatalf("first page = %q, buttons = %v", send.sent, send.keyboards)
	}
	assertMessageSize(t, send.sent[0])
	for _, page := range []int{2, 3, 2, 1} {
		press(a, send, now, 1, buttonData("tasks", int64(page), "page"))
		e := lastEdit(t, send)
		if e.messageID != 1 || !strings.Contains(e.text, fmt.Sprintf("page %d/3", page)) ||
			!strings.Contains(e.text, fmt.Sprintf("%d. Task-%02d", (page-1)*5+1, (page-1)*5+1)) {
			t.Fatalf("page %d = %+v", page, e)
		}
		assertMessageSize(t, e.text)
		for _, row := range e.keyboard {
			for _, button := range row {
				if len(button.Data) > 64 {
					t.Fatalf("callback exceeds Telegram limit: %q", button.Data)
				}
			}
		}
	}
	after, err := st.OpenTasks(ctx)
	if err != nil || !slices.Equal(before, after) {
		t.Fatalf("browsing modified tasks: %v, %v", after, err)
	}
	// A stale last-page button reloads current data and clamps to the new last page.
	if err := st.SetTaskStatus(ctx, ids[11], store.TaskDone); err != nil {
		t.Fatal(err)
	}
	press(a, send, now, 1, "tasks:3:page")
	if e := lastEdit(t, send); !strings.Contains(e.text, "page 2/2") || strings.Contains(e.text, "Task-11") ||
		len(e.keyboard) != 6 || !sameRows(dataOf(e.keyboard[5:]), [][]string{{"«=tasks:1:page", "‹=tasks:1:page"}}) {
		t.Fatalf("after closing a task = %+v", e)
	}
	for _, id := range ids {
		if err := st.SetTaskStatus(ctx, id, store.TaskDone); err != nil {
			t.Fatal(err)
		}
	}
	press(a, send, now, 1, "tasks:2:page")
	if e := lastEdit(t, send); e.text != "☐ No open tasks" || len(e.keyboard) != 0 {
		t.Fatalf("empty list = %+v", e)
	}
}

func TestTasksErrors(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Lang = "en" })
	now := at(t, "2026-12-03 10:00")
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/tasks"})
	if !sameStrings(send.sent, []string{"☐ No open tasks"}) || len(send.keyboards[0]) != 0 {
		t.Fatalf("empty list = %q", send.sent)
	}
	cb := tg.Callback{ChatID: 42, MessageID: 1, Data: "tasks:1:page"}
	send.failEdits = 1
	if notice := a.HandleCallback(ctx, now, cb); notice != "Something went wrong, try again" {
		t.Fatalf("failed navigation = %q", notice)
	}
	if notice := a.HandleCallback(ctx, now, cb); notice != "" {
		t.Fatalf("retry = %q", notice)
	}
	for _, data := range []string{"tasks:0:page", "tasks:-1:page", "tasks:1:unknown", "tasks:1:done:0", "tasks:1:cancel:x", "tasks:1:done:1:extra", "tasks:99:done:1"} {
		cb.Data = data
		if notice := a.HandleCallback(ctx, now, cb); notice != "No longer relevant" {
			t.Errorf("%s: notice = %q", data, notice)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/tasks"})
	if got := send.sent[len(send.sent)-1]; got != "Could not load your tasks. Try /tasks again." {
		t.Fatalf("store failure = %q", got)
	}
}

func TestTaskListActions(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		button       int
	}{
		{"done", store.TaskDone, 0},
		{"tomorrow", store.TaskOpen, 1},
		{"cancel", store.TaskCancelled, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Lang = "en" })
			now := at(t, "2026-10-24 18:30") // Tomorrow crosses the end of daylight saving time.
			for i := 6; i >= 1; i-- {
				if _, err := st.CreateTask(ctx, fmt.Sprintf("Task-%d", i), now.AddDate(0, 0, i), now); err != nil {
					t.Fatal(err)
				}
			}
			before, err := st.OpenTasks(ctx)
			if err != nil {
				t.Fatal(err)
			}
			a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/tasks"})
			press(a, send, now, 1, "tasks:2:page")
			row := lastEdit(t, send).keyboard[0]
			// Last row is task ID 1, not its visible number 6 or page number 2.
			cb := tg.Callback{ChatID: 42, MessageID: 1, Data: row[tc.button].Data}
			send.failEdits = 1
			if notice := a.HandleCallback(ctx, now, cb); notice != "Something went wrong, try again" {
				t.Fatalf("failed edit = %q", notice)
			}
			wantTime := before[5].Remind
			if tc.name == "tomorrow" {
				wantTime = at(t, "2026-10-25 18:30")
				// A reminder tick between retries must not be undone by the retry.
				if err := st.MarkTaskReminded(ctx, 1, wantTime); err != nil {
					t.Fatal(err)
				}
			}
			// The exact same callback after midnight redraws without repeating the mutation.
			if notice := a.HandleCallback(ctx, at(t, "2026-10-25 19:00"), cb); notice != "" {
				t.Fatalf("retry = %q", notice)
			}
			for _, original := range before {
				got, err := st.Task(ctx, original.ID)
				if err != nil {
					t.Fatal(err)
				}
				if original.ID != 1 {
					if got != original {
						t.Fatalf("action changed another task: %+v", got)
					}
					continue
				}
				if got.Status != tc.status || !got.Remind.Equal(wantTime) || (tc.name == "tomorrow" && !got.Reminded) {
					t.Fatalf("target task = %+v, want %s at %s", got, tc.status, wantTime)
				}
			}
			e := lastEdit(t, send)
			if e.messageID != 1 || strings.Contains(e.text, "Task-6") ||
				(tc.name != "tomorrow" && (strings.Contains(e.text, "page") || len(e.keyboard) != 5)) {
				t.Fatalf("list was not refreshed after action: %+v", e)
			}
			if tc.name != "tomorrow" {
				// Old buttons cannot reschedule a closed task or change its final status.
				for _, index := range []int{1, 2 - tc.button} {
					cb.Data = row[index].Data
					if notice := a.HandleCallback(ctx, now, cb); notice != "No longer relevant" {
						t.Fatalf("closed-task action = %q", notice)
					}
				}
			}
		})
	}
}

func TestTaskListExpiredTomorrow(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Lang = "en" })
	now := at(t, "2026-12-03 10:00")
	id, err := st.CreateTask(ctx, "Later", now.AddDate(0, 0, 7), now)
	if err != nil {
		t.Fatal(err)
	}
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/tasks"})
	cb := tg.Callback{ChatID: 42, MessageID: 1, Data: send.keyboards[0][0][1].Data}
	if notice := a.HandleCallback(ctx, now.AddDate(0, 0, 2), cb); notice != "No longer relevant" {
		t.Fatalf("expired tomorrow = %q", notice)
	}
	task, err := st.Task(ctx, id)
	if err != nil || !task.Remind.Equal(now.AddDate(0, 0, 7)) || len(send.edits) != 0 {
		t.Fatalf("expired button changed task or message: %+v, %v", task, err)
	}
}
