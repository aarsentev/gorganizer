package app

import (
	"context"

	"go-organizer/internal/tg"
)

const findLimit = 5

type findView struct {
	Query string
	Total int
	Notes []noteLine
}

func (a *App) handleFind(ctx context.Context, chatID int64, query string) {
	if query == "" {
		a.replyBlock(ctx, chatID, "find_usage", nil)
		return
	}
	notes, total, err := a.store.SearchNotes(ctx, query, findLimit)
	if err != nil {
		a.log.Error("find notes", "err", err)
		a.replyBlock(ctx, chatID, "find_failed", nil)
		return
	}
	if total == 0 {
		a.replyBlock(ctx, chatID, "find_empty", query)
		return
	}
	view := findView{Query: query, Total: total}
	var keyboard [][]tg.Button
	for i, note := range notes {
		line := noteLine{N: i + 1, Text: shorten(note.Text, noteMaxRunes), Done: note.Done}
		view.Notes = append(view.Notes, line)
		keyboard = append(keyboard, []tg.Button{{
			Text: a.label("btn_note_open", line.N), Data: buttonData("inb", note.ID, "open"),
		}})
	}
	text, err := a.render("find", view)
	if err != nil {
		a.log.Error("render find", "err", err)
		return
	}
	if _, err := a.send.SendButtons(ctx, chatID, text, keyboard); err != nil {
		a.log.Error("send find", "err", err)
	}
}
