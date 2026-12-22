package extract

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/adrianmusante/subtitle-tools/internal/fs"
	"github.com/adrianmusante/subtitle-tools/internal/mkv"
	"github.com/adrianmusante/subtitle-tools/internal/run"
)

// TrackInfo describes a subtitle track discovered in an MKV container.
type TrackInfo struct {
	ID           int    `json:"track_id"`
	Number       uint64 `json:"track_number"`
	UID          uint64 `json:"uid"`
	CodecID      string `json:"codec"`
	Extension    string `json:"extension,omitempty"`
	Supported    bool   `json:"supported"`
	Language     string `json:"language"`
	RawLanguage  string `json:"raw_language,omitempty"`
	LanguageIETF string `json:"language_ietf,omitempty"`
	Name         string `json:"name,omitempty"`
	Default      bool   `json:"default"`
	Forced       bool   `json:"forced"`
	HI           bool   `json:"hi"`
}

// Options controls subtitle extraction from an MKV file.
type Options struct {
	InputPath  string
	OutputPath string
	OutputDir  string
	Overwrite  bool
	DryRun     bool
	WorkDir    string

	Tracks    []int
	Languages []string
}

// ExtractedFile describes a single extracted subtitle output.
type ExtractedFile struct {
	Track       TrackInfo
	WrittenPath string
	CueCount    int
}

// Result contains all files extracted during a Run.
type Result struct {
	Files []ExtractedFile
}

// Inspect reads the MKV headers and returns metadata for all subtitle tracks
// without scanning video/audio clusters.
func Inspect(inputPath string) ([]TrackInfo, error) {
	if inputPath == "" {
		return nil, errors.New("input path is required")
	}
	f, err := os.Open(inputPath)
	if err != nil {
		return nil, err
	}
	defer fs.CloseOrLog(f, inputPath)

	info, err := mkv.ReadInfo(f)
	if err != nil {
		return nil, err
	}
	return buildTrackInfos(info.SubtitleTracks()), nil
}

// Run extracts matching text subtitle tracks from an MKV file in a single pass.
func Run(ctx context.Context, opts Options) (Result, error) {
	if err := validateOptions(opts); err != nil {
		return Result{}, err
	}

	f, err := os.Open(opts.InputPath)
	if err != nil {
		return Result{}, err
	}
	defer fs.CloseOrLog(f, opts.InputPath)

	fileInfo, err := mkv.ReadInfo(f)
	if err != nil {
		return Result{}, err
	}

	subTracks := buildTrackInfos(fileInfo.SubtitleTracks())
	if len(subTracks) == 0 {
		return Result{}, fmt.Errorf("no subtitle tracks found in %s", opts.InputPath)
	}

	selected, err := selectTracks(fileInfo.Tracks, subTracks, opts.Tracks, opts.Languages)
	if err != nil {
		return Result{}, err
	}

	if opts.OutputPath != "" && len(selected) > 1 {
		return Result{}, fmt.Errorf(
			"--output can only be used when extracting a single track (%d tracks matched; use --output-dir or narrow selection with --track/--lang)",
			len(selected),
		)
	}

	plannedPaths := PlanOutputPaths(opts.InputPath, opts.OutputDir, opts.OutputPath, selected)

	if err := validateOutputDestinations(opts, plannedPaths); err != nil {
		return Result{}, err
	}

	trackNums := make([]uint64, len(selected))
	trackIDs := make([]int, len(selected))
	for i, tr := range selected {
		trackNums[i] = tr.Number
		trackIDs[i] = tr.ID
	}

	slog.Info("extracting subtitles from MKV", "input_path", opts.InputPath, "track_ids", trackIDs)

	_, extractedMap, err := mkv.ExtractSubtitles(f, trackNums)
	if err != nil {
		return Result{}, err
	}

	return writeExtractedTracks(ctx, opts, selected, plannedPaths, extractedMap)
}

func validateOptions(opts Options) error {
	if opts.InputPath == "" {
		return errors.New("input path is required")
	}
	if opts.WorkDir == "" {
		return errors.New("workdir is required (create one with run.NewWorkdir)")
	}
	if opts.OutputPath != "" && opts.OutputDir != "" {
		return errors.New("--output and --output-dir cannot be used together")
	}
	return nil
}

func buildTrackInfos(tracks []mkv.Track) []TrackInfo {
	infos := make([]TrackInfo, 0, len(tracks))
	for _, t := range tracks {
		ext, supported := mkv.CodecExtension(t.CodecID)
		infos = append(infos, TrackInfo{
			ID:           t.Index,
			Number:       t.Number,
			UID:          t.UID,
			CodecID:      t.CodecID,
			Extension:    ext,
			Supported:    supported,
			Language:     ResolveTrackLanguage(t),
			RawLanguage:  t.Language,
			LanguageIETF: t.LanguageIETF,
			Name:         t.Name,
			Default:      t.FlagDefault,
			Forced:       DetectForced(t),
			HI:           DetectHI(t),
		})
	}
	return infos
}

func selectTracks(allTracks []mkv.Track, subTracks []TrackInfo, requestedIDs []int, requestedLangs []string) ([]TrackInfo, error) {
	candidates, err := collectCandidateTracks(allTracks, subTracks, requestedIDs)
	if err != nil {
		return nil, err
	}

	selected := filterTracksByLanguage(candidates, requestedLangs)
	if len(selected) == 0 {
		return nil, noMatchingTracksError(len(subTracks), requestedLangs)
	}
	return selected, nil
}

func collectCandidateTracks(allTracks []mkv.Track, subTracks []TrackInfo, requestedIDs []int) ([]TrackInfo, error) {
	if len(requestedIDs) > 0 {
		return selectRequestedTracks(allTracks, subTracks, requestedIDs)
	}
	return selectAllSupportedTracks(subTracks), nil
}

func selectRequestedTracks(allTracks []mkv.Track, subTracks []TrackInfo, requestedIDs []int) ([]TrackInfo, error) {
	allByID := make(map[int]mkv.Track, len(allTracks))
	for _, t := range allTracks {
		allByID[t.Index] = t
	}
	subByID := make(map[int]TrackInfo, len(subTracks))
	for _, st := range subTracks {
		subByID[st.ID] = st
	}

	seen := make(map[int]bool, len(requestedIDs))
	candidates := make([]TrackInfo, 0, len(requestedIDs))
	for _, id := range requestedIDs {
		if seen[id] {
			continue
		}
		seen[id] = true

		st, err := validateRequestedTrack(id, allByID, subByID)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, st)
	}
	return candidates, nil
}

func validateRequestedTrack(id int, allByID map[int]mkv.Track, subByID map[int]TrackInfo) (TrackInfo, error) {
	raw, exists := allByID[id]
	if id < 0 || !exists {
		return TrackInfo{}, fmt.Errorf("track %d not found (use --list to inspect available subtitle tracks)", id)
	}
	if raw.Type != mkv.TrackTypeSubtitle {
		return TrackInfo{}, fmt.Errorf("track %d is not a subtitle track (codec %s)", id, raw.CodecID)
	}
	st := subByID[id]
	if !st.Supported {
		return TrackInfo{}, fmt.Errorf("track %d has unsupported subtitle codec %s (only text subtitles SRT, ASS, SSA, and WebVTT are supported)", id, st.CodecID)
	}
	return st, nil
}

func selectAllSupportedTracks(subTracks []TrackInfo) []TrackInfo {
	candidates := make([]TrackInfo, 0, len(subTracks))
	for _, st := range subTracks {
		if !st.Supported {
			slog.Warn("skipping unsupported subtitle track", "track_id", st.ID, "codec", st.CodecID, "language", st.Language, "name", st.Name)
			continue
		}
		candidates = append(candidates, st)
	}
	return candidates
}

func filterTracksByLanguage(candidates []TrackInfo, requestedLangs []string) []TrackInfo {
	selected := make([]TrackInfo, 0, len(candidates))
	for _, st := range candidates {
		if MatchesLanguageFilter(st, requestedLangs) {
			selected = append(selected, st)
		}
	}
	return selected
}

func noMatchingTracksError(totalSubTracks int, requestedLangs []string) error {
	if len(requestedLangs) > 0 {
		return fmt.Errorf(
			"no supported text subtitle tracks matched language filter %q (use --list to inspect available tracks)",
			strings.Join(requestedLangs, ","),
		)
	}
	return fmt.Errorf(
		"no supported text subtitle tracks found (%d subtitle track(s) present; use --list to inspect codecs)",
		totalSubTracks,
	)
}

func validateOutputDestinations(opts Options, plannedPaths []string) error {
	if opts.DryRun {
		return nil
	}
	if opts.OutputDir != "" {
		if err := os.MkdirAll(opts.OutputDir, 0o755); err != nil {
			return fmt.Errorf("create output directory %s: %w", opts.OutputDir, err)
		}
	}

	var existing []string
	validatedDirs := make(map[string]bool)

	for _, outPath := range plannedPaths {
		conflict, err := checkOutputDestination(opts.InputPath, outPath, opts.Overwrite, validatedDirs)
		if err != nil {
			return err
		}
		if conflict {
			existing = append(existing, outPath)
		}
	}

	if len(existing) > 0 {
		return fmt.Errorf(
			"output file(s) already exist: %s (use --overwrite to replace)",
			strings.Join(existing, ", "),
		)
	}
	return nil
}

func checkOutputDestination(inputPath, outPath string, overwrite bool, validatedDirs map[string]bool) (bool, error) {
	if fs.SameFilePath(inputPath, outPath) {
		return false, fmt.Errorf("output path must be different from input path: %s", outPath)
	}

	fileExists, conflict, err := statOutputDestination(outPath, overwrite)
	if err != nil || conflict {
		return conflict, err
	}

	dir := filepath.Dir(outPath)
	if !fileExists && validatedDirs[dir] {
		return false, nil
	}
	if err := fs.ValidatePathWritable(outPath); err != nil {
		return false, fmt.Errorf("invalid output path %s: %w", outPath, err)
	}
	if !fileExists {
		validatedDirs[dir] = true
	}
	return false, nil
}

func statOutputDestination(outPath string, overwrite bool) (fileExists bool, conflict bool, err error) {
	fi, err := os.Stat(outPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, false, nil
		}
		return false, false, err
	}
	if fi.IsDir() {
		return false, false, fmt.Errorf("output path is a directory: %s", outPath)
	}
	if !overwrite {
		return true, true, nil
	}
	return true, false, nil
}

func writeExtractedTracks(
	ctx context.Context,
	opts Options,
	selected []TrackInfo,
	plannedPaths []string,
	extractedMap map[uint64]*mkv.TrackSubtitles,
) (Result, error) {
	var result Result

	for i, tr := range selected {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}

		ts := extractedMap[tr.Number]
		if ts == nil || len(ts.Cues) == 0 {
			slog.Warn("skipping empty subtitle track", "track_id", tr.ID, "language", tr.Language, "name", tr.Name)
			continue
		}

		targetPath := plannedPaths[i]
		namer := run.NewTempNamer(opts.WorkDir, targetPath)
		stagedPath := namer.Step("extracted")

		if err := writeTrackFile(stagedPath, ts); err != nil {
			return Result{}, fmt.Errorf("write track %d: %w", tr.ID, err)
		}

		writtenPath := stagedPath
		if !opts.DryRun {
			if err := fs.MoveFile(stagedPath, targetPath); err != nil {
				return Result{}, fmt.Errorf("move track %d output to %s: %w", tr.ID, targetPath, err)
			}
			writtenPath = targetPath
		}

		result.Files = append(result.Files, ExtractedFile{
			Track:       tr,
			WrittenPath: writtenPath,
			CueCount:    len(ts.Cues),
		})
	}

	if len(result.Files) == 0 {
		return Result{}, errors.New("no subtitle cues were found in the selected track(s)")
	}
	return result, nil
}

func writeTrackFile(path string, ts *mkv.TrackSubtitles) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	writeErr := mkv.WriteTrackSubtitles(out, ts)
	closeErr := out.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}
