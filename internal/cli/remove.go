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
		Short: "Remove many Titles from this Instance's Library at once, keeping their files",
		RunE: func(cmd *cobra.Command, args []string) error {
			sel, err := makeSelection(cmd, inst, args, filter, guard)
			if err != nil {
				return err
			}
			ctx, w := cmd.Context(), cmd.OutOrStdout()
			titles, err := guard.settle(cmd, inst, sel.titles, bulkAction{
				verb: "remove", done: "removed",
				pickTitle: "Which to remove? All are ticked; untick any to keep",
				question: func(n int) string {
					return fmt.Sprintf("Remove %s from %s, keeping their files?", countTitles(inst.App, n), inst.Name)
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
	return cmd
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
