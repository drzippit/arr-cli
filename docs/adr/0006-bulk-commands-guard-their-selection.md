# Bulk commands guard their Selection

`edit`, `hunt` and `remove` act on a Selection: every Title in one Instance's Library that a query, filters, IDs on stdin or a hand-picked list match. One mistyped filter could otherwise unmonitor a whole Library, send hundreds of searches to the indexers or Remove Titles someone meant to keep, so these commands guard the Selection in four ways, and `remove` in two more.

- **Nothing without asking.** In a terminal, they show the Selection in a multi-select picker, all preselected, then one summary to confirm. From a script, or when IDs come from stdin (`-`), they never ask: they refuse unless given `--yes`, or `--dry-run`, which prints the plan and changes nothing.
- **No whole Library by default.** With no query, filter or stdin, they refuse unless given `--all`, so leaving out a filter cannot widen the Selection to everything.
- **A cap on Hunts.** A Hunt over more than 25 Titles is refused unless `--max` raises the cap, or `--all` is given, because every Title is a search against the indexers' API limits. `edit` has no cap, since it changes only the Library.
- **One Instance at a time.** Like every write (ADR 0002), they name their Instance; there is no `arr edit` across every Instance.
- **Nothing ticked without a filter (`remove`).** With no query or filter, `remove` in a terminal shows the whole Library in the picker with nothing ticked, so each Title is chosen on purpose; it needs no `--all` there. A query or filter still preselects everything it matches. From a script, no query still needs `--all`.
- **Files on disk need their own yes (`remove`).** Removing keeps a Title's files unless asked. In a terminal the confirm offers keeping the files, deleting them, or cancelling, with cancel preselected, and deleting asks once more, with no preselected, giving the size it frees. From a script only `--delete-files` deletes them. `remove` has no cap like a Hunt's: there is no API limit to spare, and the confirms are the guard.

We chose this over trusting the person typing, as the Apps' own bulk editors do, because a command line has no visible checkboxes and a script repeats a mistake every time it runs. The cost is extra flags in scripts (`--yes`, `--max`), and since those flags are part of the scripting surface (ADR 0004), loosening a guard later is a change scripts may notice.
