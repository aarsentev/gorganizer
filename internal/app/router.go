package app

import (
	"context"
	"strings"
	"time"

	"go-organizer/internal/tg"
)

// HandleText is called by tg for every message from the allowed chat.
func (a *App) HandleText(ctx context.Context, now time.Time, m tg.Message) {
	cmd, args := splitCommand(m.Text)
	switch cmd {
	case "":
		// Text that answers the open question is taken as the answer, the rest is asked about.
		if args != "" && !a.answerDraft(ctx, now, m.ChatID, args) {
			a.askKind(ctx, m)
		}
	case "/today":
		a.handleToday(ctx, now, m.ChatID)
	case "/add":
		a.handleAdd(ctx, now, m.ChatID, args)
	case "/cancel":
		a.handleCancel(ctx, m.ChatID)
	case "/task":
		a.handleTask(ctx, now, m.ChatID, args)
	case "/tasks":
		a.handleTasks(ctx, now, m.ChatID)
	case "/note":
		a.handleNote(ctx, now, m.ChatID, args)
	case "/inbox":
		a.handleInbox(ctx, m.ChatID)
	case "/find":
		a.handleFind(ctx, m.ChatID, args)
	case "/trackers":
		a.handleTrackers(ctx, m.ChatID)
	case "/grid":
		a.handleGrid(ctx, now, m.ChatID, args)
	case "/tz":
		a.handleTZ(ctx, now, m.ChatID, args)
	case "/pause":
		a.handlePause(ctx, now, m.ChatID, args)
	case "/status":
		a.handleStatus(ctx, now, m.ChatID)
	case "/lang":
		a.handleLang(ctx, m.ChatID, args)
	case "/start", "/help":
		a.handleHelp(ctx, m.ChatID)
	default:
		a.replyBlock(ctx, m.ChatID, "unknown_command", cmd)
	}
}

// splitCommand turns "/task@my_bot buy milk" into ("/task", "buy milk").
// Plain text yields an empty command.
func splitCommand(text string) (string, string) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return "", text
	}
	cmd, args, _ := strings.Cut(text, " ")
	cmd, _, _ = strings.Cut(cmd, "@")
	return strings.ToLower(cmd), strings.TrimSpace(args)
}
