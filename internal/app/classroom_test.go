package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go-organizer/internal/classroom"
	"go-organizer/internal/config"
)

func TestSyncSelectedCoursesKeepsFailedSnapshot(t *testing.T) {
	ctx, st := t.Context(), openStore(t)
	if err := st.ReplaceClassroomAssignments(ctx, "a", []classroom.Assignment{{CourseID: "a", ID: "old"}}); err != nil {
		t.Fatal(err)
	}
	courses := map[string]string{"a": "Math", "b": "English"}
	failure := errors.New("offline")
	fetch := func(_ context.Context, id string) ([]classroom.Assignment, error) {
		switch id {
		case "a":
			return nil, failure
		case "b":
			return []classroom.Assignment{{CourseID: id, ID: "new"}}, nil
		default:
			t.Fatalf("unselected course %q", id)
			return nil, nil
		}
	}
	n, err := syncCourses(ctx, st, courses, fetch)
	if n != 1 || !errors.Is(err, failure) {
		t.Fatalf("sync returned %d, %v", n, err)
	}
	for id, want := range map[string]string{"a": "old", "b": "new"} {
		got, err := st.ClassroomAssignments(ctx, id)
		if err != nil || len(got) != 1 || got[0].ID != want {
			t.Fatalf("course %s: %v, %v", id, got, err)
		}
	}
}

func TestDigestUsesSelectedCoursesAtSendTime(t *testing.T) {
	ctx := t.Context()
	a, send, st := newTestApp(t, nil, func(cfg *config.Config) {
		cfg.Classroom = config.Classroom{Enabled: true, Courses: map[string]string{"a": "Math"}}
	})
	now := at(t, "2026-09-29 07:30")
	earlier := now.Add(-time.Minute).UTC()
	later := now.Add(48 * time.Hour).UTC()
	items := []classroom.Assignment{
		{CourseID: "a", ID: "1", Title: "Expired", SubmissionState: classroom.SubmissionCreated, DueAt: &earlier},
		{CourseID: "a", ID: "2", Title: "Submitted", SubmissionState: classroom.SubmissionTurnedIn, DueAt: &later},
		{CourseID: "a", ID: "3", Title: "Future", SubmissionState: classroom.SubmissionNew, DueAt: &later, URL: "https://example.com/3"},
		{CourseID: "a", ID: "4", Title: "Undated", SubmissionState: classroom.SubmissionCreated},
	}
	if err := st.ReplaceClassroomAssignments(ctx, "a", items); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceClassroomAssignments(ctx, "b", []classroom.Assignment{{CourseID: "b", ID: "1", Title: "Unselected", SubmissionState: classroom.SubmissionNew}}); err != nil {
		t.Fatal(err)
	}
	a.Tick(ctx, now)
	if len(send.sent) != 0 {
		t.Fatal("digest sent before initial Classroom sync")
	}
	// Missing credentials must not prevent a digest from the existing cache.
	a.SyncAssignments(ctx, now)
	a.Tick(ctx, now)
	if len(send.sent) != 1 {
		t.Fatalf("expected one digest, got %v", send.sent)
	}
	for _, want := range []string{"Math", "Future", "1 окт 07:30", "https://example.com/3", "Undated", "без срока"} {
		if !strings.Contains(send.sent[0], want) {
			t.Errorf("missing %q in %q", want, send.sent[0])
		}
	}
	for _, unwanted := range []string{"Expired", "Submitted", "Unselected", "задач нет"} {
		if strings.Contains(send.sent[0], unwanted) {
			t.Errorf("unexpected %q in %q", unwanted, send.sent[0])
		}
	}
	a.cfg.Classroom.Enabled = false
	plan, err := a.dayPlan(ctx, now)
	if err != nil || len(plan.Assignments) != 0 {
		t.Fatalf("disabled classroom: %v, %v", plan.Assignments, err)
	}
}
