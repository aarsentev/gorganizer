package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"go-organizer/internal/classroom"
)

func TestClassroomAssignmentsSurviveRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "organizer.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2027, 1, 2, 0, 30, 0, 250000000, time.FixedZone("UTC+8", 8*3600))
	essay := classroom.Assignment{
		CourseID: "fr", ID: "42", Title: "Écrire un essai", URL: "https://example.org/42",
		SubmissionState: classroom.SubmissionCreated, DueAt: &due,
		Attachments: []classroom.Attachment{
			{Title: "Sujet.pdf", URL: "https://example.org/pdf", DriveFileID: "file-1"},
			{Title: "Notes", URL: "https://example.org/notes"},
		},
	}
	reading := classroom.Assignment{CourseID: "fr", ID: "17", Title: "Reading"}
	if err := s.ReplaceClassroomAssignments(ctx, "fr", []classroom.Assignment{reading, essay}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	got, err := s.ClassroomAssignments(ctx, "fr")
	if err != nil {
		t.Fatal(err)
	}
	utc := due.UTC()
	essay.DueAt = &utc
	if want := []classroom.Assignment{essay, reading}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after restart got %+v, want %+v", got, want)
	}
}

func TestClassroomCourseRefreshAndDeletion(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	first := date(2027, 1, 2)
	later := first.Add(time.Hour)
	essay := classroom.Assignment{CourseID: "fr", ID: "1", SubmissionState: classroom.SubmissionNew, DueAt: &later}
	reading := classroom.Assignment{CourseID: "fr", ID: "2", SubmissionState: classroom.SubmissionReclaimed}
	problem := classroom.Assignment{CourseID: "math", ID: "1", SubmissionState: classroom.SubmissionCreated, DueAt: &first}
	if err := s.ReplaceClassroomAssignments(ctx, "math", []classroom.Assignment{problem}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.ReplaceClassroomAssignments(ctx, "fr", []classroom.Assignment{essay, reading}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.OpenClassroomAssignments(ctx)
	if err != nil || !reflect.DeepEqual(got, []classroom.Assignment{problem, essay, reading}) {
		t.Fatalf("open assignments = %+v, %v", got, err)
	}

	// The teacher removed the reading assignment and the student turned in the essay.
	essay.SubmissionState = classroom.SubmissionTurnedIn
	essay.DueAt = nil
	if err := s.ReplaceClassroomAssignments(ctx, "fr", []classroom.Assignment{essay}); err != nil {
		t.Fatal(err)
	}
	got, err = s.ClassroomAssignments(ctx, "fr")
	if err != nil || !reflect.DeepEqual(got, []classroom.Assignment{essay}) {
		t.Fatalf("after refresh = %+v, %v", got, err)
	}
	got, err = s.OpenClassroomAssignments(ctx)
	if err != nil || !reflect.DeepEqual(got, []classroom.Assignment{problem}) {
		t.Fatalf("open after submission = %+v, %v", got, err)
	}

	for range 2 {
		if err := s.DeleteClassroomAssignment(ctx, "fr", "1"); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.ClassroomAssignments(ctx, "fr"); err != nil || len(got) != 0 {
		t.Fatalf("deleted assignment still present: %+v, %v", got, err)
	}
	if got, err := s.ClassroomAssignments(ctx, "math"); err != nil || !reflect.DeepEqual(got, []classroom.Assignment{problem}) {
		t.Fatalf("other course changed: %+v, %v", got, err)
	}
}

func TestClassroomOnlyCompleteSnapshotsReplaceCache(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	old := classroom.Assignment{CourseID: "fr", ID: "1", Title: "Original"}
	if err := s.ReplaceClassroomAssignments(ctx, "fr", []classroom.Assignment{old}); err != nil {
		t.Fatal(err)
	}
	updated := old
	updated.Title = "Updated"
	for name, snapshot := range map[string][]classroom.Assignment{
		"failed fetch": nil,
		"wrong course": {updated, {CourseID: "math", ID: "2"}},
		"missing ID":   {updated, {CourseID: "fr"}},
		"duplicate ID": {updated, updated},
	} {
		t.Run(name, func(t *testing.T) {
			if err := s.ReplaceClassroomAssignments(ctx, "fr", snapshot); err == nil {
				t.Fatal("invalid snapshot accepted")
			}
			got, err := s.ClassroomAssignments(ctx, "fr")
			if err != nil || !reflect.DeepEqual(got, []classroom.Assignment{old}) {
				t.Fatalf("previous snapshot lost: %+v, %v", got, err)
			}
		})
	}
	if err := s.ReplaceClassroomAssignments(ctx, "fr", []classroom.Assignment{}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ClassroomAssignments(ctx, "fr"); err != nil || len(got) != 0 {
		t.Fatalf("empty course = %+v, %v", got, err)
	}
}
