// Package ui is the terminal interface: the task list, the detail panel and
// the side terminal.
package ui

import (
	"context"
	"fmt"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/fsnotify/fsnotify"

	"github.com/edgardleal/beads-tuxedo/internal/beads"
	"github.com/edgardleal/beads-tuxedo/internal/harness"
	"github.com/edgardleal/beads-tuxedo/internal/tasks"
	"github.com/edgardleal/beads-tuxedo/internal/term"
)

// Beads are polled, never watched: bd writes to .beads even when it only
// reads, so a watcher would trigger itself forever.
const (
	pollIdle   = 30 * time.Second
	pollActive = 4 * time.Second // while a harness is running
	flashTime  = 6 * time.Second
	frameDelay = 15 * time.Millisecond
	debounce   = 120 * time.Millisecond
)

type panel int

const (
	panelNone panel = iota
	panelDetail
	panelTerminal
)

type session struct {
	harness harness.Harness
	task    tasks.Task
	term    *term.Terminal
}

// Model is the Bubble Tea model of the whole application.
type Model struct {
	dir     string
	client  beads.Client
	watcher *fsnotify.Watcher

	tasks   []tasks.Task
	taskErr error

	beads      map[string]beads.Bead
	asked      map[string]bool // ids already looked up, found or not
	categories map[string]string
	beadErr    error
	beadTime   time.Time
	fetching   bool
	again      bool // another fetch was requested meanwhile
	pollSeq    int

	visible   []int // indexes into tasks
	cursor    int   // index into visible
	top       int
	hideDone  bool
	filter    string
	filtering bool

	panel        panel
	detailScroll int
	termFocus    bool
	session      *session

	question string // asked in the footer while confirm is set
	confirm  func() (tea.Model, tea.Cmd)
	flash    string
	flashSeq int

	background    color.Color
	width, height int
}

type (
	tasksMsg struct {
		tasks []tasks.Task
		err   error
	}
	beadsMsg struct {
		ids        []string
		found      map[string]beads.Bead
		categories map[string]string
		err        error
	}
	fileMsg  struct{}
	pollMsg  int
	flashMsg int
	termMsg  struct{ t *term.Terminal }
)

// New returns the model for a project directory.
func New(dir string) (*Model, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	// The directory, not the file: tools replace the file by renaming.
	if err := w.Add(dir); err != nil {
		w.Close()
		return nil, err
	}
	return &Model{
		dir:     dir,
		client:  beads.Client{Dir: dir},
		watcher: w,
		beads:   map[string]beads.Bead{},
		asked:   map[string]bool{},
	}, nil
}

// Close releases the watcher and ends a running harness.
func (m *Model) Close() {
	m.watcher.Close()
	if m.session != nil {
		m.session.term.Close()
	}
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.loadTasks(), m.watchFile(), tea.RequestBackgroundColor)
}

func (m *Model) loadTasks() tea.Cmd {
	dir := m.dir
	return func() tea.Msg {
		ts, err := tasks.Load(context.Background(), dir)
		return tasksMsg{ts, err}
	}
}

func (m *Model) watchFile() tea.Cmd {
	w, name := m.watcher, filepath.Join(m.dir, tasks.FileName)
	return func() tea.Msg {
		for {
			select {
			case e, ok := <-w.Events:
				if !ok {
					return nil
				}
				if filepath.Clean(e.Name) != name || e.Op == fsnotify.Chmod {
					continue
				}
				time.Sleep(debounce)
				for { // the burst of one save is one change
					select {
					case <-w.Events:
						continue
					default:
					}
					break
				}
				return fileMsg{}
			case _, ok := <-w.Errors:
				if !ok {
					return nil
				}
			}
		}
	}
}

// fetchBeads refreshes every referenced bead. Only one bd call runs at a
// time, because concurrent ones just queue on its database lock.
func (m *Model) fetchBeads() tea.Cmd {
	if m.fetching {
		m.again = true
		return nil
	}
	var ids []string
	seen := map[string]bool{}
	for _, t := range m.tasks {
		for _, id := range t.BeadIDs {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	m.fetching = true
	c, cats := m.client, m.categories
	return func() tea.Msg {
		ctx := context.Background()
		found, err := c.Fetch(ctx, ids)
		if err == nil && cats == nil {
			// Only affects icons of custom statuses; retried on the next poll.
			cats, _ = c.Categories(ctx)
		}
		return beadsMsg{ids, found, cats, err}
	}
}

func (m *Model) schedulePoll() tea.Cmd {
	d := pollIdle
	if m.running() {
		d = pollActive
	}
	m.pollSeq++
	seq := m.pollSeq
	return tea.Tick(d, func(time.Time) tea.Msg { return pollMsg(seq) })
}

func (m *Model) say(format string, args ...any) tea.Cmd {
	m.flash = fmt.Sprintf(format, args...)
	m.flashSeq++
	seq := m.flashSeq
	return tea.Tick(flashTime, func(time.Time) tea.Msg { return flashMsg(seq) })
}

func waitTerm(t *term.Terminal) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-t.Dirty():
			time.Sleep(frameDelay) // group a burst of output into one frame
		case <-t.Done():
		}
		return termMsg{t}
	}
}

func (m *Model) running() bool { return m.session != nil && m.session.term.Running() }

func (m *Model) current() *tasks.Task {
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return nil
	}
	return &m.tasks[m.visible[m.cursor]]
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layoutChanged()

	case tea.BackgroundColorMsg:
		m.background = msg.Color

	case tasksMsg:
		m.setTasks(msg)
		return m, m.fetchBeads()

	case fileMsg:
		return m, tea.Batch(m.loadTasks(), m.watchFile())

	case beadsMsg:
		return m, m.setBeads(msg)

	case pollMsg:
		if int(msg) != m.pollSeq {
			return m, nil // superseded
		}
		if cmd := m.fetchBeads(); cmd != nil {
			return m, cmd
		}
		return m, m.schedulePoll()

	case flashMsg:
		if int(msg) == m.flashSeq {
			m.flash = ""
		}

	case termMsg:
		if m.session == nil || m.session.term != msg.t {
			return m, nil
		}
		if msg.t.Running() {
			return m, waitTerm(msg.t)
		}
		m.termFocus = false
		return m, tea.Batch(m.fetchBeads(), m.loadTasks(),
			m.say("%s encerrou (código %d)", m.session.harness.Name, msg.t.ExitCode()))

	case tea.KeyPressMsg:
		return m.key(msg)

	case tea.PasteMsg:
		if m.termFocus {
			m.session.term.Paste(msg.Content)
		} else if m.filtering {
			m.setFilter(m.filter + strings.Join(strings.Fields(msg.Content), " "))
		}

	case tea.MouseMsg:
		m.mouse(msg)
	}
	return m, nil
}

func (m *Model) setTasks(msg tasksMsg) {
	m.taskErr = msg.err
	if msg.err != nil {
		return // keep showing the last good list
	}
	old := m.current()
	var sel tasks.Task
	if old != nil {
		sel = *old
	}
	m.tasks = msg.tasks
	tasks.Sort(m.tasks)
	if m.session != nil {
		if i := tasks.Find(m.tasks, m.session.task); i >= 0 {
			m.session.task = m.tasks[i]
		}
	}
	target := -1
	if old != nil {
		target = tasks.Find(m.tasks, sel)
	}
	m.refilter(target)
}

func (m *Model) setBeads(msg beadsMsg) tea.Cmd {
	m.fetching = false
	m.beadErr = msg.err
	var cmds []tea.Cmd
	if msg.err == nil {
		m.beadTime = time.Now()
		m.categories = msg.categories
		var changes []string
		for _, id := range msg.ids {
			now, ok := msg.found[id]
			if was, had := m.beads[id]; had && ok && was.Status != now.Status {
				changes = append(changes, fmt.Sprintf("%s: %s → %s %s", id, was.Status, m.icon(now.Status), now.Status))
			}
			m.asked[id] = true
			if ok {
				m.beads[id] = now
			} else {
				delete(m.beads, id)
			}
		}
		if m.filter != "" {
			m.setFilter(m.filter) // it can match on bead status
		}
		if len(changes) > 0 {
			cmds = append(cmds, m.say("%s", strings.Join(changes, "  ")))
		}
	}
	if m.again {
		m.again = false
		cmds = append(cmds, m.fetchBeads())
	} else {
		cmds = append(cmds, m.schedulePoll())
	}
	return tea.Batch(cmds...)
}

// refilter rebuilds the visible list and selects the task at index target,
// or stays near the current row when it is not visible.
func (m *Model) refilter(target int) {
	m.visible = m.visible[:0]
	words := strings.Fields(strings.ToLower(m.filter))
	for i, t := range m.tasks {
		if m.hideDone && t.Done {
			continue
		}
		hay := strings.ToLower(t.Raw)
		for _, id := range t.BeadIDs {
			hay += " " + m.beads[id].Status
		}
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
			m.visible = append(m.visible, i)
		}
	}
	if i := slices.Index(m.visible, target); i >= 0 {
		m.cursor = i
	}
	m.move(0)
}

func (m *Model) setFilter(s string) {
	target := -1
	if m.cursor < len(m.visible) {
		target = m.visible[m.cursor]
	}
	m.filter = s
	m.refilter(target)
}

func (m *Model) move(d int) {
	m.cursor = max(0, min(m.cursor+d, len(m.visible)-1))
	if d != 0 {
		m.detailScroll = 0
	}
	h := m.bodyHeight()
	if m.cursor < m.top {
		m.top = m.cursor
	}
	if m.cursor >= m.top+h {
		m.top = m.cursor - h + 1
	}
	m.top = max(0, min(m.top, len(m.visible)-h))
}

func (m *Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()

	if m.confirm != nil {
		f := m.confirm
		m.confirm = nil
		if k == "s" || k == "y" || k == "enter" {
			return f()
		}
		return m, nil
	}
	if m.termFocus {
		// Everything but Tab belongs to the harness, Ctrl+C included.
		if k == "tab" {
			m.setFocus(false)
			return m, nil
		}
		m.session.term.Key(uv.Key(msg.Key()))
		return m, nil
	}
	if m.filtering {
		switch k {
		case "enter":
			m.filtering = false
		case "esc":
			m.filtering = false
			m.setFilter("")
		case "backspace":
			if r := []rune(m.filter); len(r) > 0 {
				m.setFilter(string(r[:len(r)-1]))
			}
		case "ctrl+c":
			return m.quit()
		default:
			if msg.Text != "" {
				m.setFilter(m.filter + msg.Text)
			}
		}
		return m, nil
	}

	switch k {
	case "q", "ctrl+c":
		return m.quit()
	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "pgdown", "ctrl+d":
		m.move(m.bodyHeight() / 2)
	case "pgup", "ctrl+u":
		m.move(-m.bodyHeight() / 2)
	case "g", "home":
		m.move(-len(m.visible))
	case "G", "end":
		m.move(len(m.visible))
	case "J", "shift+down":
		m.detailScroll += 3
	case "K", "shift+up":
		m.detailScroll = max(0, m.detailScroll-3)
	case "/":
		m.filtering = true
	case "a":
		target := -1
		if m.cursor < len(m.visible) {
			target = m.visible[m.cursor]
		}
		m.hideDone = !m.hideDone
		m.refilter(target)
	case "r":
		return m, tea.Batch(m.loadTasks(), m.say("Atualizando…"))
	case "enter", "d":
		if m.panel == panelDetail {
			m.setPanel(panelNone)
		} else {
			m.detailScroll = 0
			m.setPanel(panelDetail)
		}
	case "esc":
		if m.panel != panelNone {
			m.setPanel(panelNone)
		} else if m.filter != "" {
			m.setFilter("")
		}
	case "tab":
		if m.session == nil {
			return m, m.say("Nenhuma sessão aberta: c abre o Claude Code, o abre o OpenCode")
		}
		m.setPanel(panelTerminal)
		m.setFocus(m.running())
	case "c":
		return m.open(harness.Claude)
	case "o":
		return m.open(harness.OpenCode)
	case "x":
		if m.session == nil {
			return m, nil
		}
		if !m.running() {
			m.dropSession()
			return m, nil
		}
		return m.ask("Encerrar a sessão do "+m.session.harness.Name+"?", func() (tea.Model, tea.Cmd) {
			t := m.dropSession()
			return m, tea.Batch(m.loadTasks(), func() tea.Msg { t.Close(); return nil })
		})
	}
	return m, nil
}

func (m *Model) ask(question string, f func() (tea.Model, tea.Cmd)) (tea.Model, tea.Cmd) {
	m.question, m.confirm = question+" [s/N]", f
	return m, nil
}

func (m *Model) quit() (tea.Model, tea.Cmd) {
	if m.running() {
		return m.ask("Sair e encerrar a sessão do "+m.session.harness.Name+"?", func() (tea.Model, tea.Cmd) { return m, tea.Quit })
	}
	return m, tea.Quit
}

func (m *Model) open(h harness.Harness) (tea.Model, tea.Cmd) {
	t := m.current()
	if t == nil {
		return m, nil
	}
	if m.running() {
		s := m.session
		m.setPanel(panelTerminal)
		if s.harness.Name == h.Name && tasks.Find([]tasks.Task{*t}, s.task) == 0 {
			m.setFocus(true)
			return m, nil
		}
		return m, m.say("Já há uma sessão do %s em outra tarefa: Tab volta a ela, x encerra", s.harness.Name)
	}
	cmd, err := h.Command(m.dir, *t, m.beads)
	if err != nil {
		return m, m.say("%v", err)
	}
	m.dropSession()
	m.setPanel(panelTerminal)
	w, hgt := m.termSize()
	tm, err := term.Start(cmd, w, hgt, m.background)
	if err != nil {
		m.setPanel(panelNone)
		return m, m.say("%s: %v", h.Name, err)
	}
	m.session = &session{harness: h, task: *t, term: tm}
	m.setFocus(true)
	return m, tea.Batch(waitTerm(tm), m.schedulePoll())
}

func (m *Model) dropSession() *term.Terminal {
	if m.session == nil {
		return nil
	}
	t := m.session.term
	m.session = nil
	m.termFocus = false
	if m.panel == panelTerminal {
		m.setPanel(panelNone)
	}
	return t
}

func (m *Model) setPanel(p panel) {
	m.panel = p
	m.layoutChanged()
}

func (m *Model) setFocus(on bool) {
	if m.session != nil && on != m.termFocus {
		m.session.term.Focus(on)
	}
	m.termFocus = on && m.session != nil
	m.layoutChanged()
}

func (m *Model) layoutChanged() {
	if m.session != nil {
		m.session.term.Resize(m.termSize())
	}
	m.move(0)
}

func (m *Model) mouse(msg tea.MouseMsg) {
	e := msg.Mouse()
	left, right := m.split()
	inRight := right > 0 && e.X >= left
	x, y := e.X-m.rightX(), e.Y-2 // below the header and the panel title
	wheel := 0
	if _, ok := msg.(tea.MouseWheelMsg); ok {
		switch e.Button {
		case tea.MouseWheelUp:
			wheel = 3
		case tea.MouseWheelDown:
			wheel = -3
		}
	}

	switch {
	case inRight && m.panel == panelTerminal && m.session != nil:
		t := m.session.term
		if _, ok := msg.(tea.MouseClickMsg); ok && !m.termFocus && m.running() {
			m.setFocus(true)
			return
		}
		if wheel != 0 && !t.AltScreen() {
			t.Scroll(wheel)
			return
		}
		w, h := m.termSize()
		if x < 0 || y < 0 || x >= w || y >= h {
			return
		}
		u := uv.Mouse{X: x, Y: y, Button: e.Button, Mod: e.Mod}
		switch msg.(type) {
		case tea.MouseClickMsg:
			t.Mouse(uv.MouseClickEvent(u))
		case tea.MouseReleaseMsg:
			t.Mouse(uv.MouseReleaseEvent(u))
		case tea.MouseMotionMsg:
			t.Mouse(uv.MouseMotionEvent(u))
		case tea.MouseWheelMsg:
			t.Mouse(uv.MouseWheelEvent(u))
		}
	case inRight:
		m.detailScroll = max(0, m.detailScroll-wheel)
	case wheel != 0:
		m.move(-wheel)
	default:
		if _, ok := msg.(tea.MouseClickMsg); !ok || e.Button != tea.MouseLeft {
			return
		}
		m.setFocus(false)
		if i := m.top + e.Y - 1; e.Y >= 1 && e.Y <= m.bodyHeight() && i < len(m.visible) {
			m.move(i - m.cursor)
		}
	}
}
