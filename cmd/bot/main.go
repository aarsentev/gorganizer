package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "time/tzdata"

	"golang.org/x/sync/errgroup"

	"go-organizer/internal/app"
	"go-organizer/internal/config"
	"go-organizer/internal/gcal"
	"go-organizer/internal/store"
	"go-organizer/internal/tg"
)

// Set when the image is built (make image, -ldflags -X): the commit and when it was
// built, so the log tells what runs on the VM. go run keeps the defaults.
var (
	version = "dev"
	built   = "unknown"
)

func main() {
	if err := run(); err != nil {
		slog.Error("Fatal", "err", err)
		os.Exit(1)
	}
}

// run holds all the logic so deferred Close calls execute before os.Exit.
func run() error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = "config.yaml"
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}

	st, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()

	tgClient, err := tg.New(cfg.BotToken, cfg.ChatID, log)
	if err != nil {
		return err
	}

	// No CALENDAR_ID: cal stays a nil interface and the app runs without a calendar.
	// A calendar that is set but broken is a startup error: silently running without it
	// would only show up as a reminder that never came.
	var cal app.Calendar
	if cfg.CalendarID != "" {
		client, err := gcal.New(ctx, cfg.SAFile, cfg.CalendarID)
		if err != nil {
			return err
		}
		cal = client
	}

	a, err := app.New(ctx, st, tgClient, cal, cfg, log)
	if err != nil {
		return err
	}

	log.Info("Started", "version", version, "built", built, "tz", a.Loc().String(), "lang", a.Lang(), "db", cfg.DBPath, "calendar", cal != nil)
	// Every start, so a menu changed in a new version reaches Telegram with the deploy.
	a.PublishCommands(ctx)
	a.SetBuild(version, built)
	// A local go run has no build time: it does not announce itself.
	if built != "unknown" {
		a.AnnounceBuild(ctx)
	}

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return tgClient.Run(ctx, tg.Handlers{
			Text: func(ctx context.Context, m tg.Message) {
				a.HandleText(ctx, time.Now(), m)
			},
			Callback: func(ctx context.Context, cb tg.Callback) string {
				return a.HandleCallback(ctx, time.Now(), cb)
			},
		})
	})
	g.Go(func() error { return app.Every(ctx, 5*time.Minute, a.Sync) })
	if cfg.Classroom.Enabled {
		g.Go(func() error { return app.Every(ctx, 5*time.Minute, a.SyncAssignments) })
	}
	g.Go(func() error { return app.Every(ctx, time.Minute, a.Tick) })
	err = g.Wait()

	log.Info("Stopped")
	return err
}
