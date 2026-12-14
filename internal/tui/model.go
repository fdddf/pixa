// Package tui is the interactive search-and-download interface.
package tui

import (
	"context"
	"fmt"
	"image"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdddf/pixa/internal/download"
	"github.com/fdddf/pixa/internal/pixabay"
	"github.com/fdddf/pixa/internal/preview"
)

// Options configures a TUI session.
type Options struct {
	Client      *pixabay.Client
	Fetcher     *preview.Fetcher
	Query       pixabay.Query
	OutputDir   string
	Variant     string
	Template    string
	Concurrency int
	PreviewMode preview.Mode
	Overwrite   bool
}

type focus int

const (
	focusList focus = iota
	focusInput
)

type dlState struct {
	active    bool
	done      int
	total     int
	current   string
	pct       float64
	failed    int
	skipped   int
	lastError string
}

// Model is the bubbletea model.
type Model struct {
	opts  Options
	input textinput.Model

	query    pixabay.Query
	result   *pixabay.Result
	items    []pixabay.Item
	cursor   int
	scroll   int
	sel      map[int]pixabay.Item
	selOrder []int

	focus     focus
	loading   bool
	searchGen int // guards against out-of-order search responses

	thumb    image.Image
	thumbFor string

	dl     dlState
	dlCh   chan tea.Msg
	dlStop context.CancelFunc

	status  string
	isError bool
	showAll bool // help overlay

	width, height int
	quitting      bool
	Downloaded    []download.Result // handed back to the caller on exit
}

// New builds a Model with the given options.
func New(opts Options) Model {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 4
	}
	if opts.Variant == "" {
		opts.Variant = "best"
	}
	ti := textinput.New()
	ti.Placeholder = "search terms, e.g.  cat orientation:vertical w:1920"
	ti.Prompt = "› "
	ti.CharLimit = 160
	ti.SetValue(queryToDSL(opts.Query))

	m := Model{
		opts:   opts,
		input:  ti,
		query:  opts.Query,
		sel:    map[int]pixabay.Item{},
		focus:  focusList,
		width:  80,
		height: 24,
	}
	if strings.TrimSpace(m.input.Value()) == "" {
		m.focus = focusInput
		m.input.Focus()
	} else {
		// Init issues this search; give it the generation up front so the
		// response is not mistaken for a stale one.
		m.searchGen = 1
	}
	return m
}

// queryToDSL renders a Query back into the inline filter syntax, so a query
// built from CLI flags shows up editable in the search box.
func queryToDSL(q pixabay.Query) string {
	parts := []string{}
	if q.Q != "" {
		parts = append(parts, q.Q)
	}
	add := func(k, v string) {
		if v != "" && v != "all" {
			parts = append(parts, k+":"+v)
		}
	}
	if q.Kind == pixabay.KindVideo {
		add("type", q.VideoType)
		if q.MinSeconds > 0 {
			parts = append(parts, fmt.Sprintf("mins:%d", q.MinSeconds))
		}
		if q.MaxSeconds > 0 {
			parts = append(parts, fmt.Sprintf("maxs:%d", q.MaxSeconds))
		}
	} else {
		add("type", q.ImageType)
		add("orientation", q.Orientation)
		add("colors", q.Colors)
	}
	add("category", q.Category)
	add("lang", q.Lang)
	add("order", q.Order)
	if q.MinWidth > 0 {
		parts = append(parts, fmt.Sprintf("w:%d", q.MinWidth))
	}
	if q.MinHeight > 0 {
		parts = append(parts, fmt.Sprintf("h:%d", q.MinHeight))
	}
	if q.EditorsChoice {
		parts = append(parts, "editors:1")
	}
	if q.SafeSearch {
		parts = append(parts, "safe:1")
	}
	if q.ExcludeAI {
		parts = append(parts, "-ai")
	}
	return strings.Join(parts, " ")
}

// --- messages ---

type searchDoneMsg struct {
	gen int
	q   pixabay.Query // the query these results answer
	res *pixabay.Result
	err error
}

type thumbMsg struct {
	url string
	img image.Image
	err error
}

type dlEventMsg struct {
	res     *download.Result
	current string
	pct     float64
	done    bool
	err     error
	all     []download.Result
}

type statusClearMsg struct{ id int }

// Init starts the first search when the model was given a query.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{textinput.Blink}
	if strings.TrimSpace(m.input.Value()) != "" {
		cmds = append(cmds, searchCmd(m.opts.Client, m.queryFor(1), m.searchGen))
	}
	return tea.Batch(cmds...)
}

// queryFor builds the query for a page from the search box plus the settings
// the box has no syntax for. It does not touch the model.
func (m Model) queryFor(page int) pixabay.Query {
	q := pixabay.Query{Kind: m.query.Kind, SafeSearch: m.query.SafeSearch, PerPage: m.query.PerPage}
	q.ApplyDSL(m.input.Value())
	if q.PerPage <= 0 {
		q.PerPage = 60
	}
	q.Page = page
	return q
}

// searchCmd runs one search in the background. gen lets Update discard a
// response that a newer search has already superseded.
func searchCmd(client *pixabay.Client, q pixabay.Query, gen int) tea.Cmd {
	if err := q.Validate(); err != nil {
		return func() tea.Msg { return searchDoneMsg{gen: gen, q: q, err: err} }
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		res, err := client.Search(ctx, q)
		return searchDoneMsg{gen: gen, q: q, res: res, err: err}
	}
}

// runSearch issues the query currently in the input box, at the given page.
func (m *Model) runSearch(page int) tea.Cmd {
	m.searchGen++
	m.loading = true
	return searchCmd(m.opts.Client, m.queryFor(page), m.searchGen)
}

// loadThumb fetches the preview image for the item under the cursor.
func (m *Model) loadThumb() tea.Cmd {
	it, ok := m.current()
	if !ok || it.ThumbURL == "" || m.opts.PreviewMode == preview.ModeNone {
		return nil
	}
	url := it.PreviewFor(preview.HiRes(m.opts.PreviewMode))
	if url == m.thumbFor && m.thumb != nil {
		return nil
	}
	if img, ok := m.opts.Fetcher.Cached(url); ok {
		m.thumb, m.thumbFor = img, url
		return nil
	}
	m.thumb, m.thumbFor = nil, url
	f := m.opts.Fetcher
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		img, err := f.Get(ctx, url)
		return thumbMsg{url: url, img: img, err: err}
	}
}

func (m Model) current() (pixabay.Item, bool) {
	if m.cursor < 0 || m.cursor >= len(m.items) {
		return pixabay.Item{}, false
	}
	return m.items[m.cursor], true
}

// targets is what a download action applies to: the explicit selection, or
// the item under the cursor when nothing is selected.
func (m Model) targets() []pixabay.Item {
	if len(m.sel) > 0 {
		out := make([]pixabay.Item, 0, len(m.sel))
		for _, id := range m.selOrder {
			if it, ok := m.sel[id]; ok {
				out = append(out, it)
			}
		}
		return out
	}
	if it, ok := m.current(); ok {
		return []pixabay.Item{it}
	}
	return nil
}

func (m *Model) toggleSelect() {
	it, ok := m.current()
	if !ok {
		return
	}
	if _, exists := m.sel[it.ID]; exists {
		delete(m.sel, it.ID)
		for i, id := range m.selOrder {
			if id == it.ID {
				m.selOrder = append(m.selOrder[:i], m.selOrder[i+1:]...)
				break
			}
		}
		return
	}
	m.sel[it.ID] = it
	m.selOrder = append(m.selOrder, it.ID)
}

func (m *Model) selectAllOnPage(on bool) {
	for _, it := range m.items {
		_, exists := m.sel[it.ID]
		switch {
		case on && !exists:
			m.sel[it.ID] = it
			m.selOrder = append(m.selOrder, it.ID)
		case !on && exists:
			delete(m.sel, it.ID)
		}
	}
	if !on {
		m.selOrder = m.selOrder[:0]
		ids := make([]int, 0, len(m.sel))
		for id := range m.sel {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		m.selOrder = append(m.selOrder, ids...)
	}
}

// startDownload runs the downloader in the background, streaming events back
// into the update loop.
func (m *Model) startDownload() tea.Cmd {
	items := m.targets()
	if len(items) == 0 {
		m.setStatus("nothing to download", true)
		return nil
	}
	if m.dl.active {
		m.setStatus("a download is already running", true)
		return nil
	}

	ch := make(chan tea.Msg, 64)
	ctx, cancel := context.WithCancel(context.Background())
	m.dlCh, m.dlStop = ch, cancel
	m.dl = dlState{active: true, total: len(items)}

	d := download.New(m.opts.OutputDir)
	d.Concurrency = m.opts.Concurrency
	d.Variant = m.opts.Variant
	d.Template = m.opts.Template
	d.Overwrite = m.opts.Overwrite

	var lastSend time.Time
	d.Progress = func(it pixabay.Item, done, total int64) {
		// Throttle: a 4K video would otherwise flood the event loop.
		if time.Since(lastSend) < 80*time.Millisecond {
			return
		}
		lastSend = time.Now()
		pct := 0.0
		if total > 0 {
			pct = float64(done) / float64(total)
		}
		select {
		case ch <- dlEventMsg{current: fmt.Sprintf("%d", it.ID), pct: pct}:
		default:
		}
	}
	d.OnResult = func(r download.Result) {
		rc := r
		select {
		case ch <- dlEventMsg{res: &rc}:
		case <-ctx.Done():
		}
	}

	go func() {
		all, err := d.Run(ctx, items)
		ch <- dlEventMsg{done: true, err: err, all: all}
		close(ch)
	}()
	return waitForDL(ch)
}

func waitForDL(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

func (m *Model) setStatus(s string, isErr bool) {
	m.status, m.isError = s, isErr
}

// openBrowser opens a Pixabay page in the user's default browser.
func openBrowser(url string) tea.Cmd {
	return func() tea.Msg {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", url)
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		default:
			cmd = exec.Command("xdg-open", url)
		}
		if err := cmd.Start(); err != nil {
			return statusMsg{text: "could not open browser: " + err.Error(), isErr: true}
		}
		return statusMsg{text: "opened " + url}
	}
}

type statusMsg struct {
	text  string
	isErr bool
}
