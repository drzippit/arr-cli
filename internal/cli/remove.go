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
				question: func(titles []libraryRecord) string {
					return removeQuestion(inst, len(titles), removal, sizeOnDisk(titles))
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

// removeQuestion asks whether to Remove n Titles from inst as removal says,
// as in "Remove 2 Movies from radarr, delete their files (8.0 GB) and exclude
// them from import lists?". size is what their files take on disk.
func removeQuestion(inst config.Instance, n int, removal arrapi.Removal, size int64) string {
	files := "keeping their files"
	if removal.DeleteFiles {
		files = fmt.Sprintf("delete their files (%s)", formatSize(size))
	}
	if removal.Exclude {
		files += " and exclude them from import lists"
	}
	return fmt.Sprintf("Remove %s from %s, %s?", countTitles(inst.App, n), inst.Name, files)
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
