package cli_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/drzippit/arr-cli/internal/cli"
)

// recordedReleases is when the Releases in testdata were recorded: their
// ages then were 400 days, 30 days, 5 hours, 10 days and 2 days.
var recordedReleases = time.Date(2026, 12, 6, 21, 45, 11, 0, time.UTC)

// fakeMediaAppForReleases replays app's recorded responses, with handler in
// front when it is set, and records the query of every Release search. A
// search for a season is answered with the season's recorded Releases.
func fakeMediaAppForReleases(t *testing.T, app string, handler http.Handler) (*httptest.Server, *[]string) {
	t.Helper()
	var searches []string
	next := handler
	if next == nil {
		next = recordedHandler(t, app)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v3/release" {
			searches = append(searches, r.URL.RawQuery)
			if handler == nil && r.URL.Query().Has("seasonNumber") {
				body, err := os.ReadFile(filepath.Join("testdata", app, "release_season.json"))
				if err != nil {
					t.Fatal(err)
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write(body)
				return
			}
		}
		next.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	SetNowForReleases(t)
	return srv, &searches
}

// SetNowForReleases makes the recorded Releases as old as when they were
// recorded.
func SetNowForReleases(t *testing.T) {
	cli.SetNow(t, func() time.Time { return recordedReleases })
}

// releaseNames gives the Release names of recs, in order.
func releaseNames(recs []map[string]any) []string {
	names := make([]string, len(recs))
	for i, r := range recs {
		names[i], _ = r["release"].(string)
	}
	return names
}

func decodeRecords(t *testing.T, out string) []map[string]any {
	t.Helper()
	var recs []map[string]any
	if err := json.Unmarshal([]byte(out), &recs); err != nil {
		t.Fatalf("output is not a JSON list: %v\n%s", err, out)
	}
	return recs
}

const (
	uhd     = "Stub.Movie.2000.2160p.UHD.BluRay.x265-STUB"
	bluray  = "Stub.Movie.2000.1080p.BluRay.x264-STUB"
	webdl   = "Stub.Movie.2000.1080p.WEB-DL.DD5.1.H.264-STUB"
	sample  = "Stub.Movie.2000.1080p.WEB-DL.DD5.1.H.264.SAMPLE-STUB"
	webdl72 = "Stub.Movie.2000.720p.WEB-DL.DD5.1.H.264-STUB"
)

func TestReleasesListsAMoviesReleasesInTheAppsOrder(t *testing.T) {
	srv, searches := fakeMediaAppForReleases(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	out, stderr, code := run(t, "radarr", "releases", "matrix")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr)
	}
	if len(*searches) != 1 || (*searches)[0] != "movieId=2" {
		t.Errorf("want one search for The Matrix (2), got %v", *searches)
	}
	assertInOrder(t, out, uhd, bluray, webdl, sample, webdl72)
	for _, want := range []string{"RELEASE", "QUALITY", "SIZE", "AGE", "INDEXER", "SCORE",
		"WEBDL-1080p", "6.0 GiB", "5h", "2d", "400d", "newznab-stub",
		"✗ Sample", "✗ Importing after download will exceed available disk space"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	// No Release is a torrent, so there is nothing to say about seeders.
	if strings.Contains(out, "SEEDERS") {
		t.Errorf("SEEDERS shown without a torrent Release:\n%s", out)
	}
}

func TestReleasesGiveEveryFieldAsJSON(t *testing.T) {
	srv, _ := fakeMediaAppForReleases(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	out, stderr, code := run(t, "radarr", "releases", "matrix", "--json")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr)
	}
	recs := decodeRecords(t, out)
	if len(recs) != 5 {
		t.Fatalf("want 5 Releases, got %d", len(recs))
	}
	r := recs[3]
	for key, want := range map[string]any{
		"instance": "radarr", "app": "radarr", "title": "The Matrix", "year": float64(1999), "tmdbId": float64(603),
		"release": sample, "quality": "WEBDL-1080p", "size": float64(1048576),
		"publishDate": "2026-11-26T21:45:11Z", "indexer": "newznab-stub", "indexerId": float64(1),
		"protocol": "usenet", "customFormatScore": float64(0), "rejected": true,
	} {
		if r[key] != want {
			t.Errorf("%s: want %v, got %v", key, want, r[key])
		}
	}
	if g, _ := r["guid"].(string); !strings.HasPrefix(g, "stub-") {
		t.Errorf("guid: want the indexer's, got %v", r["guid"])
	}
	if rej, _ := r["rejections"].([]any); len(rej) != 1 || rej[0] != "Sample" {
		t.Errorf("rejections: want [Sample], got %v", r["rejections"])
	}
	if _, ok := r["seeders"]; ok {
		t.Errorf("seeders given for a usenet Release: %v", r["seeders"])
	}
	if rej, ok := recs[1]["rejections"].([]any); !ok || len(rej) != 0 {
		t.Errorf("an allowed Release's rejections: want [], got %v", recs[1]["rejections"])
	}
}

func TestReleasesSortBySizeOrAgeAndReverse(t *testing.T) {
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"--sort", "app"}, []string{uhd, bluray, webdl, sample, webdl72}},
		{[]string{"--sort", "app", "--reverse"}, []string{webdl72, sample, webdl, bluray, uhd}},
		{[]string{"--sort", "size"}, []string{uhd, bluray, webdl, webdl72, sample}},
		{[]string{"--sort", "size", "--reverse"}, []string{sample, webdl72, webdl, bluray, uhd}},
		{[]string{"--sort", "age"}, []string{webdl, webdl72, sample, bluray, uhd}},
		{[]string{"--sort", "age", "--reverse"}, []string{uhd, bluray, sample, webdl72, webdl}},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			srv, _ := fakeMediaAppForReleases(t, "radarr", nil)
			useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

			out, stderr, code := run(t, append([]string{"radarr", "releases", "matrix", "--json"}, tc.args...)...)

			if code != 0 {
				t.Fatalf("exit code %d, stderr: %s", code, stderr)
			}
			if got := releaseNames(decodeRecords(t, out)); !slices.Equal(got, tc.want) {
				t.Errorf("want\n%v\ngot\n%v", tc.want, got)
			}
		})
	}
}

func TestReleasesRefuseAnUnknownSort(t *testing.T) {
	srv, searches := fakeMediaAppForReleases(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	_, stderr, code := run(t, "radarr", "releases", "matrix", "--sort", "seeders")

	if code != 1 || !strings.Contains(stderr, `--sort "seeders" is not one of app, size, age`) || len(*searches) != 0 {
		t.Errorf("exit code %d, %d searches, stderr %q", code, len(*searches), stderr)
	}
}

func TestReleasesStopWaitingAfterTheTimeout(t *testing.T) {
	recorded := recordedHandler(t, "radarr")
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/release" {
			select {
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
			}
			return
		}
		recorded.ServeHTTP(w, r)
	})
	srv, _ := fakeMediaAppForReleases(t, "radarr", slow)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	start := time.Now()
	_, stderr, code := run(t, "radarr", "releases", "matrix", "--timeout", "100ms")

	if code != 1 || !strings.Contains(stderr, "radarr's indexers did not answer within 100ms; pass --timeout to wait longer") {
		t.Errorf("exit code %d, stderr %q", code, stderr)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("waited %s, past the timeout", took)
	}
}

func TestReleasesSayWhenThereAreNone(t *testing.T) {
	recorded := recordedHandler(t, "radarr")
	none := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/release" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte("[]"))
			return
		}
		recorded.ServeHTTP(w, r)
	})
	srv, _ := fakeMediaAppForReleases(t, "radarr", none)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	out, stderr, code := run(t, "radarr", "releases", "matrix", "--json")

	if code != 0 || strings.TrimSpace(out) != "[]" || !strings.Contains(stderr, "no Releases found for The Matrix (1999)") {
		t.Errorf("exit code %d, stdout %q, stderr %q", code, out, stderr)
	}
}

func TestReleasesNeedTheQueryToMatchOneTitle(t *testing.T) {
	cases := []struct {
		query, refusal string
	}{
		{"dune", `no Title in radarr's Library matches "dune"`},
		{"ma", `"ma" matches 2 Titles in radarr's Library: The Matrix (1999), Project Hail Mary (2026); narrow the query`},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			srv, searches := fakeMediaAppForReleases(t, "radarr", nil)
			useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

			_, stderr, code := run(t, "radarr", "releases", tc.query)

			if code != 1 || !strings.Contains(stderr, tc.refusal) || len(*searches) != 0 {
				t.Errorf("exit code %d, %d searches, stderr %q", code, len(*searches), stderr)
			}
		})
	}
}

// withMatrixReloaded answers Radarr's movie list with the recorded Movies plus
// The Matrix Reloaded (ID 5), whose title contains The Matrix's.
func withMatrixReloaded(t *testing.T) http.Handler {
	t.Helper()
	recorded := recordedHandler(t, "radarr")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v3/movie" {
			recorded.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		recorded.ServeHTTP(rec, r)
		var movies []map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &movies); err != nil {
			t.Fatal(err)
		}
		movies = append(movies, map[string]any{"id": 5, "title": "The Matrix Reloaded", "year": 2003, "tmdbId": 604, "monitored": true, "qualityProfileId": 1})
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(movies)
	})
}

func TestReleasesTakeATitleThatMatchesTheQueryExactly(t *testing.T) {
	srv, searches := fakeMediaAppForReleases(t, "radarr", withMatrixReloaded(t))
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	// "the matrix" is part of The Matrix Reloaded's title too, but The
	// Matrix matches it exactly.
	_, stderr, code := run(t, "radarr", "releases", "the", "matrix")

	if code != 0 || len(*searches) != 1 || (*searches)[0] != "movieId=2" {
		t.Errorf("exit code %d, searches %v, stderr %q", code, *searches, stderr)
	}
}

func TestReleasesInATerminalAskWhichTitleWhenSeveralMatch(t *testing.T) {
	srv, searches := fakeMediaAppForReleases(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	var asked []string
	cli.SetChooser(t, func(title string, options []string, selected int) (int, error) {
		asked = append(asked, title)
		if !slices.Equal(options, []string{"The Matrix (1999)", "Project Hail Mary (2026)"}) {
			t.Errorf("options: %v", options)
		}
		return 0, nil
	})

	_, stderr, code := run(t, "radarr", "releases", "ma")

	if code != 0 || len(asked) != 1 || len(*searches) != 1 || (*searches)[0] != "movieId=2" {
		t.Errorf("exit code %d, asked %v, searches %v, stderr %q", code, asked, *searches, stderr)
	}
}

func TestReleasesOfAnEpisode(t *testing.T) {
	for _, args := range [][]string{
		{"severance", "S01E01"},
		{"severance", "s01e01"},
		{"severance", "--season", "1", "--episode", "1"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			srv, searches := fakeMediaAppForReleases(t, "sonarr", nil)
			useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

			out, stderr, code := run(t, append([]string{"sonarr", "releases", "--json"}, args...)...)

			if code != 0 {
				t.Fatalf("exit code %d, stderr: %s", code, stderr)
			}
			// 102 is the ID of Severance's first episode.
			if len(*searches) != 1 || (*searches)[0] != "episodeId=102" {
				t.Errorf("want one search for episode 102, got %v", *searches)
			}
			recs := decodeRecords(t, out)
			if len(recs) != 5 {
				t.Fatalf("want 5 Releases, got %d", len(recs))
			}
			r := recs[2]
			for key, want := range map[string]any{
				"title": "Severance", "tvdbId": float64(371980), "season": float64(1), "episode": float64(1),
				"release": "Stub.Series.S01E01.1080p.WEB-DL.DD5.1.H.264-STUB", "rejected": false,
			} {
				if r[key] != want {
					t.Errorf("%s: want %v, got %v", key, want, r[key])
				}
			}
		})
	}
}

func TestReleasesOfASeason(t *testing.T) {
	for _, args := range [][]string{
		{"severance", "S01"},
		{"severance", "--season", "1"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			srv, searches := fakeMediaAppForReleases(t, "sonarr", nil)
			useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

			out, stderr, code := run(t, append([]string{"sonarr", "releases", "--json"}, args...)...)

			if code != 0 {
				t.Fatalf("exit code %d, stderr: %s", code, stderr)
			}
			if len(*searches) != 1 || (*searches)[0] != "seasonNumber=1&seriesId=7" {
				t.Errorf("want one search for season 1 of Severance (7), got %v", *searches)
			}
			recs := decodeRecords(t, out)
			if len(recs) != 5 || recs[0]["release"] != "Stub.Series.S01.2160p.UHD.BluRay.x265-STUB" || recs[0]["season"] != float64(1) {
				t.Errorf("want season 1's packs, got %v", recs)
			}
			if _, ok := recs[0]["episode"]; ok {
				t.Errorf("a season's Release names an episode: %v", recs[0])
			}
		})
	}
}

func TestReleasesOfASeriesFromAScriptNeedASeason(t *testing.T) {
	srv, searches := fakeMediaAppForReleases(t, "sonarr", nil)
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

	_, stderr, code := run(t, "sonarr", "releases", "severance")

	if code != 1 || !strings.Contains(stderr, "Severance (2022) is a Series: say which season or episode, as in S01E01, or --season 1 with or without --episode 1") || len(*searches) != 0 {
		t.Errorf("exit code %d, %d searches, stderr %q", code, len(*searches), stderr)
	}
}

func TestReleasesOfASeriesInATerminalAskForTheSeasonThenTheEpisode(t *testing.T) {
	cases := []struct {
		name          string
		season, ep    int
		wantSearch    string
		wantEpisodes0 string
	}{
		{"an episode", 0, 2, "episodeId=103", "The whole season"},
		{"the whole season", 0, 0, "seasonNumber=1&seriesId=7", "The whole season"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, searches := fakeMediaAppForReleases(t, "sonarr", nil)
			useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})
			var asked [][]string
			cli.SetChooser(t, func(title string, options []string, selected int) (int, error) {
				asked = append(asked, options)
				if len(asked) == 1 {
					if !slices.Equal(options, []string{"Season 1", "Season 2", "Specials"}) {
						t.Errorf("seasons: %v", options)
					}
					return tc.season, nil
				}
				if len(options) != 10 || options[0] != tc.wantEpisodes0 || options[2] != "S01E02 · Half Loop" {
					t.Errorf("episodes: %v", options)
				}
				return tc.ep, nil
			})

			_, stderr, code := run(t, "sonarr", "releases", "severance")

			if code != 0 || len(asked) != 2 || len(*searches) != 1 || (*searches)[0] != tc.wantSearch {
				t.Errorf("exit code %d, asked %d times, searches %v, stderr %q", code, len(asked), *searches, stderr)
			}
		})
	}
}

func TestReleasesRefuseASeasonOrEpisodeTheTitleDoesNotHave(t *testing.T) {
	cases := []struct {
		app     string
		args    []string
		refusal string
	}{
		{"sonarr", []string{"severance", "S09"}, "Severance (2022) has no season 9"},
		{"sonarr", []string{"severance", "S01E99"}, "Severance (2022) has no S01E99"},
		{"sonarr", []string{"severance", "--episode", "1"}, "--episode needs --season"},
		{"sonarr", []string{"severance", "S01E01", "--season", "1"}, "give the season once"},
		{"radarr", []string{"matrix", "S01E01"}, "The Matrix (1999) is a Movie, which has no seasons or episodes"},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			srv, searches := fakeMediaAppForReleases(t, tc.app, nil)
			useConfig(t, instanceDef{tc.app, tc.app, srv.URL, testAPIKey})

			_, stderr, code := run(t, append([]string{tc.app, "releases"}, tc.args...)...)

			if code != 1 || !strings.Contains(stderr, tc.refusal) || len(*searches) != 0 {
				t.Errorf("exit code %d, %d searches, stderr %q", code, len(*searches), stderr)
			}
		})
	}
}

func TestReleasesOfAnEpisodeSayWhichEpisodeWhenThereAreNone(t *testing.T) {
	recorded := recordedHandler(t, "sonarr")
	none := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/release" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte("[]"))
			return
		}
		recorded.ServeHTTP(w, r)
	})
	srv, _ := fakeMediaAppForReleases(t, "sonarr", none)
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

	_, stderr, code := run(t, "sonarr", "releases", "severance", "S01E02")

	if code != 0 || !strings.Contains(stderr, "no Releases found for Severance (2022) S01E02") {
		t.Errorf("exit code %d, stderr %q", code, stderr)
	}
}

func TestReleaseCommandsHelpSpeaksOfSeasonsOnlyForSonarr(t *testing.T) {
	cases := []struct {
		app, command string
		want, never  []string
	}{
		{"radarr", "releases", []string{"releases [title] [flags]", "one Movie", "arr radarr releases heat --sort size"},
			[]string{"S02E07", "--season", "--episode", "Series", "-1"}},
		{"radarr", "grab", []string{"grab ([title] | -) [flags]", "arr radarr releases heat --json | jq '.[0]' | arr radarr grab -"},
			[]string{"S02E07", "--season", "--episode", "Series", "-1"}},
		{"sonarr", "releases", []string{"releases [title [S02E07]] [flags]", "one season or episode of a Series", "--season int", "--episode int", "arr sonarr releases severance S02E07"},
			[]string{"Movie", "(default -1)"}},
		{"sonarr", "grab", []string{"grab ([title [S02E07]] | -) [flags]", "--season int", "arr sonarr grab severance S02"},
			[]string{"Movie", "(default -1)"}},
	}
	for _, tc := range cases {
		t.Run(tc.app+" "+tc.command, func(t *testing.T) {
			useConfig(t, instanceDef{tc.app, tc.app, "http://127.0.0.1:1", testAPIKey})

			out, stderr, code := run(t, tc.app, tc.command, "--help")

			if code != 0 {
				t.Fatalf("exit code %d, stderr: %s", code, stderr)
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("help missing %q:\n%s", w, out)
				}
			}
			for _, n := range tc.never {
				if strings.Contains(out, n) {
					t.Errorf("help mentions %q:\n%s", n, out)
				}
			}
		})
	}
}

func TestReleasesOfAMovieRefuseSeasonFlags(t *testing.T) {
	srv, searches := fakeMediaAppForReleases(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

	_, stderr, code := run(t, "radarr", "releases", "matrix", "--season", "1")

	if code != 1 || !strings.Contains(stderr, "unknown flag: --season") || len(*searches) != 0 {
		t.Errorf("exit code %d, %d searches, stderr %q", code, len(*searches), stderr)
	}
}

func TestReleasesTakeAnEpisodeAfterATitleOfSeveralWords(t *testing.T) {
	srv, searches := fakeMediaAppForReleases(t, "sonarr", nil)
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})

	// The recorded episodes answer for any Series, so S01E01 is 102 here too.
	out, stderr, code := run(t, "sonarr", "releases", "twin", "peaks", "S01E01", "--json")

	if code != 0 || len(*searches) != 1 || (*searches)[0] != "episodeId=102" {
		t.Fatalf("exit code %d, searches %v, stderr %q", code, *searches, stderr)
	}
	if recs := decodeRecords(t, out); recs[0]["title"] != "Twin Peaks" {
		t.Errorf("want Twin Peaks' Releases, got %v", recs[0]["title"])
	}
}
