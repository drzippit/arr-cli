# arr-cli

[![CI](https://github.com/drzippit/arr-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/drzippit/arr-cli/actions/workflows/ci.yml)
[![Release](https://github.com/drzippit/arr-cli/actions/workflows/release.yml/badge.svg)](https://github.com/drzippit/arr-cli/actions/workflows/release.yml)
[![Latest release](https://img.shields.io/github/v/release/drzippit/arr-cli?sort=semver&label=release)](https://github.com/drzippit/arr-cli/releases/latest)
[![Go](https://img.shields.io/badge/go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![Sonarr](https://img.shields.io/badge/Sonarr-4%2B-35c5f4)](docs/adr/0003-current-major-app-versions-only.md)
[![Radarr](https://img.shields.io/badge/Radarr-5%2B-ffc230)](docs/adr/0003-current-major-app-versions-only.md)
[![SABnzbd](https://img.shields.io/badge/SABnzbd-4%2B-f5c518)](docs/adr/0003-current-major-app-versions-only.md)
[![Platforms](https://img.shields.io/badge/platforms-linux%20%7C%20macOS%20%7C%20windows-lightgrey)](#install)

**Run your self-hosted \*arr media stack from the terminal.**

`arr` talks to every Sonarr, Radarr and SABnzbd you run at once. Check that they're all healthy, watch what's downloading and see what's due this month, search your Libraries, add new Series and Movies, change, hunt for or remove many of them at once, and pick a Release to grab by hand, without opening a single web UI. Every command prints a readable table in a terminal and clean JSON for scripts.

```
$ arr status
╭──────────┬─────────┬───────────┬─────────────┬─────────────┬───────────┬───────────┬──────────╮
│ INSTANCE │ APP     │ REACHABLE │ VERSION     │ STATE       │ SPEED     │ FREE      │ WARNINGS │
├──────────┼─────────┼───────────┼─────────────┼─────────────┼───────────┼───────────┼──────────┤
│ sonarr   │ sonarr  │ yes       │ 4.0.20.3014 │ -           │ -         │ -         │ 0        │
│ radarr   │ radarr  │ yes       │ 7.0.3.10918 │ -           │ -         │ -         │ 1        │
│ sab      │ sabnzbd │ yes       │ 5.1.3       │ downloading │ 2.0 MiB/s │ 812.5 GiB │ 0        │
╰──────────┴─────────┴───────────┴─────────────┴─────────────┴───────────┴───────────┴──────────╯
```

## Features

- **Every Instance at once.** `arr status`, `arr queue`, `arr calendar`, `arr list` and `arr history` ask all your Instances in parallel and show the answers together, including a second Sonarr for 4K or anime.
- **Downloads in one place.** `arr queue` shows each Download once, with the Title Sonarr or Radarr grabbed it for and SABnzbd's live progress; `--watch` keeps it on screen. `arr history` shows what SABnzbd finished or failed.
- **One Instance by name.** `arr sonarr-4k queue` works on just that one, so a command that changes something always names what it changes.
- **Add Series and Movies.** Search, pick a Candidate, and add it with your usual quality profile and root folder, interactively or fully from a script.
- **Choose a Release by hand.** `arr radarr releases heat` lists what the indexers offer, rejected ones included, and `arr radarr grab heat` lets you sort them by size or age and Grab the one you want. Leave out the title and `arr sonarr grab` lets you pick the Series, season and episode from your Library first.
- **Many Titles at once.** Filter a Library by `--missing`, `--unmonitored`, `--quality` or `--status`, then `edit` their monitoring or quality profile, `hunt` for Releases of them, or `remove` them, with a preview, a picker and a confirm before anything changes.
- **A month at a glance.** `arr calendar` draws the episodes and Movie releases due this month as a grid in your terminal.
- **Made for scripts too.** `--json` on every command, `--plain` lists, IDs on stdin for `edit`, `hunt` and `remove`, a Release on stdin for `grab`, no prompts when there's no terminal, and a non-zero exit code when an Instance can't be reached.
- **Shell completion** for fish, zsh and bash, including the names of your Instances and the Titles in their Libraries (`arr radarr grab Pro<TAB>`).

## Install

### From a release

Each [release](https://github.com/drzippit/arr-cli/releases) has an archive per platform (Linux and macOS on amd64/arm64, Windows on amd64) and a `SHA256SUMS`. Pick your platform; `v` becomes the latest release (or set it yourself, as in `v=v0.3.0`):

```sh
platform=linux_amd64
v=$(curl -fsSLI -o /dev/null -w '%{url_effective}' https://github.com/drzippit/arr-cli/releases/latest); v=${v##*/}
curl -fsSLO "https://github.com/drzippit/arr-cli/releases/download/$v/arr_${v}_${platform}.tar.gz"
curl -fsSLO "https://github.com/drzippit/arr-cli/releases/download/$v/SHA256SUMS"
sha256sum --check --ignore-missing SHA256SUMS   # on macOS: shasum -a 256 --check --ignore-missing SHA256SUMS
tar -xzf "arr_${v}_${platform}.tar.gz" arr
sudo install arr /usr/local/bin/
arr --version
```

### With Go

With Go 1.27 or later, this installs the latest arr version, which `arr --version` then reports:

```sh
go install github.com/drzippit/arr-cli/cmd/arr@latest
```

### From source

```sh
git clone https://github.com/drzippit/arr-cli.git
cd arr-cli
go build -o arr ./cmd/arr
```

## Quick start

1. **Add an Instance.** `arr config add` asks for its name, App, URL and API key (Settings › General in Sonarr or Radarr, Config › General in SABnzbd), checks that it can reach it, and saves it:

   ```sh
   arr config add
   ```

   Repeat for each Sonarr, Radarr and SABnzbd you run.

2. **Check on everything:**

   ```sh
   arr status
   ```

3. **Explore:** `arr queue`, `arr calendar`, `arr list --missing`, `arr radarr grab` to pick a Movie and a Release to download, and `arr <instance> --help` for what one Instance can do, such as `edit`, `hunt` and `remove`.

## Configuration

The config lives at `~/.config/arr-cli/config.toml`; set `ARR_CLI_CONFIG` to use another file. `arr config add` writes it for you, keeping anything already there, and `arr config list` shows what's configured with the API keys hidden. You can also edit it by hand:

```toml
[[instance]]
name = "sonarr"
app = "sonarr"
url = "http://sonarr.lan:8989"
api_key = "0123456789abcdef0123456789abcdef"
quality_profile = "HD-1080p"     # defaults for arr sonarr add
root_folder = "/tv"
monitor = "all"

[[instance]]
name = "radarr-4k"
app = "radarr"
url = "http://radarr.lan:7878"
api_key_cmd = "pass show radarr-4k"   # a command that prints the key, instead of api_key
quality_profile = "Ultra-HD"     # defaults for arr radarr-4k add
root_folder = "/movies-4k"
minimum_availability = "released"

[[instance]]
name = "sab"
app = "sabnzbd"
url = "http://sab.lan:8080"
api_key_cmd = "pass show sabnzbd"
```

| Key | Required | Meaning |
| --- | --- | --- |
| `name` | yes | What you call the Instance in commands, as in `arr radarr-4k status`. It can't be the name of a top-level command such as `status` or `config`. |
| `app` | yes | `sonarr`, `radarr` or `sabnzbd`. |
| `url` | yes | Where the Instance answers, including any URL base. |
| `api_key` / `api_key_cmd` | one of them | The API key, or a shell command that prints it (for a password manager). |
| `quality_profile` | no | Quality profile name `add` uses when you don't pass `--quality`. This key and the three below are for adding Titles, so a `sabnzbd` Instance can't have them. |
| `root_folder` | no | Root folder `add` uses when you don't pass `--root`. |
| `monitor` | no | Sonarr only: which episodes `add` monitors when you don't pass `--monitor`. |
| `minimum_availability` | no | Radarr only: `announced`, `inCinemas` or `released` (the default). |

## Usage

Commands take the form `arr <instance> <command>`. Leave out the Instance and the read commands run across every Instance:

```sh
arr status              # every Instance
arr radarr-4k status    # just radarr-4k
```

### Commands

| Command | What it does |
| --- | --- |
| `arr [<instance>] status` | Whether each Instance is reachable, its version, and how many Warnings it reports. For SABnzbd also whether it is downloading or paused, its speed, and the free space in its download folders. `-v` lists each Warning. |
| `arr [<instance>] queue` | Downloads in progress, with progress and time left. `arr queue` shows each Download once: one that Sonarr or Radarr grabbed and SABnzbd is fetching shows the Title and episode, with SABnzbd's live progress, priority and category, and one you added to SABnzbd by hand shows under its own name. `arr <instance> queue` shows just what that Instance reports, and for SABnzbd that includes Downloads it is still verifying, repairing or unpacking. `-w` / `--watch` keeps it on screen and refreshes it every 2s (`--interval 5s` for another pace) until Ctrl-C, with SABnzbd's speed and time left underneath. |
| `arr [<instance>] calendar` | Episodes and Movie releases due this month, as a grid in a wide enough terminal. `--month 2026-12`, `--month next` or `prev` picks another month; `--list` gives a list by date; `--unmonitored` includes unmonitored ones. |
| `arr [<instance>] list [query]` | The Titles in each Library, optionally only those matching `query`. Filters narrow it further, and a Title must match them all: `--monitored` or `--unmonitored`; `--missing` (monitored and out, but without all its files); `--quality <profile>`; `--status <status>` in the App's own words, such as `ended` or `released`. `--plain` prints one Title per line. |
| `arr [<instance>] history` | Downloads SABnzbd has finished, newest first, with why a failed one failed. `--failed` shows only failed ones; `--limit 50` shows more than the 20 it shows by default. |
| `arr <instance> search <query>` | Series or Movies that could be added to that Instance, marking those already in its Library. |
| `arr <instance> edit [query]` | Change many Titles at once: `--set-monitored=true\|false` and `--set-quality <profile>`. The query and `list`'s filters choose which. See [Changing many Titles](#changing-many-titles). |
| `arr <instance> hunt [query]` | Ask Sonarr or Radarr to look through its indexers for Releases of many Titles at once, as its own search button does. Unlike `search`, which finds Titles to add, `hunt` looks for something to download. See [Changing many Titles](#changing-many-titles). |
| `arr <instance> remove [query]` | Remove many Titles from the Library at once. Their files stay on disk unless you pass `--delete-files`; `--exclude` keeps import lists from adding them back. See [Changing many Titles](#changing-many-titles). |
| `arr <instance> releases [title] [S02E07]` | The Releases the indexers offer for one Movie, or one season (`S02`, `--season 2`) or episode (`S02E07`, `--season 2 --episode 7`) of a Series, as the App's interactive search shows them, with rejected ones dimmed under the App's reasons. A terminal asks for the Title, season and episode when they are left out. `--sort size` (largest first) or `--sort age` (newest first) and `--reverse` change the order; `--timeout 5m` waits longer than the default 2 minutes for slow indexers. |
| `arr <instance> grab [title] [S02E07]` | Pick one Release of a Movie, season or episode and Grab it, even one the App would reject. See [Choosing a Release](#choosing-a-release). From a script, `grab -` takes one Release from `releases --json` on stdin. |
| `arr <sonarr> add [query]` | Add a Series. See [Adding Titles](#adding-titles). |
| `arr <radarr> add [query]` | Add a Movie. See [Adding Titles](#adding-titles). |
| `arr config add` | Add an Instance to the config, after checking `arr` can reach it. |
| `arr config list` | The Instances in the config, with API keys hidden. |
| `arr completion <shell>` | A completion script for fish, zsh or bash. |

`calendar`, `list`, `search`, `releases`, `grab`, `add`, `edit`, `hunt` and `remove` are about Titles, so they leave SABnzbd out, and a SABnzbd Instance has only `status`, `queue` and `history`. `history` covers SABnzbd only.

Every command takes `--json` to print JSON instead of a table, and `--help` for its flags.

### Adding Titles

```sh
arr sonarr add "severance"          # pick from the Candidates, then the quality profile, root folder and monitoring
arr sonarr add --tvdb 371980 --monitor future --quality HD-1080p --root /tv
arr radarr add "project hail mary"
arr radarr add --tmdb 603 --no-search    # The Matrix, without searching yet
```

`add` looks your query up, lets you pick a Candidate, and adds it monitored, then starts a search for it (`--no-search` skips the search). The quality profile and root folder come from `--quality` / `--root`, then the Instance's config, then a picker. For a Series, `--monitor` takes Sonarr's options: `all`, `future`, `missing`, `existing`, `firstSeason`, `latestSeason` or `none`. For a Movie, `--availability` sets when it counts as available.

In a terminal, `arr` asks for whatever it's missing. From a script it never asks: it adds the only Candidate that matches, or fails and lists them so you can pass `--tvdb` / `--tmdb`, and it fails naming the flag and config key for any other setting it lacks.

### Changing many Titles

```sh
arr sonarr list --missing --status ended          # preview: ended Series with episodes missing
arr sonarr edit --missing --status ended --set-monitored=false
arr radarr edit --quality HD-1080p --set-quality Ultra-HD --dry-run
arr radarr hunt --missing                          # look for Releases of every Missing Movie
arr radarr remove --unmonitored --status released  # take unmonitored Movies out of the Library
arr sonarr remove                                  # tick the Series to remove from the whole Library
```

`edit` makes its Selection with the same query and filters as `list`, and changes it in one request to the App. `--set-monitored` sets only the Series' or Movie's own flag; a Series' episodes keep theirs. Then it prints each Title with what changed.

`edit`, `hunt` and `remove` guard against changing more than you meant to (see [ADR 0006](docs/adr/0006-bulk-commands-guard-their-selection.md)):

- In a terminal they first list the Titles they matched, all ticked, so you can untick any to leave out, then say what they will do and ask. From a script they refuse unless you pass `--yes`, or `--dry-run`, which shows the plan and changes nothing.
- With no query and no filter they would act on the whole Library, so you have to pass `--all` for that. `remove` is the exception in a terminal: with no query it shows the whole Library with nothing ticked, so you tick each Title to remove. Its picker shows each Title's size on disk.
- They work on one named Instance at a time, and refuse a Sonarr or Radarr older than arr supports.

When nothing matches, it says so, changes nothing, and exits 0.

For a Selection no filter can express, pass `-` in place of the query and give the TVDB (Sonarr) or TMDB (Radarr) IDs on stdin: one per line, or the JSON `arr list --json` prints for the same Instance. Filters still narrow what comes in. Since stdin is then a pipe, arr can't ask, so `-` needs `--yes` or `--dry-run`:

```sh
arr sonarr list --json --monitored | jq '[.[] | select(.seasons > 5)]' | arr sonarr edit - --set-quality HD-1080p --yes
```

`hunt` makes its Selection the same way and asks the App to Hunt each Title, as its own search button does: one command per Series in Sonarr, one for all the Movies in Radarr. Each Title's Hunt counts against your indexers' API limits, so a Hunt over more than 25 Titles is refused unless you pass `--max <n>` or `--all`; `--dry-run` previews it anyway. Its HUNT column (`hunt` in `--json`) says whether the App took each one. If some failed, `hunt` still tries the rest, names the failures on stderr, and exits 1.

`remove` makes its Selection the same way and Removes it from the Library in one request to the App. The Titles' files stay on disk unless you pass `--delete-files`, which deletes them too and can't be undone. In a terminal, `remove` asks whether to keep the files or delete them, starting on Cancel, and deleting asks once more, starting on No, so pressing Return through every prompt removes nothing. `--exclude` adds an Import List Exclusion for each Title, so a Trakt list or Plex watchlist doesn't quietly add it back. Its ON DISK column (`filesDeleted` in `--json`) says what happened to the files, and `excluded` in `--json` says whether the Title was excluded. Removing doesn't cancel a Title's Downloads that are still in the Queue, so `remove` warns about them before it asks, and on stderr with `--yes` or `--dry-run`.

### Choosing a Release

```sh
arr radarr releases heat --sort size                 # every Release the indexers offer, largest first
arr sonarr releases severance S02E07                 # one episode; S02 or --season 2 for a whole season
arr radarr grab heat                                 # pick one and Grab it
arr sonarr grab                                      # pick the Series, season and episode too
arr radarr releases heat --json | jq '[.[] | select(.quality == "Bluray-1080p")][0]' | arr radarr grab -
```

`hunt` lets the App pick the best Release. `releases` and `grab` let you pick it yourself, as the App's interactive search does. The App searches its indexers live, so it can take a while: arr shows a spinner and gives up after 2 minutes, or what `--timeout` says. Sonarr can't search a whole Series, so name a season or an episode. In a terminal, arr asks for whatever you leave out, the Title included: with no title it lists the whole Library to pick from. TAB completes the title from the Instance's Library.

`releases` shows each Release's name, quality, size, age, indexer and custom format score, and seeders when it is a torrent, in the App's order. A Release the App would not grab itself is dimmed, with the App's reasons under it, such as `✗ Sample`.

`grab` shows the same Releases in a picker, opening in the order `--sort` and `--reverse` give. Press `s` to sort by size (largest first), `a` by age (newest first) and `o` for the App's order again; the same key twice reverses it. `/` filters by name, as in `/remux`, and Esc clears the filter. Return grabs the Release under the cursor, and Esc backs out. Picking a Release the App rejected asks once more, starting on No, so pressing Return straight through grabs nothing.

From a script, pipe one Release from `releases --json` into `grab -`. It grabs a Release the App allows straight away, and one it rejected only with `--yes`. The App keeps its search results for a short while only, so grab soon after searching. Once it has dropped them, run `releases` again.

### In scripts

- `--json` prints the same records as the table, for `jq` and friends.
- `arr list --plain` prints one Title per line.
- Pickers and prompts only appear when both stdin and stdout are a terminal. `edit`, `hunt` and `remove` then refuse unless you pass `--yes`, or `--dry-run` to see what they would do.
- `edit -`, `hunt -` and `remove -` read their Titles' IDs from stdin: one per line, or `arr list --json` output.
- `releases` needs a title from a script, and `grab` takes its Release on stdin instead: `arr radarr releases heat --json | jq '.[0]' | arr radarr grab -`. See [Choosing a Release](#choosing-a-release).
- Finding nothing, such as no Titles matching or no Releases found, is not an error: arr says so on stderr and exits 0. A refusal, a failure, or cancelling a prompt exits 1.
- A command across several Instances still shows what the reachable ones said, reports each one that failed on stderr, and exits non-zero. Warnings an Instance reports about itself don't change the exit code.

```sh
arr status --json | jq -r '.[] | select(.warnings > 0) | .instance'
```

### Shell completion

```sh
arr completion fish > ~/.config/fish/completions/arr.fish
arr completion zsh > "${fpath[1]}/_arr"
arr completion bash > ~/.local/share/bash-completion/completions/arr
```

Completion offers the top-level commands and your Instance names (`arr ra<TAB>`), then each Instance's commands (`arr radarr <TAB>`). For `releases` and `grab` it also completes the title from the Instance's Library (`arr radarr grab Pro<TAB>` gives `Project\ Hail\ Mary`), asking the Instance as you press TAB; when it doesn't answer within 3 seconds, it offers nothing.

## Supported App versions

`arr` supports **Sonarr 4 and later** and **Radarr 5 and later**, the current major versions, and **SABnzbd 4 and later**: `arr` only reads from SABnzbd, and versions 4 and 5 answer it alike. `arr status` marks an older Instance as unsupported, and commands that change an Instance, such as `add`, `edit`, `hunt`, `remove` and `grab`, refuse to run against one. See [ADR 0003](docs/adr/0003-current-major-app-versions-only.md).

## Versioning

`arr --version` prints the arr version you are running (`arr v0.7.1`), or `dev` and the commit for a build that is not one (`arr dev (52b07aa-dirty)`). Add `--json` for `{"version", "commit", "dirty"}`. It works even when the config does not load.

arr versions follow [SemVer](https://semver.org) over what scripts use: commands and flags, `--json` output, the config file and exit codes. Removing or renaming a JSON field is a breaking change; adding one is not. Tables and other output meant for people can change in any arr version. While `arr` is on `0.x`, a minor arr version may break things. See [ADR 0004](docs/adr/0004-semver-over-the-scripting-surface.md).

## Development

```sh
go test ./...          # the unit tests, against recorded API responses
make integration       # against real Sonarr, Radarr and SABnzbd in Docker
make integration-up    # leave them running to try arr by hand:
eval "$(make -s integration-env)"   # points arr at them (fish: make -s integration-env | source)
make integration-down  # and remove them
make dist VERSION=dev  # the release archives, into dist/
```

- `main` takes changes only through PRs from `feat/`, `fix/` or `chore/` branches. Run `make hooks` once after cloning to turn on the git hooks that enforce it; see [docs/agents/branching.md](docs/agents/branching.md).
- `make integration` needs Docker with Compose; see [docs/integration-tests.md](docs/integration-tests.md). CI runs it on every PR, next to `go vet` and `go test`.
- Pushing a `v*` tag on `main` (for example `v0.2.0`) builds and publishes a release through [the Release workflow](.github/workflows/release.yml). A tag with a hyphen (`v0.2.0-rc1`) becomes a pre-release, and a tag that is not SemVer fails the workflow.
- `arr` is released under the [MIT License](LICENSE).
- The domain language (App, Instance, Title, Library, Candidate, Warning…) is defined in [GLOSSARY.md](GLOSSARY.md), and design decisions are recorded in [docs/adr](docs/adr).
