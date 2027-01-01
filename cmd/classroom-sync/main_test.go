package main

import (
	"maps"
	"path/filepath"
	"testing"

	"go-organizer/internal/classroom"
	"go-organizer/internal/config"
)

func TestSelectionPersistsIDsAndCanBeDisabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "classroom.yaml")
	t.Setenv("CLASSROOM_CONFIG", path)
	courses := []classroom.Course{
		{ID: "421", Name: "Math"},
		{ID: "302", Name: "Math"},
		{ID: "189", Name: "English"},
	}
	selected, err := selectCourses(courses, "2, 3 2")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Classroom{Path: path, Enabled: true, Courses: selected}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := config.LoadClassroom()
	if err != nil || !got.Enabled || !maps.Equal(got.Courses, map[string]string{"302": "Math", "189": "English"}) {
		t.Fatalf("saved selection: %v, %v", got.Courses, err)
	}
	if _, err := selectCourses(courses, "1,4"); err == nil {
		t.Fatal("accepted an out-of-range number")
	}
	if selected, err := selectCourses(courses, "0"); err != nil || len(selected) != 0 {
		t.Fatal("0 must clear the selection")
	}
}
