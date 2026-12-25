package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edgardleal/beads-tuxedo/internal/beads"
	"github.com/edgardleal/beads-tuxedo/internal/tasks"
)

func TestCommandCarriesTaskAndBeads(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	task := tasks.Task{N: 7, Raw: "(A) pagar $(rm -rf x) `y` src:a-1 src:a-2", BeadIDs: []string{"a-1", "a-2"}}
	cmd, err := Claude.Command("/proj", task, map[string]beads.Bead{"a-1": {ID: "a-1", Status: "blocked", Title: "Pagar"}})
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Dir != "/proj" || len(cmd.Args) != 2 {
		t.Fatalf("dir %q args %q", cmd.Dir, cmd.Args)
	}
	for _, want := range []string{task.Raw, "a-1 [blocked, P0] Pagar", "a-2 (não carregado)", "bd show a-1 a-2"} {
		if !strings.Contains(cmd.Args[1], want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if _, err := OpenCode.Command("/proj", task, nil); err == nil {
		t.Error("missing binary must be an error")
	}
}
