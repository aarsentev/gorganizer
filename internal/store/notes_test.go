package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNoteLifecycle(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 9, 29, 10, 0, 0, 0, time.UTC)

	bulb, err := s.CreateNote(ctx, "buy a light bulb", now)
	if err != nil {
		t.Fatal(err)
	}
	call, _ := s.CreateNote(ctx, "call about the meter", now.Add(time.Minute))
	idea, _ := s.CreateNote(ctx, "idea: CSV export", now.Add(2*time.Minute))

	got, err := s.Note(ctx, call)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "call about the meter" || !got.At.Equal(now.Add(time.Minute)) || got.Done {
		t.Fatalf("note = %+v", got)
	}

	if ids, _ := s.OpenNoteIDs(ctx); !sameIDs(ids, []int64{bulb, call, idea}) {
		t.Fatalf("open = %v, want all three oldest first", ids)
	}

	if err := s.SetNoteDone(ctx, call, true); err != nil {
		t.Fatal(err)
	}
	if ids, _ := s.OpenNoteIDs(ctx); !sameIDs(ids, []int64{bulb, idea}) {
		t.Fatalf("open = %v, a handled note must leave the inbox", ids)
	}
	if got, _ := s.Note(ctx, call); !got.Done {
		t.Fatal("handled note is not marked done")
	}

	// Pressed by mistake: the note comes back to its place.
	if err := s.SetNoteDone(ctx, call, false); err != nil {
		t.Fatal(err)
	}
	if ids, _ := s.OpenNoteIDs(ctx); !sameIDs(ids, []int64{bulb, call, idea}) {
		t.Fatalf("open = %v after undo", ids)
	}
}

func TestMissingNote(t *testing.T) {
	ctx := context.Background()
	s := open(t)

	if _, err := s.Note(ctx, 7); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Note err = %v, want ErrNotFound", err)
	}
	if err := s.SetNoteDone(ctx, 7, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetNoteDone err = %v, want ErrNotFound", err)
	}
	if ids, err := s.OpenNoteIDs(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("open = %v, %v; want empty", ids, err)
	}
}

func TestSearchNoteIDs(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	texts := []string{
		strings.Repeat("details\n", 100) + "Passport 42",
		"Rendez-vous à l’ÉCOLE",
		"СЕРЫЙ ЁЖИК",
		"discount 20%_off",
		"PASSPORT renewal",
		"Passport copy",
		"An unrelated note",
	}
	for _, text := range texts {
		if _, err := s.CreateNote(ctx, text, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetNoteDone(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query string
		maxID int64
		ids   []int64
	}{
		{"passport", 5, []int64{5, 1}}, // Later captures must not shift old pages.
		{"passport", 6, []int64{6, 5, 1}},
		{"  pAsSpOrT  ", 0, []int64{6, 5, 1}},
		{"passport 42", 0, []int64{1}}, // Full text of a handled note.
		{"école", 0, []int64{2}},
		{"école", 1, nil},
		{"ёЖиК", 0, []int64{3}},
		{"%_", 0, []int64{4}}, // SQL wildcards are literal text.
		{"' OR 1=1 --", 0, nil},
		{"missing", 0, nil},
		{" \n\t", 0, nil},
	} {
		t.Run(tc.query, func(t *testing.T) {
			ids, err := s.SearchNoteIDs(ctx, tc.query, tc.maxID)
			if err != nil || !sameIDs(ids, tc.ids) {
				t.Fatalf("notes = %v, err = %v; want %v", ids, err, tc.ids)
			}
		})
	}
}
