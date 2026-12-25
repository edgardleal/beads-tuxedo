package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/edgardleal/beads-tuxedo/internal/term"
)

// app drives the real binary inside the emulator, with fake external tools.
type app struct {
	*testing.T
	term *term.Terminal
	dir  string
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

const (
	openTasks = `[{"n":1,"raw":"(A) 2026-01-01 Primeira src:a-1","done":false,"priority":"A"},{"n":2,"raw":"Segunda src:a-2 src:a-404","done":false},{"n":3,"raw":"Terceira","done":false}]`
	doneTasks = `[{"n":1,"raw":"x 2026-01-02 2026-01-01 Primeira src:a-1","done":true,"completed":"2026-01-02"},{"n":2,"raw":"Segunda src:a-2 src:a-404","done":false},{"n":3,"raw":"Terceira","done":false}]`
	beadsOpen = `[{"id":"a-1","title":"Bead um","status":"open","priority":1,"description":"Descricao do bead"},{"id":"a-2","title":"Bead dois","status":"revisao"}]`
)

func startApp(t *testing.T, w, h int) *app {
	t.Helper()
	tmp := t.TempDir()
	bin, dir := filepath.Join(tmp, "bin"), filepath.Join(tmp, "proj")
	for _, d := range []string{bin, dir} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(tmp, "beads-tuxedo")
	if out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	write(t, filepath.Join(dir, "todo.txt"), openTasks)
	write(t, filepath.Join(dir, "beads.json"), beadsOpen)
	write(t, filepath.Join(bin, "tuxedo"), "#!/bin/sh\ncat todo.txt\n")
	write(t, filepath.Join(bin, "bd"), `#!/bin/sh
case "$*" in
*statuses*) echo '{"built_in_statuses":[],"custom_statuses":[{"name":"revisao","category":"wip"}]}';;
*) cat beads.json;;
esac
`)
	write(t, filepath.Join(bin, "claude"), `#!/bin/sh
echo "$1" | grep -q 'Primeira src:a-1' && echo CONTEXTO-OK
read cmd; echo "li $cmd"
sed 's/"open"/"closed"/' beads.json > b.tmp && mv b.tmp beads.json
printf '%s' '`+doneTasks+`' > t.tmp && mv t.tmp todo.txt
read fim
`)
	cmd := exec.Command(exe, dir)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	tm, err := term.Start(cmd, w, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tm.Close)
	return &app{t, tm, dir}
}

func (a *app) screen() string { return ansi.Strip(strings.Join(a.term.Lines(), "\n")) }

func (a *app) wait(pattern string) {
	a.Helper()
	re := regexp.MustCompile(pattern)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if re.MatchString(a.screen()) {
			return
		}
	}
	a.Fatalf("screen never matched %q:\n%s", pattern, a.screen())
}

func (a *app) press(s string) {
	for _, r := range s {
		a.term.Key(uv.Key{Code: r, Text: string(r)})
	}
}

func TestHarnessChangesReachTheList(t *testing.T) {
	a := startApp(t, 140, 20)
	a.wait(`⚪ +\[ \] \(A\) Primeira`)
	a.wait(`🔄❓ \[ \] +Segunda`) // custom status by category, unknown bead

	a.term.Key(uv.Key{Code: uv.KeyEnter})
	a.wait(`Descricao do bead`)

	a.press("c")
	a.wait(`CONTEXTO-OK`)
	a.press("qj") // goes to the harness, not to the list
	a.term.Key(uv.Key{Code: uv.KeyEnter})
	a.wait(`li qj`)
	a.wait(`✅ +\[x\] +Primeira`) // the task and its bead, with no key pressed

	a.term.Key(uv.Key{Code: uv.KeyTab})
	a.press("q")
	a.wait(`Sair e encerrar`)
	a.press("n")
	a.wait(`j/k move|a-1: open → ✅ closed`)
	a.press("qs")
	select {
	case <-a.term.Done():
	case <-time.After(5 * time.Second):
		t.Fatalf("did not quit:\n%s", a.screen())
	}
}

func TestFilterAndNarrowWindow(t *testing.T) {
	a := startApp(t, 60, 12)
	a.wait(`Terceira`)
	a.press("/terc")
	a.term.Key(uv.Key{Code: uv.KeyEnter})
	a.wait(`filtro: terc`)
	if strings.Contains(a.screen(), "Segunda") {
		t.Errorf("filter kept other tasks:\n%s", a.screen())
	}
	a.term.Key(uv.Key{Code: uv.KeyEnter})
	a.wait(`Sem bead vinculado`)
	a.term.Resize(130, 12)
	a.wait(`Terceira.*│ todo.txt · linha 3`)
}
