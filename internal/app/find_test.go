package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"go-organizer/internal/config"
	"go-organizer/internal/tg"
)

func TestFindAndOpenNotes(t *testing.T) {
	for _, tc := range []struct {
		lang, query, word, header, open, prev, next string
	}{
		{"en", "passport", "PASSPORT", "🔎 Notes matching “passport”: 12", "Open", "‹ Back", "Next ›"},
		{"fr", "école", "ÉCOLE", "🔎 Notes correspondant à « école » : 12", "Ouvrir", "‹ Précédent", "Suivant ›"},
		{"ru", "ёжик", "ЁЖИК", "🔎 Заметки по запросу «ёжик»: 12", "Открыть", "‹ Назад", "Далее ›"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			ctx := context.Background()
			a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Lang = tc.lang })
			now := at(t, "2026-12-08 10:00")
			// The match is beyond the preview; emoji also exercise Telegram's size limit.
			body := strings.Repeat("😀", 250) + "\n\n  " + tc.word + " 42\nhttps://example.com/note"
			for range 12 {
				if _, err := st.CreateNote(ctx, body, now); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := st.CreateNote(ctx, "Unrelated note", now); err != nil {
				t.Fatal(err)
			}
			if err := st.SetNoteDone(ctx, 12, true); err != nil {
				t.Fatal(err)
			}
			command := "/FiNd@my_bot  " + tc.query + "  "
			a.HandleText(ctx, now, tg.Message{ChatID: 42, ID: 100, Text: command})
			if len(send.sent) != 1 || !strings.HasPrefix(send.sent[0], tc.header) ||
				!strings.Contains(send.sent[0], "1/3") || !strings.Contains(send.sent[0], "1. ☑") ||
				!strings.Contains(send.sent[0], "2. ☐") || strings.Contains(send.sent[0], tc.word) {
				t.Fatalf("search result = %q", send.sent)
			}
			assertMessageSize(t, send.sent[0])
			keyboard := send.keyboards[0]
			if len(keyboard) != 6 || send.replyTo[0] != 100 {
				t.Fatalf("result rows = %v, reply to = %d", keyboard, send.replyTo[0])
			}
			for i, row := range keyboard[:5] {
				if len(row) != 1 || row[0].Text != fmt.Sprintf("%d %s", i+1, tc.open) || row[0].Data != buttonData("inb", int64(12-i), "open") {
					t.Fatalf("row %d = %v", i+1, row)
				}
			}
			if len(keyboard[5]) != 1 || keyboard[5][0] != (tg.Button{Text: tc.next, Data: "find:12:2"}) {
				t.Fatalf("first-page navigation = %v", keyboard[5])
			}
			// A later capture and another search must not shift this result list.
			if _, err := st.CreateNote(ctx, tc.word+" new", now); err != nil {
				t.Fatal(err)
			}
			a.HandleText(ctx, now, tg.Message{ChatID: 42, ID: 101, Text: "/find Unrelated"})
			if len(send.keyboards[1]) != 1 || !strings.Contains(send.sent[1], "1/1") || send.replyTo[1] != 101 {
				t.Fatalf("single-page search = %q, buttons = %v", send.sent[1], send.keyboards[1])
			}
			// Navigation keeps working after the app is recreated on the same store.
			var err error
			a, err = New(ctx, st, send, nil, a.cfg, discard)
			if err != nil {
				t.Fatal(err)
			}
			for _, page := range []int{2, 3, 2, 1} {
				cb := tg.Callback{ChatID: 42, MessageID: 1, Data: fmt.Sprintf("find:12:%d", page), ReplyText: command}
				if notice := a.HandleCallback(ctx, now, cb); notice != "" {
					t.Fatalf("page %d: %s", page, notice)
				}
				got := lastEdit(t, send)
				if got.messageID != 1 || !strings.HasPrefix(got.text, tc.header) || !strings.Contains(got.text, fmt.Sprintf("%d/3", page)) {
					t.Fatalf("page %d = %+v", page, got)
				}
				assertMessageSize(t, got.text)
				start := (page - 1) * 5
				n := min(5, 12-start)
				if len(got.keyboard) != n+1 {
					t.Fatalf("page %d rows = %v", page, got.keyboard)
				}
				for i, row := range got.keyboard[:n] {
					want := tg.Button{Text: fmt.Sprintf("%d %s", start+i+1, tc.open), Data: buttonData("inb", int64(12-start-i), "open")}
					if len(row) != 1 || row[0] != want {
						t.Fatalf("page %d row %d = %v, want %v", page, i, row, want)
					}
				}
				var nav []tg.Button
				if page > 1 {
					nav = append(nav, tg.Button{Text: tc.prev, Data: fmt.Sprintf("find:12:%d", page-1)})
				}
				if page < 3 {
					nav = append(nav, tg.Button{Text: tc.next, Data: fmt.Sprintf("find:12:%d", page+1)})
				}
				if !sameRows(dataOf(got.keyboard[n:]), dataOf([][]tg.Button{nav})) {
					t.Fatalf("page %d navigation = %v, want %v", page, got.keyboard[n], nav)
				}
			}
			cb := tg.Callback{ChatID: 42, MessageID: 1, Data: keyboard[0][0].Data, Keyboard: keyboard}
			if notice := a.HandleCallback(ctx, now, cb); notice != "" || len(send.sent) != 3 || send.sent[2] != body || len(send.edits) != 4 {
				t.Fatalf("open search result: notice %q, messages %q, edits %v", notice, send.sent, send.edits)
			}
			note, err := st.Note(ctx, 12)
			if err != nil || !note.Done || note.Text != body {
				t.Fatalf("search or Open changed the handled note: %+v, %v", note, err)
			}
		})
	}
}

func TestFindUsageEmptyAndFailure(t *testing.T) {
	for _, tc := range []struct {
		lang, usage, empty, failure string
	}{
		{"en", "Search all notes, including handled ones: /find passport", "🔎 No notes match “passport”", "Couldn't search notes, try again"},
		{"fr", "Recherchez dans toutes les notes, y compris celles déjà traitées : /find passeport", "🔎 Aucune note ne correspond à « passport »", "Impossible de rechercher les notes, réessayez"},
		{"ru", "Поиск по всем заметкам, включая разобранные: /find паспорт", "🔎 Нет заметок по запросу «passport»", "Не получилось найти заметки, попробуй ещё раз"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			ctx := context.Background()
			a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Lang = tc.lang })
			now := at(t, "2026-12-08 10:00")
			a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/find  \t\n"})
			a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/find passport"})
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/find passport"})
			if !sameStrings(send.sent, []string{tc.usage, tc.empty, tc.failure}) {
				t.Fatalf("find replies = %q", send.sent)
			}
			for _, keyboard := range send.keyboards {
				if len(keyboard) != 0 {
					t.Fatalf("unexpected buttons: %v", keyboard)
				}
			}
		})
	}
}

func TestFindLongQuery(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, nil)
	now := at(t, "2026-12-08 10:00")
	query := strings.Repeat("😀", 1500)
	for range 6 {
		if _, err := st.CreateNote(ctx, query, now); err != nil {
			t.Fatal(err)
		}
	}
	command := "/find " + query
	a.HandleText(ctx, now, tg.Message{ChatID: 42, ID: 100, Text: command})
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/find " + query + "x"})
	if len(send.sent) != 2 || len(send.keyboards[0]) != 6 || len(send.keyboards[1]) != 0 {
		t.Fatalf("messages = %d, keyboards = %v", len(send.sent), send.keyboards)
	}
	cb := tg.Callback{ChatID: 42, MessageID: 1, Data: send.keyboards[0][5][0].Data, ReplyText: command}
	if notice := a.HandleCallback(ctx, now, cb); notice != "" {
		t.Fatal(notice)
	}
	got := lastEdit(t, send)
	if !strings.Contains(got.text, "2/2") || got.keyboard[0][0].Data != "inb:1:open" {
		t.Fatalf("long-query page = %+v", got)
	}
	for _, keyboard := range [][][]tg.Button{send.keyboards[0], got.keyboard} {
		for _, row := range keyboard {
			for _, b := range row {
				if len(b.Data) > 64 {
					t.Fatalf("callback data exceeds Telegram limit: %d bytes", len(b.Data))
				}
			}
		}
	}
	assertMessageSize(t, got.text)
	for _, text := range send.sent {
		assertMessageSize(t, text)
	}
}

func TestFindNavigationFailureAndRetry(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Lang = "en" })
	now := at(t, "2026-12-09 10:00")
	for i := range 7 {
		if _, err := st.CreateNote(ctx, fmt.Sprintf("passport %d", i+1), now); err != nil {
			t.Fatal(err)
		}
	}
	a.HandleText(ctx, now, tg.Message{ChatID: 42, ID: 100, Text: "/find passport"})
	cb := tg.Callback{ChatID: 42, MessageID: 1, Data: "find:7:2", ReplyText: "/find passport"}
	send.failEdits = 1
	if notice := a.HandleCallback(ctx, now, cb); notice != "Something went wrong, try again" || len(send.edits) != 0 {
		t.Fatalf("failed edit: %q, edits = %v", notice, send.edits)
	}
	if notice := a.HandleCallback(ctx, now, cb); notice != "" {
		t.Fatalf("retry: %s", notice)
	}
	page := lastEdit(t, send)
	if !strings.Contains(page.text, "page 2/2") || !strings.Contains(page.text, "6. ☐ passport 2") {
		t.Fatalf("retried page = %+v", page)
	}
	cb.Data = page.keyboard[0][0].Data
	if notice := a.HandleCallback(ctx, now, cb); notice != "" || len(send.sent) != 2 || send.sent[1] != "passport 2" {
		t.Fatalf("open second-page note: %q, messages = %q", notice, send.sent)
	}
	// An out-of-range page clamps before arithmetic or slicing.
	cb.Data = "find:7:9223372036854775807"
	if notice := a.HandleCallback(ctx, now, cb); notice != "" || lastEdit(t, send).text != page.text {
		t.Fatalf("out-of-range page: %q, edits = %v", notice, send.edits)
	}
	edits := len(send.edits)
	for _, tc := range []struct{ data, reply string }{
		{"find:7:2", ""}, // Deleted original command.
		{"find:7:2", "/note passport"},
		{"find:7:2", "/find"},
		{"find:7:0", "/find passport"},
		{"find:7:-1", "/find passport"},
		{"find:0:2", "/find passport"},
		{"find:7:next", "/find passport"},
		{"find:7:9223372036854775808", "/find passport"},
	} {
		cb.Data, cb.ReplyText = tc.data, tc.reply
		if notice := a.HandleCallback(ctx, now, cb); notice != "No longer relevant" || len(send.edits) != edits {
			t.Fatalf("invalid navigation %+v: %q, edits = %v", tc, notice, send.edits)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	cb.Data, cb.ReplyText = "find:7:2", "/find passport"
	if notice := a.HandleCallback(ctx, now, cb); notice != "Something went wrong, try again" || len(send.edits) != edits {
		t.Fatalf("store failure: %q, edits = %v", notice, send.edits)
	}
}
