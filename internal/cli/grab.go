package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/drzippit/arr-cli/internal/arrapi"
	"github.com/drzippit/arr-cli/internal/config"
)

// newGrabCmd builds `arr <instance> grab`, which asks a Media App to
// download one Release chosen by hand: in a terminal from a picker of the
// Releases for one Title, and from a script as `grab -`, taking it from
// releases --json on stdin.
func newGrabCmd(inst config.Instance, flags *globalFlags) *cobra.Command {
	var (
		search releaseSearch
		yes    bool
	)
	cmd := &cobra.Command{
		Use:               "grab ([title" + episodeUsage(inst.App) + "] | -)",
		Short:             "Grab one Release you choose, even one the App would reject",
		Example:           grabExample(inst),
		ValidArgsFunction: completeTitles(inst),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 || args[0] != "-" {
				return grabPicked(cmd, inst, args, search, yes, flags)
			}
			rec, err := readRelease(cmd.InOrStdin(), inst)
			if err != nil {
				return err
			}
			if rec.Rejected && !yes {
				return fmt.Errorf("%s rejected this Release: %s; pass --yes to grab it anyway", inst.Name, strings.Join(rec.Rejections, "; "))
			}
			client, err := newMediaAppClient(inst)
			if err != nil {
				return err
			}
			if err := requireSupportedVersion(cmd.Context(), inst, client); err != nil {
				return err
			}
			return grab(cmd, inst, client, rec, search, flags)
		},
	}
	search.addFlags(cmd, inst.App)
	cmd.Flags().BoolVar(&yes, "yes", false, "grab a Release the App rejected without asking")
	return cmd
}

func grabExample(inst config.Instance) string {
	title, part := "heat", ""
	if inst.App == config.Sonarr {
		title, part = "severance", " S02"
	}
	return fmt.Sprintf("  arr %[1]s grab                       # pick the Title too\n"+
		"  arr %[1]s grab %[2]s%[3]s                  # pick one in a terminal\n"+
		"  arr %[1]s releases %[2]s%[3]s --json | jq '.[0]' | arr %[1]s grab -", inst.Name, title, part)
}

// grabPicked searches the Releases of what args name, as releases does, lets
// the person at the terminal pick one, and grabs it. A Release the App
// rejected is grabbed only after a second yes, unless --yes was given.
func grabPicked(cmd *cobra.Command, inst config.Instance, args []string, search releaseSearch, yes bool, flags *globalFlags) error {
	pick := newReleasePicker(cmd.InOrStdin(), cmd.OutOrStdout())
	if pick == nil {
		title := strings.Join(args, " ")
		if title == "" {
			title = "<title>"
		}
		return fmt.Errorf("grab picks a Release in a terminal; from a script, pipe one Release from arr %s releases %s --json into arr %s grab -",
			inst.Name, title, inst.Name)
	}
	if err := search.check(cmd); err != nil {
		return err
	}
	client, err := newMediaAppClient(inst)
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	if err := requireSupportedVersion(ctx, inst, client); err != nil {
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
		fmt.Fprintf(cmd.ErrOrStderr(), "arr: no Releases found for %s; nothing grabbed\n", target.describe())
		return nil
	}
	i, err := pick(fmt.Sprintf("Grab which Release of %s?", target.describe()), recs, search.sort, search.reverse)
	if err != nil {
		return err
	}
	rec := recs[i]
	if rec.Rejected && !yes {
		ask := newConfirmer(cmd.InOrStdin(), cmd.OutOrStdout())
		if ask == nil {
			return fmt.Errorf("%s rejected this Release: %s; pass --yes to grab it anyway", inst.Name, strings.Join(rec.Rejections, "; "))
		}
		ok, err := ask(fmt.Sprintf("%s rejected %s: %s. Grab it anyway?", inst.Name, rec.Release, strings.Join(rec.Rejections, "; ")))
		if err != nil {
			return err
		}
		if !ok {
			return errCancelled
		}
	}
	return grab(cmd, inst, client, rec, search, flags)
}

// grab asks inst's App to download rec, then shows it and says it is in the
// Queue.
func grab(cmd *cobra.Command, inst config.Instance, client *arrapi.Client, rec releaseRecord, search releaseSearch, flags *globalFlags) error {
	err := client.WithTimeout(search.timeout).Grab(cmd.Context(), rec.GUID, rec.IndexerID)
	var se *arrapi.StatusError
	switch {
	case errors.As(err, &se) && se.Code == http.StatusNotFound:
		return fmt.Errorf("%s no longer has this Release (%s); run arr %s releases again and grab from the new list",
			inst.Name, se.Message, inst.Name)
	case err != nil:
		return err
	}
	if err := renderReleases(cmd.OutOrStdout(), []releaseRecord{rec}, flags.json); err != nil {
		return err
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "arr: grabbed %s; it is in %s's Queue\n", rec.Release, inst.Name)
	return nil
}

// readRelease reads one Release from r as arr releases --json prints it for
// inst: one record, or a list holding one.
func readRelease(r io.Reader, inst config.Instance) (releaseRecord, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return releaseRecord{}, err
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return releaseRecord{}, fmt.Errorf("stdin is empty; pipe one Release from arr %s releases --json", inst.Name)
	}
	notOne := fmt.Errorf("stdin is not a Release as arr releases --json prints it")
	var rec releaseRecord
	if data[0] == '[' {
		var recs []releaseRecord
		if err := json.Unmarshal(data, &recs); err != nil {
			return releaseRecord{}, fmt.Errorf("%w: %v", notOne, err)
		}
		if len(recs) != 1 {
			return releaseRecord{}, fmt.Errorf("stdin has %d Releases; grab takes one, as from jq '.[0]'", len(recs))
		}
		rec = recs[0]
	} else if err := json.Unmarshal(data, &rec); err != nil {
		return releaseRecord{}, fmt.Errorf("%w: %v", notOne, err)
	}
	if rec.GUID == "" || rec.IndexerID == 0 {
		return releaseRecord{}, fmt.Errorf("%w: it has no guid and indexerId", notOne)
	}
	// A record without its Instance is taken to be from inst, as for edit.
	if rec.Instance != "" && rec.Instance != inst.Name {
		return releaseRecord{}, fmt.Errorf("stdin has a Release from Instance %q, not %s; only that Instance can grab it", rec.Instance, inst.Name)
	}
	return rec, nil
}
