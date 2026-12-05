package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"go-organizer/internal/config"
	"go-organizer/internal/tg"
)

func TestInboxScenario(t *testing.T) {
	ctx := context.Background()
	a, send, _ := newTestApp(t, nil, nil)
	now := at(t, "2026-09-29 10:00")

	for _, text := range []string{
		"buy a bulb", "call about the meter", "idea: CSV export", "return the book",
		"book the dentist", "renew the passport", "fix the bike",
	} {
		a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/note " + text})
	}
	if len(send.sent) != 7 || send.sent[6] != "📥 Записал в ящик" {
		t.Fatalf("sent %q, want a confirmation for every note", send.sent)
	}

	// Page 1 of 2: five notes, Done and Open for each, arrows forward only.
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/inbox"})
	if send.sent[7] != "📥 Ящик: 7 · стр. 1/2\n1. ☐ buy a bulb\n2. ☐ call about the meter\n"+
		"3. ☐ idea: CSV export\n4. ☐ return the book\n5. ☐ book the dentist" {
		t.Fatalf("inbox = %q", send.sent[7])
	}
	if !sameRows(dataOf(send.keyboards[7]), [][]string{
		{"1 ✓=inb:1:done", "1 Открыть=inb:1:open"},
		{"2 ✓=inb:2:done", "2 Открыть=inb:2:open"},
		{"3 ✓=inb:3:done", "3 Открыть=inb:3:open"},
		{"4 ✓=inb:4:done", "4 Открыть=inb:4:open"},
		{"5 ✓=inb:5:done", "5 Открыть=inb:5:open"},
		{"›=inb:5:next", "»=inb:0:last"},
	}) {
		t.Fatalf("inbox buttons = %v", dataOf(send.keyboards[7]))
	}

	// A closed note stays on the page with ☑ until the page changes.
	press(a, send, now, 8, "inb:2:done")
	e := lastEdit(t, send)
	if e.text != "📥 Ящик: 6 · стр. 1/2\n1. ☐ buy a bulb\n2. ☑ call about the meter\n"+
		"3. ☐ idea: CSV export\n4. ☐ return the book\n5. ☐ book the dentist" {
		t.Fatalf("after closing = %q", e.text)
	}
	if got := dataOf(e.keyboard)[1][0]; got != "2 ☑=inb:2:undo" {
		t.Fatalf("closed note button = %s", got)
	}

	// Page 2 continues right after the last note of page 1, arrows back only.
	press(a, send, now, 8, "inb:5:next")
	e = lastEdit(t, send)
	if e.text != "📥 Ящик: 6 · стр. 2/2\n1. ☐ renew the passport\n2. ☐ fix the bike" ||
		!sameRows(dataOf(e.keyboard), [][]string{
			{"1 ✓=inb:6:done", "1 Открыть=inb:6:open"},
			{"2 ✓=inb:7:done", "2 Открыть=inb:7:open"},
			{"«=inb:0:first", "‹=inb:6:prev"},
		}) {
		t.Fatalf("page 2 = %q %v", e.text, dataOf(e.keyboard))
	}

	// Back to the start: the closed note is gone, the next one moves up.
	press(a, send, now, 8, "inb:0:first")
	if e := lastEdit(t, send); e.text != "📥 Ящик: 6 · стр. 1/2\n1. ☐ buy a bulb\n2. ☐ idea: CSV export\n"+
		"3. ☐ return the book\n4. ☐ book the dentist\n5. ☐ renew the passport" {
		t.Fatalf("page 1 again = %q", e.text)
	}
}

func TestInboxUndoAndEmpty(t *testing.T) {
	ctx := context.Background()
	a, send, _ := newTestApp(t, nil, nil)
	now := at(t, "2026-09-29 10:00")

	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/inbox"})
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/note buy a bulb"})
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/inbox"})
	if send.sent[0] != "📥 Ящик пуст" || send.keyboards[0] != nil {
		t.Fatalf("empty inbox = %q %v", send.sent[0], send.keyboards[0])
	}
	if send.sent[2] != "📥 Ящик: 1\n1. ☐ buy a bulb" {
		t.Fatalf("one page = %q, want no page number", send.sent[2])
	}

	press(a, send, now, 3, "inb:1:done")
	if e := lastEdit(t, send); e.text != "📥 Ящик: 0\n1. ☑ buy a bulb" {
		t.Fatalf("after closing = %q", e.text)
	}
	// Pressed by mistake: the note comes back.
	press(a, send, now, 3, "inb:1:undo")
	e := lastEdit(t, send)
	if e.text != "📥 Ящик: 1\n1. ☐ buy a bulb" || !sameRows(dataOf(e.keyboard), [][]string{{"1 ✓=inb:1:done", "1 Открыть=inb:1:open"}}) {
		t.Fatalf("after undo = %q %v", e.text, dataOf(e.keyboard))
	}
}

func TestOpenNoteFromInbox(t *testing.T) {
	for _, tc := range []struct{ lang, label string }{
		{"en", "2 Open"}, {"ru", "2 Открыть"}, {"fr", "2 Ouvrir"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			ctx := context.Background()
			a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Lang = tc.lang })
			now := at(t, "2026-12-05 10:00")
			for range 6 {
				if _, err := st.CreateNote(ctx, "Another note", now); err != nil {
					t.Fatal(err)
				}
			}
			text := "Recipe 🥖\n\n" + strings.Repeat("  Keep this line and its indentation.\n", 10) + "https://example.com/recipe?a=1&b=2"
			id, err := st.CreateNote(ctx, text, now)
			if err != nil {
				t.Fatal(err)
			}
			a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/inbox"})
			press(a, send, now, 1, "inb:5:next")
			page := lastEdit(t, send)
			button := page.keyboard[1][1] // Second note on this page, stored ID 7.
			if button.Text != tc.label || button.Data != buttonData("inb", id, "open") || strings.Contains(page.text, text) {
				t.Fatalf("note preview or Open button = %+v", page)
			}
			cb := tg.Callback{ChatID: 42, MessageID: 1, Data: button.Data, Keyboard: page.keyboard}
			if notice := a.HandleCallback(ctx, now, cb); notice != "" || !sameStrings(send.sent[1:], []string{text}) || len(send.edits) != 1 {
				t.Fatalf("open note: notice %q, messages %q, edits %v", notice, send.sent, send.edits)
			}
			note, err := st.Note(ctx, id)
			if err != nil || note.Text != text || note.Done {
				t.Fatalf("opening changed the note: %+v, %v", note, err)
			}
			// A note marked Done on this page can still be opened without undoing it.
			press(a, send, now, 1, buttonData("inb", id, "done"))
			if notice := a.HandleCallback(ctx, now, cb); notice != "" || send.sent[2] != text || len(send.edits) != 2 {
				t.Fatalf("open handled note: notice %q, messages %q", notice, send.sent)
			}
			note, err = st.Note(ctx, id)
			if err != nil || !note.Done || note.Text != text {
				t.Fatalf("opening restored or changed the note: %+v, %v", note, err)
			}
		})
	}
}

func TestOpenLongNote(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, nil)
	now := at(t, "2026-12-05 10:00")
	text := strings.Repeat("é😀", 3000) + "\n\n" + strings.Repeat("  Keep this indentation.\n\n", 300) + "Fin.\nhttps://example.com/notes"
	id, err := st.CreateNote(ctx, text, now)
	if err != nil {
		t.Fatal(err)
	}
	cb := tg.Callback{ChatID: 42, MessageID: 1, Data: buttonData("inb", id, "open")}
	if notice := a.HandleCallback(ctx, now, cb); notice != "" || len(send.sent) < 2 || strings.Join(send.sent, "") != text {
		t.Fatalf("long note lost content: notice %q, %d messages", notice, len(send.sent))
	}
	for _, message := range send.sent {
		assertMessageSize(t, message)
	}
}

type failingNoteSender struct {
	Sender
	calls int
}

func (s *failingNoteSender) Send(ctx context.Context, chatID int64, text string) (int64, error) {
	s.calls++
	if s.calls == 2 {
		return 0, errors.New("telegram is down")
	}
	return s.Sender.Send(ctx, chatID, text)
}

func TestOpenNoteFailureAndRetry(t *testing.T) {
	ctx := context.Background()
	a, send, st := newTestApp(t, nil, func(c *config.Config) { c.Lang = "en" })
	now := at(t, "2026-12-05 10:00")
	text := strings.Repeat("x", 4097)
	id, err := st.CreateNote(ctx, text, now)
	if err != nil {
		t.Fatal(err)
	}
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/inbox"})
	a.send = &failingNoteSender{Sender: send}
	cb := tg.Callback{ChatID: 42, MessageID: 1, Data: buttonData("inb", id, "open")}
	if notice := a.HandleCallback(ctx, now, cb); notice != "Something went wrong, try again" || !slices.Equal(send.deleted, []int64{2}) {
		t.Fatalf("partial send: notice %q, deleted %v", notice, send.deleted)
	}
	if notice := a.HandleCallback(ctx, now, cb); notice != "" || strings.Join(send.sent[2:], "") != text {
		t.Fatalf("retry: notice %q, messages %q", notice, send.sent)
	}
	note, err := st.Note(ctx, id)
	if err != nil || note.Done || note.Text != text || len(send.edits) != 0 {
		t.Fatalf("opening changed the note or inbox: %+v, %v", note, err)
	}
	cb.Data = "inb:99:open"
	if notice := a.HandleCallback(ctx, now, cb); notice != "No longer relevant" {
		t.Fatalf("missing note: %q", notice)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	cb.Data = buttonData("inb", id, "open")
	if notice := a.HandleCallback(ctx, now, cb); notice != "Something went wrong, try again" {
		t.Fatalf("store failure: %q", notice)
	}
}

func TestPickPage(t *testing.T) {
	// Twelve open notes; the gaps are notes closed earlier.
	open := []int64{1, 2, 3, 5, 8, 9, 10, 11, 12, 14, 15, 16}
	cases := []struct {
		action string
		anchor int64
		want   []int64
	}{
		{"first", 0, []int64{1, 2, 3, 5, 8}},
		{"next", 8, []int64{9, 10, 11, 12, 14}},
		{"next", 14, []int64{15, 16}},
		{"next", 6, []int64{8, 9, 10, 11, 12}}, // the anchor itself was closed meanwhile
		{"next", 16, []int64{1, 2, 3, 5, 8}},   // nothing after: the first page
		{"prev", 15, []int64{9, 10, 11, 12, 14}},
		{"prev", 9, []int64{1, 2, 3, 5, 8}},
		{"prev", 4, []int64{1, 2, 3}},
		{"prev", 1, []int64{1, 2, 3, 5, 8}}, // nothing before: the first page
		{"last", 0, []int64{15, 16}},
	}
	for _, c := range cases {
		if got := pickPage(open, c.action, c.anchor); !slices.Equal(got, c.want) {
			t.Errorf("%s from %d = %v, want %v", c.action, c.anchor, got, c.want)
		}
	}
	if got := pickPage(nil, "last", 0); len(got) != 0 {
		t.Errorf("empty inbox gave %v", got)
	}
}

func TestShorten(t *testing.T) {
	cases := map[string]string{
		"short":                   "short",
		" two\nlines  and\ttabs ": "two lines and tabs",
		strings.Repeat("я", 200):  strings.Repeat("я", 200),
		strings.Repeat("я", 201):  strings.Repeat("я", 199) + "…",
	}
	for in, want := range cases {
		if got := shorten(in, 200); got != want {
			t.Errorf("shorten(%q) = %q, want %q", in, got, want)
		}
	}
}
