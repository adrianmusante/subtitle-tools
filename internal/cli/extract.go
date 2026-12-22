package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/adrianmusante/subtitle-tools/internal/extract"
	"github.com/adrianmusante/subtitle-tools/internal/fs"
	"github.com/adrianmusante/subtitle-tools/internal/logging"
	"github.com/adrianmusante/subtitle-tools/internal/run"
	"github.com/spf13/cobra"
)

var extractCmd = &cobra.Command{
	Use:   "extract [flags] <input-file>",
	Short: "Extract text subtitle tracks from an MKV file",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := resolveBoolFlagFromEnv(cmd, flagDryRun, envDryRun); err != nil {
			return err
		}
		if err := resolveStringFlagFromEnv(cmd, flagWorkdir, envWorkdir); err != nil {
			return err
		}

		ctx := cmd.Context()
		log := logging.FromContext(ctx)

		inputPath := args[0]
		if inputPath == "-" {
			return errors.New("stdin is not supported; pass an MKV file path")
		}

		absInput, err := fs.ResolveAbsPath(inputPath)
		if err != nil {
			return err
		}
		inputPath = absInput

		listOnly, _ := cmd.Flags().GetBool(flagList)
		jsonOutput, _ := cmd.Flags().GetBool(flagJSON)
		if jsonOutput && !listOnly {
			return errors.New("--json can only be used with --list")
		}

		if listOnly {
			tracks, err := extract.Inspect(inputPath)
			if err != nil {
				return err
			}
			if jsonOutput {
				return writeTrackListJSON(cmd.OutOrStdout(), tracks)
			}
			return writeTrackListTable(cmd.OutOrStdout(), tracks)
		}

		rawTracks, _ := cmd.Flags().GetStringSlice(flagTrack)
		trackIDs, err := parseTrackIDs(rawTracks)
		if err != nil {
			return err
		}
		langs, _ := cmd.Flags().GetStringSlice(flagLang)

		outputPath, _ := cmd.Flags().GetString(flagOutput)
		outputDir, _ := cmd.Flags().GetString(flagOutputDir)
		if outputPath != "" && outputDir != "" {
			return errors.New("--output and --output-dir cannot be used together")
		}
		if outputPath != "" {
			absOut, err := fs.ResolveAbsPath(outputPath)
			if err != nil {
				return err
			}
			outputPath = absOut
		}
		if outputDir != "" {
			absDir, err := fs.ResolveAbsPath(outputDir)
			if err != nil {
				return err
			}
			outputDir = absDir
		}

		overwrite, _ := cmd.Flags().GetBool(flagOverwrite)
		dryRun, _ := cmd.Flags().GetBool(flagDryRun)
		workdir, _ := cmd.Flags().GetString(flagWorkdir)
		if workdir != "" {
			absWorkdir, err := fs.ResolveAbsPath(workdir)
			if err != nil {
				return err
			}
			workdir = absWorkdir
		}

		runWorkdir, cleanup, err := run.NewWorkdir(workdir, "extract")
		if err != nil {
			return err
		}
		log.Debug("using workdir", "workdir", runWorkdir)
		if !dryRun {
			defer cleanup()
		}

		opts := extract.Options{
			InputPath:  inputPath,
			OutputPath: outputPath,
			OutputDir:  outputDir,
			Overwrite:  overwrite,
			DryRun:     dryRun,
			WorkDir:    runWorkdir,
			Tracks:     trackIDs,
			Languages:  langs,
		}

		log.Debug("running extract", "opts", opts)

		result, err := extract.Run(ctx, opts)
		if err != nil {
			return err
		}

		for _, f := range result.Files {
			log.Info(
				"extracted subtitle track",
				"track_id", f.Track.ID,
				"lang", f.Track.Language,
				"cues", f.CueCount,
				"path", f.WrittenPath,
			)
		}
		return nil
	},
}

func init() {
	registerExtractFlags(extractCmd)
}

func registerExtractFlags(cmd *cobra.Command) {
	cmd.Flags().BoolP(flagList, flagListShorthand, false, "List subtitle tracks in the MKV without extracting")
	cmd.Flags().Bool(flagJSON, false, "Output track list as JSON (requires --list)")
	cmd.Flags().StringSliceP(flagTrack, flagTrackShorthand, nil, "0-based track ID(s) to extract (comma-separated or repeatable)")
	cmd.Flags().StringSlice(flagLang, nil, "Language code(s) to extract (comma-separated or repeatable, e.g. en, es, es-419, es-MX, spl)")
	cmd.Flags().StringP(flagOutput, flagOutputShorthand, "", "Output file path (only valid when extracting a single track)")
	cmd.Flags().StringP(flagOutputDir, flagOutputDirShorthand, "", "Output directory for extracted files (defaults to input file directory)")
	cmd.Flags().Bool(flagOverwrite, false, "Overwrite output file(s) if they already exist")
	cmd.Flags().Bool(flagDryRun, false, "Write extracted files to a temporary directory without modifying the destination")
	cmd.Flags().StringP(flagWorkdir, flagWorkdirShorthand, "", "Working directory base. If set, a unique subdirectory is created per run")
}

func parseTrackIDs(raw []string) ([]int, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	ids := make([]int, 0, len(raw))
	for _, s := range raw {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid track ID %q (expected non-negative integer)", s)
		}
		ids = append(ids, n)
	}
	return ids, nil
}

func writeTrackListJSON(w io.Writer, tracks []extract.TrackInfo) error {
	if tracks == nil {
		tracks = []extract.TrackInfo{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(tracks)
}

func writeTrackListTable(w io.Writer, tracks []extract.TrackInfo) error {
	if len(tracks) == 0 {
		_, err := fmt.Fprintln(w, "No subtitle tracks found.")
		return err
	}

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "TRACK_ID\tUID\tCODEC\tLANG\tFLAGS\tNAME"); err != nil {
		return err
	}
	for _, tr := range tracks {
		flags := formatTrackFlags(tr)
		name := tr.Name
		if name == "" {
			name = "-"
		}
		if _, err := fmt.Fprintf(
			tw,
			"%d\t%d\t%s\t%s\t%s\t%s\n",
			tr.ID,
			tr.UID,
			tr.CodecID,
			tr.Language,
			flags,
			name,
		); err != nil {
			return err
		}
	}
	return tw.Flush()
}

func formatTrackFlags(tr extract.TrackInfo) string {
	var flags []string
	if tr.Default {
		flags = append(flags, "default")
	}
	if tr.HI {
		flags = append(flags, "hi")
	}
	if tr.Forced {
		flags = append(flags, "forced")
	}
	if !tr.Supported {
		flags = append(flags, "unsupported")
	}
	if len(flags) == 0 {
		return "-"
	}
	return strings.Join(flags, ",")
}
