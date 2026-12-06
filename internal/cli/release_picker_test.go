package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// pickerReleases are four Releases in the App's order, as name, size in GiB
// and age in hours. The 2160p one is rejected.
func pickerReleases() []releaseRecord {
	base := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	mk := func(name string, gib int64, hours int, rejections ...string) releaseRecord {
		return releaseRecord{
			Release: name, Size: gib << 30, PublishDate: base.Add(-time.Duration(hours) * time.Hour),
			Quality: "WEBDL-1080p", Indexer: "stub", Rejected: len(rejections) > 0, Rejections: rejections,
		}
	}
	return []releaseRecord{
		mk("Heat.1995.2160p.REMUX-A", 60, 9000, "Not wanted in profile"),
		mk("Heat.1995.1080p.BluRay-B", 12, 700),
		mk("Heat.1995.1080p.WEB-DL-C", 6, 5),
		mk("Heat.1995.720p.WEB-DL-D", 3, 48),
	}
}

func newTestPicker(by string, reverse bool) releasePickerModel {
	return newReleasePickerModel("Grab which Release of Heat (1995)?", pickerReleases(), by, reverse, lipgloss.NewRenderer(nil))
}

// press sends keys to m, one at a time, as the person at the terminal would
// type them; "enter", "esc" and "down" are those keys.
func press(m releasePickerModel, keys ...string) releasePickerModel {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "ctrl+c":
			msg = tea.KeyMsg{Type: tea.KeyCtrlC}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		next, _ := m.Update(msg)
		m = next.(releasePickerModel)
	}
	return m
}

// shown gives the names of the Releases m shows, in order.
func shown(m releasePickerModel) []string {
	var names []string
	for _, i := range m.view {
		names = append(names, m.recs[i].Release)
	}
	return names
}

func TestReleasePickerOpensInTheOrderAskedFor(t *testing.T) {
	cases := []struct {
		by      string
		reverse bool
		want    []string
	}{
		{"app", false, []string{"Heat.1995.2160p.REMUX-A", "Heat.1995.1080p.BluRay-B", "Heat.1995.1080p.WEB-DL-C", "Heat.1995.720p.WEB-DL-D"}},
		{"size", false, []string{"Heat.1995.2160p.REMUX-A", "Heat.1995.1080p.BluRay-B", "Heat.1995.1080p.WEB-DL-C", "Heat.1995.720p.WEB-DL-D"}},
		{"size", true, []string{"Heat.1995.720p.WEB-DL-D", "Heat.1995.1080p.WEB-DL-C", "Heat.1995.1080p.BluRay-B", "Heat.1995.2160p.REMUX-A"}},
		{"age", false, []string{"Heat.1995.1080p.WEB-DL-C", "Heat.1995.720p.WEB-DL-D", "Heat.1995.1080p.BluRay-B", "Heat.1995.2160p.REMUX-A"}},
	}
	for _, tc := range cases {
		if got := shown(newTestPicker(tc.by, tc.reverse)); !slices.Equal(got, tc.want) {
			t.Errorf("%s reverse=%v: want %v, got %v", tc.by, tc.reverse, tc.want, got)
		}
	}
}

func TestReleasePickerSortsByKeyAndReversesOnTheSameKeyAgain(t *testing.T) {
	m := newTestPicker("app", false)

	m = press(m, "a")
	if got := shown(m); got[0] != "Heat.1995.1080p.WEB-DL-C" || !strings.Contains(m.View(), "sorted by age, newest first") {
		t.Errorf("a: want newest first, got %v", got)
	}
	m = press(m, "a")
	if got := shown(m); got[0] != "Heat.1995.2160p.REMUX-A" || !strings.Contains(m.View(), "sorted by age, oldest first") {
		t.Errorf("a a: want oldest first, got %v", got)
	}
	m = press(m, "s")
	if got := shown(m); got[0] != "Heat.1995.2160p.REMUX-A" || !strings.Contains(m.View(), "sorted by size, largest first") {
		t.Errorf("s: want largest first, got %v", got)
	}
	m = press(m, "s")
	if got := shown(m); got[0] != "Heat.1995.720p.WEB-DL-D" || !strings.Contains(m.View(), "sorted by size, smallest first") {
		t.Errorf("s s: want smallest first, got %v", got)
	}
	m = press(m, "o")
	if got := shown(m); got[1] != "Heat.1995.1080p.BluRay-B" || !strings.Contains(m.View(), "in the App's order") {
		t.Errorf("o: want the App's order, got %v", got)
	}
}

func TestReleasePickerKeepsTheCursorOnItsReleaseWhenSorting(t *testing.T) {
	m := press(newTestPicker("app", false), "down", "down") // on the WEB-DL C

	m = press(m, "s", "enter")

	if m.chosen != 2 {
		t.Errorf("want the WEB-DL C (2) chosen after sorting, got %d", m.chosen)
	}
}

func TestReleasePickerPicksTheReleaseUnderTheCursor(t *testing.T) {
	m := press(newTestPicker("size", true), "down", "enter")

	// Smallest first, the second is the WEB-DL C, index 2 in the App's order.
	if m.chosen != 2 || !m.done {
		t.Errorf("want 2 chosen, got %d (done %v)", m.chosen, m.done)
	}
}

func TestReleasePickerFiltersByName(t *testing.T) {
	m := press(newTestPicker("app", false), "/", "w", "e", "b")

	if got := shown(m); !slices.Equal(got, []string{"Heat.1995.1080p.WEB-DL-C", "Heat.1995.720p.WEB-DL-D"}) {
		t.Errorf("filter web: got %v", got)
	}
	if !strings.Contains(m.View(), "/ web") {
		t.Errorf("filter not shown:\n%s", m.View())
	}
	// Return keeps the filter, so the next Return picks.
	m = press(m, "enter", "down", "enter")
	if m.chosen != 3 {
		t.Errorf("want the 720p (3) chosen from the filtered rows, got %d", m.chosen)
	}
}

func TestReleasePickerClearsTheFilterOnEsc(t *testing.T) {
	m := press(newTestPicker("app", false), "/", "w", "e", "b", "esc")

	if got := shown(m); len(got) != 4 || m.filtering {
		t.Errorf("want every Release shown again, got %v (filtering %v)", got, m.filtering)
	}
	// Keys sort again once the filter is gone.
	if m = press(m, "s"); m.by != "size" {
		t.Errorf("s after esc: want sorted by size, got %q", m.by)
	}
}

func TestReleasePickerShowsWhyTheReleaseUnderTheCursorIsRejected(t *testing.T) {
	m := newTestPicker("app", false)

	if !strings.Contains(m.View(), "✗ Not wanted in profile") {
		t.Errorf("rejection not shown for the rejected Release:\n%s", m.View())
	}
	if m = press(m, "down"); strings.Contains(m.View(), "Not wanted in profile") {
		t.Errorf("rejection shown for an allowed Release:\n%s", m.View())
	}
}

func TestReleasePickerCancelsOnEscOrCtrlC(t *testing.T) {
	for _, key := range []string{"esc", "ctrl+c"} {
		if m := press(newTestPicker("app", false), "down", key); m.chosen != -1 || !m.done {
			t.Errorf("%s: want nothing chosen, got %d (done %v)", key, m.chosen, m.done)
		}
	}
}

func TestReleasePickerScrollsToKeepTheCursorOnScreen(t *testing.T) {
	m := newTestPicker("app", false)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: pickerChrome + 2})
	m = next.(releasePickerModel)

	m = press(m, "down", "down", "down")

	view := m.View()
	if strings.Contains(view, "REMUX-A") || strings.Contains(view, "BluRay-B") || !strings.Contains(view, "› ") || !strings.Contains(view, "720p.WEB-DL-D") {
		t.Errorf("want the last two Releases on screen:\n%s", view)
	}
}
