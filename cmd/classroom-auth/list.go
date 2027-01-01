package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"go-organizer/internal/classroom"
)

// listClassroom reads the student's current coursework without updating the bot's database.
func listClassroom(ctx context.Context, client *classroom.Client, out io.Writer, includeAssignments bool) error {
	courses, err := client.Courses(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Active courses: %d\n", len(courses))
	total, pending := 0, 0
	for _, course := range courses {
		if !includeAssignments {
			fmt.Fprintf(out, "  %q: %q\n", course.ID, course.Name)
			continue
		}
		assignments, err := client.Assignments(ctx, course.ID)
		if err != nil {
			return fmt.Errorf("read assignments for %q: %w", course.Name, err)
		}
		fmt.Fprintf(out, "\n%s (%d)\n", course.Name, len(assignments))
		total += len(assignments)
		for _, a := range assignments {
			if a.NeedsSubmission() {
				pending++
			}
			state := a.SubmissionState
			if state == classroom.SubmissionUnknown {
				state = "UNKNOWN"
			}
			due := "no deadline"
			if a.DueAt != nil {
				due = a.DueAt.Local().Format(time.RFC3339)
			}
			fmt.Fprintf(out, "  [%s] %s | %s | attachments: %d\n", state, a.Title, due, len(a.Attachments))
			if a.URL != "" {
				fmt.Fprintf(out, "    %s\n", a.URL)
			}
		}
	}
	if !includeAssignments {
		return nil
	}
	fmt.Fprintf(out, "\nAssignments: %d, pending: %d\n", total, pending)
	return nil
}
