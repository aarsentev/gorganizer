package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func taskIDs(tasks []Task) []int64 {
	var out []int64
	for _, t := range tasks {
		out = append(out, t.ID)
	}
	return out
}

func sameIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestTaskLifecycle(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 9, 29, 10, 0, 0, 0, time.UTC)

	part, err := s.CreateTask(ctx, "Pick up the part", now.Add(6*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	call, _ := s.CreateTask(ctx, "Call the bank", now.Add(time.Hour), now)
	later, _ := s.CreateTask(ctx, "Renew passport", now.Add(48*time.Hour), now)

	got, err := s.Task(ctx, part)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Pick up the part" || !got.Remind.Equal(now.Add(6*time.Hour)) || got.Status != TaskOpen || got.Reminded {
		t.Fatalf("task = %+v", got)
	}

	if due, _ := s.DueTasks(ctx, now.Add(time.Hour)); !sameIDs(taskIDs(due), []int64{call}) {
		t.Fatalf("due at +1h = %v, want [%d]", taskIDs(due), call)
	}
	if err := s.MarkTaskReminded(ctx, call, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if due, _ := s.DueTasks(ctx, now.Add(6*time.Hour)); !sameIDs(taskIDs(due), []int64{part}) {
		t.Fatalf("due at +6h = %v, a reminded task must not come back", taskIDs(due))
	}

	// "In an hour": a new time arms the reminder again.
	if err := s.RescheduleTask(ctx, call, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if due, _ := s.DueTasks(ctx, now.Add(2*time.Hour)); !sameIDs(taskIDs(due), []int64{call}) {
		t.Fatalf("due after reschedule = %v", taskIDs(due))
	}

	if open, _ := s.OpenTasksBefore(ctx, now.Add(24*time.Hour)); !sameIDs(taskIDs(open), []int64{call, part}) {
		t.Fatalf("open today = %v, want [%d %d] without %d", taskIDs(open), call, part, later)
	}
	if err := s.SetTaskStatus(ctx, part, TaskDone); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTaskStatus(ctx, call, TaskCancelled); err != nil {
		t.Fatal(err)
	}
	if open, _ := s.OpenTasksBefore(ctx, now.Add(24*time.Hour)); len(open) != 0 {
		t.Fatalf("open after closing = %v", taskIDs(open))
	}
	if due, _ := s.DueTasks(ctx, now.Add(72*time.Hour)); !sameIDs(taskIDs(due), []int64{later}) {
		t.Fatalf("closed tasks must never be due, got %v", taskIDs(due))
	}
}

// A reschedule that lands while the old reminder is being sent must not be disarmed by it.
func TestMarkRemindedAfterReschedule(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 9, 29, 10, 0, 0, 0, time.UTC)
	id, _ := s.CreateTask(ctx, "Call the bank", now, now)

	if err := s.RescheduleTask(ctx, id, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkTaskReminded(ctx, id, now); err != nil {
		t.Fatal(err)
	}
	if due, _ := s.DueTasks(ctx, now.Add(time.Hour)); !sameIDs(taskIDs(due), []int64{id}) {
		t.Fatalf("due at the new time = %v, want [%d]", taskIDs(due), id)
	}
}

func TestOpenTasksDue(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 9, 29, 19, 0, 0, 0, time.UTC)
	reminded, _ := s.CreateTask(ctx, "Reminded earlier", now.Add(-time.Hour), now)
	s.MarkTaskReminded(ctx, reminded, now.Add(-time.Hour))
	dueNow, _ := s.CreateTask(ctx, "Due this very second", now, now)
	s.CreateTask(ctx, "Still ahead", now.Add(time.Second), now)

	if got, _ := s.OpenTasksDue(ctx, now); !sameIDs(taskIDs(got), []int64{reminded, dueNow}) {
		t.Fatalf("due = %v, want [%d %d]", taskIDs(got), reminded, dueNow)
	}
}

func TestOpenTasks(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	future, _ := s.CreateTask(ctx, "Future", now.Add(48*time.Hour), now)
	overdue, _ := s.CreateTask(ctx, "Already reminded", now.Add(-time.Hour), now)
	sameTime, _ := s.CreateTask(ctx, "Same future time", now.Add(48*time.Hour), now)
	if err := s.MarkTaskReminded(ctx, overdue, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{TaskDone, TaskCancelled} {
		id, err := s.CreateTask(ctx, status, now, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetTaskStatus(ctx, id, status); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.OpenTasks(ctx)
	if err != nil || !sameIDs(taskIDs(got), []int64{overdue, future, sameTime}) {
		t.Fatalf("OpenTasks = %v, %v", taskIDs(got), err)
	}
	if !got[0].Reminded {
		t.Fatal("listing tasks changed the reminder state")
	}
}

func TestDisarmDueTasks(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 9, 29, 19, 0, 0, 0, time.UTC)
	due, _ := s.CreateTask(ctx, "Due", now.Add(-time.Hour), now)
	ahead, _ := s.CreateTask(ctx, "Still ahead", now.Add(time.Hour), now)
	closed, _ := s.CreateTask(ctx, "Closed", now.Add(-time.Hour), now)
	s.SetTaskStatus(ctx, closed, TaskDone)

	if err := s.DisarmDueTasks(ctx, now); err != nil {
		t.Fatal(err)
	}

	if got, _ := s.DueTasks(ctx, now.Add(2*time.Hour)); !sameIDs(taskIDs(got), []int64{ahead}) {
		t.Fatalf("due later = %v, want only [%d]: the due one is disarmed", taskIDs(got), ahead)
	}
	// Disarmed is not closed: the day review still sees it.
	if got, _ := s.OpenTasksDue(ctx, now); !sameIDs(taskIDs(got), []int64{due}) {
		t.Fatalf("open and due = %v, want [%d]", taskIDs(got), due)
	}
}

func TestMissingTask(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	if _, err := s.Task(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Task(99) err = %v, want ErrNotFound", err)
	}
	if err := s.SetTaskStatus(ctx, 99, TaskDone); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetTaskStatus(99) err = %v, want ErrNotFound", err)
	}
}

func TestOpenTaskCount(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 9, 29, 10, 0, 0, 0, time.UTC)
	for _, title := range []string{"Call mom", "Pick up the part", "Renew passport"} {
		if _, err := s.CreateTask(ctx, title, now.Add(48*time.Hour), now); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetTaskStatus(ctx, 2, "done"); err != nil {
		t.Fatal(err)
	}

	// Open whenever due: the two left count even though both are days ahead.
	if n, err := s.OpenTaskCount(ctx); err != nil || n != 2 {
		t.Fatalf("OpenTaskCount = %d, %v; want 2", n, err)
	}
}
