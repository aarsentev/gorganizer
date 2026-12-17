// Package classroom represents coursework and deadlines independently of Google Calendar.
package classroom

import (
	"errors"
	"time"

	classroomapi "google.golang.org/api/classroom/v1"
)

// SubmissionState describes the current student's submission in Classroom.
// The zero value means the submission state is not known yet.
type SubmissionState string

const (
	SubmissionUnknown   SubmissionState = ""
	SubmissionNew       SubmissionState = "NEW"
	SubmissionCreated   SubmissionState = "CREATED"
	SubmissionTurnedIn  SubmissionState = "TURNED_IN"
	SubmissionReturned  SubmissionState = "RETURNED"
	SubmissionReclaimed SubmissionState = "RECLAIMED_BY_STUDENT"
)

// Attachment describes a material the teacher attached to an assignment.
type Attachment struct {
	Title       string
	URL         string
	DriveFileID string // Empty for materials outside Google Drive.
}

// Assignment is a coursework item with an optional submission deadline.
// CourseID and ID identify the source item across repeated imports.
type Assignment struct {
	ID       string
	CourseID string
	Title    string
	URL      string

	SubmissionState SubmissionState
	Attachments     []Attachment

	// DueAt is the submission deadline in UTC, not a reminder time.
	// A nil value means the assignment has no deadline.
	DueAt *time.Time
}

// FromCourseWork converts a Classroom API item into an Assignment.
// The student's submission state is supplied separately.
// It operates on supplied data without credentials or network requests.
// A nil item or an invalid deadline results in an error.
func FromCourseWork(item *classroomapi.CourseWork) (Assignment, error) {
	return Assignment{}, errors.New("coursework conversion is not implemented")
}

// parseDeadline combines a Classroom date and time into a UTC deadline.
// An absent date and time represent no deadline and produce a nil result.
// Invalid date or time components result in an error.
func parseDeadline(date *classroomapi.Date, clock *classroomapi.TimeOfDay) (*time.Time, error) {
	return nil, errors.New("deadline parsing is not implemented")
}
