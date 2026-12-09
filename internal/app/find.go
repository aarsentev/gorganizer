package app

import (
	"context"
	"strconv"

	"go-organizer/internal/tg"
)

const findLimit = 5

type findView struct {
	Query              string
	Total, Page, Pages int
	Notes              []noteLine
}

func (a *App) handleFind(ctx context.Context, m tg.Message, query string) {
	if query == "" {
		a.replyBlock(ctx, m.ChatID, "find_usage", nil)
		return
	}
	text, keyboard, err := a.renderFind(ctx, query, 0, 1)
	if err != nil {
		a.log.Error("find notes", "err", err)
		a.replyBlock(ctx, m.ChatID, "find_failed", nil)
		return
	}
	// The reply carries the complete query back on every navigation press, even
	// after a restart. Button data stays short regardless of the query's length.
	if _, err := a.send.Reply(ctx, m.ChatID, m.ID, text, keyboard); err != nil {
		a.log.Error("send find", "err", err)
	}
}

func (a *App) onFind(ctx context.Context, cb tg.Callback, maxID int64, action string) error {
	page, err := strconv.ParseInt(action, 10, 64)
	if err != nil || page < 1 || maxID < 1 {
		return errStale
	}
	cmd, query := splitCommand(cb.ReplyText)
	if cmd != "/find" || query == "" {
		return errStale
	}
	text, keyboard, err := a.renderFind(ctx, query, maxID, page)
	if err != nil {
		return err
	}
	return a.send.Edit(ctx, cb.ChatID, cb.MessageID, text, keyboard)
}

func (a *App) renderFind(ctx context.Context, query string, maxID, page int64) (string, [][]tg.Button, error) {
	ids, err := a.store.SearchNoteIDs(ctx, query, maxID)
	if err != nil {
		return "", nil, err
	}
	if len(ids) == 0 {
		text, err := a.render("find_empty", query)
		return text, nil, err
	}
	if maxID == 0 {
		maxID = ids[0]
	}
	count := (len(ids) + findLimit - 1) / findLimit
	page = max(1, min(page, int64(count)))
	start := (int(page) - 1) * findLimit
	view := findView{Query: query, Total: len(ids), Page: int(page), Pages: count}
	var keyboard [][]tg.Button
	for i, id := range ids[start:min(start+findLimit, len(ids))] {
		note, err := a.store.Note(ctx, id)
		if err != nil {
			return "", nil, err
		}
		line := noteLine{N: start + i + 1, Text: shorten(note.Text, noteMaxRunes), Done: note.Done}
		view.Notes = append(view.Notes, line)
		keyboard = append(keyboard, []tg.Button{{
			Text: a.label("btn_note_open", line.N), Data: buttonData("inb", note.ID, "open"),
		}})
	}
	var nav []tg.Button
	button := func(label string, target int) tg.Button {
		return tg.Button{Text: a.label(label, nil), Data: buttonData("find", maxID, strconv.Itoa(target))}
	}
	if view.Page > 1 {
		nav = append(nav, button("btn_find_prev", view.Page-1))
	}
	if view.Page < count {
		nav = append(nav, button("btn_find_next", view.Page+1))
	}
	if len(nav) > 0 {
		keyboard = append(keyboard, nav)
	}
	text, err := a.render("find", view)
	return text, keyboard, err
}
