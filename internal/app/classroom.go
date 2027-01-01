package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"go-organizer/internal/classroom"
	"go-organizer/internal/classroomauth"
	"go-organizer/internal/config"
	"go-organizer/internal/store"
)

// SyncClassroom is shared by the bot and the standalone sync command.
// Each run picks up refreshed credentials without prompting for a login.
func SyncClassroom(ctx context.Context, st *store.Store, cfg config.Classroom) (int, error) {
	if !cfg.Enabled {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	httpClient, err := classroomauth.SavedClient(ctx, cfg.ClientFile, cfg.TokenFile)
	if err != nil {
		return 0, err
	}
	client, err := classroom.New(ctx, httpClient)
	if err != nil {
		return 0, err
	}
	return syncCourses(ctx, st, cfg.Courses, client.Assignments)
}

// Each course has its own transaction. A failed fetch leaves that course intact.
func syncCourses(ctx context.Context, st *store.Store, courses map[string]string,
	fetch func(context.Context, string) ([]classroom.Assignment, error)) (int, error) {
	total := 0
	var failures []error
	for _, id := range slices.Sorted(maps.Keys(courses)) {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		items, err := fetch(ctx, id)
		if err == nil {
			err = st.ReplaceClassroomAssignments(ctx, id, items)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("course %s: %w", id, classroomauth.TokenError(err)))
			continue
		}
		total += len(items)
	}
	return total, errors.Join(failures...)
}

// SyncAssignments runs independently of Calendar. Once the initial attempt
// finishes, the digest can use the last good snapshot even during an outage.
func (a *App) SyncAssignments(ctx context.Context, _ time.Time) {
	n, err := SyncClassroom(ctx, a.store, a.cfg.Classroom)
	a.classroomAttempted.Store(true)
	if err != nil {
		a.log.Error("sync classroom", "err", err)
		return
	}
	a.log.Info("synced classroom", "courses", len(a.cfg.Classroom.Courses), "assignments", n)
}

type assignmentView struct {
	Course, Title, URL string
	Due                *time.Time
}

func (a *App) classroomPlan(ctx context.Context, local time.Time) ([]assignmentView, error) {
	if !a.cfg.Classroom.Enabled {
		return nil, nil
	}
	open, err := a.store.OpenClassroomAssignments(ctx)
	if err != nil {
		return nil, err
	}
	var items []assignmentView
	for _, item := range open {
		course, selected := a.cfg.Classroom.Courses[item.CourseID]
		if !selected || (item.DueAt != nil && item.DueAt.Before(local)) {
			continue
		}
		view := assignmentView{Course: course, Title: item.Title, URL: item.URL}
		if item.DueAt != nil {
			due := item.DueAt.In(local.Location())
			view.Due = &due
		}
		items = append(items, view)
	}
	return items, nil
}
