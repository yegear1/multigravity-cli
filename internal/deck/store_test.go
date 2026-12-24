package deck

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestStore_AutoSeedsDefaultDeck(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".multigravity", "decks.json")
	store := NewStore(path)

	decks, err := store.List()
	if err != nil {
		t.Fatalf("List() failed: %v", err)
	}
	if len(decks) != 1 {
		t.Fatalf("expected 1 auto-seeded deck, got %d", len(decks))
	}
	d := decks[0]
	if d.ID != "default" || d.Name != "Principal" || d.Layout != LayoutDashboard {
		t.Fatalf("unexpected default deck: %+v", d)
	}
	if d.Groups == nil {
		t.Fatalf("expected non-nil empty Groups slice")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected decks.json to be persisted: %v", err)
	}

	got, err := store.Get("default")
	if err != nil {
		t.Fatalf("Get(default) failed: %v", err)
	}
	if got.Name != "Principal" {
		t.Fatalf("unexpected name: %q", got.Name)
	}
}

func TestStore_UpsertGetDeleteLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "decks.json")
	store := NewStore(path)

	created, err := store.Upsert(Deck{
		ID:            "backend",
		Name:          "Backend Squad",
		Icon:          "server",
		Layout:        LayoutMaster,
		EcoMode:       true,
		SidecarOpen:   true,
		InspectorOpen: true,
		Groups: []ProjectGroup{
			{
				ID:             "grp-1",
				Name:           "API",
				Path:           "/work/api",
				Color:          "#3b82f6",
				DefaultProfile: "yegear1",
				WorktreeIDs:    []string{"wt-1", "wt-2"},
				Collapsed:      false,
			},
		},
	})
	if err != nil {
		t.Fatalf("Upsert create failed: %v", err)
	}
	if created.UpdatedAt.IsZero() {
		t.Fatalf("expected UpdatedAt to be populated")
	}

	// Mutating returned value must not corrupt stored state.
	created.Groups[0].WorktreeIDs[0] = "mutated"

	fetched, err := store.Get("backend")
	if err != nil {
		t.Fatalf("Get(backend) failed: %v", err)
	}
	if fetched.Layout != LayoutMaster || !fetched.EcoMode || fetched.Groups[0].WorktreeIDs[0] != "wt-1" {
		t.Fatalf("unexpected fetched deck: %+v", fetched)
	}

	// Update existing deck.
	updated, err := store.Upsert(Deck{
		ID:     "backend",
		Name:   "Backend Updated",
		Layout: LayoutFocus,
	})
	if err != nil {
		t.Fatalf("Upsert update failed: %v", err)
	}
	if updated.Name != "Backend Updated" || updated.Layout != LayoutFocus {
		t.Fatalf("unexpected updated deck: %+v", updated)
	}
	if updated.Groups == nil {
		t.Fatalf("expected Groups to be normalized to non-nil slice")
	}

	decks, err := store.List()
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(decks) != 2 {
		t.Fatalf("expected 2 decks (default + backend), got %d", len(decks))
	}

	// Delete deck.
	if err := store.Delete("backend"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := store.Get("backend"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	if err := store.Delete("backend"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}
}

func TestStore_ValidationAndDefaultStorePath(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("MULTIGRAVITY_HOME", tmpHome)

	ds := DefaultStore()
	wantPath := filepath.Join(tmpHome, ".multigravity", "decks.json")
	if ds.path != wantPath {
		t.Fatalf("DefaultStore path mismatch: want %q, got %q", wantPath, ds.path)
	}

	if _, err := ds.Upsert(Deck{ID: "   "}); err == nil {
		t.Errorf("expected error for empty deck id")
	}
	if _, err := ds.Upsert(Deck{ID: "bad-layout", Layout: LayoutMode("spiral")}); err == nil {
		t.Errorf("expected error for invalid layout mode")
	}
	if _, err := ds.Get("missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for missing id, got %v", err)
	}
}

func TestStore_ConcurrentUpserts(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "decks.json"))

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := "deck-" + string(rune('a'+idx))
			if _, err := store.Upsert(Deck{ID: id, Name: id, Layout: LayoutGrid}); err != nil {
				t.Errorf("concurrent Upsert(%s) failed: %v", id, err)
			}
		}(i)
	}
	wg.Wait()

	decks, err := store.List()
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	// 1 seeded default + 20 upserted decks
	if len(decks) != 21 {
		t.Fatalf("expected 21 decks after concurrent upserts, got %d", len(decks))
	}
}
