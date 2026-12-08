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

func TestSearchNotes(t *testing.T) {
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
		limit int
		ids   []int64
		total int
	}{
		{"passport", 2, []int64{6, 5}, 3},
		{"  pAsSpOrT  ", 5, []int64{6, 5, 1}, 3},
		{"passport 42", 5, []int64{1}, 1}, // Full text of a handled note.
		{"école", 5, []int64{2}, 1},
		{"ёЖиК", 5, []int64{3}, 1},
		{"%_", 5, []int64{4}, 1}, // SQL wildcards are literal text.
		{"' OR 1=1 --", 5, nil, 0},
		{"missing", 5, nil, 0},
		{" \n\t", 5, nil, 0},
	} {
		t.Run(tc.query, func(t *testing.T) {
			notes, total, err := s.SearchNotes(ctx, tc.query, tc.limit)
			if err != nil || total != tc.total {
				t.Fatalf("total = %d, err = %v; want %d", total, err, tc.total)
			}
			var ids []int64
			for _, note := range notes {
				ids = append(ids, note.ID)
				if note.Text != texts[note.ID-1] || !note.At.Equal(now) || note.Done != (note.ID == 1) {
					t.Fatalf("search changed note data: %+v", note)
				}
			}
			if !sameIDs(ids, tc.ids) {
				t.Fatalf("notes = %v, want %v", ids, tc.ids)
			}
		})
	}
	if _, _, err := s.SearchNotes(ctx, "passport", 0); err == nil {
		t.Fatal("accepted a zero limit")
	}
}
