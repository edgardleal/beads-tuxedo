package beads

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeBD(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bd"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

func TestFetch(t *testing.T) {
	fakeBD(t, `case "$*" in *"list --id=a-1,a-2 --all"*) ;; *) echo "args: $*" >&2; exit 1;; esac
echo '[{"id":"a-1","title":"T","status":"open","priority":1,"dependencies":[{"depends_on_id":"a-0","type":"blocks"}]}]'`)
	got, err := Client{t.TempDir()}.Fetch(context.Background(), []string{"a-1", "a-2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["a-1"].Status != "open" || got["a-1"].Deps[0].ID != "a-0" {
		t.Errorf("got %+v", got)
	}
}

func TestFetchReportsFirstErrorLine(t *testing.T) {
	fakeBD(t, `printf 'Error: no beads database found\nHint: x\n' >&2; exit 1`)
	_, err := Client{t.TempDir()}.Fetch(context.Background(), []string{"a-1"})
	if err == nil || !strings.HasSuffix(err.Error(), "database found") {
		t.Errorf("err = %v", err)
	}
}

func TestIconFallsBackToCategory(t *testing.T) {
	c := map[string]string{"review": "wip", "backlog": "unspecified"}
	for status, want := range map[string]string{"closed": "✅", "review": "🔄", "backlog": "🔹", "nope": "🔹"} {
		if got := Icon(status, c); got != want {
			t.Errorf("Icon(%s) = %s, want %s", status, got, want)
		}
	}
}
