package app

import (
	"context"
	"fmt"
	"testing"

	"go-organizer/internal/store"
	"go-organizer/internal/tg"
)

func TestFailedPressGetsNotice(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, nil)
	now := at(t, "2026-09-29 10:00")
	answer := func() string {
		return a.HandleCallback(ctx, now, tg.Callback{ChatID: 42, MessageID: 1, Data: "ask:10:note", ReplyText: "размер шин"})
	}

	a.HandleText(ctx, now, tg.Message{ChatID: 42, ID: 10, Text: "размер шин"})
	send.failEdits = 1
	if got := answer(); got != "Не получилось, попробуй ещё раз" {
		t.Fatalf("notice = %q", got)
	}
	// The note was saved before the edit failed: pressing again does not save it twice.
	if got := answer(); got != "Уже неактуально" {
		t.Fatalf("second press: notice = %q", got)
	}
	if ids, _ := st.OpenNoteIDs(ctx); len(ids) != 1 {
		t.Fatalf("open notes = %v, want one", ids)
	}
}

func TestStaleButtonGetsNotice(t *testing.T) {
	ctx := context.Background()
	a, send, _ := newTestApp(t, withCalendar(), nil)
	now := at(t, "2026-09-29 10:00")
	notice := func(messageID int64, data string) string {
		return a.HandleCallback(ctx, now, tg.Callback{ChatID: 42, MessageID: messageID, Data: data})
	}

	// The second /add replaces the first draft: the first card's buttons refer to nothing.
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/add 30.09 9:00-10:00 first"})
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/add 30.09 11:00-12:00 second"})

	for _, data := range []string{"evt:1:create", "evt:1:cancel", "card:99:ok", "rem:99:done", "chk:99:done"} {
		if got := notice(1, data); got != "Уже неактуально" {
			t.Errorf("%s: notice = %q", data, got)
		}
	}
	if len(send.edits) != 0 {
		t.Fatalf("a stale button edited a message: %+v", send.edits)
	}

	// A button that works and a press the bot cannot read have nothing to say.
	if got := notice(2, "evt:2:cancel"); got != "" {
		t.Errorf("working button: notice = %q", got)
	}
	if got := notice(2, "zzz:1:ok"); got != "" {
		t.Errorf("unreadable press: notice = %q", got)
	}

	if err := a.SetLang(ctx, "en"); err != nil {
		t.Fatal(err)
	}
	if got := notice(1, "evt:1:create"); got != "No longer relevant" {
		t.Errorf("in English: notice = %q", got)
	}
}

func TestClosedTaskButtonsAreStale(t *testing.T) {
	for _, status := range []string{store.TaskDone, store.TaskCancelled} {
		t.Run(status, func(t *testing.T) {
			ctx := context.Background()
			a, send, st := newTestApp(t, nil, nil)
			now := at(t, "2026-09-29 21:00")
			id, err := st.CreateTask(ctx, "Call mom", now, now)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.MarkTaskReminded(ctx, id, now); err != nil {
				t.Fatal(err)
			}
			if err := st.SetTaskStatus(ctx, id, status); err != nil {
				t.Fatal(err)
			}
			before, err := st.Task(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			for _, action := range []string{
				"card:%d:ok", "card:%d:time", "card:%d:cancel", "card:%d:tomorrow",
				"card:%d:at-morning", "card:%d:at-afternoon", "card:%d:at-evening", "card:%d:at-eod",
				"rem:%d:done", "rem:%d:hour", "rem:%d:eod", "rem:%d:tomorrow",
				"chk:%d:done", "chk:%d:tomorrow", "chk:%d:delete",
			} {
				cb := tg.Callback{ChatID: 42, MessageID: 1, Data: fmt.Sprintf(action, id)}
				if notice := a.HandleCallback(ctx, now, cb); notice != "Уже неактуально" {
					t.Errorf("%s: notice = %q", cb.Data, notice)
				}
				after, err := st.Task(ctx, id)
				if err != nil || after != before {
					t.Fatalf("%s changed the closed task: %+v, %v", cb.Data, after, err)
				}
			}
			// The review's state label is still a harmless no-op.
			cb := tg.Callback{ChatID: 42, MessageID: 1, Data: buttonData("chk", id, "noop")}
			if notice := a.HandleCallback(ctx, now, cb); notice != "" || len(send.edits) != 0 || len(send.sent) != 0 {
				t.Fatalf("closed task feedback: notice %q, edits %+v, sends %q", notice, send.edits, send.sent)
			}
		})
	}
}
