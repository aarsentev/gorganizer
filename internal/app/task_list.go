package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go-organizer/internal/store"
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

func (a *App) handleTasks(ctx context.Context, now time.Time, chatID int64) {
	text, keyboard, err := a.renderTaskList(ctx, now, 1)
	if err != nil {
		a.log.Error("list tasks", "err", err)
		a.replyBlock(ctx, chatID, "tasks_failed", nil)
		return
	}
	if _, err := a.send.SendButtons(ctx, chatID, text, keyboard); err != nil {
		a.log.Error("send task list", "err", err)
	}
}

// Navigation carries a page number; task actions carry the task ID and the page
// to redraw. Completing a task must never depend on its current list position.
func (a *App) onTaskList(ctx context.Context, now time.Time, cb tg.Callback, id int64, action string) error {
	page := id
	if action != "page" {
		parts := strings.Split(action, ":")
		if len(parts) < 2 {
			return errStale
		}
		var err error
		page, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || page < 1 {
			return errStale
		}
		if err := a.applyTaskListAction(ctx, now, id, parts); err != nil {
			return err
		}
	}
	if page < 1 {
		return errStale
	}
	text, keyboard, err := a.renderTaskList(ctx, now, page)
	if err != nil {
		return err
	}
	return a.send.Edit(ctx, cb.ChatID, cb.MessageID, text, keyboard)
}

func (a *App) applyTaskListAction(ctx context.Context, now time.Time, id int64, parts []string) error {
	if !((len(parts) == 2 && (parts[0] == "done" || parts[0] == "cancel")) ||
		(len(parts) == 3 && parts[0] == "at")) {
		return errStale
	}
	task, err := a.store.Task(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return errStale
	}
	if err != nil {
		return err
	}
	if parts[0] == "at" {
		stamp, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil || task.Status != store.TaskOpen {
			return errStale
		}
		remind := time.Unix(stamp, 0)
		// A retry only redraws the page, even if midnight or a reminder tick has
		// passed since the first press. Never re-arm an unchanged reminder.
		if task.Remind.Equal(remind) {
			return nil
		}
		if !remind.After(now) {
			return errStale
		}
		return a.store.RescheduleTask(ctx, id, remind)
	}
	status := store.TaskDone
	if parts[0] == "cancel" {
		status = store.TaskCancelled
	}
	if task.Status == status {
		return nil // Recover a failed edit after the action was already saved.
	}
	if task.Status != store.TaskOpen {
		return errStale
	}
	return a.store.SetTaskStatus(ctx, id, status)
}

// Each navigation press reloads the current list. If tasks were closed elsewhere,
// a page that no longer exists falls back to the last remaining page.
func (a *App) renderTaskList(ctx context.Context, now time.Time, page int64) (string, [][]tg.Button, error) {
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
	var keyboard [][]tg.Button
	for i, task := range tasks[start:min(start+taskListPageSize, len(tasks))] {
		n := start + i + 1
		view.Tasks = append(view.Tasks, taskListLine{N: n, Title: task.Title, Remind: task.Remind.In(loc)})
		// Capture tomorrow at display time so retries cannot advance it again.
		tomorrow := a.sameTimeTomorrow(task, now)
		keyboard = append(keyboard, []tg.Button{
			{Text: a.label("btn_chk_done", n), Data: buttonData("tasks", task.ID, fmt.Sprintf("done:%d", page))},
			{Text: a.label("btn_chk_tomorrow", n), Data: buttonData("tasks", task.ID, fmt.Sprintf("at:%d:%d", page, tomorrow.Unix()))},
			{Text: a.label("btn_chk_delete", n), Data: buttonData("tasks", task.ID, fmt.Sprintf("cancel:%d", page))},
		})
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
	if len(nav) > 0 {
		keyboard = append(keyboard, nav)
	}
	text, err := a.render("tasks", view)
	return text, keyboard, err
}
