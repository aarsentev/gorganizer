// Package classroom represents coursework and deadlines independently of Google Calendar.
package classroom

import (
	"errors"
	"fmt"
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

// Attachment describes a resource the teacher attached to an assignment.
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
	if item == nil {
		return Assignment{}, errors.New("missing coursework")
	}
	due, err := parseDeadline(item.DueDate, item.DueTime)
	if err != nil {
		return Assignment{}, fmt.Errorf("coursework %q deadline: %w", item.Id, err)
	}
	return Assignment{
		ID:          item.Id,
		CourseID:    item.CourseId,
		Title:       item.Title,
		URL:         item.AlternateLink,
		Attachments: attachments(item.Materials),
		DueAt:       due,
	}, nil
}

// NeedsSubmission reports whether Classroom says the student still has work to do.
// A missing submission record is not evidence of an outstanding assignment.
func (a Assignment) NeedsSubmission() bool {
	switch a.SubmissionState {
	case SubmissionNew, SubmissionCreated, SubmissionReclaimed:
		return true
	default:
		return false
	}
}

func attachments(materials []*classroomapi.Material) []Attachment {
	var out []Attachment
	for _, m := range materials {
		if m == nil {
			continue
		}
		var a Attachment
		switch {
		case m.DriveFile != nil && m.DriveFile.DriveFile != nil:
			f := m.DriveFile.DriveFile
			a = Attachment{Title: f.Title, URL: f.AlternateLink, DriveFileID: f.Id}
		case m.Link != nil:
			a = Attachment{Title: m.Link.Title, URL: m.Link.Url}
		case m.Form != nil:
			a = Attachment{Title: m.Form.Title, URL: m.Form.FormUrl}
		case m.YoutubeVideo != nil:
			a = Attachment{Title: m.YoutubeVideo.Title, URL: m.YoutubeVideo.AlternateLink}
		case m.Gem != nil:
			a = Attachment{Title: m.Gem.Title, URL: m.Gem.Url}
		case m.Notebook != nil:
			a = Attachment{Title: m.Notebook.Title, URL: m.Notebook.Url}
		}
		if a.URL != "" || a.DriveFileID != "" {
			out = append(out, a)
		}
	}
	return out
}

// parseDeadline combines a Classroom date and time into a UTC deadline.
// Classroom defaults a date without a time to 23:59 UTC. An explicit midnight
// arrives as a non-nil TimeOfDay with all fields set to zero.
func parseDeadline(date *classroomapi.Date, clock *classroomapi.TimeOfDay) (*time.Time, error) {
	if date == nil {
		if clock != nil {
			return nil, errors.New("time without a date")
		}
		return nil, nil
	}
	if clock == nil {
		clock = &classroomapi.TimeOfDay{Hours: 23, Minutes: 59}
	}
	if date.Year < 1 || date.Year > 9999 || date.Month < 1 || date.Month > 12 || date.Day < 1 || date.Day > 31 {
		return nil, errors.New("invalid date")
	}
	if clock.Hours < 0 || clock.Hours > 23 || clock.Minutes < 0 || clock.Minutes > 59 ||
		clock.Seconds < 0 || clock.Seconds > 59 || clock.Nanos < 0 || clock.Nanos >= 1e9 {
		return nil, errors.New("invalid time")
	}
	due := time.Date(int(date.Year), time.Month(date.Month), int(date.Day),
		int(clock.Hours), int(clock.Minutes), int(clock.Seconds), int(clock.Nanos), time.UTC)
	// time.Date rolls impossible dates such as April 31 into the next month.
	if due.Day() != int(date.Day) {
		return nil, errors.New("invalid day for month")
	}
	return &due, nil
}
