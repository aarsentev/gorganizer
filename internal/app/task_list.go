package app

import (
	"context"
	"time"

	"go-organizer/internal/tg"
)

// Five shortened titles and their dates fit comfortably in one Telegram message.
const taskListPageSize = 5

type taskListLine struct {
	N      int
	Title  string
	Remind time.Time
}

type taskListView struct {
	Total, Page, Pages int
	Zone               string
	Tasks              []taskListLine
}

func (a *App) handleTasks(ctx context.Context, chatID int64) {
	text, keyboard, err := a.renderTaskList(ctx, 1)
	if err != nil {
		a.log.Error("list tasks", "err", err)
		a.replyBlock(ctx, chatID, "tasks_failed", nil)
		return
	}
	if _, err := a.send.SendButtons(ctx, chatID, text, keyboard); err != nil {
		a.log.Error("send task list", "err", err)
	}
}

func (a *App) onTaskList(ctx context.Context, cb tg.Callback, page int64, action string) error {
	if action != "page" || page < 1 {
		return errStale
	}
	text, keyboard, err := a.renderTaskList(ctx, page)
	if err != nil {
		return err
	}
	return a.send.Edit(ctx, cb.ChatID, cb.MessageID, text, keyboard)
}

// Each navigation press reloads the current list. If tasks were closed elsewhere,
// a page that no longer exists falls back to the last remaining page.
func (a *App) renderTaskList(ctx context.Context, page int64) (string, [][]tg.Button, error) {
	tasks, err := a.store.OpenTasks(ctx)
	if err != nil {
		return "", nil, err
	}
	if len(tasks) == 0 {
		text, err := a.render("tasks_empty", nil)
		return text, nil, err
	}
	count := (len(tasks) + taskListPageSize - 1) / taskListPageSize
	page = max(1, min(page, int64(count)))
	start := (int(page) - 1) * taskListPageSize
	loc := a.Loc()
	view := taskListView{Total: len(tasks), Page: int(page), Pages: count, Zone: loc.String()}
	for i, task := range tasks[start:min(start+taskListPageSize, len(tasks))] {
		view.Tasks = append(view.Tasks, taskListLine{N: start + i + 1, Title: task.Title, Remind: task.Remind.In(loc)})
	}
	var nav []tg.Button
	button := func(label string, target int) tg.Button {
		return tg.Button{Text: a.label(label, nil), Data: buttonData("tasks", int64(target), "page")}
	}
	if view.Page > 1 {
		nav = append(nav, button("btn_first", 1), button("btn_prev", view.Page-1))
	}
	if view.Page < count {
		nav = append(nav, button("btn_next", view.Page+1), button("btn_last", count))
	}
	var keyboard [][]tg.Button
	if len(nav) > 0 {
		keyboard = [][]tg.Button{nav}
	}
	text, err := a.render("tasks", view)
	return text, keyboard, err
}
