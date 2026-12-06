//go:build integration

// The tests in this file run arr against real Sonarr, Radarr and SABnzbd Instances in
// Docker, before a release. `make integration` starts the Instances, runs
// them and stops the Instances again; see docs/integration-tests.md.

package cli_test

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/drzippit/arr-cli/internal/config"
)

func TestIntegrationStatusOfSabnzbd(t *testing.T) {
	useConfig(t, realInstanceFor(t, "sabnzbd"))

	out, stderr, code := run(t, "sabnzbd", "status", "--json")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	var recs []struct {
		Reachable bool   `json:"reachable"`
		Version   string `json:"version"`
		Supported bool   `json:"supported"`
		State     string `json:"state"`
		Speed     *int64 `json:"speed"`
		FreeSpace *int64 `json:"freeSpace"`
		Warnings  *int   `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(out), &recs); err != nil || len(recs) != 1 {
		t.Fatalf("want one record: %v\n%s", err, out)
	}
	r := recs[0]
	if !r.Reachable || !r.Supported || !strings.HasPrefix(r.Version, "5.1.") {
		t.Errorf("want a reachable, supported SABnzbd 5.1:\n%s", out)
	}
	if r.State == "" || r.Speed == nil || r.FreeSpace == nil || *r.FreeSpace <= 0 || r.Warnings == nil {
		t.Errorf("want state, speed, free space and a Warning count:\n%s", out)
	}
}

// realInstanceFor returns the Instance of app that `make integration`
// started, named after its App, from the ARR_IT_<APP>_URL and
// ARR_IT_<APP>_API_KEY variables it sets. Without them the test fails, since
// only `make integration` should run this file.
func realInstanceFor(t *testing.T, app string) instanceDef {
	t.Helper()
	prefix := "ARR_IT_" + strings.ToUpper(app) + "_"
	url, key := os.Getenv(prefix+"URL"), os.Getenv(prefix+"API_KEY")
	if url == "" || key == "" {
		t.Fatalf("%sURL and %sAPI_KEY are not set; run the integration tests with make integration", prefix, prefix)
	}
	return instanceDef{name: app, app: app, url: url, key: key}
}

func TestIntegrationStatusOfSonarr(t *testing.T) {
	useConfig(t, realInstanceFor(t, "sonarr"))

	out, stderr, code := run(t, "sonarr", "status")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	assertRow(t, out, "sonarr", "sonarr", "yes", " 4.0.")
}

func TestIntegrationStatusOfRadarr(t *testing.T) {
	useConfig(t, realInstanceFor(t, "radarr"))

	out, stderr, code := run(t, "radarr", "status")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	assertRow(t, out, "radarr", "radarr", "yes", " 7.0.")
}

func TestIntegrationStatusAcrossBothApps(t *testing.T) {
	useConfig(t, realInstanceFor(t, "sonarr"), realInstanceFor(t, "radarr"))

	out, stderr, code := run(t, "status", "--json")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	var recs []struct {
		Instance  string `json:"instance"`
		Reachable bool   `json:"reachable"`
		Supported bool   `json:"supported"`
	}
	if err := json.Unmarshal([]byte(out), &recs); err != nil {
		t.Fatalf("status --json is not a list: %v\n%s", err, out)
	}
	if len(recs) != 2 {
		t.Fatalf("got %d records, want one per Instance:\n%s", len(recs), out)
	}
	for _, r := range recs {
		if !r.Reachable || !r.Supported {
			t.Errorf("%s should be reachable and supported:\n%s", r.Instance, out)
		}
	}
}

// records runs arr with args, which must include --json, and decodes its
// output as a list of records. Every record must name the Instance and App
// it came from.
func records(t *testing.T, args ...string) []map[string]any {
	t.Helper()
	out, stderr, code := run(t, args...)
	if code != 0 {
		t.Fatalf("arr %s: exit code %d, stderr: %s\n%s", strings.Join(args, " "), code, stderr, out)
	}
	var recs []map[string]any
	if err := json.Unmarshal([]byte(out), &recs); err != nil {
		t.Fatalf("arr %s: output is not a JSON list: %v\n%s", strings.Join(args, " "), err, out)
	}
	for _, r := range recs {
		if r["instance"] == "" || r["app"] == "" {
			t.Errorf("arr %s: record without instance or app: %v", strings.Join(args, " "), r)
		}
	}
	return recs
}

// useBothInstances makes the config hold both real Instances.
func useBothInstances(t *testing.T) {
	t.Helper()
	useConfig(t, realInstanceFor(t, "sonarr"), realInstanceFor(t, "radarr"))
}

// ensureRootFolder makes path a root folder of inst, unless it already is.
// A new Instance has none, and add needs one.
func ensureRootFolder(t *testing.T, inst instanceDef, path string) {
	t.Helper()
	call := func(method string, body []byte) []byte {
		req, err := http.NewRequest(method, inst.url+"/api/v3/rootfolder", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Api-Key", inst.key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		buf.ReadFrom(resp.Body)
		if resp.StatusCode >= 300 {
			t.Fatalf("%s rootfolder on %s: %s\n%s", method, inst.name, resp.Status, buf.String())
		}
		return buf.Bytes()
	}
	var folders []struct{ Path string }
	if err := json.Unmarshal(call(http.MethodGet, nil), &folders); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(folders, func(f struct{ Path string }) bool { return strings.TrimRight(f.Path, "/") == path }) {
		return
	}
	call(http.MethodPost, []byte(fmt.Sprintf(`{"path": %q}`, path)))
}

// The read-only tests below run across both Instances. Another test may have
// added a Title first, so they check the shape of the output, not that it is
// empty.

func TestIntegrationQueueAcrossBothApps(t *testing.T) {
	useBothInstances(t)
	records(t, "queue", "--json")
}

func TestIntegrationCalendarAcrossBothApps(t *testing.T) {
	useBothInstances(t)
	records(t, "calendar", "--json")

	out, stderr, code := run(t, "calendar", "--list")
	if code != 0 {
		t.Fatalf("calendar --list: exit code %d, stderr: %s\n%s", code, stderr, out)
	}
}

func TestIntegrationListAcrossBothApps(t *testing.T) {
	useBothInstances(t)
	records(t, "list", "--json")
}

// The search and add tests go through the App to its metadata service, so
// they need the internet and fail when that service is down.

func TestIntegrationSearchRadarr(t *testing.T) {
	useConfig(t, realInstanceFor(t, "radarr"))

	recs := records(t, "radarr", "search", "the matrix", "--json")

	if !slices.ContainsFunc(recs, func(r map[string]any) bool { return r["tmdbId"] == float64(603) }) {
		t.Errorf("want a Candidate with TMDB ID 603 (The Matrix), got %v", recs)
	}
}

func TestIntegrationSearchSonarr(t *testing.T) {
	useConfig(t, realInstanceFor(t, "sonarr"))

	recs := records(t, "sonarr", "search", "breaking bad", "--json")

	if !slices.ContainsFunc(recs, func(r map[string]any) bool { return r["tvdbId"] == float64(81189) }) {
		t.Errorf("want a Candidate with TVDB ID 81189 (Breaking Bad), got %v", recs)
	}
}

// The add tests are the only ones that change an Instance, so each keeps its
// steps in one test, in order.

func TestIntegrationAddThenListMovie(t *testing.T) {
	radarr := realInstanceFor(t, "radarr")
	useConfig(t, radarr)
	ensureRootFolder(t, radarr, "/movies")

	out, stderr, code := run(t, "radarr", "add", "--tmdb", "603", "--quality", "Any", "--root", "/movies", "--no-search", "--json")
	if code != 0 {
		t.Fatalf("add: exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	var added struct {
		ID     int    `json:"id"`
		Title  string `json:"title"`
		TmdbID int    `json:"tmdbId"`
	}
	if err := json.Unmarshal([]byte(out), &added); err != nil || added.ID == 0 || added.TmdbID != 603 {
		t.Fatalf("add --json should describe the added Movie, got %+v (%v):\n%s", added, err, out)
	}

	recs := records(t, "radarr", "list", "matrix", "--json")
	if !slices.ContainsFunc(recs, func(r map[string]any) bool { return r["tmdbId"] == float64(603) }) {
		t.Errorf("list should show the added Movie, got %v", recs)
	}

	_, stderr, code = run(t, "radarr", "add", "--tmdb", "603", "--quality", "Any", "--root", "/movies", "--no-search")
	if code == 0 || !strings.Contains(stderr, "already in library") {
		t.Errorf("adding it again should be refused as already in library, got exit %d, stderr %q", code, stderr)
	}
}

func TestIntegrationAddThenListSeries(t *testing.T) {
	sonarr := realInstanceFor(t, "sonarr")
	useConfig(t, sonarr)
	ensureRootFolder(t, sonarr, "/tv")

	out, stderr, code := run(t, "sonarr", "add", "--tvdb", "81189", "--quality", "Any", "--root", "/tv", "--monitor", "none", "--no-search", "--json")
	if code != 0 {
		t.Fatalf("add: exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	var added struct {
		ID     int    `json:"id"`
		Title  string `json:"title"`
		TvdbID int    `json:"tvdbId"`
	}
	if err := json.Unmarshal([]byte(out), &added); err != nil || added.ID == 0 || added.TvdbID != 81189 {
		t.Fatalf("add --json should describe the added Series, got %+v (%v):\n%s", added, err, out)
	}

	recs := records(t, "sonarr", "list", "breaking", "--json")
	if !slices.ContainsFunc(recs, func(r map[string]any) bool { return r["tvdbId"] == float64(81189) }) {
		t.Errorf("list should show the added Series, got %v", recs)
	}

	_, stderr, code = run(t, "sonarr", "add", "--tvdb", "81189", "--quality", "Any", "--root", "/tv", "--monitor", "none", "--no-search")
	if code == 0 || !strings.Contains(stderr, "already in library") {
		t.Errorf("adding it again should be refused as already in library, got exit %d, stderr %q", code, stderr)
	}
}

func TestIntegrationConfigAddSavesSonarr(t *testing.T) {
	sonarr := realInstanceFor(t, "sonarr")
	path := useMissingConfig(t)
	want := config.Instance{Name: "sonarr", App: config.Sonarr, URL: sonarr.url, APIKey: sonarr.key}
	fillForm(t, want)

	out, stderr, code := run(t, "config", "add")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("config after add: %v", err)
	}
	if len(cfg.Instances) != 1 || cfg.Instances[0] != want {
		t.Errorf("Instances %+v, want %+v", cfg.Instances, want)
	}
}

func TestIntegrationConfigAddSavesSabnzbdAndRefusesAWrongKey(t *testing.T) {
	sab := realInstanceFor(t, "sabnzbd")
	path := useMissingConfig(t)
	fillForm(t, config.Instance{Name: "sabnzbd", App: config.Sabnzbd, URL: sab.url, APIKey: "wrong"})

	_, stderr, code := run(t, "config", "add")

	if code != 1 || !strings.Contains(stderr, "check the API key") {
		t.Errorf("a wrong key: exit code %d, stderr %q", code, stderr)
	}

	want := config.Instance{Name: "sabnzbd", App: config.Sabnzbd, URL: sab.url, APIKey: sab.key}
	fillForm(t, want)

	out, stderr, code := run(t, "config", "add")

	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	if !strings.Contains(out, "Added sabnzbd (SABnzbd 5.1.") {
		t.Errorf("want the App and version named:\n%s", out)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("config after add: %v", err)
	}
	if len(cfg.Instances) != 1 || cfg.Instances[0] != want {
		t.Errorf("Instances %+v, want %+v", cfg.Instances, want)
	}
}

func TestIntegrationConfigAddRefusesSonarrAsRadarr(t *testing.T) {
	sonarr := realInstanceFor(t, "sonarr")
	path := useMissingConfig(t)
	fillForm(t, config.Instance{Name: "radarr", App: config.Radarr, URL: sonarr.url, APIKey: sonarr.key})

	_, stderr, code := run(t, "config", "add")

	if code == 0 || !strings.Contains(stderr, "runs Sonarr, not Radarr") {
		t.Errorf("want a refusal saying it runs Sonarr, not Radarr, got exit %d, stderr %q", code, stderr)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("nothing should be saved, but %s exists (%v)", filepath.Base(path), err)
	}
}

// addNZB uploads testdata/sabnzbd/example.nzb to the SABnzbd Instance under
// name, with the given SABnzbd priority (-2 adds it paused), and returns its
// nzo_id.
func addNZB(t *testing.T, inst instanceDef, name string, priority int) string {
	t.Helper()
	nzb, err := os.ReadFile(filepath.Join("testdata", "sabnzbd", "example.nzb"))
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("name", name+".nzb")
	if err != nil {
		t.Fatal(err)
	}
	part.Write(nzb)
	form.Close()
	u := fmt.Sprintf("%s/api?mode=addfile&output=json&apikey=%s&priority=%d", inst.url, inst.key, priority)
	resp, err := http.Post(u, form.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var added struct {
		Status bool     `json:"status"`
		NzoIDs []string `json:"nzo_ids"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&added); err != nil || !added.Status || len(added.NzoIDs) != 1 {
		t.Fatalf("adding %s to %s: %v %+v", name, inst.name, err, added)
	}
	return added.NzoIDs[0]
}

func TestIntegrationQueueOfSabnzbdShowsAnAddedDownload(t *testing.T) {
	sab := realInstanceFor(t, "sabnzbd")
	useConfig(t, sab)
	id := addNZB(t, sab, "Arr.Cli.Queue.Test", -2)

	var found map[string]any
	for _, r := range records(t, "sabnzbd", "queue", "--json") {
		if r["downloadId"] == id {
			found = r
		}
	}
	if found == nil {
		t.Fatalf("Download %s not in the queue", id)
	}
	if found["release"] != "Arr.Cli.Queue.Test" || found["title"] != nil || found["status"] != "paused" || found["position"] == nil || found["size"].(float64) <= 0 {
		t.Errorf("want the paused Download with its position and size, got %v", found)
	}
}

func TestIntegrationHistoryOfSabnzbdShowsAFailedDownload(t *testing.T) {
	sab := realInstanceFor(t, "sabnzbd")
	useConfig(t, sab)
	// Against nntp-stub, which has no articles, the Download fails at once.
	id := addNZB(t, sab, "Arr.Cli.History.Test", 0)

	r := awaitFailedDownload(t, id, "sabnzbd", "history", "--failed", "--json")

	if r["release"] != "Arr.Cli.History.Test" || r["title"] != nil || r["status"] != "failed" || r["failMessage"] == nil {
		t.Errorf("want the failed Download with why it failed, got %v", r)
	}
}

func TestIntegrationHistoryAcrossInstancesCoversSabnzbd(t *testing.T) {
	sab := realInstanceFor(t, "sabnzbd")
	useConfig(t, realInstanceFor(t, "sonarr"), realInstanceFor(t, "radarr"), sab)
	id := addNZB(t, sab, "Arr.Cli.History.Across.Test", 0)

	r := awaitFailedDownload(t, id, "history", "--json")

	if r["instance"] != "sabnzbd" || r["status"] != "failed" {
		t.Errorf("want SABnzbd's failed Download, got %v", r)
	}
}

// awaitFailedDownload runs arr with args, which list History records as
// JSON, until the Download with ID id is among them, and returns its record.
// It gives up after 60s.
func awaitFailedDownload(t *testing.T, id string, args ...string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		for _, r := range records(t, args...) {
			if r["downloadId"] == id {
				return r
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Download %s not in arr %s after 60s", id, strings.Join(args, " "))
		}
		time.Sleep(time.Second)
	}
}

func TestIntegrationQueueAcrossMediaAppsAndSabnzbdShowsAHandAddedDownloadOnce(t *testing.T) {
	sab := realInstanceFor(t, "sabnzbd")
	useConfig(t, realInstanceFor(t, "sonarr"), realInstanceFor(t, "radarr"), sab)
	id := addNZB(t, sab, "Arr.Cli.Joined.Queue.Test", -2)

	var found []map[string]any
	for _, r := range records(t, "queue", "--json") {
		if r["downloadId"] == id {
			found = append(found, r)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want Download %s once, got %d rows", id, len(found))
	}
	r := found[0]
	if r["instance"] != "sabnzbd" || r["release"] != "Arr.Cli.Joined.Queue.Test" || r["title"] != nil {
		t.Errorf("want SABnzbd's own row, by its release and with no Title: %v", r)
	}
}

// listed reports whether arr list with args, which must include --json,
// shows the Title whose key (tvdbId or tmdbId) is id.
func listed(t *testing.T, key string, id int, args ...string) bool {
	t.Helper()
	return slices.ContainsFunc(records(t, args...), func(r map[string]any) bool { return r[key] == float64(id) })
}

// waitForCommands waits until inst has no command queued or running, such
// as the refresh that adding a Title starts.
func waitForCommands(t *testing.T, inst instanceDef) {
	t.Helper()
	ok := eventually(func() bool {
		var cmds []struct{ Name, Status string }
		if err := json.Unmarshal(apiGet(t, inst, "command"), &cmds); err != nil {
			t.Fatal(err)
		}
		return !slices.ContainsFunc(cmds, func(c struct{ Name, Status string }) bool {
			return c.Status == "queued" || c.Status == "started"
		})
	})
	if !ok {
		t.Fatalf("%s still has commands running after 60s", inst.name)
	}
}

// eventually retries ok for up to 60s, for what an App does in the
// background after a change.
func eventually(ok func() bool) bool {
	deadline := time.Now().Add(60 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Second)
	}
	return true
}

func TestIntegrationListFiltersOfRadarr(t *testing.T) {
	radarr := realInstanceFor(t, "radarr")
	useConfig(t, radarr)
	ensureRootFolder(t, radarr, "/movies")
	// Heat (1995): out long ago, so available, and with no file it is Missing.
	if out, stderr, code := run(t, "radarr", "add", "--tmdb", "949", "--quality", "HD-1080p", "--root", "/movies", "--no-search"); code != 0 {
		t.Fatalf("add: exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	heat := func(args ...string) bool {
		return listed(t, "tmdbId", 949, append([]string{"radarr", "list", "--json"}, args...)...)
	}

	for _, f := range [][]string{{"--monitored"}, {"--quality", "hd-1080p"}, {"--status", "released"}, {"--missing"}} {
		if !heat(f...) {
			t.Errorf("list %v should show Heat", f)
		}
	}
	for _, f := range [][]string{{"--unmonitored"}, {"--quality", "Any"}, {"--status", "announced"}} {
		if heat(f...) {
			t.Errorf("list %v should not show Heat", f)
		}
	}
}

func TestIntegrationListFiltersOfSonarr(t *testing.T) {
	sonarr := realInstanceFor(t, "sonarr")
	useConfig(t, sonarr)
	ensureRootFolder(t, sonarr, "/tv")
	// The Wire: ended, and with every episode monitored and none on disk, Missing.
	if out, stderr, code := run(t, "sonarr", "add", "--tvdb", "79126", "--quality", "HD-1080p", "--root", "/tv", "--monitor", "all", "--no-search"); code != 0 {
		t.Fatalf("add: exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	wire := func(args ...string) bool {
		return listed(t, "tvdbId", 79126, append([]string{"sonarr", "list", "--json"}, args...)...)
	}

	// Sonarr fetches the episodes in the background after adding.
	if !eventually(func() bool { return wire("--missing") }) {
		t.Errorf("list --missing should show The Wire once Sonarr has its episodes")
	}
	for _, f := range [][]string{{"--monitored"}, {"--quality", "HD-1080p"}, {"--status", "ended"}} {
		if !wire(f...) {
			t.Errorf("list %v should show The Wire", f)
		}
	}
	for _, f := range [][]string{{"--unmonitored"}, {"--quality", "Any"}, {"--status", "continuing"}} {
		if wire(f...) {
			t.Errorf("list %v should not show The Wire", f)
		}
	}
}

// addTitle adds the Title with this TVDB (Sonarr) or TMDB (Radarr) ID to
// inst with the given quality profile, without searching, and returns its
// title. A Series gets every episode monitored.
func addTitle(t *testing.T, inst instanceDef, id int, quality string) string {
	t.Helper()
	args := []string{inst.app, "add", "--quality", quality, "--no-search"}
	key := "tmdbId"
	if inst.app == "sonarr" {
		ensureRootFolder(t, inst, "/tv")
		args = append(args, "--tvdb", fmt.Sprint(id), "--root", "/tv", "--monitor", "all")
		key = "tvdbId"
	} else {
		ensureRootFolder(t, inst, "/movies")
		args = append(args, "--tmdb", fmt.Sprint(id), "--root", "/movies")
	}
	if out, stderr, code := run(t, args...); code != 0 {
		t.Fatalf("add: exit code %d, stderr: %s\n%s", code, stderr, out)
	}
	for _, r := range records(t, inst.app, "list", "--json") {
		if r[key] == float64(id) {
			return r["title"].(string)
		}
	}
	t.Fatalf("added Title %d not listed", id)
	return ""
}

func TestIntegrationEditChangesMonitoringAndQuality(t *testing.T) {
	cases := []struct {
		app, key string
		id       int
	}{
		{"radarr", "tmdbId", 348},   // Alien
		{"sonarr", "tvdbId", 78874}, // Firefly
	}
	for _, c := range cases {
		t.Run(c.app, func(t *testing.T) {
			inst := realInstanceFor(t, c.app)
			useConfig(t, inst)
			title := addTitle(t, inst, c.id, "HD-1080p")
			// Adding a Title starts a refresh of it in the background, which
			// saves the Title as it was before an edit that comes first.
			waitForCommands(t, inst)

			out, stderr, code := run(t, c.app, "edit", title, "--set-monitored=false", "--set-quality", "Any", "--yes")
			if code != 0 {
				t.Fatalf("edit: exit code %d, stderr: %s\n%s", code, stderr, out)
			}

			if !listed(t, c.key, c.id, c.app, "list", "--json", "--unmonitored", "--quality", "Any") {
				t.Errorf("after edit, list --unmonitored --quality Any should show %s", title)
			}
		})
	}
}

func TestIntegrationHuntIsTakenByTheApp(t *testing.T) {
	cases := []struct {
		app, key string
		id       int
	}{
		{"radarr", "tmdbId", 578},   // Jaws
		{"sonarr", "tvdbId", 76321}, // Freaks and Geeks
	}
	for _, c := range cases {
		t.Run(c.app, func(t *testing.T) {
			inst := realInstanceFor(t, c.app)
			useConfig(t, inst)
			title := addTitle(t, inst, c.id, "Any")

			// The test Instances have no indexers, but the App still takes
			// the search command; it only finds nothing.
			recs := records(t, c.app, "hunt", title, "--yes", "--json")

			if len(recs) != 1 || recs[0][c.key] != float64(c.id) || recs[0]["hunt"] != "queued" {
				t.Errorf("want the Title's Hunt queued, got %v", recs)
			}
		})
	}
}

func TestIntegrationRemoveTakesTitlesOutOfTheLibrary(t *testing.T) {
	cases := []struct {
		app, key string
		id       int
	}{
		{"radarr", "tmdbId", 238},   // The Godfather
		{"sonarr", "tvdbId", 72173}, // Arrested Development
	}
	for _, c := range cases {
		t.Run(c.app, func(t *testing.T) {
			inst := realInstanceFor(t, c.app)
			useConfig(t, inst)
			title := addTitle(t, inst, c.id, "Any")

			recs := records(t, c.app, "remove", title, "--yes", "--json")

			if len(recs) != 1 || recs[0][c.key] != float64(c.id) || recs[0]["filesDeleted"] != false {
				t.Errorf("want the Title removed, keeping its files, got %v", recs)
			}
			if listed(t, c.key, c.id, c.app, "list", "--json") {
				t.Errorf("after remove, list should not show %s", title)
			}
		})
	}
}

func TestIntegrationRemoveWithDeleteFilesAndExcludeAddsAnExclusion(t *testing.T) {
	cases := []struct {
		app, key, exclusions string
		id                   int
	}{
		{"radarr", "tmdbId", "exclusions", 680},            // Pulp Fiction
		{"sonarr", "tvdbId", "importlistexclusion", 75760}, // How I Met Your Mother
	}
	for _, c := range cases {
		t.Run(c.app, func(t *testing.T) {
			inst := realInstanceFor(t, c.app)
			useConfig(t, inst)
			title := addTitle(t, inst, c.id, "Any")

			recs := records(t, c.app, "remove", title, "--delete-files", "--exclude", "--yes", "--json")

			if len(recs) != 1 || recs[0]["filesDeleted"] != true || recs[0]["excluded"] != true {
				t.Errorf("want the Title removed with its files and excluded, got %v", recs)
			}
			if listed(t, c.key, c.id, c.app, "list", "--json") {
				t.Errorf("after remove, list should not show %s", title)
			}
			// The App adds the exclusion once the Title is gone, in the
			// background, so it may take a moment to show up.
			var excluded []map[string]any
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(250 * time.Millisecond) {
				if err := json.Unmarshal(apiGet(t, inst, c.exclusions), &excluded); err != nil {
					t.Fatal(err)
				}
				if slices.ContainsFunc(excluded, func(e map[string]any) bool { return e[c.key] == float64(c.id) }) {
					break
				}
				if time.Now().After(deadline) {
					t.Errorf("want an Import List Exclusion for %s within 10s, got %v", title, excluded)
					break
				}
			}
		})
	}
}

// apiGet GETs path from inst's API and returns the body, failing the test
// unless the App answers 200 OK.
func apiGet(t *testing.T, inst instanceDef, path string) []byte {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, inst.url+"/api/v3/"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Api-Key", inst.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s on %s: %s %v\n%s", path, inst.name, resp.Status, err, body)
	}
	return body
}

// apiSend sends body as JSON to path on inst's API with method, and returns
// the answer, failing the test unless the App accepts it.
func apiSend(t *testing.T, inst instanceDef, method, path string, body any) []byte {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, inst.url+"/api/v3/"+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Api-Key", inst.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode >= 300 {
		t.Fatalf("%s %s on %s: %s %v\n%s", method, path, inst.name, resp.Status, err, answer)
	}
	return answer
}

// stubCategories are the Newznab categories newznab-stub files its Releases
// under, for each Media App.
var stubCategories = map[string][]int{"sonarr": {5000, 5040}, "radarr": {2000, 2040}}

// ensureStubIndexer makes newznab-stub an indexer of inst unless it already
// is, for interactive search only: RSS and automatic search would let the
// App grab its Releases on its own, behind other tests' backs.
func ensureStubIndexer(t *testing.T, inst instanceDef) {
	t.Helper()
	var indexers []struct{ Name string }
	if err := json.Unmarshal(apiGet(t, inst, "indexer"), &indexers); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(indexers, func(i struct{ Name string }) bool { return i.Name == "newznab-stub" }) {
		return
	}
	apiSend(t, inst, http.MethodPost, "indexer", map[string]any{
		"name": "newznab-stub", "implementation": "Newznab", "configContract": "NewznabSettings", "protocol": "usenet",
		"enableRss": false, "enableAutomaticSearch": false, "enableInteractiveSearch": true, "priority": 25,
		"fields": []map[string]any{
			{"name": "baseUrl", "value": "http://newznab-stub:8080"},
			{"name": "apiPath", "value": "/api"},
			{"name": "apiKey", "value": "stub"},
			{"name": "categories", "value": stubCategories[inst.app]},
		},
	})
}

func TestIntegrationReleasesOfAMovie(t *testing.T) {
	inst := realInstanceFor(t, "radarr")
	useConfig(t, inst)
	ensureStubIndexer(t, inst)
	title := addTitle(t, inst, 1891, "Any") // The Empire Strikes Back

	recs := records(t, "radarr", "releases", title, "--sort", "size", "--json")

	// newznab-stub offers five Releases for every search; one is a sample,
	// which Radarr rejects.
	if len(recs) != 5 {
		t.Fatalf("want newznab-stub's 5 Releases, got %d: %v", len(recs), recs)
	}
	var sizes []float64
	sampleRejected := false
	for _, r := range recs {
		if r["tmdbId"] != float64(1891) || r["indexer"] != "newznab-stub" || r["guid"] == "" {
			t.Errorf("want a Release of %s from newznab-stub, got %v", title, r)
		}
		sizes = append(sizes, r["size"].(float64))
		rejections, _ := r["rejections"].([]any)
		if r["rejected"] == true && slices.Contains(rejections, any("Sample")) {
			sampleRejected = true
		}
	}
	if !slices.IsSortedFunc(sizes, func(a, b float64) int { return cmp.Compare(b, a) }) {
		t.Errorf("--sort size: want largest first, got %v", sizes)
	}
	if !sampleRejected {
		t.Errorf("want the sample Release rejected as one, got %v", recs)
	}
}

// waitForEpisodes waits until Sonarr has fetched the episodes of the Series
// with TVDB ID tvdbID, which it does a moment after the Series is added.
func waitForEpisodes(t *testing.T, inst instanceDef, tvdbID int) {
	t.Helper()
	var series []struct{ ID, TvdbID int }
	if err := json.Unmarshal(apiGet(t, inst, "series"), &series); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(series, func(s struct{ ID, TvdbID int }) bool { return s.TvdbID == tvdbID })
	if i < 0 {
		t.Fatalf("no Series with TVDB ID %d in %s", tvdbID, inst.name)
	}
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		var eps []struct{ ID int }
		if err := json.Unmarshal(apiGet(t, inst, fmt.Sprintf("episode?seriesId=%d", series[i].ID)), &eps); err != nil {
			t.Fatal(err)
		}
		if len(eps) > 0 {
			return
		}
	}
	t.Fatalf("Sonarr fetched no episodes of %d within a minute", tvdbID)
}

func TestIntegrationReleasesOfAnEpisodeAndASeason(t *testing.T) {
	inst := realInstanceFor(t, "sonarr")
	useConfig(t, inst)
	ensureStubIndexer(t, inst)
	title := addTitle(t, inst, 121361, "Any") // Game of Thrones
	waitForEpisodes(t, inst, 121361)

	for _, tc := range []struct {
		args   []string
		prefix string
	}{
		{[]string{"S01E01"}, "Stub.Series.S01E01."},
		{[]string{"--season", "1"}, "Stub.Series.S01."},
	} {
		recs := records(t, append([]string{"sonarr", "releases", title, "--json"}, tc.args...)...)
		if len(recs) != 5 {
			t.Fatalf("%v: want newznab-stub's 5 Releases, got %d: %v", tc.args, len(recs), recs)
		}
		for _, r := range recs {
			name, _ := r["release"].(string)
			if r["tvdbId"] != float64(121361) || r["season"] != float64(1) || !strings.HasPrefix(name, tc.prefix) {
				t.Errorf("%v: want a Release of %s season 1, got %v", tc.args, title, r)
			}
		}
	}
}

// ensureSabnzbdDownloadClient makes the SABnzbd Instance a Download Client of
// inst, a Sonarr or Radarr Instance, unless it already is one, so a Grab has
// somewhere to go. compose.yaml gives SABnzbd the tv and movies categories.
func ensureSabnzbdDownloadClient(t *testing.T, inst instanceDef) {
	t.Helper()
	var clients []struct{ Name string }
	if err := json.Unmarshal(apiGet(t, inst, "downloadclient"), &clients); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(clients, func(c struct{ Name string }) bool { return c.Name == "sabnzbd" }) {
		return
	}
	category := map[string]map[string]any{
		"sonarr": {"name": "tvCategory", "value": "tv"},
		"radarr": {"name": "movieCategory", "value": "movies"},
	}[inst.app]
	apiSend(t, inst, http.MethodPost, "downloadclient", map[string]any{
		"name": "sabnzbd", "implementation": "Sabnzbd", "configContract": "SabnzbdSettings", "protocol": "usenet",
		"enable": true, "priority": 1,
		"fields": []map[string]any{
			{"name": "host", "value": "sabnzbd"},
			{"name": "port", "value": 8080},
			{"name": "apiKey", "value": realInstanceFor(t, "sabnzbd").key},
			category,
		},
	})
}

// waitForDownload waits until SABnzbd has a Download named name, in its
// Queue or, once it has failed against nntp-stub, its History.
func waitForDownload(t *testing.T, name string) {
	t.Helper()
	sab := realInstanceFor(t, "sabnzbd")
	names := func(mode string) []string {
		resp, err := http.Get(fmt.Sprintf("%s/api?mode=%s&output=json&apikey=%s", sab.url, mode, sab.key))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var answer map[string]struct {
			Slots []struct {
				Filename, Name string
			}
		}
		if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range answer[mode].Slots {
			out = append(out, s.Filename, s.Name)
		}
		return out
	}
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		if slices.Contains(names("queue"), name) || slices.Contains(names("history"), name) {
			return
		}
	}
	t.Errorf("SABnzbd got no Download named %s within 30s", name)
}

func TestIntegrationGrabFromStdinReachesSabnzbd(t *testing.T) {
	cases := []struct {
		app     string
		id      int
		episode []string
	}{
		{"radarr", 11, nil},                    // Star Wars
		{"sonarr", 305288, []string{"S01E02"}}, // Stranger Things
	}
	for _, c := range cases {
		t.Run(c.app, func(t *testing.T) {
			inst := realInstanceFor(t, c.app)
			useConfig(t, inst)
			ensureStubIndexer(t, inst)
			ensureSabnzbdDownloadClient(t, inst)
			title := addTitle(t, inst, c.id, "Any")
			if c.app == "sonarr" {
				waitForEpisodes(t, inst, c.id)
			}
			out, stderr, code := run(t, append([]string{c.app, "releases", title, "--json"}, c.episode...)...)
			if code != 0 {
				t.Fatalf("releases: exit code %d, stderr: %s", code, stderr)
			}
			var allowed map[string]any
			for _, r := range decodeRecords(t, out) {
				if r["rejected"] == false {
					allowed = r
					break
				}
			}
			if allowed == nil {
				t.Fatalf("no Release the App allows: %s", out)
			}

			out, stderr, code = runWithStdin(t, mustJSON(allowed), c.app, "grab", "-", "--json")

			if code != 0 {
				t.Fatalf("grab: exit code %d, stderr: %s", code, stderr)
			}
			if recs := decodeRecords(t, out); len(recs) != 1 || recs[0]["guid"] != allowed["guid"] {
				t.Errorf("want the grabbed Release, got %v", recs)
			}
			waitForDownload(t, allowed["release"].(string))
		})
	}
}
