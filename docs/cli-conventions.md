# CLI conventions

How arr behaves at its edges, the same way in every command. Write an issue's acceptance criteria and review a command against these. The ADRs hold the decisions behind them, and the code is the source of truth for the details.

## Exit codes and stderr

Every message to stderr starts with `arr: `.

| What happened | stderr | Exit |
|---|---|---|
| Done | nothing, or a one-line `arr: …` report such as `arr: grabbed …` | 0 |
| Nothing matched or found: no Titles, no Releases | `arr: no Titles matched; nothing removed` | 0 |
| Cancelled at a prompt, picker or confirm | `arr: cancelled` | 1 |
| Refused or failed | `arr: <what is wrong>; <how to fix it>` | 1 |
| One of several Instances failed | `arr: <instance>: <error>` for each; the others still print | 1 |

Finding nothing is an answer, not a failure, so a script can run a command on a schedule without treating an empty day as an error. Cancelling is a failure, so `arr … && next` stops.

## Refusals name the fix

A refusal says what to do instead, with the flag or command spelled out: `pass --yes to grab it anyway`, `narrow the query`, `pass --timeout to wait longer`, `run arr radarr releases again`.

## A terminal asks; a script is told

A command asks only when both stdin and stdout are terminals. With input it can't ask for, a script gets a refusal that names the flag or argument that would answer it, such as a Title, `--season`, `--yes` or `grab -`. A command never waits on a prompt that no one will see.

Commands that change a Selection follow ADR 0006: they confirm in a terminal, and a script needs `--yes` or `--dry-run`, plus `--all` for a whole Library.

## Output

- **`--json`** is always a JSON array of records, even for one record or none, and every record names its `instance` (and `app`, where it varies). JSON fields are part of the scripting surface (ADR 0004): add fields freely, and never rename or remove one before 1.0 without a minor bump that says so.
- **Tables** are for people and can change in any arr version.
- **Help** speaks only of its Instance's App's Titles: Movies for Radarr, Series, seasons and episodes for Sonarr. `TestEveryCommandsHelpSpeaksOfItsOwnApp` checks it.
- **Words** come from `GLOSSARY.md`, capitalized as it writes them: Title, Instance, Library, Release, Grab, Hunt, Download, Queue.

## Instances

- A command that reads can cover every Instance (`arr queue`). A command that changes something names one Instance (ADR 0002).
- Before changing an Instance, a command checks its App version (ADR 0003).
