package term

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func start(t *testing.T, script string) *Terminal {
	t.Helper()
	tm, err := Start(exec.Command("sh", "-c", script), 40, 6, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tm.Close)
	return tm
}

func screen(tm *Terminal) string { return ansi.Strip(strings.Join(tm.Lines(), "\n")) }

func waitFor(t *testing.T, tm *Terminal, want string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if strings.Contains(screen(tm), want) {
			return
		}
	}
	t.Fatalf("screen never showed %q:\n%s", want, screen(tm))
}

func typeText(tm *Terminal, s string) {
	for _, r := range s {
		tm.Key(uv.Key{Code: r, Text: string(r)})
	}
}

func TestInputColorsAndExitCode(t *testing.T) {
	tm := start(t, `printf '\033[31mnome?\033[0m '; read n; echo "oi $n"; exit 3`)
	waitFor(t, tm, "nome?")
	if !strings.Contains(strings.Join(tm.Lines(), ""), "\x1b[31m") {
		t.Error("color was lost")
	}
	typeText(tm, "Zé!")
	tm.Key(uv.Key{Code: uv.KeyEnter, Mod: uv.ModCapsLock})
	waitFor(t, tm, "oi Zé!")
	<-tm.Done()
	if tm.ExitCode() != 3 {
		t.Errorf("code = %d, want 3", tm.ExitCode())
	}
	typeText(tm, "x") // must not block after exit
}

func TestResizeReachesProgram(t *testing.T) {
	tm := start(t, `trap 'stty size' WINCH; echo pronto; while :; do sleep 0.05; done`)
	waitFor(t, tm, "pronto")
	tm.Resize(30, 8)
	waitFor(t, tm, "8 30")
}

func TestTerminalQueryIsAnswered(t *testing.T) {
	tm := start(t, `stty raw -echo; printf '\033[6n'; dd bs=1 count=6 2>/dev/null | od -c | head -1; stty sane; echo fim`)
	waitFor(t, tm, "fim")
	if !strings.Contains(screen(tm), "033") {
		t.Errorf("no reply:\n%s", screen(tm))
	}
}

func TestScrollback(t *testing.T) {
	tm := start(t, `seq 1 50; echo fim; sleep 30`)
	waitFor(t, tm, "fim")
	tm.Scroll(1000)
	if got := strings.TrimSpace(tm.Lines()[0]); ansi.Strip(got) != "1" {
		t.Errorf("top line = %q, want 1", got)
	}
	if n := len(tm.Lines()); n != 6 {
		t.Errorf("%d lines, want 6", n)
	}
}

func TestInputNeverBlocksWhenProgramIgnoresIt(t *testing.T) {
	tm := start(t, `stty raw -echo; echo pronto; sleep 30`)
	waitFor(t, tm, "pronto")
	ok := make(chan struct{})
	go func() { tm.Paste(strings.Repeat("x", 1<<20)); close(ok) }()
	select {
	case <-ok:
	case <-time.After(3 * time.Second):
		t.Fatal("input blocked")
	}
}

func TestCloseEndsStubbornProgram(t *testing.T) {
	tm := start(t, `trap '' HUP TERM; echo pronto; while :; do sleep 1; done`)
	waitFor(t, tm, "pronto")
	tm.Close()
	if tm.Running() {
		t.Error("still running")
	}
}
