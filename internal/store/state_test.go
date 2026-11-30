package store

import (
	"context"
	"slices"
	"testing"
)

func TestEveningMessagePages(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	// An upgrade must still read the scalar value written by older versions.
	if err := s.set(ctx, keyEveningMessageID, "4242"); err != nil {
		t.Fatal(err)
	}
	if ids, err := s.EveningMessageIDs(ctx); err != nil || !slices.Equal(ids, []int64{4242}) {
		t.Fatalf("legacy evening message = %v, %v", ids, err)
	}
	for _, want := range [][]int64{{11, 12, 13}, {99}, nil} {
		if err := s.SetEveningMessageIDs(ctx, want); err != nil {
			t.Fatal(err)
		}
		if got, err := s.EveningMessageIDs(ctx); err != nil || !slices.Equal(got, want) {
			t.Fatalf("stored pages = %v, %v; want %v", got, err, want)
		}
	}
	if err := s.set(ctx, keyEveningMessageID, "[broken"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EveningMessageIDs(ctx); err == nil {
		t.Fatal("malformed stored pages were accepted")
	}
}
