// Command beads-tuxedo shows a project's todo.txt next to the beads its tasks
// refer to, and opens an AI harness on the selected task.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/edgardleal/beads-tuxedo/internal/tasks"
	"github.com/edgardleal/beads-tuxedo/internal/ui"
)

func main() {
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "uso: beads-tuxedo [PASTA]\n\nAbre o todo.txt da PASTA (padrão: a atual) com o status dos beads vinculados.")
	}
	flag.Parse()
	if err := run(flag.Arg(0)); err != nil {
		fmt.Fprintln(os.Stderr, "beads-tuxedo:", err)
		os.Exit(1)
	}
}

func run(dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, tasks.FileName)); err != nil {
		return fmt.Errorf("nenhum %s em %s", tasks.FileName, dir)
	}
	if _, err := exec.LookPath("tuxedo"); err != nil {
		return errors.New("comando tuxedo não encontrado no PATH")
	}
	m, err := ui.New(dir)
	if err != nil {
		return err
	}
	defer m.Close()
	_, err = tea.NewProgram(m).Run()
	return err
}
