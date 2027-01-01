package classroom

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	classroomapi "google.golang.org/api/classroom/v1"
	"google.golang.org/api/option"
)

// Course identifies a Classroom course and its web page.
type Course struct {
	ID   string
	Name string
	URL  string
}

// Client reads courses and assignments from Google Classroom.
// Authentication is supplied by the caller through an HTTP client.
type Client struct {
	svc *classroomapi.Service
}

// New constructs a Classroom client using the supplied HTTP client.
// Construction does not read credential files or make network requests.
// A nil HTTP client results in an error.
func New(ctx context.Context, httpClient *http.Client) (*Client, error) {
	if httpClient == nil {
		return nil, errors.New("classroom: missing HTTP client")
	}
	svc, err := classroomapi.NewService(ctx, option.WithHTTPClient(httpClient))
	if err != nil {
		return nil, fmt.Errorf("classroom: %w", err)
	}
	return &Client{svc: svc}, nil
}

// Courses returns all active courses in which the authenticated user is a student.
// Results include every page returned by the API.
func (c *Client) Courses(ctx context.Context) ([]Course, error) {
	var courses []Course
	call := c.svc.Courses.List().StudentId("me").CourseStates("ACTIVE").
		Fields("nextPageToken,courses(id,name,alternateLink)")
	err := call.Pages(ctx, func(page *classroomapi.ListCoursesResponse) error {
		for _, item := range page.Courses {
			if item == nil || item.Id == "" {
				return errors.New("missing course ID")
			}
			courses = append(courses, Course{ID: item.Id, Name: item.Name, URL: item.AlternateLink})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list classroom courses: %w", err)
	}
	return courses, nil
}

// Assignments returns all published coursework visible to the user in a course.
// Results include every page and assignments without a deadline.
// An empty course returns a non-nil empty slice. Errors return nil, so a failed
// fetch cannot be mistaken for a complete, empty snapshot by the cache.
func (c *Client) Assignments(ctx context.Context, courseID string) ([]Assignment, error) {
	if strings.TrimSpace(courseID) == "" {
		return nil, errors.New("classroom: missing course ID")
	}
	var assignments []Assignment
	call := c.svc.Courses.CourseWork.List(courseID).CourseWorkStates("PUBLISHED").
		Fields("nextPageToken,courseWork(id,courseId,title,alternateLink,dueDate,dueTime,materials)")
	err := call.Pages(ctx, func(page *classroomapi.ListCourseWorkResponse) error {
		for _, item := range page.CourseWork {
			a, err := FromCourseWork(item)
			if err != nil {
				return err
			}
			if a.ID == "" {
				return errors.New("missing coursework ID")
			}
			assignments = append(assignments, a)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list coursework for course %q: %w", courseID, err)
	}
	if len(assignments) == 0 {
		return []Assignment{}, nil
	}

	states, err := c.submissionStates(ctx, courseID)
	if err != nil {
		return nil, err
	}
	for i := range assignments {
		assignments[i].SubmissionState = states[assignments[i].ID]
	}
	return assignments, nil
}

// The "-" wildcard fetches the student's submissions across the whole course.
// Coursework and submissions are paginated independently and may differ in order.
func (c *Client) submissionStates(ctx context.Context, courseID string) (map[string]SubmissionState, error) {
	states := make(map[string]SubmissionState)
	call := c.svc.Courses.CourseWork.StudentSubmissions.List(courseID, "-").UserId("me").
		Fields("nextPageToken,studentSubmissions(courseWorkId,state)")
	err := call.Pages(ctx, func(page *classroomapi.ListStudentSubmissionsResponse) error {
		for _, s := range page.StudentSubmissions {
			if s == nil || s.CourseWorkId == "" {
				return errors.New("missing coursework ID in submission")
			}
			states[s.CourseWorkId] = SubmissionState(s.State)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list student submissions for course %q: %w", courseID, err)
	}
	return states, nil
}
