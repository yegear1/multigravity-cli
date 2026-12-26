package swarm

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

type MatchKind int

const (
	MatchTerm      MatchKind = 1
	MatchSymptom   MatchKind = 2
	MatchComponent MatchKind = 3
	MatchExplicit  MatchKind = 4
)
const (
	ScoreExplicit  = 1000
	ScoreComponent = 100
	ScoreSymptom   = 50
	ScoreTerm      = 5
)

type KnowledgeCard struct {
	ID, Title, Path, Severity, Body    string
	Tags, AffectedComponents, Symptoms []string
}
type KnowledgeMatch struct {
	Card  KnowledgeCard
	Score int
	Kind  MatchKind
}

func (m KnowledgeMatch) HighConfidence() bool { return m.Kind >= MatchComponent }

var cardID = regexp.MustCompile(`(?i)\bk-\d{3}\b`)
var backticks = regexp.MustCompile("`([^`\\n]+)`")

func scalar(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "\"") {
		if v, err := strconv.Unquote(s); err == nil {
			return v
		}
		return ""
	}
	if strings.HasPrefix(s, "'") {
		if len(s) < 2 || !strings.HasSuffix(s, "'") {
			return ""
		}
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	if i := strings.Index(s, " #"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
func LoadKnowledgeCards(repoRoot string) []KnowledgeCard {
	files, _ := filepath.Glob(filepath.Join(repoRoot, ".agent", "knowledge", "*.md"))
	sort.Strings(files)
	var cards []KnowledgeCard
	for _, file := range files {
		name := filepath.Base(file)
		if name == "000-schema.md" || name == "k-000-template.md" {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		lines := strings.Split(text, "\n")
		c := KnowledgeCard{Path: file}
		start := 0
		if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
			end := -1
			for i := 1; i < len(lines); i++ {
				if strings.TrimSpace(lines[i]) == "---" {
					end = i
					break
				}
			}
			if end < 0 {
				continue
			}
			start = end + 1
			key := ""
			for _, line := range lines[1:end] {
				t := strings.TrimSpace(line)
				if strings.HasPrefix(t, "- ") {
					v := scalar(strings.TrimSpace(t[2:]))
					if v == "" {
						continue
					}
					switch key {
					case "tags":
						c.Tags = append(c.Tags, v)
					case "affected_components":
						c.AffectedComponents = append(c.AffectedComponents, v)
					case "symptoms":
						c.Symptoms = append(c.Symptoms, v)
					}
					continue
				}
				k, v, ok := strings.Cut(t, ":")
				if !ok {
					key = ""
					continue
				}
				key = strings.TrimSpace(k)
				v = scalar(v)
				switch key {
				case "id":
					c.ID = v
				case "title":
					c.Title = v
				case "severity":
					c.Severity = v
				}
			}
		}
		c.Body = strings.Join(lines[start:], "\n")
		for _, line := range lines[start:] {
			if strings.HasPrefix(line, "# ") {
				h := strings.TrimSpace(line[2:])
				if c.Title == "" {
					c.Title = h
				}
				if c.ID == "" {
					c.ID = cardID.FindString(h)
				}
				break
			}
		}
		if c.ID == "" {
			c.ID = cardID.FindString(name)
		}
		c.ID = strings.ToLower(c.ID)
		if c.ID == "" {
			continue
		}
		if len(c.AffectedComponents) == 0 {
			for _, m := range backticks.FindAllStringSubmatch(c.Body, -1) {
				v := m[1]
				if strings.ContainsAny(v, "/.") && !strings.ContainsAny(v, " \t\n") && !strings.HasPrefix(v, "/") && !strings.Contains(v, "://") {
					c.AffectedComponents = append(c.AffectedComponents, v)
				}
			}
		}
		cards = append(cards, c)
	}
	return cards
}
func tokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, v := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		out[v] = true
	}
	return out
}
func SelectHighConfidenceCards(repoRoot string, paths, readRefs []string, brief string) []KnowledgeMatch {
	all := strings.Join(append(append([]string{brief}, paths...), readRefs...), " ")
	refs := map[string]bool{}
	for _, id := range cardID.FindAllString(all, -1) {
		refs[strings.ToLower(id)] = true
	}
	query := tokens(all)
	var matches []KnowledgeMatch
	for _, c := range LoadKnowledgeCards(repoRoot) {
		m := KnowledgeMatch{Card: c}
		if refs[strings.ToLower(c.ID)] {
			m.Score += ScoreExplicit
			m.Kind = MatchExplicit
		}
		component := false
		for _, a := range c.AffectedComponents {
			a = strings.TrimSuffix(filepath.ToSlash(a), "/")
			if a == "" {
				continue
			}
			for _, p := range paths {
				p = strings.TrimSuffix(filepath.ToSlash(p), "/")
				glob, _ := path.Match(a, p)
				if a == p || glob || strings.HasPrefix(p, a+"/") || strings.HasPrefix(a, p+"/") {
					component = true
					break
				}
			}
		}
		if component {
			m.Score += ScoreComponent
			if m.Kind < MatchComponent {
				m.Kind = MatchComponent
			}
		}
		for _, s := range c.Symptoms {
			if s != "" && strings.Contains(strings.ToLower(brief), strings.ToLower(s)) {
				m.Score += ScoreSymptom
				if m.Kind < MatchSymptom {
					m.Kind = MatchSymptom
				}
				break
			}
		}
		terms := tokens(strings.Join(c.Tags, " ") + " " + c.Title + " " + strings.TrimSuffix(filepath.Base(c.Path), filepath.Ext(c.Path)))
		for t := range terms {
			if query[t] {
				m.Score += ScoreTerm
				if m.Kind < MatchTerm {
					m.Kind = MatchTerm
				}
			}
		}
		if m.HighConfidence() {
			matches = append(matches, m)
		}
	}
	rank := func(s string) int {
		switch strings.ToLower(s) {
		case "critical":
			return 4
		case "high":
			return 3
		case "medium":
			return 2
		case "low":
			return 1
		}
		return 0
	}
	sort.Slice(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if rank(a.Card.Severity) != rank(b.Card.Severity) {
			return rank(a.Card.Severity) > rank(b.Card.Severity)
		}
		if a.Card.ID != b.Card.ID {
			return a.Card.ID < b.Card.ID
		}
		return a.Card.Path < b.Card.Path
	})
	return matches
}
func RenderKnowledgeSection(matches []KnowledgeMatch, maxBytes int) string {
	if len(matches) == 0 || maxBytes <= 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n[PROJECT KNOWLEDGE]\n")
	for _, m := range matches {
		b.WriteString("\n" + m.Card.ID + ": " + m.Card.Title + "\n")
		var selected strings.Builder
		active := false
		for _, line := range strings.Split(m.Card.Body, "\n") {
			if strings.HasPrefix(line, "## ") {
				h := strings.ToLower(strings.TrimSpace(line[3:]))
				active = strings.HasPrefix(h, "approved solution") || strings.HasPrefix(h, "what never to do") || strings.HasPrefix(h, "solução aprovada") || strings.HasPrefix(h, "o que nunca")
			}
			if active {
				selected.WriteString(line + "\n")
			}
		}
		if selected.Len() > 0 {
			b.WriteString(selected.String())
		} else {
			b.WriteString(headBytes(m.Card.Body, 1024))
			b.WriteByte('\n')
		}
	}
	return headBytes(b.String(), maxBytes)
}
