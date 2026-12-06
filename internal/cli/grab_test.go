package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/drzippit/arr-cli/internal/cli"
)

// grabRequest is a POST to a Media App's release API, which grabs a Release
// from its cache of recent searches.
type grabRequest struct {
	GUID      string `json:"guid"`
	IndexerID int    `json:"indexerId"`
}

// fakeMediaAppForGrab replays app's recorded responses, with handler in
// front when it is set, and records every Grab. A Grab whose guid is
// expired is answered as an App answers one no longer in its cache.
func fakeMediaAppForGrab(t *testing.T, app string, handler http.Handler) (*httptest.Server, *[]grabRequest) {
	t.Helper()
	var grabs []grabRequest
	next := handler
	if next == nil {
		next = recordedHandler(t, app)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != "/api/v3/release" {
			t.Errorf("unexpected POST to %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var g grabRequest
		if err := json.Unmarshal(body, &g); err != nil {
			t.Errorf("POST body: %v\n%s", err, body)
		}
		grabs = append(grabs, g)
		w.Header().Set("Content-Type", "application/json")
		if g.GUID == "expired" {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"message": "Couldn't find requested release in cache, try searching again"}`))
			return
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	SetNowForReleases(t)
	return srv, &grabs
}

// releaseJSON gives the Release of the Matrix named name as releases --json
// prints it, one record.
func releaseJSON(t *testing.T, name string) string {
	t.Helper()
	srv, _ := fakeMediaAppForReleases(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	out, stderr, code := run(t, "radarr", "releases", "matrix", "--json")
	if code != 0 {
		t.Fatalf("releases: exit code %d, stderr: %s", code, stderr)
	}
	for _, r := range decodeRecords(t, out) {
		if r["release"] == name {
			return mustJSON(r)
		}
	}
	t.Fatalf("no Release %s", name)
	return ""
}

func TestGrabTakesAReleaseFromStdin(t *testing.T) {
	for name, stdin := range map[string]func(string) string{
		"one record":    func(r string) string { return r },
		"a list of one": func(r string) string { return "[" + r + "]" },
	} {
		t.Run(name, func(t *testing.T) {
			rec := releaseJSON(t, webdl)
			srv, grabs := fakeMediaAppForGrab(t, "radarr", nil)
			useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

			out, stderr, code := runWithStdin(t, stdin(rec), "radarr", "grab", "-")

			if code != 0 {
				t.Fatalf("exit code %d, stderr: %s", code, stderr)
			}
			if len(*grabs) != 1 || (*grabs)[0].IndexerID != 1 || !strings.HasPrefix((*grabs)[0].GUID, "stub-Stub.Movie.2000.1080p.WEB-DL") {
				t.Errorf("want the WEB-DL grabbed, got %+v", *grabs)
			}
			if !strings.Contains(out, webdl) || !strings.Contains(stderr, "grabbed "+webdl+"; it is in radarr's Queue") {
				t.Errorf("stdout %q, stderr %q", out, stderr)
			}
		})
	}
}

func TestGrabGivesTheGrabbedReleaseAsJSON(t *testing.T) {
	rec := releaseJSON(t, webdl)
	srv, _ := fakeMediaAppForGrab(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	out, stderr, code := runWithStdin(t, rec, "radarr", "grab", "-", "--json")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr)
	}
	recs := decodeRecords(t, out)
	if len(recs) != 1 || recs[0]["release"] != webdl || recs[0]["title"] != "The Matrix" || recs[0]["instance"] != "radarr" {
		t.Errorf("want the grabbed Release, got %v", recs)
	}
}

func TestGrabNeedsYesForARejectedRelease(t *testing.T) {
	rec := releaseJSON(t, sample)

	t.Run("without --yes", func(t *testing.T) {
		srv, grabs := fakeMediaAppForGrab(t, "radarr", nil)
		useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

		_, stderr, code := runWithStdin(t, rec, "radarr", "grab", "-")

		if code != 1 || len(*grabs) != 0 || !strings.Contains(stderr, "radarr rejected this Release: Sample; pass --yes to grab it anyway") {
			t.Errorf("exit code %d, %d grabs, stderr %q", code, len(*grabs), stderr)
		}
	})
	t.Run("with --yes", func(t *testing.T) {
		srv, grabs := fakeMediaAppForGrab(t, "radarr", nil)
		useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

		_, stderr, code := runWithStdin(t, rec, "radarr", "grab", "-", "--yes")

		if code != 0 || len(*grabs) != 1 {
			t.Errorf("exit code %d, %d grabs, stderr %q", code, len(*grabs), stderr)
		}
	})
}

func TestGrabRefusesStdinThatIsNotOneRelease(t *testing.T) {
	rec := releaseJSON(t, webdl)
	cases := []struct {
		name, stdin, refusal string
	}{
		{"nothing", "", "stdin is empty; pipe one Release from arr radarr releases --json"},
		{"two", "[" + rec + "," + rec + "]", "stdin has 2 Releases; grab takes one, as from jq '.[0]'"},
		{"none", "[]", "stdin has 0 Releases; grab takes one"},
		{"not JSON", "Stub.Movie\n", "stdin is not a Release as arr releases --json prints it"},
		{"a Title", `{"instance": "radarr", "title": "The Matrix", "tmdbId": 603}`, "stdin is not a Release as arr releases --json prints it: it has no guid and indexerId"},
		{"another Instance", strings.Replace(rec, `"instance":"radarr"`, `"instance":"radarr-4k"`, 1), `stdin has a Release from Instance "radarr-4k", not radarr`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, grabs := fakeMediaAppForGrab(t, "radarr", nil)
			useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

			_, stderr, code := runWithStdin(t, tc.stdin, "radarr", "grab", "-")

			if code != 1 || len(*grabs) != 0 || !strings.Contains(stderr, tc.refusal) {
				t.Errorf("exit code %d, %d grabs, stderr %q", code, len(*grabs), stderr)
			}
		})
	}
}

func TestGrabSaysToSearchAgainWhenTheAppNoLongerHasTheRelease(t *testing.T) {
	rec := strings.Replace(releaseJSON(t, webdl), `"guid":"stub-`, `"guid":"expired","was":"`, 1)
	srv, _ := fakeMediaAppForGrab(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	_, stderr, code := runWithStdin(t, rec, "radarr", "grab", "-")

	if code != 1 || !strings.Contains(stderr, "radarr no longer has this Release (Couldn't find requested release in cache, try searching again); run arr radarr releases again and grab from the new list") {
		t.Errorf("exit code %d, stderr %q", code, stderr)
	}
}

func TestGrabRefusesRadarrOlderThanSupported(t *testing.T) {
	rec := releaseJSON(t, webdl)
	srv, grabs := fakeMediaAppForGrab(t, "radarr", runningVersion("Radarr", "4.7.5.7809", recordedHandler(t, "radarr")))
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	_, stderr, code := runWithStdin(t, rec, "radarr", "grab", "-")

	if code != 1 || !strings.Contains(stderr, "supports Radarr 5") || len(*grabs) != 0 {
		t.Errorf("exit code %d, %d grabs, stderr %q", code, len(*grabs), stderr)
	}
}

func TestGrabFromAScriptNeedsAReleaseOnStdin(t *testing.T) {
	srv, grabs := fakeMediaAppForGrab(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	_, stderr, code := run(t, "radarr", "grab", "matrix")

	if code != 1 || len(*grabs) != 0 || !strings.Contains(stderr, "grab picks a Release in a terminal; from a script, pipe one Release from arr radarr releases matrix --json into arr radarr grab -") {
		t.Errorf("exit code %d, %d grabs, stderr %q", code, len(*grabs), stderr)
	}
}

func TestGrabInATerminalGrabsTheReleasePicked(t *testing.T) {
	srv, grabs := fakeMediaAppForGrab(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	var opened []string
	cli.SetReleasePicker(t, func(title string, names []string, by string, reverse bool) (int, error) {
		opened = append(opened, title, by, strconv.FormatBool(reverse))
		if len(names) != 5 || names[0] != uhd {
			t.Errorf("want the Releases in the App's order, got %v", names)
		}
		return 2, nil // the WEB-DL
	})
	cli.SetConfirm(t, func(question string) (bool, error) {
		t.Errorf("asked %q for an allowed Release", question)
		return false, nil
	})

	_, stderr, code := run(t, "radarr", "grab", "matrix", "--sort", "size", "--reverse")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr)
	}
	if !slices.Equal(opened, []string{"Grab which Release of The Matrix (1999)?", "size", "true"}) {
		t.Errorf("picker opened as %v", opened)
	}
	if len(*grabs) != 1 || !strings.HasPrefix((*grabs)[0].GUID, "stub-Stub.Movie.2000.1080p.WEB-DL.DD5.1.H.264-STUB") {
		t.Errorf("want the WEB-DL grabbed, got %+v", *grabs)
	}
	if !strings.Contains(stderr, "grabbed "+webdl) {
		t.Errorf("stderr %q", stderr)
	}
}

func TestGrabInATerminalAsksAgainForARejectedRelease(t *testing.T) {
	for _, yes := range []bool{false, true} {
		t.Run(strconv.FormatBool(yes), func(t *testing.T) {
			srv, grabs := fakeMediaAppForGrab(t, "radarr", nil)
			useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
			// Return straight through: the picker starts on the first
			// Release, rejected, and the confirm starts on No.
			cli.SetReleasePicker(t, func(string, []string, string, bool) (int, error) { return 0, nil })
			var asked []string
			cli.SetConfirm(t, func(question string) (bool, error) {
				asked = append(asked, question)
				return yes, nil
			})

			_, stderr, code := run(t, "radarr", "grab", "matrix")

			want := "radarr rejected " + uhd + ": Importing after download will exceed available disk space. Grab it anyway?"
			if len(asked) != 1 || asked[0] != want {
				t.Errorf("want asked %q, got %v", want, asked)
			}
			if yes && (code != 0 || len(*grabs) != 1) {
				t.Errorf("yes: exit code %d, %d grabs, stderr %q", code, len(*grabs), stderr)
			}
			if !yes && (code != 1 || len(*grabs) != 0 || !strings.Contains(stderr, "cancelled")) {
				t.Errorf("no: exit code %d, %d grabs, stderr %q", code, len(*grabs), stderr)
			}
		})
	}
}

func TestGrabInATerminalGrabsNothingWhenThePickerIsCancelled(t *testing.T) {
	srv, grabs := fakeMediaAppForGrab(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	cli.SetReleasePicker(t, func(string, []string, string, bool) (int, error) { return 0, cli.ErrCancelled })

	_, stderr, code := run(t, "radarr", "grab", "matrix")

	if code != 1 || len(*grabs) != 0 || !strings.Contains(stderr, "cancelled") {
		t.Errorf("exit code %d, %d grabs, stderr %q", code, len(*grabs), stderr)
	}
}

func TestGrabInATerminalSaysWhenThereAreNoReleases(t *testing.T) {
	recorded := recordedHandler(t, "radarr")
	none := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/release" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte("[]"))
			return
		}
		recorded.ServeHTTP(w, r)
	})
	srv, grabs := fakeMediaAppForGrab(t, "radarr", none)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	cli.SetReleasePicker(t, func(string, []string, string, bool) (int, error) {
		t.Error("picker opened with no Releases")
		return 0, nil
	})

	_, stderr, code := run(t, "radarr", "grab", "matrix")

	if code != 0 || len(*grabs) != 0 || !strings.Contains(stderr, "no Releases found for The Matrix (1999); nothing grabbed") {
		t.Errorf("exit code %d, %d grabs, stderr %q", code, len(*grabs), stderr)
	}
}

func TestGrabInATerminalPicksAnEpisodeOfASeries(t *testing.T) {
	srv, grabs := fakeMediaAppForGrab(t, "sonarr", nil)
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})
	cli.SetReleasePicker(t, func(title string, names []string, _ string, _ bool) (int, error) {
		if title != "Grab which Release of Severance (2022) S01E01?" {
			t.Errorf("title %q", title)
		}
		return 2, nil
	})

	_, stderr, code := run(t, "sonarr", "grab", "severance", "S01E01", "--json")

	if code != 0 || len(*grabs) != 1 || !strings.HasPrefix((*grabs)[0].GUID, "stub-Stub.Series.S01E01.1080p.WEB-DL") {
		t.Errorf("exit code %d, grabs %+v, stderr %q", code, *grabs, stderr)
	}
}
