package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/drzippit/arr-cli/internal/arrapi"
	"github.com/drzippit/arr-cli/internal/config"
)

// removeRecord is one Title of a Selection that remove takes out of the
// Library, with what happened to its files and whether it was excluded from
// import lists.
type removeRecord struct {
	libraryRecord
	FilesDeleted bool `json:"filesDeleted"`
	Excluded     bool `json:"excluded"`
}

// newRemoveCmd builds `arr <instance> remove`, which Removes a Selection
// from the Library in one request to the App's bulk editor.
func newRemoveCmd(inst config.Instance, flags *globalFlags) *cobra.Command {
	var (
		filter  titleFilter
		guard   selectionGuard
		removal arrapi.Removal
	)
	cmd := &cobra.Command{
		Use:   "remove [query]",
		Short: "Remove many Titles from this Instance's Library at once, and their files if you ask",
		RunE: func(cmd *cobra.Command, args []string) error {
			sel, err := makeSelection(cmd, inst, args, filter, guard)
			if err != nil {
				return err
			}
			ctx, w := cmd.Context(), cmd.OutOrStdout()
			titles, err := guard.settle(cmd, inst, sel.titles, bulkAction{
				verb: "remove", done: "removed",
				pickTitle:     "Which to remove? All are ticked; untick any to keep",
				pickNoneTitle: "Which to remove? Tick each one to remove",
				unticked:      sel.unchosen,
				option: func(r libraryRecord) string {
					size := "no files"
					if r.SizeOnDisk > 0 {
						size = formatSize(r.SizeOnDisk)
					}
					return r.displayTitle() + " · " + size
				},
				confirm: func(titles []libraryRecord, refusal string) error {
					return confirmRemoval(cmd, guard, inst, titles, &removal, refusal)
				},
				render: func(titles []libraryRecord) error {
					return renderRemovals(w, removeRecords(titles, removal), flags.json)
				},
			})
			if err != nil || titles == nil {
				return err
			}
			if inst.App == config.Sonarr {
				err = sel.client.RemoveSeries(ctx, titleIDs(titles), removal)
			} else {
				err = sel.client.RemoveMovies(ctx, titleIDs(titles), removal)
			}
			if err != nil {
				return err
			}
			return renderRemovals(w, removeRecords(titles, removal), flags.json)
		},
	}
	filter.addFlags(cmd)
	guard.addFlags(cmd)
	guard.handPicked = true
	cmd.Flags().BoolVar(&removal.DeleteFiles, "delete-files", false, "delete the Titles' files from disk too")
	cmd.Flags().BoolVar(&removal.Exclude, "exclude", false, "add an Import List Exclusion for each Title, so import lists do not add it again")
	return cmd
}

// confirmRemoval asks the person at the terminal whether to Remove titles
// from inst, and whether to delete their files too, unless --yes was given
// (ADR 0006). Deleting files always needs its own yes, with No to start
// with, so pressing Return through every prompt cancels. Choosing to delete
// sets removal.DeleteFiles.
func confirmRemoval(cmd *cobra.Command, guard selectionGuard, inst config.Instance, titles []libraryRecord, removal *arrapi.Removal, refusal string) error {
	if guard.yes {
		return nil
	}
	size := formatSize(sizeOnDisk(titles))
	if size == "-" {
		size = "nothing on disk"
	}
	what := countTitles(inst.App, len(titles))
	them := "them"
	if len(titles) == 1 {
		them = "it"
	}
	excluded := ""
	if removal.Exclude {
		excluded = " and exclude " + them + " from import lists"
	}
	if removal.DeleteFiles {
		its := "their"
		if len(titles) == 1 {
			its = "its"
		}
		return guard.confirm(cmd, fmt.Sprintf("This deletes %s from disk and cannot be undone. Remove %s from %s, delete %s files%s?",
			size, what, inst.Name, its, excluded), refusal)
	}
	choose := newChooser(cmd.InOrStdin(), cmd.OutOrStdout())
	if choose == nil {
		return fmt.Errorf("%s; from a script pass --yes, or --dry-run to see it first", refusal)
	}
	const keep, del, cancel = 0, 1, 2
	choice, err := choose(fmt.Sprintf("Remove %s from %s%s?", what, inst.Name, excluded), []string{
		keep:   "Remove, keep files on disk",
		del:    fmt.Sprintf("Remove and delete files on disk (%s)", size),
		cancel: "Cancel",
	}, cancel)
	switch {
	case err != nil:
		return err
	case choice == keep:
		return nil
	case choice == cancel:
		return errCancelled
	}
	if err := guard.confirm(cmd, fmt.Sprintf("This deletes %s from disk and cannot be undone. Delete?", size), refusal); err != nil {
		return err
	}
	removal.DeleteFiles = true
	return nil
}

// sizeOnDisk is what the files of titles take on disk together.
func sizeOnDisk(titles []libraryRecord) int64 {
	var n int64
	for _, r := range titles {
		n += r.SizeOnDisk
	}
	return n
}

// removeRecords gives a row for each of titles, Removed as removal says.
func removeRecords(titles []libraryRecord, removal arrapi.Removal) []removeRecord {
	recs := make([]removeRecord, len(titles))
	for i, r := range titles {
		recs[i] = removeRecord{libraryRecord: r, FilesDeleted: removal.DeleteFiles, Excluded: removal.Exclude}
	}
	return recs
}

func renderRemovals(w io.Writer, recs []removeRecord, asJSON bool) error {
	if asJSON {
		if recs == nil {
			recs = []removeRecord{}
		}
		return renderJSON(w, recs)
	}
	rows := make([][]string, len(recs))
	for i, r := range recs {
		onDisk := "kept"
		if r.FilesDeleted {
			onDisk = "deleted"
		}
		rows[i] = append(r.libraryRow(), onDisk)
	}
	return renderTable(w, append(libraryHeader(), "ON DISK"), rows)
}
