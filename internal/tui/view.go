package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/fdddf/pixa/internal/pixabay"
	"github.com/fdddf/pixa/internal/preview"
)

// previewCols is how much of the window width the preview pane takes.
const previewFraction = 0.42

func (m Model) View() string {
	if m.quitting {
		return ""
	}
	if m.showAll {
		return m.helpView()
	}

	listW, prevW := m.paneWidths()
	rows := m.listRows()

	body := m.listView(listW, rows)
	if prevW > 0 {
		body = joinPanes(
			strings.Split(body, "\n"),
			strings.Split(m.previewView(prevW, rows), "\n"),
			listW, prevW, rows,
		)
	}

	rule := styRule.Render(strings.Repeat("─", max(m.width, 1)))
	return strings.Join([]string{
		m.headerView(),
		rule,
		body,
		rule,
		m.statusView(),
		m.helpBar(),
	}, "\n")
}

// joinPanes places the preview beside the list, one row at a time. This is
// done by hand rather than with lipgloss.JoinHorizontal because the preview
// rows are dense ANSI colour runs: any re-wrapping of those would double the
// pane's height and push the layout off screen.
func joinPanes(left, right []string, leftW, rightW, rows int) string {
	var b strings.Builder
	for i := 0; i < rows; i++ {
		l, r := "", ""
		if i < len(left) {
			l = truncate(left[i], leftW)
		}
		if i < len(right) {
			r = truncate(right[i], rightW)
		}
		b.WriteString(l)
		b.WriteString(strings.Repeat(" ", max(leftW-lipgloss.Width(l), 0)))
		b.WriteString(styRule.Render("│"))
		b.WriteByte(' ')
		b.WriteString(r)
		if i < rows-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// paneWidths splits the window between the list and the preview, leaving two
// columns for the separator and the gutter. Narrow terminals drop the preview
// rather than squeezing both into unreadability.
func (m Model) paneWidths() (listW, prevW int) {
	if m.opts.PreviewMode == preview.ModeNone || m.width < 72 {
		return m.width, 0
	}
	prevW = min(max(int(float64(m.width)*previewFraction), 24), 48)
	return m.width - prevW - 2, prevW
}

func (m Model) headerView() string {
	kind := "images"
	if m.query.Kind == pixabay.KindVideo {
		kind = "videos"
	}
	title := styTitle.Render("pixa") + " " + styBadge.Render("["+kind+"]")

	var right string
	if m.result != nil {
		pages := m.result.Pages()
		right = styDim.Render(fmt.Sprintf("%d hits · page %d/%d", m.result.TotalHits, m.query.Page, pages))
		if m.result.TotalHits >= pixabay.MaxTotalHits {
			right = styDim.Render(fmt.Sprintf("%d of %d hits reachable · page %d/%d",
				pixabay.MaxTotalHits, m.result.Total, m.query.Page, pages))
		}
	}
	if m.loading {
		right = styDim.Render("searching…")
	}

	gap := m.width - lipgloss.Width(title) - lipgloss.Width(right)
	if gap < 1 {
		// No room for both; the counts matter less than knowing what is
		// being searched, so drop them.
		right, gap = "", max(m.width-lipgloss.Width(title), 0)
	}
	line1 := truncate(title+strings.Repeat(" ", gap)+right, m.width)

	line2 := m.input.View()
	if m.focus != focusInput {
		v := m.input.Value()
		if v == "" {
			v = styDim.Render("(press / to search)")
		}
		line2 = styDim.Render("› ") + v
	}

	filters := m.query.Summary()
	line3 := styLabel.Render("filters: ")
	if filters == "" {
		line3 += styDim.Render("none")
	} else {
		line3 += filters
	}
	line3 += styLabel.Render("   quality: ") + m.opts.Variant
	line3 += styLabel.Render("   → ") + m.opts.OutputDir
	return line1 + "\n" + truncate(line2, m.width) + "\n" + truncate(line3, m.width)
}

func (m Model) listView(width, rows int) string {
	if len(m.items) == 0 {
		msg := "No results yet."
		if m.loading {
			msg = "Searching…"
		} else if m.input.Value() != "" {
			msg = "No results. Try broader terms, or drop a filter."
		}
		return pad(styDim.Render(msg), rows)
	}

	var b strings.Builder
	end := min(m.scroll+rows, len(m.items))
	for i := m.scroll; i < end; i++ {
		b.WriteString(m.rowView(m.items[i], i == m.cursor, width))
		if i < end-1 {
			b.WriteByte('\n')
		}
	}
	return pad(b.String(), rows)
}

func (m Model) rowView(it pixabay.Item, isCursor bool, width int) string {
	cursor := "  "
	if isCursor {
		cursor = styCursor.Render("▸ ")
	}
	mark := "[ ]"
	if _, ok := m.sel[it.ID]; ok {
		mark = styMark.Render("[✓]")
	}

	meta := it.Type
	if v, ok := it.Best(); ok && v.Width > 0 {
		meta = fmt.Sprintf("%dx%d", v.Width, v.Height)
	}
	if it.Kind == pixabay.KindVideo {
		meta = fmt.Sprintf("%s %ds", meta, it.Duration)
	}

	head := fmt.Sprintf("%s%s %-8d ", cursor, mark, it.ID)
	tail := styDim.Render(" " + meta)
	room := max(width-lipgloss.Width(head)-lipgloss.Width(tail)-1, 8)
	tags := truncatePlain(it.TagString(), room)
	gap := strings.Repeat(" ", max(room-lipgloss.Width(tags), 0))
	if isCursor {
		tags = stySelected.Render(tags)
	}
	return truncate(head+tags+gap+tail, width)
}

func (m Model) previewView(width, rows int) string {
	it, ok := m.current()
	if !ok {
		return pad("", rows)
	}
	inner := width

	var out []string
	if m.opts.PreviewMode != preview.ModeNone {
		imgRows := max(rows-9, 3)
		switch {
		case m.thumb != nil:
			if rows, ok := preview.InlineRows(m.thumb, m.opts.PreviewMode, inner, imgRows); ok {
				out = append(out, rows...)
			} else {
				out = append(out, preview.Render(m.thumb, m.opts.PreviewMode, inner, imgRows))
			}
		case it.ThumbURL == "":
			out = append(out, styDim.Render("(no preview)"))
		default:
			out = append(out, styDim.Render("loading preview…"))
		}
		out = append(out, "")
	}

	out = append(out, styLabel.Render("id      ")+fmt.Sprintf("%d", it.ID))
	out = append(out, styLabel.Render("by      ")+it.User)
	if it.Kind == pixabay.KindVideo {
		out = append(out, styLabel.Render("length  ")+fmt.Sprintf("%ds · %s", it.Duration, it.Type))
	} else {
		out = append(out, styLabel.Render("type    ")+it.Type)
	}
	out = append(out, styLabel.Render("stats   ")+fmt.Sprintf("%d↓ %d♥", it.Downloads, it.Likes))
	if it.IsAIGenerated {
		out = append(out, styWarn.Render("AI generated"))
	}

	out = append(out, "", styLabel.Render("sizes"))
	for _, v := range it.Variants {
		bullet := "  "
		if picked, ok := it.Variant(m.opts.Variant); ok && picked.Name == v.Name {
			bullet = styOK.Render("→ ")
		}
		out = append(out, bullet+truncatePlain(v.Label(), inner-2))
	}
	out = append(out, "", styDim.Render(truncatePlain(it.TagString(), inner*2)))

	return pad(strings.Join(out, "\n"), rows)
}

func (m Model) statusView() string {
	if m.dl.active {
		bar := progressBar(m.dl.pct, 18)
		txt := fmt.Sprintf("downloading %d/%d %s %s", m.dl.done+1, m.dl.total, bar, m.dl.current)
		return truncate(styOK.Render("⇣ ")+txt, m.width)
	}
	if m.status == "" {
		n := len(m.sel)
		if n == 0 {
			return styDim.Render("ready")
		}
		return styMark.Render(fmt.Sprintf("%d selected", n))
	}
	s := m.status
	if m.isError {
		s = styWarn.Render("! " + s)
	}
	if n := len(m.sel); n > 0 {
		s += styMark.Render(fmt.Sprintf("   [%d selected]", n))
	}
	return truncate(s, m.width)
}

func (m Model) helpBar() string {
	k := styKey.Render
	items := []string{
		k("/") + " search", k("↑↓") + " move", k("space") + " select",
		k("d") + " download", k("n/p") + " page", k("tab") + " img/vid",
		k("v") + " quality", k("o") + " open", k("?") + " help", k("q") + " quit",
	}
	return truncate(styDim.Render(strings.Join(items, styDim.Render(" · "))), m.width)
}

func (m Model) helpView() string {
	k := styKey.Render
	rows := [][2]string{
		{"/  or  i", "edit the search box (enter runs it, esc cancels)"},
		{"↑ ↓  j k", "move the cursor"},
		{"pgup pgdn", "move a screen at a time"},
		{"g  G", "jump to first / last result"},
		{"space  x", "select or deselect the item under the cursor"},
		{"a", "select everything on this page"},
		{"A", "clear the selection"},
		{"d  enter", "download the selection (or the item under the cursor)"},
		{"esc", "cancel a running download"},
		{"n  p", "next / previous page of results"},
		{"tab  t", "switch between images and videos"},
		{"v", "cycle the download quality for the current item"},
		{"r", "re-run the current search"},
		{"o", "open the Pixabay page in a browser"},
		{"q  ctrl+c", "quit"},
	}
	var b strings.Builder
	b.WriteString(styTitle.Render("pixa — keys") + "\n\n")
	for _, r := range rows {
		b.WriteString(fmt.Sprintf("  %s  %s\n", lipgloss.NewStyle().Width(12).Render(k(r[0])), styDim.Render(r[1])))
	}
	b.WriteString("\n" + styTitle.Render("search box filters") + "\n\n")
	for _, r := range [][2]string{
		{"cat dog", "free text is the search term"},
		{"orientation:vertical", "also: type: category: colors: lang: order:"},
		{"w:1920 h:1080", "minimum width / height in pixels"},
		{"mins:5 maxs:30", "video duration in seconds"},
		{"editors:1 safe:1", "editor's choice / safesearch"},
		{"-ai", "hide AI-generated media"},
	} {
		b.WriteString(fmt.Sprintf("  %s  %s\n", lipgloss.NewStyle().Width(22).Render(k(r[0])), styDim.Render(r[1])))
	}
	b.WriteString("\n" + styDim.Render("Media from Pixabay · press any key to go back"))
	return b.String()
}

// --- helpers ---

func progressBar(pct float64, width int) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}
	filled := int(pct * float64(width))
	return "[" + strings.Repeat("█", filled) + strings.Repeat("·", width-filled) + "]"
}

// pad makes a block exactly n lines tall so panes line up.
func pad(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// truncate cuts a possibly-styled line to width columns.
func truncate(s string, width int) string {
	if width <= 0 || lipgloss.Width(s) <= width {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(s)
}

// truncatePlain cuts unstyled text, adding an ellipsis.
func truncatePlain(s string, width int) string {
	if width <= 1 {
		return ""
	}
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	return string(r[:width-1]) + "…"
}
