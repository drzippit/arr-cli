package cli_test

import (
	"regexp"
	"strings"
	"testing"
)

// otherAppsWords are words an Instance's help must not use, because they are
// about the other Media App's Titles.
var otherAppsWords = map[string]*regexp.Regexp{
	"radarr": regexp.MustCompile(`(?i)\b(series|seasons?|episodes?|S02E07|tvdb)\b`),
	"sonarr": regexp.MustCompile(`(?i)\b(movies?|tmdb)\b`),
}

// TestEveryCommandsHelpSpeaksOfItsOwnApp walks every command of a Radarr
// and a Sonarr Instance, so a new command is checked without a new test.
func TestEveryCommandsHelpSpeaksOfItsOwnApp(t *testing.T) {
	for app, never := range otherAppsWords {
		t.Run(app, func(t *testing.T) {
			useConfig(t, instanceDef{app, app, "http://" + app + ".invalid", testAPIKey})
			commands := complete(t, app, "")
			if len(commands) < 5 {
				t.Fatalf("want %s's commands, got %v", app, commands)
			}
			for _, c := range commands {
				out, stderr, code := run(t, app, c, "--help")
				if code != 0 {
					t.Errorf("%s --help: exit code %d, stderr: %s", c, code, stderr)
					continue
				}
				for _, line := range strings.Split(out, "\n") {
					if m := never.FindString(line); m != "" {
						t.Errorf("arr %s %s --help says %q:\n  %s", app, c, m, strings.TrimSpace(line))
					}
				}
			}
		})
	}
}
