package classroom

import (
	"testing"
	"time"

	classroomapi "google.golang.org/api/classroom/v1"
)

func TestParseDeadline(t *testing.T) {
	day := &classroomapi.Date{Year: 2028, Month: 2, Day: 29}
	cases := []struct {
		name    string
		date    *classroomapi.Date
		clock   *classroomapi.TimeOfDay
		want    string
		wantErr bool
	}{
		{name: "no deadline"},
		{
			name: "date without time defaults to end of day",
			date: day,
			want: "2028-02-29T23:59:00Z",
		},
		{
			name:  "midnight on a leap day",
			date:  day,
			clock: &classroomapi.TimeOfDay{},
			want:  "2028-02-29T00:00:00Z",
		},
		{
			name:  "fractional seconds",
			date:  day,
			clock: &classroomapi.TimeOfDay{Hours: 17, Minutes: 30, Seconds: 15, Nanos: 250000000},
			want:  "2028-02-29T17:30:15.25Z",
		},
		{
			name:    "time without a date",
			clock:   &classroomapi.TimeOfDay{Hours: 12},
			wantErr: true,
		},
		{
			name:    "February 29 in a non-leap year",
			date:    &classroomapi.Date{Year: 2027, Month: 2, Day: 29},
			clock:   &classroomapi.TimeOfDay{Hours: 12},
			wantErr: true,
		},
		{
			name:    "invalid minute",
			date:    day,
			clock:   &classroomapi.TimeOfDay{Hours: 17, Minutes: 60},
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseDeadline(tc.date, tc.clock)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("got %v, want an error", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if got != nil {
					t.Fatalf("got %v, want no deadline", got)
				}
				return
			}
			if got == nil || got.Location() != time.UTC || got.Format(time.RFC3339Nano) != tc.want {
				t.Fatalf("got %v, want %s in UTC", got, tc.want)
			}
		})
	}
}

func TestNeedsSubmission(t *testing.T) {
	for state, want := range map[SubmissionState]bool{
		SubmissionNew: true, SubmissionCreated: true, SubmissionReclaimed: true,
		SubmissionTurnedIn: false, SubmissionReturned: false, SubmissionUnknown: false,
	} {
		a := Assignment{SubmissionState: state}
		if got := a.NeedsSubmission(); got != want {
			t.Errorf("state %q: NeedsSubmission() = %v, want %v", state, got, want)
		}
	}
}

func TestFromCourseWork(t *testing.T) {
	item := &classroomapi.CourseWork{
		CourseId: "42", Id: "17", Title: "Reading assignment",
		AlternateLink: "https://classroom.google.com/c/42/a/17/details",
	}

	t.Run("assignment without a deadline", func(t *testing.T) {
		got, err := FromCourseWork(item)
		if err != nil {
			t.Fatal(err)
		}
		if got.CourseID != "42" || got.ID != "17" || got.Title != item.Title || got.URL != item.AlternateLink {
			t.Fatalf("unexpected assignment details: %+v", got)
		}
		if got.DueAt != nil {
			t.Fatalf("got deadline %v, want no deadline", got.DueAt)
		}
	})

	t.Run("assignment with a deadline", func(t *testing.T) {
		work := *item
		work.DueDate = &classroomapi.Date{Year: 2027, Month: 1, Day: 5}
		work.DueTime = &classroomapi.TimeOfDay{Hours: 15, Minutes: 59}
		got, err := FromCourseWork(&work)
		if err != nil {
			t.Fatal(err)
		}
		want := time.Date(2027, 1, 5, 15, 59, 0, 0, time.UTC)
		if got.DueAt == nil || !got.DueAt.Equal(want) {
			t.Fatalf("got deadline %v, want %v", got.DueAt, want)
		}
	})

	t.Run("invalid deadline", func(t *testing.T) {
		work := *item
		work.DueTime = &classroomapi.TimeOfDay{Hours: 9}
		if _, err := FromCourseWork(&work); err == nil {
			t.Fatal("accepted a deadline without a date")
		}
	})

	t.Run("nil item", func(t *testing.T) {
		if _, err := FromCourseWork(nil); err == nil {
			t.Fatal("accepted a nil coursework item")
		}
	})
}
