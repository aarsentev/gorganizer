package classroom

import (
	"context"
	"errors"
	"net/http"

	classroomapi "google.golang.org/api/classroom/v1"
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
	return nil, errors.New("Classroom client construction is not implemented")
}

// Courses returns all active courses in which the authenticated user is a student.
// Results include every page returned by the API.
func (c *Client) Courses(ctx context.Context) ([]Course, error) {
	return nil, errors.New("course listing is not implemented")
}

// Assignments returns all published coursework visible to the user in a course.
// Results include every page and assignments without a deadline.
// An empty course ID or a failed request or conversion results in an error.
func (c *Client) Assignments(ctx context.Context, courseID string) ([]Assignment, error) {
	return nil, errors.New("assignment listing is not implemented")
}
