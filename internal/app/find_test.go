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
		lang, query, word, header, more, open string
	}{
		{"en", "passport", "PASSPORT", "🔎 Notes matching “passport”: 7", "Showing the 5 newest matches.", "Open"},
		{"fr", "école", "ÉCOLE", "🔎 Notes correspondant à « école » : 7", "Les 5 résultats les plus récents sont affichés.", "Ouvrir"},
		{"ru", "ёжик", "ЁЖИК", "🔎 Заметки по запросу «ёжик»: 7", "Показаны 5 самых новых.", "Открыть"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			ctx := context.Background()
			a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Lang = tc.lang })
			now := at(t, "2026-12-08 10:00")
			// The match is beyond the preview; emoji also exercise Telegram's size limit.
			body := strings.Repeat("😀", 250) + "\n\n  " + tc.word + " 42\nhttps://example.com/note"
			for range 7 {
				if _, err := st.CreateNote(ctx, body, now); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := st.CreateNote(ctx, "Unrelated note", now); err != nil {
				t.Fatal(err)
			}
			if err := st.SetNoteDone(ctx, 7, true); err != nil {
				t.Fatal(err)
			}
			a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/FiNd@my_bot  " + tc.query + "  "})
			if len(send.sent) != 1 || !strings.HasPrefix(send.sent[0], tc.header) ||
				!strings.Contains(send.sent[0], tc.more) || !strings.Contains(send.sent[0], "1. ☑") ||
				!strings.Contains(send.sent[0], "2. ☐") || strings.Contains(send.sent[0], tc.word) {
				t.Fatalf("search result = %q", send.sent)
			}
			assertMessageSize(t, send.sent[0])
			keyboard := send.keyboards[0]
			if len(keyboard) != 5 {
				t.Fatalf("result rows = %v, want 5", keyboard)
			}
			for i, row := range keyboard {
				if len(row) != 1 || row[0].Text != fmt.Sprintf("%d %s", i+1, tc.open) || row[0].Data != buttonData("inb", int64(7-i), "open") {
					t.Fatalf("row %d = %v", i+1, row)
				}
			}
			// A later capture must not change which note the search button opens.
			if _, err := st.CreateNote(ctx, tc.word+" new", now); err != nil {
				t.Fatal(err)
			}
			cb := tg.Callback{ChatID: 42, MessageID: 1, Data: keyboard[0][0].Data, Keyboard: keyboard}
			if notice := a.HandleCallback(ctx, now, cb); notice != "" || len(send.sent) != 2 || send.sent[1] != body || len(send.edits) != 0 {
				t.Fatalf("open search result: notice %q, messages %q, edits %v", notice, send.sent, send.edits)
			}
			note, err := st.Note(ctx, 7)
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
	for range 5 {
		if _, err := st.CreateNote(ctx, query, now); err != nil {
			t.Fatal(err)
		}
	}
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/find " + query})
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/find " + query + "x"})
	if len(send.sent) != 2 || len(send.keyboards[0]) != 5 || len(send.keyboards[1]) != 0 {
		t.Fatalf("messages = %d, keyboards = %v", len(send.sent), send.keyboards)
	}
	for _, text := range send.sent {
		assertMessageSize(t, text)
	}
}
