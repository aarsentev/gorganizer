// Command classroom-sync selects courses and updates SQLite without starting Telegram.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"go-organizer/internal/app"
	"go-organizer/internal/classroom"
	"go-organizer/internal/classroomauth"
	"go-organizer/internal/config"
	"go-organizer/internal/store"
)

func main() {
	choose := flag.Bool("select", false, "Select courses interactively before syncing")
	db := flag.String("db", os.Getenv("DB_PATH"), "SQLite path (default DB_PATH or organizer.db)")
	flag.Parse()
	if *db == "" {
		*db = "organizer.db"
	}
	if err := run(context.Background(), *db, *choose); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, db string, choose bool) error {
	cfg, err := config.LoadClassroom()
	if err != nil && !(choose && errors.Is(err, os.ErrNotExist)) {
		return err
	}
	if choose {
		courses, err := activeCourses(ctx, cfg)
		if err != nil {
			return err
		}
		for i, c := range courses {
			mark := " "
			if _, selected := cfg.Courses[c.ID]; selected {
				mark = "x"
			}
			fmt.Printf("%d. [%s] %s\n", i+1, mark, c.Name)
		}
		fmt.Print("Выбери номера через пробел или запятую. 0 — выключить, Enter — отменить.\n> ")
		input := bufio.NewScanner(os.Stdin)
		if !input.Scan() || strings.TrimSpace(input.Text()) == "" {
			return input.Err()
		}
		selected, err := selectCourses(courses, input.Text())
		if err != nil {
			return err
		}
		cfg.Courses = selected
		cfg.Enabled = len(selected) != 0
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Printf("Выбор сохранён в %s. Если бот запущен, перезапусти его.\n", cfg.Path)
	}
	if !cfg.Enabled {
		fmt.Println("Classroom выключен. Для выбора курсов запусти с -select.")
		return nil
	}
	st, err := store.Open(ctx, db)
	if err != nil {
		return err
	}
	defer st.Close()
	n, err := app.SyncClassroom(ctx, st, cfg)
	fmt.Printf("Сохранено заданий в %s — %d\n", db, n)
	return err
}

func activeCourses(ctx context.Context, cfg config.Classroom) ([]classroom.Course, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	httpClient, err := classroomauth.SavedClient(ctx, cfg.ClientFile, cfg.TokenFile)
	if err != nil {
		return nil, err
	}
	client, err := classroom.New(ctx, httpClient)
	if err != nil {
		return nil, err
	}
	courses, err := client.Courses(ctx)
	return courses, classroomauth.TokenError(err)
}

// Only stable course IDs are stored. The next API response can be in any order.
func selectCourses(courses []classroom.Course, input string) (map[string]string, error) {
	selected := make(map[string]string)
	if strings.TrimSpace(input) == "0" {
		return selected, nil
	}
	for _, field := range strings.Fields(strings.ReplaceAll(input, ",", " ")) {
		n, err := strconv.Atoi(field)
		if err != nil || n < 1 || n > len(courses) {
			return nil, fmt.Errorf("нет курса с номером %q", field)
		}
		c := courses[n-1]
		selected[c.ID] = c.Name
	}
	if len(selected) == 0 {
		return nil, errors.New("не указаны номера курсов")
	}
	return selected, nil
}
