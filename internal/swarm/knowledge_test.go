package swarm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestKnowledgeSelection(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".agent", "knowledge")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"000-schema.md": "# [K-999] schema", "k-000-template.md": "# [K-000] template", "k-003-broken.md": "---\nid: k-003\n",
		"k-001-card.md": "---\nid: k-001\ntitle: network issue\nseverity: high\ntags:\n  - network\naffected_components:\n  - internal/swarm\n  - cmd/*.go\nsymptoms:\n  - connection lost\n---\n# Card\n",
		"k-002-card.md": "---\nid: k-002\ntitle: other\n---\n# Card\n",
	}
	for n, s := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(LoadKnowledgeCards(root)); got != 2 {
		t.Fatalf("cards = %d", got)
	}
	for _, tc := range []struct {
		name  string
		paths []string
		brief string
		want  int
	}{
		{"exact", []string{"internal/swarm"}, "", 1}, {"directory", []string{"internal/swarm/x.go"}, "", 1}, {"glob", []string{"cmd/main.go"}, "", 1}, {"terms", nil, "network issue", 0}, {"symptom", nil, "connection lost", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(SelectHighConfidenceCards(root, tc.paths, nil, tc.brief)); got != tc.want {
				t.Fatalf("got %d", got)
			}
		})
	}
	got := SelectHighConfidenceCards(root, []string{"internal/swarm"}, nil, "K-002 network")
	if len(got) != 2 || got[0].Card.ID != "k-002" {
		t.Fatalf("ranking: %+v", got)
	}
}
func TestKnowledgeRender(t *testing.T) {
	for _, tc := range []struct{ body, want string }{{"## Approved Solution\nfix\n## What NEVER to Do\navoid\n## Other\nhidden", "fix\n## What NEVER to Do\navoid"}, {"## Solução Aprovada\ncorreção\n## O que NUNCA fazer\nevite", "correção\n## O que NUNCA fazer\nevite"}} {
		m := []KnowledgeMatch{{Card: KnowledgeCard{ID: "k-001", Body: tc.body}}}
		got := RenderKnowledgeSection(m, 1000)
		if !strings.Contains(got, tc.want) || strings.Contains(got, "hidden") {
			t.Fatal(got)
		}
		for n := 1; n < len(got); n++ {
			s := RenderKnowledgeSection(m, n)
			if len(s) > n || !utf8.ValidString(s) {
				t.Fatalf("limit %d: %q", n, s)
			}
		}
	}
	if RenderKnowledgeSection(nil, 100) != "" || RenderKnowledgeSection([]KnowledgeMatch{{}}, 0) != "" {
		t.Fatal("expected empty")
	}
}
