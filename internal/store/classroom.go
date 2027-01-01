package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go-organizer/internal/classroom"
)

// ReplaceClassroomAssignments saves a complete course in one transaction.
// A successful empty result clears this course. A failed fetch (nil), a mixed
// course list or a duplicate ID leaves the previous snapshot intact.
func (s *Store) ReplaceClassroomAssignments(ctx context.Context, courseID string, assignments []classroom.Assignment) error {
	if strings.TrimSpace(courseID) == "" {
		return errors.New("replace classroom assignments: missing course ID")
	}
	if assignments == nil {
		return errors.New("replace classroom assignments: missing snapshot")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("replace classroom assignments: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "DELETE FROM classroom_assignments WHERE course_id = ?", courseID); err != nil {
		return fmt.Errorf("clear classroom course %q: %w", courseID, err)
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO classroom_assignments
			(course_id, id, title, url, submission_state, due_utc, due_nanos, attachments_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare classroom assignments: %w", err)
	}
	defer stmt.Close()

	for _, a := range assignments {
		if a.CourseID != courseID || strings.TrimSpace(a.ID) == "" {
			return fmt.Errorf("invalid assignment %q from course %q in snapshot for %q", a.ID, a.CourseID, courseID)
		}
		attachments, err := json.Marshal(a.Attachments)
		if err != nil {
			return fmt.Errorf("encode attachments for %q: %w", a.ID, err)
		}
		var seconds sql.NullInt64
		var nanos int
		if a.DueAt != nil {
			seconds = sql.NullInt64{Int64: a.DueAt.Unix(), Valid: true}
			nanos = a.DueAt.Nanosecond()
		}
		if _, err := stmt.ExecContext(ctx, courseID, a.ID, a.Title, a.URL, a.SubmissionState,
			seconds, nanos, string(attachments)); err != nil {
			return fmt.Errorf("save classroom assignment %q/%q: %w", courseID, a.ID, err)
		}
	}
	return tx.Commit()
}

// DeleteClassroomAssignment removes only the local copy. A later snapshot can
// restore the assignment if it is still published in Classroom.
func (s *Store) DeleteClassroomAssignment(ctx context.Context, courseID, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM classroom_assignments WHERE course_id = ? AND id = ?", courseID, id)
	if err != nil {
		return fmt.Errorf("delete classroom assignment %q/%q: %w", courseID, id, err)
	}
	return nil
}

// ClassroomAssignments lists one course, including submitted assignments.
func (s *Store) ClassroomAssignments(ctx context.Context, courseID string) ([]classroom.Assignment, error) {
	return s.queryClassroomAssignments(ctx, "WHERE course_id = ?", courseID)
}

// OpenClassroomAssignments lists outstanding work across courses, earliest
// deadline first, with undated assignments last. Overdue work stays visible.
func (s *Store) OpenClassroomAssignments(ctx context.Context) ([]classroom.Assignment, error) {
	all, err := s.queryClassroomAssignments(ctx, "")
	if err != nil {
		return nil, err
	}
	var open []classroom.Assignment
	for _, a := range all {
		if a.NeedsSubmission() {
			open = append(open, a)
		}
	}
	return open, nil
}

func (s *Store) queryClassroomAssignments(ctx context.Context, where string, args ...any) ([]classroom.Assignment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT course_id, id, title, url, submission_state, due_utc, due_nanos, attachments_json
		FROM classroom_assignments `+where+`
		ORDER BY due_utc NULLS LAST, due_nanos, course_id, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("query classroom assignments: %w", err)
	}
	defer rows.Close()

	var assignments []classroom.Assignment
	for rows.Next() {
		var a classroom.Assignment
		var seconds sql.NullInt64
		var nanos int64
		var attachments string
		if err := rows.Scan(&a.CourseID, &a.ID, &a.Title, &a.URL, &a.SubmissionState,
			&seconds, &nanos, &attachments); err != nil {
			return nil, fmt.Errorf("scan classroom assignment: %w", err)
		}
		if seconds.Valid {
			due := time.Unix(seconds.Int64, nanos).UTC()
			a.DueAt = &due
		}
		if err := json.Unmarshal([]byte(attachments), &a.Attachments); err != nil {
			return nil, fmt.Errorf("decode attachments for %q/%q: %w", a.CourseID, a.ID, err)
		}
		assignments = append(assignments, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("query classroom assignments: %w", err)
	}
	return assignments, nil
}
