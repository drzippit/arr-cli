package cli

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// releasePicker lets the person at the terminal pick one of recs, shown first
// in the order by (one of releaseSorts) and reverse give, and returns its
// index in recs.
type releasePicker func(title string, recs []releaseRecord, by string, reverse bool) (int, error)

// newReleasePicker returns a releasePicker that asks through in and out, or
// nil when either is not a terminal. Tests replace it.
var newReleasePicker = func(in io.Reader, out io.Writer) releasePicker {
	if !isTerminal(in) || !isTerminal(out) {
		return nil
	}
	return func(title string, recs []releaseRecord, by string, reverse bool) (int, error) {
		m := newReleasePickerModel(title, recs, by, reverse, lipgloss.NewRenderer(out))
		final, err := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out)).Run()
		if err != nil {
			return 0, err
		}
		m = final.(releasePickerModel)
		if m.chosen < 0 {
			return 0, errCancelled
		}
		return m.chosen, nil
	}
}

// releasePickerModel is the Release picker: a list of Releases with a
// cursor, which s, a and o sort by size, by age or in the App's order (the
// same key again reverses), and / narrows by name.
type releasePickerModel struct {
	title string
	recs  []releaseRecord
	// view holds the indexes in recs of the rows shown, in the order shown.
	view    []int
	by      string
	reverse bool
	filter  textinput.Model
	// filtering is set while the filter is being typed.
	filtering bool
	cursor    int // index in view
	top       int // index in view of the first row on screen
	height    int // lines the terminal has
	// chosen is the index in recs of the Release picked, or -1.
	chosen int
	done   bool
	styles releasePickerStyles
}

type releasePickerStyles struct {
	title, header, cursor, dim, help lipgloss.Style
}

// pickerChrome is how many lines the picker draws besides its rows: the
// title, the header, the details of the Release under the cursor, the
// filter and the help line.
const pickerChrome = 5

func newReleasePickerModel(title string, recs []releaseRecord, by string, reverse bool, r *lipgloss.Renderer) releasePickerModel {
	f := textinput.New()
	f.Prompt = "/ "
	f.Placeholder = "part of a Release name"
	m := releasePickerModel{
		title: title, recs: recs, by: by, reverse: reverse, filter: f, height: 24, chosen: -1,
		styles: releasePickerStyles{
			title:  r.NewStyle().Bold(true),
			header: r.NewStyle().Bold(true),
			cursor: r.NewStyle().Foreground(lipgloss.Color("6")).Bold(true),
			dim:    r.NewStyle().Faint(true),
			help:   r.NewStyle().Foreground(lipgloss.Color("8")),
		},
	}
	m.refresh()
	return m
}

func (m releasePickerModel) Init() tea.Cmd { return nil }

// refresh rebuilds the rows shown from the sort order and the filter,
// keeping the cursor on the same Release when it is still shown.
func (m *releasePickerModel) refresh() {
	current := -1
	if m.cursor < len(m.view) {
		current = m.view[m.cursor]
	}
	order := releaseOrder(m.recs, m.by, m.reverse)
	query := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	// A new slice, since copies of the model share the old one.
	view := make([]int, 0, len(order))
	for _, i := range order {
		if query == "" || strings.Contains(strings.ToLower(m.recs[i].Release), query) {
			view = append(view, i)
		}
	}
	m.view = view
	m.cursor = max(0, slices.Index(m.view, current))
	m.scroll()
}

// releaseOrder gives the indexes of recs, which are in the App's order, in
// the order by (one of releaseSorts) and reverse ask for: by size largest
// first, by age newest first, and reverse turning it round.
func releaseOrder(recs []releaseRecord, by string, reverse bool) []int {
	order := make([]int, len(recs))
	for i := range order {
		order[i] = i
	}
	switch by {
	case "size":
		slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(recs[b].Size, recs[a].Size) })
	case "age":
		slices.SortStableFunc(order, func(a, b int) int { return recs[b].PublishDate.Compare(recs[a].PublishDate) })
	}
	if reverse {
		slices.Reverse(order)
	}
	return order
}

// rows is how many Releases fit on screen.
func (m releasePickerModel) rows() int { return max(1, m.height-pickerChrome) }

// scroll keeps the cursor on screen.
func (m *releasePickerModel) scroll() {
	switch {
	case m.cursor < m.top:
		m.top = m.cursor
	case m.cursor >= m.top+m.rows():
		m.top = m.cursor - m.rows() + 1
	}
	m.top = max(0, min(m.top, len(m.view)-m.rows()))
}

// sortBy sorts by by, or reverses the order when it already sorts by by.
func (m *releasePickerModel) sortBy(by string) {
	if m.by == by {
		m.reverse = !m.reverse
	} else {
		m.by, m.reverse = by, false
	}
	m.refresh()
}

func (m releasePickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = msg.Height
		m.scroll()
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.done = true
			return m, tea.Quit
		}
		if m.filtering {
			return m.updateFilter(msg)
		}
		switch msg.String() {
		case "up", "k":
			m.cursor = max(0, m.cursor-1)
		case "down", "j":
			m.cursor = min(len(m.view)-1, m.cursor+1)
		case "pgup":
			m.cursor = max(0, m.cursor-m.rows())
		case "pgdown":
			m.cursor = min(len(m.view)-1, m.cursor+m.rows())
		case "home", "g":
			m.cursor = 0
		case "end", "G":
			m.cursor = len(m.view) - 1
		case "s":
			m.sortBy("size")
		case "a":
			m.sortBy("age")
		case "o":
			m.sortBy("app")
		case "/":
			m.filtering = true
			return m, m.filter.Focus()
		case "esc":
			if m.filter.Value() != "" {
				m.filter.SetValue("")
				m.refresh()
				return m, nil
			}
			m.done = true
			return m, tea.Quit
		case "enter":
			if len(m.view) == 0 {
				return m, nil
			}
			m.chosen, m.done = m.view[m.cursor], true
			return m, tea.Quit
		}
		m.cursor = max(0, m.cursor)
		m.scroll()
	}
	return m, nil
}

// updateFilter handles a key while the filter is being typed: Return keeps
// it, Esc clears it, and anything else edits it.
func (m releasePickerModel) updateFilter(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		m.filtering = false
		m.filter.Blur()
		return m, nil
	case "esc":
		m.filtering = false
		m.filter.Blur()
		m.filter.SetValue("")
		m.refresh()
		return m, nil
	}
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	m.refresh()
	return m, cmd
}

// orderName says in words what order the rows are in.
func (m releasePickerModel) orderName() string {
	switch {
	case m.by == "size" && !m.reverse:
		return "sorted by size, largest first"
	case m.by == "size":
		return "sorted by size, smallest first"
	case m.by == "age" && !m.reverse:
		return "sorted by age, newest first"
	case m.by == "age":
		return "sorted by age, oldest first"
	case m.reverse:
		return "in the App's order, reversed"
	}
	return "in the App's order"
}

func (m releasePickerModel) View() string {
	if m.done {
		return ""
	}
	seeders := anyTorrent(m.recs)
	header := append([]string{"  "}, releaseHeader(seeders)...)
	cells := make([][]string, len(m.view))
	widths := make([]int, len(header))
	for i, h := range header {
		widths[i] = ansi.StringWidth(h)
	}
	// Columns are as wide as every Release needs, shown or not, so they do
	// not jump while sorting or filtering.
	for _, r := range m.recs {
		for i, c := range append([]string{"  "}, pickerRow(r, seeders)...) {
			widths[i] = max(widths[i], ansi.StringWidth(c))
		}
	}
	for i, idx := range m.view {
		mark := "  "
		if m.recs[idx].Rejected {
			mark = "✗ "
		}
		cells[i] = append([]string{mark}, pickerRow(m.recs[idx], seeders)...)
	}
	line := func(cs []string) string {
		parts := make([]string, len(cs))
		for i, c := range cs {
			parts[i] = c + strings.Repeat(" ", widths[i]-ansi.StringWidth(c))
		}
		return strings.TrimRight(strings.Join(parts, "  "), " ")
	}

	var b strings.Builder
	b.WriteString(m.styles.title.Render(m.title) + "\n")
	b.WriteString("  " + m.styles.header.Render(line(header)) + "\n")
	end := min(len(m.view), m.top+m.rows())
	for i := m.top; i < end; i++ {
		row := line(cells[i])
		switch {
		case i == m.cursor:
			b.WriteString(m.styles.cursor.Render("› " + row))
		case m.recs[m.view[i]].Rejected:
			b.WriteString("  " + m.styles.dim.Render(row))
		default:
			b.WriteString("  " + row)
		}
		b.WriteString("\n")
	}
	if len(m.view) == 0 {
		b.WriteString(m.styles.dim.Render("  No Release matches the filter") + "\n")
	}
	details := ""
	if m.cursor < len(m.view) {
		if r := m.recs[m.view[m.cursor]]; r.Rejected {
			details = "✗ " + strings.Join(r.Rejections, "; ")
		}
	}
	b.WriteString(m.styles.dim.Render(details) + "\n")
	if m.filtering || m.filter.Value() != "" {
		b.WriteString(m.filter.View() + "\n")
	}
	shown := ""
	if len(m.view) != len(m.recs) {
		shown = fmt.Sprintf(" · %d of %d shown", len(m.view), len(m.recs))
	}
	help := m.orderName() + shown + " · s size · a age · o App's order · / filter · enter grab · esc cancel"
	if m.filtering {
		help = "type to filter by name · enter keep the filter · esc clear it"
	}
	b.WriteString(m.styles.help.Render(help))
	return b.String()
}

// pickerRow gives r's cells in the picker: as in a Release table, but on
// one line, the rejections going to the details line.
func pickerRow(r releaseRecord, withSeeders bool) []string {
	row := []string{r.Release, orDash(r.Quality), formatSize(r.Size), formatAge(now().Sub(r.PublishDate)), orDash(r.Indexer), strconv.Itoa(r.CustomFormatScore)}
	if withSeeders {
		seeders := "-"
		if r.Seeders != nil {
			seeders = strconv.Itoa(*r.Seeders)
		}
		row = append(row, seeders)
	}
	return row
}
