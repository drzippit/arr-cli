package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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

	if code != 1 || len(*grabs) != 0 || !strings.Contains(stderr, "pipe one Release from arr radarr releases matrix --json into arr radarr grab -") {
		t.Errorf("exit code %d, %d grabs, stderr %q", code, len(*grabs), stderr)
	}
}
