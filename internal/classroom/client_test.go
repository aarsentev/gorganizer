package classroom

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"google.golang.org/api/googleapi"
)

// fakeAPI answers the SDK's HTTP requests in memory.
type fakeAPI func(*http.Request) (int, string)

func (f fakeAPI) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}, nil
}

func TestStudentCoursework(t *testing.T) {
	api := fakeAPI(func(r *http.Request) (int, string) {
		q := r.URL.Query()
		if r.Method != http.MethodGet {
			t.Fatalf("unexpected %s request", r.Method)
		}
		switch r.URL.Path {
		case "/v1/courses":
			if q.Get("studentId") != "me" || q.Get("courseStates") != "ACTIVE" {
				t.Fatalf("unexpected course filters: %v", q)
			}
			// Google may return an empty page with a continuation token.
			if q.Get("pageToken") == "" {
				return 200, `{"nextPageToken":"courses2"}`
			}
			return 200, `{"courses":[{"id":"42","name":"French","alternateLink":"https://example.org/course"}]}`
		case "/v1/courses/42/courseWork":
			if q.Get("courseWorkStates") != "PUBLISHED" {
				t.Fatalf("unexpected coursework filters: %v", q)
			}
			if q.Get("pageToken") == "" {
				return 200, `{"courseWork":[{"courseId":"42","id":"a","title":"Essay",
					"materials":[null,{"driveFile":{}},
						{"driveFile":{"driveFile":{"id":"pdf1","title":"Essay.pdf","alternateLink":"https://example.org/pdf"}}},
						{"link":{"title":"Notes","url":"https://example.org/notes"}}]}],"nextPageToken":"work2"}`
			}
			return 200, `{"courseWork":[{"courseId":"42","id":"b"},{"courseId":"42","id":"c"}]}`
		case "/v1/courses/42/courseWork/-/studentSubmissions":
			if q.Get("userId") != "me" {
				t.Fatalf("unexpected submission filters: %v", q)
			}
			if q.Get("pageToken") == "" {
				return 200, `{"studentSubmissions":[{"courseWorkId":"b","state":"TURNED_IN"}],"nextPageToken":"states2"}`
			}
			return 200, `{"studentSubmissions":[{"courseWorkId":"a","state":"RECLAIMED_BY_STUDENT"}]}`
		default:
			t.Fatalf("unexpected request: %v", r.URL)
			return 404, ""
		}
	})

	ctx := context.Background()
	c, err := New(ctx, &http.Client{Transport: api})
	if err != nil {
		t.Fatal(err)
	}
	courses, err := c.Courses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(courses) != 1 || courses[0] != (Course{ID: "42", Name: "French", URL: "https://example.org/course"}) {
		t.Fatalf("courses = %+v", courses)
	}
	got, err := c.Assignments(ctx, courses[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].SubmissionState != SubmissionReclaimed ||
		got[1].SubmissionState != SubmissionTurnedIn || got[2].SubmissionState != SubmissionUnknown {
		t.Fatalf("assignments with student states = %+v", got)
	}
	want := []Attachment{
		{Title: "Essay.pdf", URL: "https://example.org/pdf", DriveFileID: "pdf1"},
		{Title: "Notes", URL: "https://example.org/notes"},
	}
	if !slices.Equal(got[0].Attachments, want) {
		t.Fatalf("attachments = %+v, want %+v", got[0].Attachments, want)
	}
}

func TestAssignmentsEmptyCourseReturnsCompleteSnapshot(t *testing.T) {
	api := fakeAPI(func(r *http.Request) (int, string) {
		if r.URL.Path != "/v1/courses/42/courseWork" {
			t.Fatalf("unexpected request: %s", r.URL)
		}
		return 200, `{}`
	})
	ctx := context.Background()
	c, err := New(ctx, &http.Client{Transport: api})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Assignments(ctx, "42")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got %+v, %v, want a non-nil empty slice", got, err)
	}
}

func TestAssignmentsRejectsIncompleteSubmissionList(t *testing.T) {
	api := fakeAPI(func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/v1/courses/42/courseWork":
			return 200, `{"courseWork":[{"courseId":"42","id":"a"}]}`
		case "/v1/courses/42/courseWork/-/studentSubmissions":
			if r.URL.Query().Get("pageToken") == "" {
				return 200, `{"studentSubmissions":[{"courseWorkId":"a","state":"NEW"}],"nextPageToken":"more"}`
			}
		}
		return 503, `{"error":{"code":503,"message":"unavailable"}}`
	})
	ctx := context.Background()
	c, err := New(ctx, &http.Client{Transport: api})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Assignments(ctx, "42")
	var apiErr *googleapi.Error
	if got != nil || !errors.As(err, &apiErr) || apiErr.Code != 503 {
		t.Fatalf("got %+v, %v, want no partial data and a 503 error", got, err)
	}
}
