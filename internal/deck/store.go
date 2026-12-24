package deck

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/config"
)

// LayoutMode defines the workspace arrangement for a deck.
type LayoutMode string

const (
	LayoutDashboard LayoutMode = "dashboard"
	LayoutGrid      LayoutMode = "grid"
	LayoutMaster    LayoutMode = "master"
	LayoutFocus     LayoutMode = "focus"

	defaultDeckID   = "default"
	defaultDeckName = "Principal"
	decksFileName   = "decks.json"
)

// ErrNotFound is returned when a deck ID does not exist in the store.
var ErrNotFound = errors.New("deck not found")

// ProjectGroup organizes related workspace paths and worktrees inside a deck.
type ProjectGroup struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Path           string   `json:"path"`
	Color          string   `json:"color,omitempty"`
	DefaultProfile string   `json:"default_profile,omitempty"`
	WorktreeIDs    []string `json:"worktree_ids"`
	Collapsed      bool     `json:"collapsed"`
}

// Deck represents a persisted workspace preset.
type Deck struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Icon          string         `json:"icon,omitempty"`
	Layout        LayoutMode     `json:"layout"`
	EcoMode       bool           `json:"eco_mode"`
	SidecarOpen   bool           `json:"sidecar_open"`
	InspectorOpen bool           `json:"inspector_open"`
	Groups        []ProjectGroup `json:"groups"`
	UpdatedAt     time.Time      `json:"updated_at"`
}

// Store persists Decks atomically to a JSON file on disk.
type Store struct {
	path string
	mu   sync.Mutex
}

// NewStore creates a Store backed by the given file path.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// DefaultStore returns a Store persisted at <MULTIGRAVITY_HOME>/.multigravity/decks.json.
func DefaultStore() *Store {
	return NewStore(filepath.Join(config.GetMultigravityHome(), ".multigravity", decksFileName))
}

// List returns all saved decks. When the backing file does not yet exist,
// a default "Principal" deck is automatically seeded and persisted.
func (s *Store) List() ([]Deck, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	decks, err := s.loadOrSeedLocked()
	if err != nil {
		return nil, err
	}
	return cloneDecks(decks), nil
}

// Get returns a single deck by ID, or ErrNotFound if absent.
func (s *Store) Get(id string) (Deck, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return Deck{}, ErrNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	decks, err := s.loadOrSeedLocked()
	if err != nil {
		return Deck{}, err
	}
	for _, d := range decks {
		if d.ID == trimmed {
			return cloneDeck(d), nil
		}
	}
	return Deck{}, ErrNotFound
}

// Upsert creates or replaces a deck by ID and persists the store atomically.
func (s *Store) Upsert(d Deck) (Deck, error) {
	d.ID = strings.TrimSpace(d.ID)
	if d.ID == "" {
		return Deck{}, fmt.Errorf("deck id cannot be empty")
	}
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" {
		d.Name = d.ID
	}
	if d.Layout == "" {
		d.Layout = LayoutDashboard
	}
	if !isValidLayout(d.Layout) {
		return Deck{}, fmt.Errorf("invalid layout mode %q", d.Layout)
	}
	d = normalizeDeck(d)
	d.UpdatedAt = time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()

	decks, err := s.loadOrSeedLocked()
	if err != nil {
		return Deck{}, err
	}

	updated := false
	for i := range decks {
		if decks[i].ID == d.ID {
			decks[i] = cloneDeck(d)
			updated = true
			break
		}
	}
	if !updated {
		decks = append(decks, cloneDeck(d))
	}

	if err := s.saveLocked(decks); err != nil {
		return Deck{}, err
	}
	return cloneDeck(d), nil
}

// Delete removes the deck with the given ID and persists the store atomically.
func (s *Store) Delete(id string) error {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return ErrNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	decks, err := s.loadOrSeedLocked()
	if err != nil {
		return err
	}

	idx := -1
	for i := range decks {
		if decks[i].ID == trimmed {
			idx = i
			break
		}
	}
	if idx == -1 {
		return ErrNotFound
	}

	decks = append(decks[:idx], decks[idx+1:]...)
	return s.saveLocked(decks)
}

func (s *Store) loadOrSeedLocked() ([]Deck, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			seed := []Deck{defaultDeck()}
			if saveErr := s.saveLocked(seed); saveErr != nil {
				return nil, saveErr
			}
			return seed, nil
		}
		return nil, err
	}

	var decks []Deck
	if err := json.Unmarshal(data, &decks); err != nil {
		return nil, fmt.Errorf("failed to parse decks store %q: %w", s.path, err)
	}
	for i := range decks {
		decks[i] = normalizeDeck(decks[i])
	}
	return decks, nil
}

func (s *Store) saveLocked(decks []Deck) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("failed to create deck store directory: %w", err)
	}

	payload, err := json.MarshalIndent(decks, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	tmp, err := os.CreateTemp(dir, ".decks-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func defaultDeck() Deck {
	return Deck{
		ID:            defaultDeckID,
		Name:          defaultDeckName,
		Icon:          "layout-dashboard",
		Layout:        LayoutDashboard,
		EcoMode:       false,
		SidecarOpen:   true,
		InspectorOpen: false,
		Groups:        []ProjectGroup{},
		UpdatedAt:     time.Now().UTC(),
	}
}

func isValidLayout(l LayoutMode) bool {
	switch l {
	case LayoutDashboard, LayoutGrid, LayoutMaster, LayoutFocus:
		return true
	default:
		return false
	}
}

func normalizeDeck(d Deck) Deck {
	if d.Groups == nil {
		d.Groups = []ProjectGroup{}
	}
	for i := range d.Groups {
		if d.Groups[i].WorktreeIDs == nil {
			d.Groups[i].WorktreeIDs = []string{}
		}
	}
	return d
}

func cloneDeck(d Deck) Deck {
	out := d
	out.Groups = make([]ProjectGroup, len(d.Groups))
	for i, g := range d.Groups {
		gc := g
		gc.WorktreeIDs = make([]string, len(g.WorktreeIDs))
		copy(gc.WorktreeIDs, g.WorktreeIDs)
		out.Groups[i] = gc
	}
	return out
}

func cloneDecks(decks []Deck) []Deck {
	out := make([]Deck, len(decks))
	for i, d := range decks {
		out[i] = cloneDeck(d)
	}
	return out
}
