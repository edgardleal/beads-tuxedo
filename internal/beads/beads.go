// Package beads reads issues through the bd CLI.
package beads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode"
)

// Bead is one beads issue.
type Bead struct {
	ID          string       `json:"id"`
	Title       string       `json:"title"`
	Status      string       `json:"status"`
	Priority    int          `json:"priority"`
	Type        string       `json:"issue_type"`
	Assignee    string       `json:"assignee"`
	Description string       `json:"description"`
	Acceptance  string       `json:"acceptance_criteria"`
	Design      string       `json:"design"`
	Notes       string       `json:"notes"`
	CloseReason string       `json:"close_reason"`
	Labels      []string     `json:"labels"`
	Updated     time.Time    `json:"updated_at"`
	Deps        []Dependency `json:"dependencies"`
}

// Dependency is an edge from a bead to one it depends on.
type Dependency struct {
	ID   string `json:"depends_on_id"`
	Type string `json:"type"`
}

// Client runs bd in one project directory.
type Client struct{ Dir string }

// Fetch returns the beads found among ids; unknown ids are absent.
//
// It uses "bd list --id" because "bd show" costs about a second per id.
func (c Client) Fetch(ctx context.Context, ids []string) (map[string]Bead, error) {
	found := map[string]Bead{}
	if len(ids) == 0 {
		return found, nil
	}
	out, err := c.run(ctx, "list", "--id="+strings.Join(ids, ","), "--all", "--limit=0", "--json")
	if err != nil {
		return nil, err
	}
	var bs []Bead
	if err := json.Unmarshal(out, &bs); err != nil {
		return nil, fmt.Errorf("bd: JSON inesperado: %w", err)
	}
	for _, b := range bs {
		for _, s := range []*string{&b.Title, &b.Status, &b.Type, &b.Assignee, &b.Description, &b.Acceptance, &b.Design, &b.Notes, &b.CloseReason} {
			*s = clean(*s)
		}
		b.Title = strings.Trim(b.Title, `"`)
		found[b.ID] = b
	}
	return found, nil
}

// Categories maps each status name of the project to its bd category.
func (c Client) Categories(ctx context.Context) (map[string]string, error) {
	out, err := c.run(ctx, "statuses", "--json")
	if err != nil {
		return nil, err
	}
	type status struct{ Name, Category string }
	var r struct {
		BuiltIn []status `json:"built_in_statuses"`
		Custom  []status `json:"custom_statuses"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("bd: JSON inesperado: %w", err)
	}
	m := map[string]string{}
	for _, s := range append(r.BuiltIn, r.Custom...) {
		m[s.Name] = s.Category
	}
	return m, nil
}

func (c Client) run(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bd", append([]string{"--readonly"}, args...)...)
	cmd.Dir = c.Dir
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			line, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), "\n")
			return nil, fmt.Errorf("bd: %s", clean(line))
		}
		return nil, fmt.Errorf("bd: %w", err)
	}
	return out, nil
}

var icons = map[string]string{
	"open":        "⚪",
	"in_progress": "🔄",
	"blocked":     "🔴",
	"deferred":    "🧊",
	"closed":      "✅",
	"pinned":      "📌",
	"hooked":      "🤖",
}

var categoryIcons = map[string]string{"active": "⚪", "wip": "🔄", "frozen": "🧊", "done": "✅"}

// Icon returns a two-cell emoji for a status. Project-defined statuses fall
// back to their category.
func Icon(status string, categories map[string]string) string {
	if i, ok := icons[status]; ok {
		return i
	}
	if i, ok := categoryIcons[categories[status]]; ok {
		return i
	}
	return "🔹"
}

func clean(s string) string {
	s = strings.ReplaceAll(s, "\t", "  ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
