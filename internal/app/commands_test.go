package app

import (
	"context"
	"testing"

	"go-organizer/internal/tg"
)

func TestHelpAndMenu(t *testing.T) {
	ctx := context.Background()
	a, send, _ := newTestApp(t, nil, nil)
	now := at(t, "2026-09-29 10:00")

	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/start"})
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/help"})

	help := "/today — План на сегодня\n" +
		"/add — Событие: /add 30.09 9:00-10:00 Приём\n" +
		"/cancel — Отменить начатое событие\n" +
		"/task — Задача: /task забрать запчасть вечером\n" +
		"/tasks — Все открытые задачи\n" +
		"/note — Заметка: мысль, факт, ссылка\n" +
		"/inbox — Ящик заметок\n" +
		"/find — Найти заметку: /find паспорт\n" +
		"/trackers — Включить или приостановить трекер настроения\n" +
		"/grid — Настроение за год: /grid mood [год]\n" +
		"/tz — Часовой пояс: /tz toronto\n" +
		"/pause — Пауза: /pause 3d, /pause off\n" +
		"/status — Версия, пояс, пауза, календарь\n" +
		"/lang — Язык: /lang en\n\n" +
		"Просто текст — спрошу, задача это или заметка."
	if !sameStrings(send.sent, []string{help, help}) {
		t.Fatalf("sent %q, want the help twice", send.sent)
	}

	a.PublishCommands(ctx)
	if len(send.menus) != 1 || len(send.menus[0]) != len(menu) ||
		send.menus[0][0] != (tg.Command{Name: "today", Description: "План на сегодня"}) {
		t.Fatalf("menus = %v", send.menus)
	}
}

func TestLang(t *testing.T) {
	ctx := context.Background()
	a, send, _ := newTestApp(t, nil, nil)
	now := at(t, "2026-09-29 10:00")

	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/lang"})
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/lang de"}) // planned, but no messages file yet
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/lang FR"})
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/today"})
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/lang zz"})
	a.HandleText(ctx, now, tg.Message{ChatID: 42, Text: "/lang EN"})

	want := []string{
		"Язык: ru. Доступно: en, fr, ru",
		"Нет языка «de». Доступно: en, fr, ru",
		"Langue : fr. Disponibles : en, fr, ru",
		"☀️ Aujourd’hui, mar. 29 sept., aucune tâche",
		"Langue « zz » indisponible. Disponibles : en, fr, ru",
		"Language: en. Available: en, fr, ru",
	}
	if !sameStrings(send.sent, want) {
		t.Fatalf("sent %q, want %q", send.sent, want)
	}
	if a.Lang() != "en" {
		t.Fatalf("Lang = %s", a.Lang())
	}
	// The menu follows the language, and only an actual switch republishes it.
	if len(send.menus) != 2 || send.menus[0][0].Description != "Programme du jour" ||
		send.menus[1][0].Description != "Today's plan" {
		t.Fatalf("menus = %v", send.menus)
	}
}
