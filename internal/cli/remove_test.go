package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/drzippit/arr-cli/internal/cli"
)

// removeRequest is a DELETE to a Media App's bulk editor: series/editor in
// Sonarr, movie/editor in Radarr.
type removeRequest struct {
	Path                   string
	SeriesIDs              []int `json:"seriesIds"`
	MovieIDs               []int `json:"movieIds"`
	DeleteFiles            *bool `json:"deleteFiles"`
	AddImportListExclusion *bool `json:"addImportListExclusion"`
	AddImportExclusion     *bool `json:"addImportExclusion"`
}

// fakeMediaAppForRemove replays app's recorded responses, with handler in
// front when it is set, and records every DELETE to the bulk editor,
// answering as the App does: 200 OK with no body.
func fakeMediaAppForRemove(t *testing.T, app string, handler http.Handler) (*httptest.Server, *[]removeRequest) {
	t.Helper()
	var removes []removeRequest
	next := handler
	if next == nil {
		next = recordedHandler(t, app)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != "/api/v3/series/editor" && r.URL.Path != "/api/v3/movie/editor" {
			t.Errorf("unexpected DELETE to %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		rr := removeRequest{Path: r.URL.Path}
		if err := json.Unmarshal(body, &rr); err != nil {
			t.Errorf("DELETE body: %v\n%s", err, body)
		}
		removes = append(removes, rr)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv, &removes
}

func TestRemoveTakesTheSelectionOutOfTheLibraryAndKeepsItsFiles(t *testing.T) {
	srv, removes := fakeMediaAppForRemove(t, "sonarr", nil)
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

	out, stderr, code := run(t, "sonarr", "remove", "shōgun", "--yes")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr)
	}
	if len(*removes) != 1 {
		t.Fatalf("want one request to the bulk editor, got %d", len(*removes))
	}
	r := (*removes)[0]
	if r.Path != "/api/v3/series/editor" || len(r.SeriesIDs) != 1 || r.SeriesIDs[0] != 12 ||
		r.DeleteFiles == nil || *r.DeleteFiles || r.AddImportListExclusion == nil || *r.AddImportListExclusion {
		t.Errorf("want Shōgun (12) removed, keeping files and adding no exclusion, got %+v", r)
	}
	for _, want := range []string{"Shōgun", "SIZE", "ON DISK", "kept"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestRemoveGivesTheRemovedMoviesAsJSON(t *testing.T) {
	srv, removes := fakeMediaAppForRemove(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	out, stderr, code := run(t, "radarr", "remove", "--missing", "--yes", "--json")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr)
	}
	if len(*removes) != 1 || (*removes)[0].Path != "/api/v3/movie/editor" || len((*removes)[0].MovieIDs) != 1 ||
		(*removes)[0].MovieIDs[0] != 1 || (*removes)[0].DeleteFiles == nil || *(*removes)[0].DeleteFiles ||
		(*removes)[0].AddImportExclusion == nil || *(*removes)[0].AddImportExclusion {
		t.Fatalf("want Good Will Hunting (1) removed in one request, keeping files, got %+v", *removes)
	}
	var recs []map[string]any
	if err := json.Unmarshal([]byte(out), &recs); err != nil || len(recs) != 1 {
		t.Fatalf("want one record: %v\n%s", err, out)
	}
	if recs[0]["title"] != "Good Will Hunting" || recs[0]["tmdbId"] != float64(489) ||
		recs[0]["filesDeleted"] != false || recs[0]["excluded"] != false {
		t.Errorf("want list's record plus filesDeleted and excluded, got %v", recs[0])
	}
}

func TestRemoveDryRunShowsThePlanAndRemovesNothing(t *testing.T) {
	srv, removes := fakeMediaAppForRemove(t, "sonarr", nil)
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

	out, stderr, code := run(t, "sonarr", "remove", "--quality", "HD-1080p", "--dry-run")

	if code != 0 || len(*removes) != 0 {
		t.Fatalf("exit code %d, %d removes, stderr %s", code, len(*removes), stderr)
	}
	for _, want := range []string{"Severance", "Twin Peaks", "kept"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(stderr, "dry run; nothing removed") {
		t.Errorf("stderr should say nothing was removed: %q", stderr)
	}
}

func TestRemoveRefusesAnUnguardedSelectionBeforeSendingAnything(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"whole Library", []string{"--yes"}, "pass --all"},
		{"script without --yes", []string{"shōgun"}, "this would remove 1 Series; from a script pass --yes"},
		{"stdin without --yes", []string{"-"}, "with -, pass --yes or --dry-run"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, removes := fakeMediaAppForRemove(t, "sonarr", nil)
			useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

			_, stderr, code := run(t, append([]string{"sonarr", "remove"}, c.args...)...)

			if code != 1 || len(*removes) != 0 || !strings.Contains(stderr, c.want) {
				t.Errorf("exit code %d, %d removes, stderr %q; want it to say %q", code, len(*removes), stderr, c.want)
			}
		})
	}
}

func TestRemoveRefusesRadarrOlderThanSupported(t *testing.T) {
	srv, removes := fakeMediaAppForRemove(t, "radarr", runningVersion("Radarr", "4.7.5.7809", recordedHandler(t, "radarr")))
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	_, stderr, code := run(t, "radarr", "remove", "matrix", "--yes")

	if code != 1 || !strings.Contains(stderr, "supports Radarr 5") || len(*removes) != 0 {
		t.Errorf("exit code %d, %d removes, stderr %q", code, len(*removes), stderr)
	}
}

func TestRemoveDeletesFilesAndExcludesOnlyWhenAsked(t *testing.T) {
	srv, removes := fakeMediaAppForRemove(t, "sonarr", nil)
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

	out, stderr, code := run(t, "sonarr", "remove", "shōgun", "--delete-files", "--exclude", "--yes", "--json")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr)
	}
	if len(*removes) != 1 {
		t.Fatalf("want one request, got %d", len(*removes))
	}
	r := (*removes)[0]
	if r.DeleteFiles == nil || !*r.DeleteFiles || r.AddImportListExclusion == nil || !*r.AddImportListExclusion {
		t.Errorf("want deleteFiles and addImportListExclusion sent, got %+v", r)
	}
	var recs []map[string]any
	if err := json.Unmarshal([]byte(out), &recs); err != nil || len(recs) != 1 ||
		recs[0]["filesDeleted"] != true || recs[0]["excluded"] != true {
		t.Errorf("want filesDeleted and excluded true: %v\n%s", err, out)
	}
}

func TestRemoveExcludesMoviesWithRadarrsOwnField(t *testing.T) {
	srv, removes := fakeMediaAppForRemove(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	out, stderr, code := run(t, "radarr", "remove", "matrix", "--exclude", "--yes")

	if code != 0 || len(*removes) != 1 {
		t.Fatalf("exit code %d, %d removes, stderr: %s", code, len(*removes), stderr)
	}
	r := (*removes)[0]
	if r.AddImportExclusion == nil || !*r.AddImportExclusion || r.DeleteFiles == nil || *r.DeleteFiles {
		t.Errorf("want addImportExclusion sent and files kept, got %+v", r)
	}
	if !strings.Contains(out, "kept") {
		t.Errorf("want the files shown as kept:\n%s", out)
	}
}

func TestRemoveWithNoQueryInATerminalPicksFromTheWholeLibraryWithNothingTicked(t *testing.T) {
	srv, removes := fakeMediaAppForRemove(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	var shown []string
	var startTicked bool
	cli.SetPicker(t, func(_ string, options []string, ticked bool) ([]int, error) {
		shown, startTicked = options, ticked
		return []int{slices.IndexFunc(options, func(o string) bool { return strings.Contains(o, "The Matrix") })}, nil
	})
	answerRemovePrompts(t, func(int) int { return 0 }, false)

	_, stderr, code := run(t, "radarr", "remove")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr)
	}
	if len(shown) != 3 || startTicked {
		t.Errorf("want all 3 Movies shown with none ticked, got %q, ticked %v", shown, startTicked)
	}
	if len(*removes) != 1 || len((*removes)[0].MovieIDs) != 1 || (*removes)[0].MovieIDs[0] != 2 {
		t.Errorf("want only The Matrix (2) removed, got %+v", *removes)
	}
}

func TestRemovePickerShowsEachTitlesSizeOnDisk(t *testing.T) {
	srv, _ := fakeMediaAppForRemove(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	var shown []string
	var startTicked bool
	cli.SetPicker(t, func(_ string, options []string, ticked bool) ([]int, error) {
		shown, startTicked = options, ticked
		return nil, nil
	})

	_, stderr, code := run(t, "radarr", "remove", "--monitored")

	if code != 0 || !strings.Contains(stderr, "nothing picked; nothing removed") {
		t.Fatalf("exit code %d, stderr: %s", code, stderr)
	}
	if !startTicked {
		t.Error("with a filter, the picker should start with every match ticked")
	}
	want := []string{"Good Will Hunting (1997) · no files", "The Matrix (1999) · 8.0 GiB"}
	if !slices.Equal(shown, want) {
		t.Errorf("shown %q, want %q", shown, want)
	}
}

func TestRemoveWithNoQueryStillNeedsAllFromAScript(t *testing.T) {
	for _, flag := range []string{"--yes", "--dry-run"} {
		srv, removes := fakeMediaAppForRemove(t, "radarr", nil)
		useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
		cli.SetPicker(t, func(string, []string, bool) ([]int, error) { t.Errorf("picker shown with %s", flag); return nil, nil })

		_, stderr, code := run(t, "radarr", "remove", flag)

		if code != 1 || len(*removes) != 0 || !strings.Contains(stderr, "pass --all") {
			t.Errorf("%s: exit code %d, %d removes, stderr %q", flag, code, len(*removes), stderr)
		}
	}
}

// removePrompts records what remove asked at the terminal, answering with the
// option chosen and the yes/no given.
type removePrompts struct {
	title    string
	options  []string
	selected int
	question string
}

func answerRemovePrompts(t *testing.T, choose func(selected int) int, confirm bool) *removePrompts {
	t.Helper()
	p := &removePrompts{selected: -1}
	cli.SetChooser(t, func(title string, options []string, selected int) (int, error) {
		p.title, p.options, p.selected = title, options, selected
		return choose(selected), nil
	})
	cli.SetConfirm(t, func(q string) (bool, error) { p.question = q; return confirm, nil })
	return p
}

func TestRemoveInATerminalAsksWhetherToKeepOrDeleteTheFiles(t *testing.T) {
	cases := []struct {
		name        string
		choose      int
		confirm     bool
		wantRemoves int
		wantDelete  bool
		wantAsked   bool
	}{
		{"keep files", 0, false, 1, false, false},
		{"delete files, confirmed", 1, true, 1, true, true},
		{"delete files, then no", 1, false, 0, false, true},
		{"cancel", 2, true, 0, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, removes := fakeMediaAppForRemove(t, "radarr", nil)
			useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
			p := answerRemovePrompts(t, func(int) int { return c.choose }, c.confirm)
			cli.SetPicker(t, func(_ string, options []string, _ bool) ([]int, error) { return []int{0, 1}, nil })

			_, stderr, code := run(t, "radarr", "remove", "--monitored")

			if p.title != "Remove 2 Movies from radarr?" {
				t.Errorf("asked %q", p.title)
			}
			wantOptions := []string{"Remove, keep files on disk", "Remove and delete files on disk (8.0 GiB)", "Cancel"}
			if !slices.Equal(p.options, wantOptions) || p.selected != 2 {
				t.Errorf("options %q starting on %d, want %q starting on Cancel", p.options, p.selected, wantOptions)
			}
			if asked := p.question != ""; asked != c.wantAsked {
				t.Errorf("asked a second time: %v (%q), want %v", asked, p.question, c.wantAsked)
			} else if asked && p.question != "This deletes 8.0 GiB from disk and cannot be undone. Delete?" {
				t.Errorf("second question %q", p.question)
			}
			if len(*removes) != c.wantRemoves {
				t.Fatalf("exit code %d, %d removes, stderr %q", code, len(*removes), stderr)
			}
			if c.wantRemoves == 0 && (code != 1 || !strings.Contains(stderr, "cancelled")) {
				t.Errorf("want cancelled, got exit code %d, stderr %q", code, stderr)
			}
			if c.wantRemoves == 1 && (code != 0 || *(*removes)[0].DeleteFiles != c.wantDelete) {
				t.Errorf("exit code %d, deleteFiles %v, want %v", code, *(*removes)[0].DeleteFiles, c.wantDelete)
			}
		})
	}
}

func TestRemovePressingReturnThroughEveryPromptCancels(t *testing.T) {
	srv, removes := fakeMediaAppForRemove(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	answerRemovePrompts(t, func(selected int) int { return selected }, false)

	_, stderr, code := run(t, "radarr", "remove", "matrix")

	if code != 1 || len(*removes) != 0 || !strings.Contains(stderr, "cancelled") {
		t.Errorf("exit code %d, %d removes, stderr %q", code, len(*removes), stderr)
	}
}

func TestRemoveWithDeleteFilesInATerminalGoesStraightToTheSecondConfirm(t *testing.T) {
	srv, removes := fakeMediaAppForRemove(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	p := answerRemovePrompts(t, func(int) int { t.Error("asked to choose"); return 2 }, true)

	_, stderr, code := run(t, "radarr", "remove", "matrix", "--delete-files", "--exclude")

	if code != 0 || len(*removes) != 1 || !*(*removes)[0].DeleteFiles || !*(*removes)[0].AddImportExclusion {
		t.Fatalf("exit code %d, removes %+v, stderr %q", code, *removes, stderr)
	}
	if p.question != "This deletes 8.0 GiB from disk and cannot be undone. Remove 1 Movie from radarr, delete its files and exclude it from import lists?" {
		t.Errorf("asked %q", p.question)
	}
}

func TestRemoveInATerminalNamesTheExclusionInItsQuestion(t *testing.T) {
	srv, _ := fakeMediaAppForRemove(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	p := answerRemovePrompts(t, func(int) int { return 2 }, false)

	run(t, "radarr", "remove", "matrix", "--exclude")

	if p.title != "Remove 1 Movie from radarr and exclude it from import lists?" {
		t.Errorf("asked %q", p.title)
	}
}

func TestRemoveWarnsAboutDownloadsInTheQueueItWillNotCancel(t *testing.T) {
	for _, args := range [][]string{
		{"--quality", "WEB-2160p", "--dry-run"},
		{"--quality", "WEB-2160p", "--yes", "--json"},
	} {
		srv, _ := fakeMediaAppForRemove(t, "sonarr", nil)
		useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

		out, stderr, code := run(t, append([]string{"sonarr", "remove"}, args...)...)

		if code != 0 {
			t.Fatalf("%v: exit code %d, stderr: %s", args, code, stderr)
		}
		// Shōgun (12) has a Download in the recorded Queue.
		if !strings.Contains(stderr, "1 of these Series has Downloads in the Queue; removing does not cancel them") {
			t.Errorf("%v: stderr should warn about Shōgun's Download: %q", args, stderr)
		}
		if strings.Contains(out, "Queue") {
			t.Errorf("%v: the warning belongs on stderr, not in the output:\n%s", args, out)
		}
	}
}

func TestRemoveInATerminalWarnsAboutDownloadsBeforeAsking(t *testing.T) {
	srv, _ := fakeMediaAppForRemove(t, "sonarr", nil)
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})
	p := answerRemovePrompts(t, func(int) int { return 2 }, false)

	run(t, "sonarr", "remove", "shōgun")

	if !strings.Contains(p.title, "1 of these Series has Downloads in the Queue; removing does not cancel them") {
		t.Errorf("want the warning in the question, got %q", p.title)
	}
}

func TestRemoveStillRemovesWhenTheQueueCannotBeRead(t *testing.T) {
	recorded := recordedHandler(t, "sonarr")
	srv, removes := fakeMediaAppForRemove(t, "sonarr", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/queue" {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		recorded.ServeHTTP(w, r)
	}))
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

	_, stderr, code := run(t, "sonarr", "remove", "shōgun", "--yes")

	if code != 0 || len(*removes) != 1 || strings.Contains(stderr, "Queue") {
		t.Errorf("exit code %d, %d removes, stderr %q", code, len(*removes), stderr)
	}
}

func TestRemoveTitlesWithoutFilesAsksWithoutASize(t *testing.T) {
	srv, removes := fakeMediaAppForRemove(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	p := answerRemovePrompts(t, func(int) int { return 1 }, true)

	_, stderr, code := run(t, "radarr", "remove", "good will hunting")

	if code != 0 || len(*removes) != 1 {
		t.Fatalf("exit code %d, %d removes, stderr %q", code, len(*removes), stderr)
	}
	if len(p.options) != 3 || p.options[1] != "Remove and delete files on disk (no files)" {
		t.Errorf("options %q", p.options)
	}
	if p.question != "This deletes their files from disk and cannot be undone. Delete?" {
		t.Errorf("second question %q", p.question)
	}
}

func TestRemoveWithYesReadsTheQueueOnce(t *testing.T) {
	recorded := recordedHandler(t, "sonarr")
	reads := 0
	srv, _ := fakeMediaAppForRemove(t, "sonarr", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/queue" {
			reads++
		}
		recorded.ServeHTTP(w, r)
	}))
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

	if _, stderr, code := run(t, "sonarr", "remove", "shōgun", "--yes"); code != 0 {
		t.Fatalf("exit code %d, stderr %q", code, stderr)
	}
	if reads != 1 {
		t.Errorf("read the Queue %d times, want once", reads)
	}
}
