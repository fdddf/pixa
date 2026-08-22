package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdddf/pixa/internal/download"
	"github.com/fdddf/pixa/internal/pixabay"
)

// Update handles one message.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.Width = max(m.width-12, 20)
		m.clampScroll()
		return m, nil

	case tea.KeyMsg:
		return m.onKey(msg)

	case searchDoneMsg:
		if msg.gen != m.searchGen {
			return m, nil // a newer search superseded this one
		}
		m.loading = false
		if msg.err != nil {
			// Keep the old query so the header still describes what is shown.
			m.setStatus(firstLine(msg.err.Error()), true)
			return m, nil
		}
		m.query = msg.q
		m.result = msg.res
		m.items = msg.res.Items
		m.cursor, m.scroll = 0, 0
		m.thumb, m.thumbFor = nil, ""
		if len(m.items) == 0 {
			m.setStatus("no results — try broader terms or fewer filters", false)
		} else {
			cached := ""
			if msg.res.Cached {
				cached = " (cached)"
			}
			m.setStatus(fmt.Sprintf("%d results%s", len(m.items), cached), false)
		}
		return m, m.loadThumb()

	case thumbMsg:
		if msg.url != m.thumbFor {
			return m, nil
		}
		if msg.err == nil {
			m.thumb = msg.img
		}
		return m, nil

	case dlEventMsg:
		return m.onDownloadEvent(msg)

	case statusMsg:
		m.setStatus(msg.text, msg.isErr)
		return m, nil
	}

	if m.focus == focusInput {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) onDownloadEvent(msg dlEventMsg) (tea.Model, tea.Cmd) {
	if msg.res != nil {
		switch msg.res.Status {
		case download.StatusFailed:
			m.dl.failed++
			if msg.res.Err != nil {
				m.dl.lastError = firstLine(msg.res.Err.Error())
			}
		case download.StatusSkipped:
			m.dl.skipped++
		}
		m.dl.done++
		m.dl.current = shortPath(msg.res.Path)
		m.dl.pct = 0
	} else if msg.current != "" {
		m.dl.pct = msg.pct
	}

	if msg.done {
		m.dl.active = false
		m.Downloaded = append(m.Downloaded, msg.all...)
		ok, skipped, failed := 0, 0, 0
		for _, r := range msg.all {
			switch r.Status {
			case download.StatusOK:
				ok++
			case download.StatusSkipped:
				skipped++
			case download.StatusFailed:
				failed++
			}
		}
		summary := fmt.Sprintf("downloaded %d → %s", ok, m.opts.OutputDir)
		if skipped > 0 {
			summary += fmt.Sprintf(" · %d already there", skipped)
		}
		if failed > 0 {
			summary += fmt.Sprintf(" · %d failed", failed)
			if m.dl.lastError != "" {
				summary += ": " + m.dl.lastError
			}
		}
		if msg.err != nil {
			summary += " · " + firstLine(msg.err.Error())
		}
		m.setStatus(summary, failed > 0 || msg.err != nil)
		if failed == 0 {
			// Downloaded items are done with; clear so the next action does
			// not silently re-target them.
			m.sel = map[int]pixabay.Item{}
			m.selOrder = nil
		}
		m.dlCh, m.dlStop = nil, nil
		return m, nil
	}
	return m, waitForDL(m.dlCh)
}

func (m Model) onKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.showAll {
		// Any key dismisses the help overlay.
		if msg.Type == tea.KeyCtrlC {
			return m.quit()
		}
		m.showAll = false
		return m, nil
	}

	if m.focus == focusInput {
		switch msg.Type {
		case tea.KeyCtrlC:
			return m.quit()
		case tea.KeyEnter:
			m.focus = focusList
			m.input.Blur()
			return m, m.runSearch(1)
		case tea.KeyEsc:
			m.focus = focusList
			m.input.Blur()
			return m, nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}

	switch msg.String() {
	case "ctrl+c", "q":
		return m.quit()

	case "esc":
		if m.dl.active && m.dlStop != nil {
			m.dlStop()
			m.setStatus("cancelling download…", false)
			return m, nil
		}
		return m, nil

	case "/", "i":
		m.focus = focusInput
		m.input.Focus()
		m.input.CursorEnd()
		return m, nil

	case "up", "k", "ctrl+p":
		return m.move(-1)
	case "down", "j", "ctrl+n":
		return m.move(1)
	case "pgup", "ctrl+b":
		return m.move(-m.listRows())
	case "pgdown", "ctrl+f":
		return m.move(m.listRows())
	case "home", "g":
		return m.moveTo(0)
	case "end", "G":
		return m.moveTo(len(m.items) - 1)

	case " ", "x":
		m.toggleSelect()
		return m.move(1)
	case "a":
		m.selectAllOnPage(true)
		m.setStatus(fmt.Sprintf("%d selected", len(m.sel)), false)
		return m, nil
	case "A", "ctrl+d":
		m.selectAllOnPage(false)
		m.setStatus("selection cleared", false)
		return m, nil

	case "n", "right", "l":
		if m.result != nil && m.query.Page < m.result.Pages() {
			return m, m.runSearch(m.query.Page + 1)
		}
		m.setStatus("already on the last page", false)
		return m, nil
	case "p", "left", "h":
		if m.query.Page > 1 {
			return m, m.runSearch(m.query.Page - 1)
		}
		m.setStatus("already on the first page", false)
		return m, nil

	case "tab", "t":
		if m.query.Kind == pixabay.KindVideo {
			m.query.Kind = pixabay.KindImage
		} else {
			m.query.Kind = pixabay.KindVideo
		}
		m.setStatus("searching "+string(m.query.Kind)+"s", false)
		return m, m.runSearch(1)

	case "v":
		m.cycleVariant()
		return m, nil

	case "r":
		return m, m.runSearch(m.query.Page)

	case "o":
		if it, ok := m.current(); ok {
			return m, openBrowser(it.PageURL)
		}
		return m, nil

	case "enter", "d":
		return m, m.startDownload()

	case "?":
		m.showAll = true
		return m, nil
	}
	return m, nil
}

// cycleVariant steps the download quality through the variants offered by the
// item under the cursor, so the label always matches something real.
func (m *Model) cycleVariant() {
	it, ok := m.current()
	names := []string{"best"}
	if ok {
		names = append(names, it.VariantNames()...)
		names = append(names, "worst")
	}
	idx := 0
	for i, n := range names {
		if strings.EqualFold(n, m.opts.Variant) {
			idx = i
			break
		}
	}
	m.opts.Variant = names[(idx+1)%len(names)]
	m.setStatus("download quality: "+m.opts.Variant, false)
}

func (m Model) quit() (tea.Model, tea.Cmd) {
	if m.dlStop != nil {
		m.dlStop()
	}
	m.quitting = true
	return m, tea.Quit
}

func (m Model) move(delta int) (tea.Model, tea.Cmd) {
	return m.moveTo(m.cursor + delta)
}

func (m Model) moveTo(i int) (tea.Model, tea.Cmd) {
	if len(m.items) == 0 {
		return m, nil
	}
	m.cursor = min(max(i, 0), len(m.items)-1)
	m.clampScroll()
	return m, m.loadThumb()
}

// listRows is how many result rows fit in the current window.
// The chrome is: header (3) + rule (1) + rule (1) + status (1) + help (1).
func (m Model) listRows() int {
	return max(m.height-7, 1)
}

func (m *Model) clampScroll() {
	rows := m.listRows()
	if m.cursor < m.scroll {
		m.scroll = m.cursor
	}
	if m.cursor >= m.scroll+rows {
		m.scroll = m.cursor - rows + 1
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func shortPath(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}
