package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"github.com/spf13/cobra"

	"github.com/drzippit/arr-cli/internal/arrapi"
	"github.com/drzippit/arr-cli/internal/config"
)

// releaseRecord is one Release an Instance's indexers offer for a Title. The
// first fields say which Title it is for; TvdbID is set for Sonarr, TmdbID
// for Radarr. Season is the season searched for, and Episode the episode,
// when a single one was. Release is the Release's name.
type releaseRecord struct {
	Instance string     `json:"instance"`
	App      config.App `json:"app"`
	Title    string     `json:"title"`
	Year     int        `json:"year,omitempty"`
	TvdbID   int        `json:"tvdbId,omitempty"`
	TmdbID   int        `json:"tmdbId,omitempty"`
	Season   *int       `json:"season,omitempty"`
	Episode  *int       `json:"episode,omitempty"`

	Release           string    `json:"release"`
	Quality           string    `json:"quality"`
	Size              int64     `json:"size"`
	PublishDate       time.Time `json:"publishDate"`
	Indexer           string    `json:"indexer"`
	IndexerID         int       `json:"indexerId"`
	GUID              string    `json:"guid"`
	Protocol          string    `json:"protocol"`
	CustomFormatScore int       `json:"customFormatScore"`
	Seeders           *int      `json:"seeders,omitempty"`
	// Rejected says the App would not grab the Release itself, and
	// Rejections says why.
	Rejected   bool     `json:"rejected"`
	Rejections []string `json:"rejections"`
}

// releaseSorts are the orders Releases can be shown in: the App's own, by
// size (largest first) and by age (newest first).
var releaseSorts = []string{"app", "size", "age"}

// releaseSearch holds the flags that say what to search Releases for, how,
// and in what order to show them. season and episode are -1 when not given;
// only a Sonarr Instance has those flags.
type releaseSearch struct {
	season, episode int
	sort            string
	reverse         bool
	timeout         time.Duration
}

// defaultReleaseTimeout is how long arr waits for an App's indexers to
// answer a Release search.
const defaultReleaseTimeout = 2 * time.Minute

// addFlags gives cmd the flags; --season and --episode only for app's
// Instances when app is Sonarr, since a Movie has neither.
func (s *releaseSearch) addFlags(cmd *cobra.Command, app config.App) {
	if app == config.Sonarr {
		cmd.Flags().IntVar(&s.season, "season", 0, "the season to search, as in --season 2")
		cmd.Flags().IntVar(&s.episode, "episode", 0, "with --season, the episode to search, as in --season 2 --episode 7")
	}
	cmd.Flags().StringVar(&s.sort, "sort", "app", "the order of the Releases: app (the App's own), size (largest first) or age (newest first)")
	cmd.Flags().BoolVar(&s.reverse, "reverse", false, "reverse the order")
	cmd.Flags().DurationVar(&s.timeout, "timeout", defaultReleaseTimeout, "how long to wait for the indexers to answer")
}

// check says why the flags cannot be used, if they cannot, and marks
// --season and --episode as not given when cmd did not get them.
func (s *releaseSearch) check(cmd *cobra.Command) error {
	if !cmd.Flags().Changed("season") {
		s.season = -1
	}
	if !cmd.Flags().Changed("episode") {
		s.episode = -1
	}
	if !slices.Contains(releaseSorts, s.sort) {
		return fmt.Errorf("--sort %q is not one of %s", s.sort, strings.Join(releaseSorts, ", "))
	}
	return nil
}

// newReleasesCmd builds `arr <instance> releases <title>`, which lists the
// Releases the Instance's indexers offer for one Title, changing nothing.
func newReleasesCmd(inst config.Instance, flags *globalFlags) *cobra.Command {
	var search releaseSearch
	cmd := &cobra.Command{
		Use:               "releases [title" + episodeUsage(inst.App) + "]",
		Short:             "Show the Releases the indexers offer for " + releaseSubject(inst.App),
		Example:           releasesExample(inst),
		ValidArgsFunction: completeTitles(inst),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := search.check(cmd); err != nil {
				return err
			}
			client, err := newMediaAppClient(inst)
			if err != nil {
				return err
			}
			target, err := releaseTargetFor(cmd, inst, client, args, search)
			if err != nil {
				return err
			}
			recs, err := searchReleases(cmd, inst, client, target, search)
			if err != nil {
				return err
			}
			if len(recs) == 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "arr: no Releases found for %s\n", target.describe())
			}
			sortReleases(recs, search.sort, search.reverse)
			return renderReleases(cmd.OutOrStdout(), recs, flags.json)
		},
	}
	search.addFlags(cmd, inst.App)
	return cmd
}

// episodeUsage gives what a command's usage adds after a Title for app's
// Instances: a season or episode for Sonarr, nothing for Radarr.
func episodeUsage(app config.App) string {
	if app == config.Sonarr {
		return " [S02E07]"
	}
	return ""
}

// titleNoun names app's Titles in the plural: Series or Movies.
func titleNoun(app config.App) string {
	if app == config.Sonarr {
		return "Series"
	}
	return "Movies"
}

// episodesKeepTheirs tells, for app's Instances, that monitoring a Series
// leaves its episodes' own setting alone; Movies have no episodes.
func episodesKeepTheirs(app config.App) string {
	if app == config.Sonarr {
		return "; episodes keep their own setting"
	}
	return ""
}

// releaseSubject says what app's Releases are searched for.
func releaseSubject(app config.App) string {
	if app == config.Sonarr {
		return "one season or episode of a Series"
	}
	return "one Movie"
}

func releasesExample(inst config.Instance) string {
	if inst.App == config.Sonarr {
		return fmt.Sprintf("  arr %[1]s releases severance S02E07\n  arr %[1]s releases severance --season 2 --sort size", inst.Name)
	}
	return fmt.Sprintf("  arr %[1]s releases heat --sort size\n  arr %[1]s releases heat --sort age --json", inst.Name)
}

// releaseTarget is what a Release search is for: one Movie, or one season
// or episode of a Series. season is nil for a Movie, and episode for a
// whole season; episodeID is the episode's ID when it is set.
type releaseTarget struct {
	title           libraryRecord
	season, episode *int
	episodeID       int
}

// describe names the target, as in "The Matrix (1999)", "Severance (2022)
// season 1" or "Severance (2022) S01E07".
func (t releaseTarget) describe() string {
	switch {
	case t.episode != nil:
		return fmt.Sprintf("%s S%02dE%02d", t.title.displayTitle(), *t.season, *t.episode)
	case t.season != nil:
		return fmt.Sprintf("%s season %d", t.title.displayTitle(), *t.season)
	}
	return t.title.displayTitle()
}

// episodeArg matches an episode as people write it, S02E07, or a season,
// S02, in any case.
var episodeArg = regexp.MustCompile(`(?i)^s(\d{1,4})(?:e(\d{1,4}))?$`)

// releaseTargetFor finds what args and search name in inst's Library: a
// Title by query, and for a Series a season or episode, given as a last
// argument such as S02E07 or by --season and --episode. The query must match
// one Title, or one exactly; when it matches several, a terminal asks which.
// A Series with no season given is asked about in a terminal, and refused
// from a script.
func releaseTargetFor(cmd *cobra.Command, inst config.Instance, client *arrapi.Client, args []string, search releaseSearch) (releaseTarget, error) {
	season, episode := search.season, search.episode
	// The last argument is a season or episode only after a Title.
	if last := len(args) - 1; last > 0 {
		if m := episodeArg.FindStringSubmatch(args[last]); m != nil {
			if season >= 0 || episode >= 0 {
				return releaseTarget{}, fmt.Errorf("give the season once: as %s or with --season and --episode, not both", args[last])
			}
			args = args[:last]
			season, _ = strconv.Atoi(m[1])
			if m[2] != "" {
				episode, _ = strconv.Atoi(m[2])
			}
		}
	}
	if episode >= 0 && season < 0 {
		return releaseTarget{}, errors.New("--episode needs --season, as in --season 2 --episode 7")
	}
	ctx := cmd.Context()
	lib := fetchLibraryWith(ctx, inst, client)
	if lib.err != nil {
		return releaseTarget{}, lib.err
	}
	title, err := oneTitle(cmd, inst, lib.titles, strings.Join(args, " "))
	if err != nil {
		return releaseTarget{}, err
	}
	target := releaseTarget{title: title}
	if inst.App == config.Radarr {
		if season >= 0 {
			return releaseTarget{}, fmt.Errorf("%s is a Movie, which has no seasons or episodes", title.displayTitle())
		}
		return target, nil
	}
	eps, err := client.Episodes(ctx, title.id)
	if err != nil {
		return releaseTarget{}, err
	}
	if season < 0 {
		return askEpisode(cmd, target, eps)
	}
	if !slices.ContainsFunc(eps, func(e arrapi.Episode) bool { return e.SeasonNumber == season }) {
		return releaseTarget{}, fmt.Errorf("%s has no season %d", title.displayTitle(), season)
	}
	target.season = &season
	if episode < 0 {
		return target, nil
	}
	i := slices.IndexFunc(eps, func(e arrapi.Episode) bool { return e.SeasonNumber == season && e.EpisodeNumber == episode })
	if i < 0 {
		return releaseTarget{}, fmt.Errorf("%s has no S%02dE%02d", title.displayTitle(), season, episode)
	}
	target.episode, target.episodeID = &episode, eps[i].ID
	return target, nil
}

// askEpisode asks the person at the terminal which season of target's
// Series to search, then which of its episodes or the whole season. Without
// a terminal it refuses, since a Series cannot be searched whole.
func askEpisode(cmd *cobra.Command, target releaseTarget, eps []arrapi.Episode) (releaseTarget, error) {
	choose := newChooser(cmd.InOrStdin(), cmd.OutOrStdout())
	if choose == nil {
		return releaseTarget{}, fmt.Errorf("%s is a Series: say which season or episode, as in S01E01, or --season 1 with or without --episode 1",
			target.title.displayTitle())
	}
	var seasons []int
	for _, e := range eps {
		if !slices.Contains(seasons, e.SeasonNumber) {
			seasons = append(seasons, e.SeasonNumber)
		}
	}
	// Specials, season 0, come last, after the seasons people mean.
	slices.SortFunc(seasons, func(a, b int) int {
		switch {
		case a == 0:
			return 1
		case b == 0:
			return -1
		}
		return a - b
	})
	if len(seasons) == 0 {
		return releaseTarget{}, fmt.Errorf("%s has no episodes yet", target.title.displayTitle())
	}
	names := make([]string, len(seasons))
	for i, n := range seasons {
		names[i] = "Season " + strconv.Itoa(n)
		if n == 0 {
			names[i] = "Specials"
		}
	}
	i, err := choose("Which season of "+target.title.displayTitle()+"?", names, 0)
	if err != nil {
		return releaseTarget{}, err
	}
	season := seasons[i]
	target.season = &season
	var inSeason []arrapi.Episode
	for _, e := range eps {
		if e.SeasonNumber == season {
			inSeason = append(inSeason, e)
		}
	}
	slices.SortFunc(inSeason, func(a, b arrapi.Episode) int { return a.EpisodeNumber - b.EpisodeNumber })
	options := []string{"The whole season"}
	for _, e := range inSeason {
		options = append(options, fmt.Sprintf("S%02dE%02d · %s", e.SeasonNumber, e.EpisodeNumber, e.Title))
	}
	i, err = choose("Which episode of "+names[slices.Index(seasons, season)]+"?", options, 0)
	if err != nil || i == 0 {
		return target, err
	}
	e := inSeason[i-1]
	target.episode, target.episodeID = &e.EpisodeNumber, e.ID
	return target, nil
}

// oneTitle picks the one Title of titles that query names: the only one that
// matches it, or the only one whose title it is. When it matches several, a
// terminal asks which; a script gets an error naming them. With no query, a
// terminal asks which of the whole Library.
func oneTitle(cmd *cobra.Command, inst config.Instance, titles []libraryRecord, query string) (libraryRecord, error) {
	if strings.TrimSpace(query) == "" {
		return anyTitle(cmd, inst, titles)
	}
	matches := titlesMatching(titles, query)
	if len(matches) > 1 {
		exact := slices.DeleteFunc(slices.Clone(matches), func(r libraryRecord) bool {
			q := strings.TrimSpace(query)
			return !strings.EqualFold(r.Title, q) && !strings.EqualFold(r.displayTitle(), q)
		})
		if len(exact) == 1 {
			matches = exact
		}
	}
	switch len(matches) {
	case 0:
		return libraryRecord{}, fmt.Errorf("no Title in %s's Library matches %q", inst.Name, query)
	case 1:
		return matches[0], nil
	}
	names := make([]string, len(matches))
	for i, r := range matches {
		names[i] = r.displayTitle()
	}
	choose := newChooser(cmd.InOrStdin(), cmd.OutOrStdout())
	if choose == nil {
		return libraryRecord{}, fmt.Errorf("%q matches %d Titles in %s's Library: %s; narrow the query",
			query, len(matches), inst.Name, strings.Join(names, ", "))
	}
	i, err := choose(fmt.Sprintf("%q matches %d Titles; which one?", query, len(matches)), names, 0)
	if err != nil {
		return libraryRecord{}, err
	}
	return matches[i], nil
}

// anyTitle asks the person at the terminal which Title of titles, the whole
// Library, to search. A script must name it.
func anyTitle(cmd *cobra.Command, inst config.Instance, titles []libraryRecord) (libraryRecord, error) {
	noun, example := "Movie", "heat"
	if inst.App == config.Sonarr {
		noun, example = "Series", "severance S01E01"
	}
	choose := newChooser(cmd.InOrStdin(), cmd.OutOrStdout())
	if choose == nil {
		return libraryRecord{}, fmt.Errorf("name the %s to search, as in arr %s releases %s", noun, inst.Name, example)
	}
	if len(titles) == 0 {
		return libraryRecord{}, fmt.Errorf("%s's Library is empty", inst.Name)
	}
	names := make([]string, len(titles))
	for i, r := range titles {
		names[i] = r.displayTitle()
	}
	i, err := choose("Which "+noun+"?", names, 0)
	if err != nil {
		return libraryRecord{}, err
	}
	return titles[i], nil
}

// completionTimeout is how long TAB waits for an Instance to give its
// Library before offering nothing.
const completionTimeout = 3 * time.Second

// completeTitles offers, as the first argument of a command about one Title
// of inst, the titles in its Library that start with what has been typed,
// whatever their case, with the year as a hint. After the Title, and when
// the Instance does not answer in time, it offers nothing.
func completeTitles(inst config.Instance) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		client, err := newMediaAppClient(inst)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), completionTimeout)
		defer cancel()
		lib := fetchLibraryWith(ctx, inst, client.WithTimeout(completionTimeout))
		var offered []cobra.Completion
		prefix := strings.ToLower(toComplete)
		for _, r := range lib.titles {
			if strings.HasPrefix(strings.ToLower(r.Title), prefix) {
				offered = append(offered, cobra.CompletionWithDesc(r.Title, strconv.Itoa(r.Year)))
			}
		}
		return offered, cobra.ShellCompDirectiveNoFileComp
	}
}

// searchReleases asks inst's indexers, through its App, for the Releases of
// target, and gives them in the App's order. It waits up to search's
// timeout, with a spinner when stderr is a terminal.
func searchReleases(cmd *cobra.Command, inst config.Instance, client *arrapi.Client, target releaseTarget, search releaseSearch) ([]releaseRecord, error) {
	ctx, cancel := context.WithTimeout(cmd.Context(), search.timeout)
	defer cancel()
	slow := client.WithTimeout(search.timeout)
	var found []arrapi.Release
	err := withSpinner(cmd.ErrOrStderr(), fmt.Sprintf("Asking %s's indexers for Releases of %s", inst.Name, target.describe()), func() error {
		var err error
		switch {
		case target.episode != nil:
			found, err = slow.EpisodeReleases(ctx, target.episodeID)
		case target.season != nil:
			found, err = slow.SeasonReleases(ctx, target.title.id, *target.season)
		default:
			found, err = slow.MovieReleases(ctx, target.title.id)
		}
		return err
	})
	if err != nil {
		if timedOut(err) {
			return nil, fmt.Errorf("%s's indexers did not answer within %s; pass --timeout to wait longer", inst.Name, search.timeout)
		}
		return nil, err
	}
	recs := make([]releaseRecord, len(found))
	for i, r := range found {
		recs[i] = target.record(inst, r)
	}
	return recs, nil
}

// timedOut reports whether err means a request ran out of time.
func timedOut(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

// record gives r as a record of a Release for t.
func (t releaseTarget) record(inst config.Instance, r arrapi.Release) releaseRecord {
	rejections := r.Rejections
	if rejections == nil {
		rejections = []string{}
	}
	return releaseRecord{
		Instance:          inst.Name,
		App:               inst.App,
		Title:             t.title.Title,
		Year:              t.title.Year,
		TvdbID:            t.title.TvdbID,
		TmdbID:            t.title.TmdbID,
		Season:            t.season,
		Episode:           t.episode,
		Release:           r.Title,
		Quality:           r.Quality.Name(),
		Size:              r.Size,
		PublishDate:       r.PublishDate.UTC(),
		Indexer:           r.Indexer,
		IndexerID:         r.IndexerID,
		GUID:              r.GUID,
		Protocol:          r.Protocol,
		CustomFormatScore: r.CustomFormatScore,
		Seeders:           r.Seeders,
		Rejected:          r.Rejected,
		Rejections:        rejections,
	}
}

// sortReleases puts recs, in the App's order, in the order by (one of
// releaseSorts) and reverse ask for.
func sortReleases(recs []releaseRecord, by string, reverse bool) {
	sorted := make([]releaseRecord, len(recs))
	for i, j := range releaseOrder(recs, by, reverse) {
		sorted[i] = recs[j]
	}
	copy(recs, sorted)
}

// releaseHeader gives the columns of a Release table; SEEDERS only when a
// Release is a torrent.
func releaseHeader(withSeeders bool) []string {
	h := []string{"RELEASE", "QUALITY", "SIZE", "AGE", "INDEXER", "SCORE"}
	if withSeeders {
		h = append(h, "SEEDERS")
	}
	return h
}

// anyTorrent reports whether any of recs is a torrent, whose seeders are
// worth a column.
func anyTorrent(recs []releaseRecord) bool {
	return slices.ContainsFunc(recs, func(r releaseRecord) bool { return r.Seeders != nil })
}

// row gives r's cells for a Release table. A rejected Release has the App's
// reasons under its name.
func (r releaseRecord) row(withSeeders bool) []string {
	name := r.Release
	if r.Rejected {
		name += "\n✗ " + strings.Join(r.Rejections, "; ")
	}
	row := []string{name, orDash(r.Quality), formatSize(r.Size), formatAge(now().Sub(r.PublishDate)), orDash(r.Indexer), strconv.Itoa(r.CustomFormatScore)}
	if withSeeders {
		seeders := "-"
		if r.Seeders != nil {
			seeders = strconv.Itoa(*r.Seeders)
		}
		row = append(row, seeders)
	}
	return row
}

// formatAge gives how old a Release is, in minutes, hours or days.
func formatAge(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", max(0, int(d.Minutes())))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// renderReleases writes recs as JSON or as a table, with rejected Releases
// dimmed in a terminal.
func renderReleases(w io.Writer, recs []releaseRecord, asJSON bool) error {
	if asJSON {
		return renderJSON(w, recs)
	}
	t, isTerm := detectTerminal(w)
	r := newRenderer(w, t, isTerm)
	header := r.NewStyle().Bold(true).Padding(0, 1)
	cell := r.NewStyle().Padding(0, 1)
	dim := cell.Faint(true)
	seeders := anyTorrent(recs)
	rows := make([][]string, len(recs))
	for i, rec := range recs {
		rows[i] = rec.row(seeders)
	}
	tbl := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(r.NewStyle().Foreground(lipgloss.Color("8"))).
		Headers(releaseHeader(seeders)...).
		Rows(rows...).
		StyleFunc(func(row, _ int) lipgloss.Style {
			switch {
			case row == table.HeaderRow:
				return header
			case recs[row].Rejected:
				return dim
			}
			return cell
		})
	_, err := fmt.Fprintln(w, tbl.Render())
	return err
}

// spinnerFrames are drawn in turn while arr waits.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// withSpinner runs fn, drawing a spinner and msg on w while it runs when w
// is a terminal, and clearing them once it is done.
func withSpinner(w io.Writer, msg string, fn func() error) error {
	if !isTerminal(w) {
		return fn()
	}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			fmt.Fprintf(w, "\r%s %s…", spinnerFrames[i%len(spinnerFrames)], msg)
			select {
			case <-done:
				fmt.Fprint(w, "\r\033[K")
				return
			case <-tick.C:
			}
		}
	}()
	err := fn()
	close(done)
	<-stopped
	return err
}
