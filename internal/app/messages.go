package app

import (
	"context"
	"strings"
	"time"

	"go-organizer/internal/tg"
)

const messageLimit = 4096

type outgoingMessage struct {
	text     string
	keyboard [][]tg.Button
}

// splitMessage prefers whole lines and never cuts a Unicode code point. Counting
// UTF-16 units conservatively also keeps messages containing emoji within the limit.
func splitMessage(text string) []string {
	var parts []string
	for _, part := range splitMessageParts(text) {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

// splitMessageParts keeps whitespace at page boundaries so opening a note does
// not lose indentation or blank lines. Callers must omit entirely blank parts.
func splitMessageParts(text string) []string {
	var parts []string
	for text != "" {
		end, units, lineEnd := len(text), 0, 0
		for i, r := range text {
			width := 1
			if r > 0xffff {
				width = 2
			}
			if units+width > messageLimit {
				end = i
				if lineEnd > 0 {
					end = lineEnd
				}
				break
			}
			units += width
			if r == '\n' {
				lineEnd = i + 1
			}
		}
		parts = append(parts, text[:end])
		text = text[end:]
	}
	return parts
}

func (a *App) sendText(ctx context.Context, chatID int64, text string) ([]int64, error) {
	var messages []outgoingMessage
	for _, part := range splitMessage(text) {
		messages = append(messages, outgoingMessage{text: part})
	}
	return a.sendMessages(ctx, chatID, messages)
}

// sendMessages rolls back a partial send as far as possible so a daily-job retry
// does not leave duplicate pages. Each review page keeps its own task buttons.
func (a *App) sendMessages(ctx context.Context, chatID int64, messages []outgoingMessage) ([]int64, error) {
	var ids []int64
	for _, message := range messages {
		var id int64
		var err error
		if len(message.keyboard) == 0 {
			id, err = a.send.Send(ctx, chatID, message.text)
		} else {
			id, err = a.send.SendButtons(ctx, chatID, message.text, message.keyboard)
		}
		if err != nil {
			a.discardMessages(ctx, chatID, ids)
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (a *App) discardMessages(ctx context.Context, chatID int64, ids []int64) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	for _, id := range ids {
		if err := a.send.Delete(cleanupCtx, chatID, id); err != nil {
			a.log.Warn("discard partial message", "message_id", id, "err", err)
		}
	}
}
