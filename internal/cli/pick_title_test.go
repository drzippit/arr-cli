package cli_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/drzippit/arr-cli/internal/cli"
)

func TestTitlesCompleteFromTheLibrary(t *testing.T) {
	cases := []struct {
		app   string
		words []string
		want  []string
	}{
		{"radarr", []string{"grab", ""}, []string{"The Matrix", "Good Will Hunting", "Project Hail Mary"}},
		{"radarr", []string{"grab", "the"}, []string{"The Matrix"}},
		{"radarr", []string{"releases", "Pro"}, []string{"Project Hail Mary"}},
		{"sonarr", []string{"grab", "sh"}, []string{"Shōgun"}},
		// After the Title come a season or episode, or nothing; after -,
		// nothing either.
		{"sonarr", []string{"grab", "Severance", ""}, nil},
		{"radarr", []string{"grab", "-", ""}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.app+" "+strings.Join(tc.words, " "), func(t *testing.T) {
			srv := httptest.NewServer(recordedHandler(t, tc.app))
			t.Cleanup(srv.Close)
			useConfig(t, instanceDef{tc.app, tc.app, srv.URL, testAPIKey})

			got := complete(t, append([]string{tc.app}, tc.words...)...)

			if !sameSet(got, tc.want) {
				t.Errorf("want %v, got %v", tc.want, got)
			}
		})
	}
}

func TestTitlesCompleteToNothingWhenTheInstanceDoesNotAnswer(t *testing.T) {
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(10 * time.Second):
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(hang.Close)
	useConfig(t, instanceDef{"radarr", "radarr", hang.URL, testAPIKey})

	start := time.Now()
	got := complete(t, "radarr", "grab", "")

	if len(got) != 0 {
		t.Errorf("want nothing offered, got %v", got)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("TAB waited %s", took)
	}
}

func TestGrabWithoutATitleInATerminalAsksWhichMovie(t *testing.T) {
	srv, grabs := fakeMediaAppForGrab(t, "radarr", nil)
	useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})
	var asked []string
	cli.SetChooser(t, func(title string, options []string, selected int) (int, error) {
		asked = append(asked, title)
		if !slices.Equal(options, []string{"Good Will Hunting (1997)", "The Matrix (1999)", "Project Hail Mary (2026)"}) {
			t.Errorf("options: %v", options)
		}
		return 1, nil
	})
	cli.SetReleasePicker(t, func(title string, names []string, _ string, _ bool) (int, error) {
		if title != "Grab which Release of The Matrix (1999)?" {
			t.Errorf("picker title %q", title)
		}
		return 2, nil
	})

	_, stderr, code := run(t, "radarr", "grab")

	if code != 0 || !slices.Equal(asked, []string{"Which Movie?"}) || len(*grabs) != 1 {
		t.Errorf("exit code %d, asked %v, %d grabs, stderr %q", code, asked, len(*grabs), stderr)
	}
}

func TestReleasesWithoutATitleInATerminalAskForTheSeriesSeasonAndEpisode(t *testing.T) {
	srv, searches := fakeMediaAppForReleases(t, "sonarr", nil)
	useConfig(t, instanceDef{"sonarr", "sonarr", srv.URL, testAPIKey})
	var asked []string
	cli.SetChooser(t, func(title string, options []string, selected int) (int, error) {
		asked = append(asked, title)
		if title == "Which Series?" {
			return slices.Index(options, "Severance (2022)"), nil
		}
		return 0, nil // Season 1, then the whole season
	})

	_, stderr, code := run(t, "sonarr", "releases")

	if code != 0 || len(asked) != 3 || asked[0] != "Which Series?" || len(*searches) != 1 || (*searches)[0] != "seasonNumber=1&seriesId=7" {
		t.Errorf("exit code %d, asked %v, searches %v, stderr %q", code, asked, *searches, stderr)
	}
}

func TestWithoutATitleAScriptIsToldToNameOne(t *testing.T) {
	cases := []struct {
		command, refusal string
	}{
		{"releases", "name the Movie to search, as in arr radarr releases heat"},
		{"grab", "grab picks a Release in a terminal; from a script, pipe one Release from arr radarr releases <title> --json into arr radarr grab -"},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			srv, searches := fakeMediaAppForReleases(t, "radarr", nil)
			useConfig(t, instanceDef{"radarr", "radarr", srv.URL, testAPIKey})

			_, stderr, code := run(t, "radarr", tc.command)

			if code != 1 || !strings.Contains(stderr, tc.refusal) || len(*searches) != 0 {
				t.Errorf("exit code %d, %d searches, stderr %q", code, len(*searches), stderr)
			}
		})
	}
}

// sameSet reports whether got and want hold the same words, in any order.
func sameSet(got, want []string) bool {
	return len(got) == len(want) && !slices.ContainsFunc(want, func(w string) bool { return !slices.Contains(got, w) })
}
