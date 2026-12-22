package cli

import (
	"errors"

	"github.com/adrianmusante/subtitle-tools/internal/convert"
	"github.com/adrianmusante/subtitle-tools/internal/fs"
	"github.com/adrianmusante/subtitle-tools/internal/logging"
	"github.com/adrianmusante/subtitle-tools/internal/run"
	"github.com/spf13/cobra"
)

var convertCmd = &cobra.Command{
	Use:   "convert [flags] <input-file>",
	Short: "Convert ASS/SSA subtitle files to clean SRT",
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
			return errors.New("stdin is not supported yet; pass a subtitle file path")
		}

		absInput, err := fs.ResolveAbsPath(inputPath)
		if err != nil {
			return err
		}
		inputPath = absInput

		outputPath, _ := cmd.Flags().GetString(flagOutput)
		if outputPath == "" {
			outputPath = convert.DefaultOutputPath(inputPath)
		} else {
			absOut, err := fs.ResolveAbsPath(outputPath)
			if err != nil {
				return err
			}
			outputPath = absOut
		}

		overwrite, _ := cmd.Flags().GetBool(flagOverwrite)
		dryRun, _ := cmd.Flags().GetBool(flagDryRun)
		workdir, _ := cmd.Flags().GetString(flagWorkdir)
		noFix, _ := cmd.Flags().GetBool(flagNoFix)
		keepSongs, _ := cmd.Flags().GetBool(flagKeepSongs)
		signsMode, _ := cmd.Flags().GetString(flagSigns)
		includeStyles, _ := cmd.Flags().GetStringSlice(flagIncludeStyle)
		excludeStyles, _ := cmd.Flags().GetStringSlice(flagExcludeStyle)

		if workdir != "" {
			absWorkdir, err := fs.ResolveAbsPath(workdir)
			if err != nil {
				return err
			}
			workdir = absWorkdir
		}

		runWorkdir, cleanup, err := run.NewWorkdir(workdir, "convert")
		if err != nil {
			return err
		}
		log.Debug("using workdir", "workdir", runWorkdir)
		if !dryRun {
			defer cleanup()
		}

		opts := convert.Options{
			InputPath:     inputPath,
			OutputPath:    outputPath,
			Overwrite:     overwrite,
			DryRun:        dryRun,
			WorkDir:       runWorkdir,
			NoFix:         noFix,
			KeepSongs:     keepSongs,
			SignsMode:     signsMode,
			IncludeStyles: includeStyles,
			ExcludeStyles: excludeStyles,
		}

		log.Debug("running convert", "opts", opts)

		result, err := convert.Run(ctx, opts)
		if err != nil {
			return err
		}

		log.Info("converted subtitles written", "path", result.WrittenPath)
		return nil
	},
}

func init() {
	registerConvertFlags(convertCmd)
}

func registerConvertFlags(cmd *cobra.Command) {
	cmd.Flags().StringP(flagOutput, flagOutputShorthand, "", "Output .srt file path (defaults to <input-stem>.srt)")
	cmd.Flags().Bool(flagOverwrite, false, "Overwrite output file if it already exists")
	cmd.Flags().Bool(flagDryRun, false, "Write output to a temporary file and do not create the final output file")
	cmd.Flags().StringP(flagWorkdir, flagWorkdirShorthand, "", "Working directory base. If set, a unique subdirectory is created per run")

	cmd.Flags().Bool(flagNoFix, false, "Skip running the default fix pipeline after converting")
	cmd.Flags().Bool(flagKeepSongs, false, "Keep opening, ending, insert song, and karaoke lyric events")
	cmd.Flags().String(flagSigns, convert.DefaultSignsMode, "On-screen sign/caption handling: auto, keep, or strip")
	cmd.Flags().StringSlice(flagIncludeStyle, nil, "ASS style name(s) to force-include as dialogue (comma-separated or repeatable)")
	cmd.Flags().StringSlice(flagExcludeStyle, nil, "ASS style name(s) to exclude (comma-separated or repeatable)")
}
