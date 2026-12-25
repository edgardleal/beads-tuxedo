// Package harness describes the AI coding tools that can work on a task.
package harness

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/edgardleal/beads-tuxedo/internal/beads"
	"github.com/edgardleal/beads-tuxedo/internal/tasks"
)

// Harness is an interactive AI tool started with a task as context.
type Harness struct {
	Name string
	Bin  string
	args func(prompt string) []string
}

var (
	Claude = Harness{"Claude Code", "claude", func(p string) []string { return []string{p} }}
	// OpenCode's flag has not been checked against an installed version.
	OpenCode = Harness{"OpenCode", "opencode", func(p string) []string { return []string{"--prompt", p} }}
)

// Command builds the process that works on a task inside dir. The prompt is
// a single argv element, so task text is never interpreted by a shell.
func (h Harness) Command(dir string, t tasks.Task, found map[string]beads.Bead) (*exec.Cmd, error) {
	bin, err := exec.LookPath(h.Bin)
	if err != nil {
		return nil, fmt.Errorf("%s: comando %q não encontrado no PATH", h.Name, h.Bin)
	}
	cmd := exec.Command(bin, h.args(Prompt(t, found))...)
	cmd.Dir = dir
	return cmd, nil
}

// Prompt is the context handed to the harness. It asks for a summary first:
// these tasks are often decisions or production steps that belong to a human.
func Prompt(t tasks.Task, found map[string]beads.Bead) string {
	var b strings.Builder
	b.WriteString("Vamos trabalhar em uma tarefa do todo.txt deste projeto.\n\n")
	fmt.Fprintf(&b, "Linha selecionada (linha %d agora; o número muda quando o arquivo muda):\n%s\n", t.N, t.Raw)
	if len(t.BeadIDs) > 0 {
		b.WriteString("\nBeads vinculados:\n")
		for _, id := range t.BeadIDs {
			if x, ok := found[id]; ok {
				fmt.Fprintf(&b, "- %s [%s, P%d] %s\n", id, x.Status, x.Priority, x.Title)
			} else {
				fmt.Fprintf(&b, "- %s (não carregado)\n", id)
			}
		}
		fmt.Fprintf(&b, "\nLeia os detalhes com `bd show %s`.\n", strings.Join(t.BeadIDs, " "))
	}
	b.WriteString(`
Primeiro só leia o contexto, resuma a situação e proponha o próximo passo. Espere minha confirmação antes de alterar qualquer coisa.

Ao atualizar status, use as próprias ferramentas: ` + "`bd`" + ` para os beads e ` + "`tuxedo`" + ` para o todo.txt (rode ` + "`tuxedo list --json`" + ` logo antes para obter o número atual da linha). A interface que abriu esta sessão percebe as mudanças sozinha.`)
	return b.String()
}
