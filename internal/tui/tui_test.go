package tui

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdddf/pixa/internal/pixabay"
	"github.com/fdddf/pixa/internal/preview"
)

func sampleItems(n int) []pixabay.Item {
	out := make([]pixabay.Item, n)
	for i := range out {
		out[i] = pixabay.Item{
			Kind: pixabay.KindImage, ID: 1000 + i, Type: "photo",
			Tags: []string{"cat", "animal", "pet"}, User: "somebody",
			PageURL: "https://pixabay.com/photos/cat-1/",
			Variants: []pixabay.Variant{
				{Name: "large", URL: "https://cdn/large.jpg", Width: 1280, Height: 853},
				{Name: "webformat", URL: "https://cdn/web.jpg", Width: 640, Height: 427},
			},
		}
	}
	return out
}

// newTestModel returns a sized model already holding results.
func newTestModel(t *testing.T, n int) Model {
	t.Helper()
	m := New(Options{
		Query:       pixabay.Query{Kind: pixabay.KindImage, Q: "cat"},
		OutputDir:   "/tmp/out",
		Variant:     "best",
		PreviewMode: preview.ModeNone, // no network in tests
	})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = mm.(Model)
	mm, _ = m.Update(searchDoneMsg{
		gen: m.searchGen,
		res: &pixabay.Result{Kind: pixabay.KindImage, Total: 500, TotalHits: 500, Page: 1, PerPage: 20, Items: sampleItems(n)},
	})
	return mm.(Model)
}

func press(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "space":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

func TestViewRendersWithinTheWindow(t *testing.T) {
	for _, size := range []struct{ w, h int }{{100, 30}, {80, 24}, {60, 20}, {40, 12}, {200, 50}} {
		m := newTestModel(t, 25)
		mm, _ := m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		m = mm.(Model)

		out := m.View()
		if out == "" {
			t.Fatalf("%dx%d rendered nothing", size.w, size.h)
		}
		lines := strings.Split(out, "\n")
		if len(lines) > size.h {
			t.Errorf("%dx%d rendered %d rows, want at most %d", size.w, size.h, len(lines), size.h)
		}
		if !strings.Contains(out, "1000") {
			t.Errorf("%dx%d did not render the first result", size.w, size.h)
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w > size.w {
				t.Errorf("%dx%d: line %d is %d columns wide and will wrap", size.w, size.h, i, w)
			}
		}
	}
}

// With a preview pane holding a rendered image, every line must still fit the
// window: an overflowing line wraps and pushes the layout off the screen.
func TestViewWithPreviewImageDoesNotOverflow(t *testing.T) {
	for _, size := range []struct{ w, h int }{{120, 36}, {100, 30}, {80, 24}, {72, 20}} {
		m := newTestModel(t, 40)
		m.opts.PreviewMode = preview.ModeBlocks
		m.thumb = gradientImage(150, 100)
		m.thumbFor = m.items[0].ThumbURL
		mm, _ := m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		m = mm.(Model)

		lines := strings.Split(m.View(), "\n")
		if len(lines) > size.h {
			t.Errorf("%dx%d rendered %d rows, want at most %d", size.w, size.h, len(lines), size.h)
		}
		blockRows := 0
		for i, line := range lines {
			if w := lipgloss.Width(line); w > size.w {
				t.Errorf("%dx%d: line %d is %d columns wide and will wrap", size.w, size.h, i, w)
			}
			if strings.ContainsRune(line, '▀') {
				blockRows++
			}
		}
		listW, prevW := m.paneWidths()
		if prevW > 0 && blockRows == 0 {
			t.Errorf("%dx%d has a %d-column preview pane but drew no image", size.w, size.h, prevW)
		}
		if listW < 1 {
			t.Errorf("%dx%d left no room for the list", size.w, size.h)
		}
	}
}

func gradientImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 255 / w), G: uint8(y * 255 / h), B: 90, A: 255})
		}
	}
	return img
}

func TestNavigationStaysInBounds(t *testing.T) {
	m := newTestModel(t, 5)
	m = press(t, m, "k", "k", "k") // up past the top
	if m.cursor != 0 {
		t.Errorf("cursor = %d after moving up from the top, want 0", m.cursor)
	}
	m = press(t, m, "j", "j", "j", "j", "j", "j", "j") // down past the end
	if m.cursor != 4 {
		t.Errorf("cursor = %d after moving past the end, want 4", m.cursor)
	}
	m = press(t, m, "g")
	if m.cursor != 0 {
		t.Errorf("g did not jump to the top: %d", m.cursor)
	}
	m = press(t, m, "G")
	if m.cursor != 4 {
		t.Errorf("G did not jump to the end: %d", m.cursor)
	}
}

func TestScrollFollowsTheCursor(t *testing.T) {
	m := newTestModel(t, 100)
	rows := m.listRows()
	for i := 0; i < rows+5; i++ {
		m = press(t, m, "j")
	}
	if m.cursor < m.scroll || m.cursor >= m.scroll+rows {
		t.Errorf("cursor %d is outside the visible window [%d,%d)", m.cursor, m.scroll, m.scroll+rows)
	}
	// The cursor must stay on screen in the rendered output too.
	if !strings.Contains(m.View(), formatID(m.items[m.cursor].ID)) {
		t.Error("the cursor's row is not visible in the rendered view")
	}
}

func formatID(id int) string {
	s := ""
	for n := id; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}

func TestSelectionAndDownloadTargets(t *testing.T) {
	m := newTestModel(t, 5)

	// Nothing selected: the action targets the item under the cursor.
	if got := m.targets(); len(got) != 1 || got[0].ID != 1000 {
		t.Fatalf("targets with no selection = %v", got)
	}

	m = press(t, m, "space") // selects 1000 and advances
	m = press(t, m, "space") // selects 1001
	if len(m.sel) != 2 {
		t.Fatalf("selected %d items, want 2", len(m.sel))
	}
	got := m.targets()
	if len(got) != 2 || got[0].ID != 1000 || got[1].ID != 1001 {
		t.Errorf("targets = %v, want the selection in order", got)
	}

	// Toggling off removes it from both the set and the order.
	m = press(t, m, "up", "space")
	if _, ok := m.sel[1001]; ok {
		t.Error("1001 is still selected after toggling it off")
	}
	if len(m.targets()) != 1 {
		t.Errorf("targets = %v after deselecting", m.targets())
	}

	m = press(t, m, "a")
	if len(m.sel) != 5 {
		t.Errorf("'a' selected %d items, want all 5", len(m.sel))
	}
	m = press(t, m, "A")
	if len(m.sel) != 0 {
		t.Errorf("'A' left %d items selected", len(m.sel))
	}
}

func TestSearchBoxFocus(t *testing.T) {
	m := newTestModel(t, 3)
	if m.focus != focusList {
		t.Fatalf("focus = %v, want the list", m.focus)
	}
	m = press(t, m, "/")
	if m.focus != focusInput {
		t.Fatal("'/' did not focus the search box")
	}
	// Typing must go to the box, not trigger list shortcuts.
	m = press(t, m, "d", "o", "g")
	if !strings.HasSuffix(m.input.Value(), "dog") {
		t.Errorf("input = %q, want it to end with 'dog'", m.input.Value())
	}
	if len(m.sel) != 0 {
		t.Error("typing in the search box changed the selection")
	}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if next.(Model).focus != focusList {
		t.Error("esc did not return focus to the list")
	}
}

func TestToggleKindReSearches(t *testing.T) {
	m := newTestModel(t, 3)
	m2, cmd := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = m2.(Model)
	if m.query.Kind != pixabay.KindVideo {
		t.Errorf("kind = %v after tab, want video", m.query.Kind)
	}
	if cmd == nil {
		t.Error("switching kind did not trigger a new search")
	}
	if !strings.Contains(m.View(), "videos") {
		t.Error("the header does not show that videos are being searched")
	}
}

func TestCycleVariantOnlyOffersRealSizes(t *testing.T) {
	m := newTestModel(t, 3)
	seen := map[string]bool{}
	for i := 0; i < 6; i++ {
		m = press(t, m, "v")
		seen[m.opts.Variant] = true
		if _, ok := m.items[m.cursor].Variant(m.opts.Variant); !ok {
			t.Fatalf("cycled to %q, which this item does not have", m.opts.Variant)
		}
	}
	for _, want := range []string{"best", "large", "webformat", "worst"} {
		if !seen[want] {
			t.Errorf("cycling never offered %q (saw %v)", want, seen)
		}
	}
}

func TestEmptyResultsRenderGuidance(t *testing.T) {
	m := New(Options{Query: pixabay.Query{Q: "asdkjhaskdjh"}, OutputDir: "/tmp", PreviewMode: preview.ModeNone})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	m = mm.(Model)
	mm, _ = m.Update(searchDoneMsg{gen: m.searchGen, res: &pixabay.Result{PerPage: 20}})
	m = mm.(Model)

	out := m.View()
	if !strings.Contains(out, "No results") {
		t.Errorf("empty results did not explain themselves:\n%s", out)
	}
	// Acting on nothing must not panic.
	press(t, m, "space", "j", "k", "v", "d")
}

func TestSearchErrorIsShown(t *testing.T) {
	m := newTestModel(t, 3)
	mm, _ := m.Update(searchDoneMsg{gen: m.searchGen, err: errBoom{}})
	if !strings.Contains(mm.(Model).View(), "boom") {
		t.Error("the search error is not visible in the view")
	}
}

type errBoom struct{}

func (errBoom) Error() string { return "boom: something went wrong\nsecond line" }

func TestStaleSearchIsIgnored(t *testing.T) {
	m := newTestModel(t, 5)
	// A response from an older generation must not replace newer results.
	mm, _ := m.Update(searchDoneMsg{gen: m.searchGen - 1, res: &pixabay.Result{PerPage: 20, Items: sampleItems(1)}})
	if len(mm.(Model).items) != 5 {
		t.Errorf("a stale response overwrote the results: %d items", len(mm.(Model).items))
	}
}

func TestHelpOverlay(t *testing.T) {
	m := press(t, newTestModel(t, 3), "?")
	out := m.View()
	for _, want := range []string{"download", "orientation:vertical", "-ai"} {
		if !strings.Contains(out, want) {
			t.Errorf("help does not mention %q", want)
		}
	}
	m = press(t, m, "j") // any key dismisses
	if m.showAll {
		t.Error("help overlay did not close")
	}
}

func TestQueryToDSLRoundTrips(t *testing.T) {
	in := pixabay.Query{
		Kind: pixabay.KindImage, Q: "cat", Orientation: "vertical",
		Category: "animals", MinWidth: 1920, ExcludeAI: true, EditorsChoice: true,
	}
	var out pixabay.Query
	out.ApplyDSL(queryToDSL(in))
	if out.Q != in.Q || out.Orientation != in.Orientation || out.Category != in.Category ||
		out.MinWidth != in.MinWidth || !out.ExcludeAI || !out.EditorsChoice {
		t.Errorf("round trip lost filters:\n in: %+v\nout: %+v\ndsl: %q", in, out, queryToDSL(in))
	}
}

// The command Init returns must carry the generation the model will accept.
// Getting this wrong silently discards the very first page of results.
func TestInitSearchIsNotTreatedAsStale(t *testing.T) {
	m := New(Options{
		Client:      pixabay.New("k", pixabay.WithCache(nil)),
		Query:       pixabay.Query{Kind: pixabay.KindImage, Q: "cat"},
		OutputDir:   "/tmp/out",
		PreviewMode: preview.ModeNone,
	})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = mm.(Model)

	if m.Init() == nil {
		t.Fatal("Init did not start a search for the seeded query")
	}
	// Deliver what that search would produce.
	res := &pixabay.Result{Kind: pixabay.KindImage, TotalHits: 500, Page: 1, PerPage: 60, Items: sampleItems(3)}
	mm, _ = m.Update(searchDoneMsg{gen: m.searchGen, q: m.queryFor(1), res: res})
	m = mm.(Model)

	if len(m.items) != 3 {
		t.Fatalf("the first search produced %d items; results were dropped as stale", len(m.items))
	}
	if m.query.Q != "cat" {
		t.Errorf("query = %q after the search landed", m.query.Q)
	}
	if !strings.Contains(m.View(), "1000") {
		t.Error("results are not rendered")
	}
}

func TestPagingUsesTheNextGeneration(t *testing.T) {
	m := newTestModel(t, 5)
	m.opts.Client = pixabay.New("k", pixabay.WithCache(nil))
	before := m.searchGen

	m2, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	m = m2.(Model)
	if cmd == nil {
		t.Fatal("'n' did not start a search for the next page")
	}
	if m.searchGen != before+1 {
		t.Errorf("searchGen = %d, want %d", m.searchGen, before+1)
	}
	// The response for that page must be accepted, and update the page shown.
	q := m.queryFor(2)
	mm, _ := m.Update(searchDoneMsg{gen: m.searchGen, q: q, res: &pixabay.Result{TotalHits: 500, Page: 2, PerPage: 60, Items: sampleItems(2)}})
	m = mm.(Model)
	if len(m.items) != 2 || m.query.Page != 2 {
		t.Errorf("page 2 not applied: %d items, page %d", len(m.items), m.query.Page)
	}
}
