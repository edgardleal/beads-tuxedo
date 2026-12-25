// Package tasks reads a project's todo.txt through the tuxedo CLI.
package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// FileName is the todo file looked up in the project directory.
const FileName = "todo.txt"

// Task is one todo.txt line.
type Task struct {
	N        int      `json:"n"` // 1-based file line; shifts when the file changes
	Raw      string   `json:"raw"`
	Done     bool     `json:"done"`
	Priority string   `json:"priority"`
	Created  string   `json:"created"`
	Finished string   `json:"completed"`
	Projects []string `json:"projects"`
	Contexts []string `json:"contexts"`
	Due      string   `json:"due"`
	Start    string   `json:"t"` // threshold date: not actionable before it

	BeadIDs []string `json:"-"`
	Text    string   `json:"-"` // description without the metadata shown elsewhere
}

// Load lists every task in dir's todo.txt, done ones included.
func Load(ctx context.Context, dir string) ([]Task, error) {
	// Without this check tuxedo would silently list its bundled sample file.
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tuxedo", "list", "--json")
	cmd.Dir = dir // ./todo.txt wins over TODO_FILE and TODO_DIR
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("tuxedo: %s", strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("tuxedo: %w", err)
	}
	return parse(out)
}

func parse(data []byte) ([]Task, error) {
	var ts []Task
	if err := json.Unmarshal(data, &ts); err != nil {
		return nil, fmt.Errorf("tuxedo: JSON inesperado: %w", err)
	}
	for i := range ts {
		ts[i].Raw = clean(ts[i].Raw)
		ts[i].BeadIDs = beadIDs(ts[i].Raw)
		ts[i].Text = text(ts[i].Raw)
	}
	return ts, nil
}

// beadIDs returns the ids in the line's src: tags, in order and deduplicated.
func beadIDs(raw string) []string {
	var ids []string
	for _, w := range strings.Fields(raw) {
		v, ok := strings.CutPrefix(w, "src:")
		if !ok {
			continue
		}
		// bd takes comma-separated ids, so a comma can never be part of one.
		for _, id := range strings.Split(v, ",") {
			if id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

var head = regexp.MustCompile(`^(x )?(\([A-Z]\) )?(\d{4}-\d{2}-\d{2} ){0,2}`)

func text(raw string) string {
	var keep []string
	for _, w := range strings.Fields(head.ReplaceAllString(raw, "")) {
		if strings.HasPrefix(w, "src:") || strings.HasPrefix(w, "due:") || strings.HasPrefix(w, "t:") {
			continue
		}
		keep = append(keep, w)
	}
	return strings.Join(keep, " ")
}

// clean drops control characters, which would otherwise reach the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// Sort puts open tasks first, by priority, then done ones, newest first.
func Sort(ts []Task) {
	slices.SortStableFunc(ts, func(a, b Task) int {
		if a.Done != b.Done {
			if a.Done {
				return 1
			}
			return -1
		}
		if a.Done {
			if c := strings.Compare(b.Finished, a.Finished); c != 0 {
				return c
			}
			return a.N - b.N
		}
		if c := strings.Compare(rank(a), rank(b)); c != 0 {
			return c
		}
		return a.N - b.N
	})
}

func rank(t Task) string {
	if t.Priority == "" {
		return "~" // after Z
	}
	return t.Priority
}

// Find locates old in a freshly loaded list, after its line may have been
// edited or moved. It returns -1 when the task is gone.
func Find(ts []Task, old Task) int {
	match := []func(Task) bool{
		func(t Task) bool { return t.Raw == old.Raw },
		func(t Task) bool { return t.Text == old.Text && slices.Equal(t.BeadIDs, old.BeadIDs) },
		func(t Task) bool { return len(old.BeadIDs) > 0 && slices.Equal(t.BeadIDs, old.BeadIDs) },
		func(t Task) bool { return t.N == old.N && t.Created == old.Created && t.Text != "" },
	}
	for _, f := range match {
		if i := slices.IndexFunc(ts, f); i >= 0 {
			return i
		}
	}
	return -1
}
