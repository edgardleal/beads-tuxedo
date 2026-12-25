package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/edgardleal/beads-tuxedo/internal/beads"
	"github.com/edgardleal/beads-tuxedo/internal/tasks"
)

// ANSI palette colors, so the user's terminal theme applies.
var (
	bold     = lipgloss.NewStyle().Bold(true)
	faint    = lipgloss.NewStyle().Faint(true)
	title    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan)
	danger   = lipgloss.NewStyle().Foreground(lipgloss.Red)
	warn     = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	accent   = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
	selected = lipgloss.NewStyle().Reverse(true)
)

const (
	minSplit = 90 // narrower windows show one pane at a time
	minList  = 40
)

func (m *Model) bodyHeight() int { return max(1, m.height-2) }

// split returns the widths of the list and of the right area, which includes
// the separator.
func (m *Model) split() (left, right int) {
	switch {
	case m.panel == panelNone:
		return m.width, 0
	case m.width < minSplit:
		return 0, m.width
	}
	left = max(minList, m.width*2/5)
	return left, m.width - left
}

// rightX is the first column of the right panel's content.
func (m *Model) rightX() int {
	left, _ := m.split()
	if left == 0 {
		return 0
	}
	return left + 2 // "│ "
}

func (m *Model) termSize() (w, h int) {
	return m.width - m.rightX(), m.bodyHeight() - 1
}

func (m *Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "beads-tuxedo · " + filepath.Base(m.dir)
	if m.width == 0 {
		return v
	}

	h := m.bodyHeight()
	left, right := m.split()
	var list, side []string
	if left > 0 {
		list = m.listLines(left, h)
	}
	if right > 0 {
		side = m.sideLines(m.width-m.rightX(), h)
	}
	sep := faint.Render("│") + " "
	if m.termFocus {
		sep = accent.Render("┃") + " "
	}

	rows := make([]string, 0, h+2)
	rows = append(rows, m.header())
	for i := range h {
		var row string
		if left > 0 {
			row = at(list, i, left)
		}
		if left > 0 && right > 0 {
			row += sep
		}
		if right > 0 {
			row += at(side, i, m.width-m.rightX())
		}
		rows = append(rows, row)
	}
	rows = append(rows, m.footer())
	v.SetContent(strings.Join(rows, "\n"))

	if m.termFocus {
		if x, y, ok := m.session.term.Cursor(); ok {
			v.Cursor = tea.NewCursor(m.rightX()+x, y+2)
		}
	}
	return v
}

// at returns line i cut and padded to exactly w cells.
func at(lines []string, i, w int) string {
	if i >= len(lines) {
		return strings.Repeat(" ", w)
	}
	return fit(lines[i], w)
}

func fit(s string, w int) string {
	s = ansi.Truncate(s, w, "…")
	return s + "\x1b[m" + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

func (m *Model) header() string {
	open := 0
	for _, t := range m.tasks {
		if !t.Done {
			open++
		}
	}
	s := title.Render("beads-tuxedo") + " " + bold.Render(filepath.Base(m.dir)) +
		faint.Render(fmt.Sprintf("  %d abertas · %d feitas", open, len(m.tasks)-open))
	if m.hideDone {
		s += faint.Render(" (ocultas)")
	}
	switch {
	case m.beadErr != nil:
		s += "  " + danger.Render("❗ "+m.beadErr.Error())
	case m.fetching && m.beadTime.IsZero():
		s += "  " + faint.Render("⏳ carregando beads…")
	case !m.beadTime.IsZero():
		s += faint.Render("  beads às " + m.beadTime.Format("15:04:05"))
	}
	if m.taskErr != nil {
		s += "  " + danger.Render("❗ "+m.taskErr.Error())
	}
	if m.running() && m.panel != panelTerminal {
		s += "  " + accent.Render("● "+m.session.harness.Name+" em segundo plano (Tab)")
	}
	return fit(s, m.width)
}

func (m *Model) footer() string {
	switch {
	case m.confirm != nil:
		return fit(warn.Render(m.question), m.width)
	case m.flash != "":
		return fit(warn.Render(m.flash), m.width)
	case m.filtering:
		return fit("/"+m.filter+"█"+faint.Render("  enter aplica · esc limpa"), m.width)
	case m.termFocus:
		return fit(accent.Render("Tab")+faint.Render(" volta para a lista · as outras teclas vão para o "+m.session.harness.Name), m.width)
	}
	keys := "j/k move · enter detalhes · c Claude · o OpenCode · Tab terminal · x encerra · / filtra · a feitas · r atualiza · q sai"
	if m.panel == panelDetail {
		keys = "J/K rola detalhes · esc fecha · " + keys
	}
	if m.filter != "" {
		keys = "filtro: " + m.filter + " (esc limpa) · " + keys
	}
	return fit(faint.Render(keys), m.width)
}

func (m *Model) icon(status string) string { return beads.Icon(status, m.categories) }

// beadIcon returns the icon for a bead id, including the states in which its
// status is not known.
func (m *Model) beadIcon(id string) string {
	b, ok := m.beads[id]
	switch {
	case ok:
		return m.icon(b.Status)
	case m.asked[id]:
		return "❓"
	case m.beadErr != nil:
		return "❗"
	}
	return "⏳"
}

const maxIcons = 3

func (m *Model) listLines(w, h int) []string {
	if len(m.visible) == 0 {
		switch {
		case m.taskErr != nil:
			return []string{"", danger.Render("  " + m.taskErr.Error())}
		case m.tasks == nil:
			return []string{"", faint.Render("  Carregando…")}
		}
		return []string{"", faint.Render("  Nenhuma tarefa")}
	}
	icons := 1
	for _, i := range m.visible {
		icons = max(icons, min(maxIcons, len(m.tasks[i].BeadIDs)))
	}
	today := time.Now().Format(time.DateOnly)
	var out []string
	for i := m.top; i < min(m.top+h, len(m.visible)); i++ {
		out = append(out, m.row(m.tasks[m.visible[i]], w, icons, today, i == m.cursor))
	}
	return out
}

func (m *Model) row(t tasks.Task, w, icons int, today string, sel bool) string {
	var ic strings.Builder
	for i, id := range t.BeadIDs {
		if i == icons {
			break
		}
		ic.WriteString(m.beadIcon(id))
	}
	mark := " "
	if m.running() && m.session.task.Raw == t.Raw {
		mark = accent.Render("●")
	}
	check, pri := "[ ]", "   "
	if t.Done {
		check = "[x]"
	}
	if t.Priority != "" && !t.Done {
		pri = "(" + t.Priority + ")"
	}

	due := ""
	if t.Due != "" && !t.Done {
		due = " " + strings.TrimPrefix(t.Due, today[:5]) // the year only when it differs
	}
	prefix := mark + fit(ic.String(), icons*2) + " "
	body := check + " " + pri + " "
	text := fit(t.Text, max(0, w-ansi.StringWidth(prefix+body)-len(due)))

	switch {
	case sel:
		return prefix + selected.Render(ansi.Strip(body+text+due))
	case t.Done || t.Start > today:
		return prefix + faint.Render(ansi.Strip(body+text+due))
	}
	switch t.Priority {
	case "A":
		body = check + " " + danger.Render(pri) + " "
	case "B":
		body = check + " " + warn.Render(pri) + " "
	}
	switch {
	case due == "":
	case t.Due < today:
		due = danger.Render(due)
	case t.Due == today:
		due = warn.Render(due)
	default:
		due = faint.Render(due)
	}
	return prefix + body + text + due
}

func (m *Model) sideLines(w, h int) []string {
	if m.panel == panelTerminal {
		if m.session == nil {
			return nil
		}
		s := m.session
		head := accent.Render("● " + s.harness.Name)
		if !s.term.Running() {
			head = faint.Render(fmt.Sprintf("○ %s encerrado (código %d), x fecha", s.harness.Name, s.term.ExitCode()))
		} else if n := s.term.Scrolled(); n > 0 {
			head += warn.Render(fmt.Sprintf(" ↑%d", n))
		}
		for _, id := range s.task.BeadIDs {
			head += " " + m.beadIcon(id) + " " + id
		}
		head += faint.Render(" " + s.task.Text)
		return append([]string{head}, s.term.Lines()...)
	}

	t := m.current()
	if t == nil {
		return nil
	}
	lines := m.detail(*t, w)
	m.detailScroll = min(m.detailScroll, max(0, len(lines)-h))
	return lines[m.detailScroll:]
}

func (m *Model) detail(t tasks.Task, w int) []string {
	var out []string
	add := func(s string) { out = append(out, strings.Split(ansi.Wrap(s, max(w, 10), ""), "\n")...) }
	field := func(name, value string) {
		if value != "" {
			add(faint.Render(name+": ") + value)
		}
	}
	section := func(name, value string) {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, "")
			add(bold.Render(name))
			add(value)
		}
	}

	add(title.Render(fmt.Sprintf("todo.txt · linha %d", t.N)))
	add(t.Text)
	out = append(out, "")
	state := "aberta"
	if t.Done {
		state = "feita em " + t.Finished
	}
	field("Estado", state)
	field("Prioridade", t.Priority)
	field("Criada", t.Created)
	field("Vence", t.Due)
	field("Oculta até", t.Start)

	if len(t.BeadIDs) == 0 {
		out = append(out, "", faint.Render("Sem bead vinculado (tag src:)"))
	}
	for _, id := range t.BeadIDs {
		out = append(out, "", faint.Render(strings.Repeat("─", max(w, 0))))
		b, ok := m.beads[id]
		if !ok {
			msg := "carregando…"
			if m.asked[id] {
				msg = "não encontrado no beads"
			} else if m.beadErr != nil {
				msg = m.beadErr.Error()
			}
			add(m.beadIcon(id) + " " + title.Render(id) + " " + msg)
			continue
		}
		add(m.icon(b.Status) + " " + title.Render(b.ID) + " " + bold.Render(b.Status))
		add(b.Title)
		out = append(out, "")
		field("Tipo", fmt.Sprintf("%s · P%d", b.Type, b.Priority))
		field("Responsável", b.Assignee)
		field("Labels", strings.Join(b.Labels, ", "))
		if !b.Updated.IsZero() {
			field("Atualizado", b.Updated.Local().Format("2006-01-02 15:04"))
		}
		var deps []string
		for _, d := range b.Deps {
			deps = append(deps, d.ID+" ("+d.Type+")")
		}
		field("Depende de", strings.Join(deps, ", "))
		section("Motivo do fechamento", b.CloseReason)
		section("Descrição", b.Description)
		section("Critérios de aceite", b.Acceptance)
		section("Design", b.Design)
		section("Notas", b.Notes)
	}
	return out
}
