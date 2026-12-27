package convert

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/adrianmusante/subtitle-tools/internal/ass"
	"github.com/adrianmusante/subtitle-tools/internal/fix"
	"github.com/adrianmusante/subtitle-tools/internal/fs"
	"github.com/adrianmusante/subtitle-tools/internal/run"
	"github.com/adrianmusante/subtitle-tools/internal/srt"
)

const (
	SignsModeAuto  = "auto"
	SignsModeKeep  = "keep"
	SignsModeStrip = "strip"

	DefaultSignsMode = SignsModeAuto
)

// Options controls ASS/SSA to SRT conversion and filtering.
type Options struct {
	InputPath  string
	OutputPath string
	Overwrite  bool
	DryRun     bool
	WorkDir    string

	NoFix         bool
	KeepSongs     bool
	SignsMode     string
	IncludeStyles []string
	ExcludeStyles []string
}

// Result contains the output path and filtering statistics of a conversion run.
type Result struct {
	WrittenPath string
	Stats       Stats
}

type filterConfig struct {
	signsMode  string
	keepSongs  bool
	includeSet map[string]struct{}
	excludeSet map[string]struct{}
}

// DefaultOutputPath returns the default .srt output path derived from inputPath.
func DefaultOutputPath(inputPath string) string {
	ext := filepath.Ext(inputPath)
	if ext == "" {
		return inputPath + ".srt"
	}
	return strings.TrimSuffix(inputPath, ext) + ".srt"
}

func normalizeSignsMode(mode string) string {
	return strings.ToLower(strings.TrimSpace(mode))
}

func isValidSignsMode(mode string) bool {
	switch mode {
	case SignsModeAuto, SignsModeKeep, SignsModeStrip:
		return true
	default:
		return false
	}
}

func resolveSignsMode(mode string) (string, error) {
	if mode == "" {
		mode = DefaultSignsMode
	}
	mode = normalizeSignsMode(mode)
	if !isValidSignsMode(mode) {
		return "", fmt.Errorf("invalid signs mode %q (supported: %s, %s, %s)", mode, SignsModeAuto, SignsModeKeep, SignsModeStrip)
	}
	return mode, nil
}

func buildStyleSet(styles []string) map[string]struct{} {
	set := make(map[string]struct{}, len(styles))
	for _, s := range styles {
		if norm := strings.ToLower(strings.TrimSpace(s)); norm != "" {
			set[norm] = struct{}{}
		}
	}
	return set
}

func resolveFilterConfig(opts Options) (filterConfig, error) {
	signsMode, err := resolveSignsMode(opts.SignsMode)
	if err != nil {
		return filterConfig{}, err
	}

	includeSet := buildStyleSet(opts.IncludeStyles)
	excludeSet := buildStyleSet(opts.ExcludeStyles)
	for style := range includeSet {
		if _, conflict := excludeSet[style]; conflict {
			return filterConfig{}, fmt.Errorf("style %q cannot be in both --include-style and --exclude-style", style)
		}
	}

	return filterConfig{
		signsMode:  signsMode,
		keepSongs:  opts.KeepSongs,
		includeSet: includeSet,
		excludeSet: excludeSet,
	}, nil
}

// ConvertDocument filters and converts a parsed ASS/SSA document into sorted,
// reindexed SRT cues along with conversion statistics.
func ConvertDocument(doc *ass.Document, opts Options) ([]*srt.Subtitle, Stats, error) {
	if doc == nil {
		return nil, Stats{}, errors.New("document is nil")
	}

	cfg, err := resolveFilterConfig(opts)
	if err != nil {
		return nil, Stats{}, err
	}

	stats := newStats(len(doc.Events))
	candidates := filterInitialEvents(doc.Events, cfg, &stats)

	var burstMask []bool
	var unlabelledSongMask []bool
	if !cfg.keepSongs {
		burstMask = detectAnimationBurstEvents(candidates, cfg.includeSet)
		var findings []SongClusterFinding
		unlabelledSongMask, findings = detectUnlabelledSongClusters(candidates, burstMask, doc.StyleDefs, cfg.includeSet)
		stats.SongFindings = findings
	}

	dialogueEvents, signEvents := partitionDialogueAndSigns(candidates, burstMask, unlabelledSongMask, cfg.includeSet, &stats)
	kept := collectKeptSubtitles(dialogueEvents, signEvents, cfg.signsMode, &stats)

	srt.Sort(kept)
	srt.Reindex(kept)

	return kept, stats, nil
}

func filterInitialEvents(events []ass.Event, cfg filterConfig, stats *Stats) []candidateEvent {
	candidates := make([]candidateEvent, 0, len(events))
	for _, ev := range events {
		feat, dropReason, keep := evaluateInitialEvent(ev, cfg)
		if !keep {
			stats.recordDrop(ev.Style, dropReason)
			continue
		}
		candidates = append(candidates, candidateEvent{event: ev, feat: feat})
	}
	return candidates
}

func evaluateInitialEvent(ev ass.Event, cfg filterConfig) (ass.TextFeatures, DropReason, bool) {
	if reason, drop := checkTechnicalEventDrop(ev); drop {
		return ass.TextFeatures{}, reason, false
	}

	feat := ass.AnalyzeText(ev.Text)
	if feat.DrawingOnly {
		return feat, DropDrawing, false
	}
	if feat.CleanText == "" {
		return feat, DropEmpty, false
	}

	styleKey := strings.ToLower(strings.TrimSpace(ev.Style))
	if _, forceExclude := cfg.excludeSet[styleKey]; forceExclude {
		return feat, DropExcludedStyle, false
	}
	if _, forceInclude := cfg.includeSet[styleKey]; forceInclude {
		return feat, "", true
	}

	if reason, drop := checkFXOrSongDrop(ev, feat, cfg.keepSongs); drop {
		return feat, reason, false
	}
	return feat, "", true
}

func checkTechnicalEventDrop(ev ass.Event) (DropReason, bool) {
	if ev.Kind != "Dialogue" {
		return DropComment, true
	}
	if ev.Start < 0 || ev.End <= ev.Start {
		return DropInvalidTime, true
	}
	return "", false
}

func checkFXOrSongDrop(ev ass.Event, feat ass.TextFeatures, keepSongs bool) (DropReason, bool) {
	if isFXEffect(ev.Effect) {
		return DropFXEffect, true
	}
	if keepSongs {
		return "", false
	}
	if feat.HasKaraokeTag {
		return DropKaraokeTag, true
	}
	if isSongStyleOrActor(ev.Style, ev.Name) {
		return DropSongStyle, true
	}
	return "", false
}

func partitionDialogueAndSigns(
	candidates []candidateEvent,
	burstMask []bool,
	unlabelledSongMask []bool,
	includeSet map[string]struct{},
	stats *Stats,
) ([]candidateEvent, []candidateEvent) {
	var dialogueEvents []candidateEvent
	var signEvents []candidateEvent

	for i, c := range candidates {
		styleKey := strings.ToLower(strings.TrimSpace(c.event.Style))
		if _, forceInclude := includeSet[styleKey]; forceInclude {
			dialogueEvents = append(dialogueEvents, c)
			continue
		}
		if len(burstMask) > i && burstMask[i] {
			stats.recordDrop(c.event.Style, DropAnimationBurst)
			continue
		}
		if len(unlabelledSongMask) > i && unlabelledSongMask[i] {
			stats.recordDrop(c.event.Style, DropUnlabelledSong)
			continue
		}
		if isSignEvent(c.event, c.feat) {
			signEvents = append(signEvents, c)
			continue
		}
		dialogueEvents = append(dialogueEvents, c)
	}

	return dialogueEvents, signEvents
}

type keptEvent struct {
	candidate candidateEvent
	isSign    bool
}

type keptEventKey struct {
	start time.Duration
	end   time.Duration
	text  string
}

func collectKeptSubtitles(
	dialogueEvents []candidateEvent,
	signEvents []candidateEvent,
	signsMode string,
	stats *Stats,
) []*srt.Subtitle {
	events := make([]keptEvent, 0, len(dialogueEvents)+len(signEvents))
	dialogueSpans := make([]timeSpan, 0, len(dialogueEvents))
	seen := make(map[keptEventKey]struct{}, len(dialogueEvents)+len(signEvents))

	for _, c := range dialogueEvents {
		key := keptEventKey{start: c.event.Start, end: c.event.End, text: c.feat.CleanText}
		if _, dup := seen[key]; dup {
			stats.recordDrop(c.event.Style, DropDuplicate)
			continue
		}
		seen[key] = struct{}{}
		stats.recordKeep(c.event.Style, false)
		dialogueSpans = append(dialogueSpans, timeSpan{start: c.event.Start, end: c.event.End})
		events = append(events, keptEvent{candidate: c, isSign: false})
	}

	mergedDialogue := mergeSpans(dialogueSpans)
	for _, c := range signEvents {
		keep, reason := shouldKeepSign(c.event, signsMode, mergedDialogue)
		if !keep {
			stats.recordDrop(c.event.Style, reason)
			continue
		}
		key := keptEventKey{start: c.event.Start, end: c.event.End, text: c.feat.CleanText}
		if _, dup := seen[key]; dup {
			stats.recordDrop(c.event.Style, DropDuplicate)
			continue
		}
		seen[key] = struct{}{}
		stats.recordKeep(c.event.Style, true)
		events = append(events, keptEvent{candidate: c, isSign: true})
	}

	return buildKeptSubtitles(events)
}

// buildKeptSubtitles converts kept events into SRT cues. When kept signs and
// dialogue overlap in time, each connected overlap cluster is consolidated into
// a single cue with signs placed above dialogue so downstream overlap merging
// cannot interleave sign lines into spoken sentences.
func buildKeptSubtitles(events []keptEvent) []*srt.Subtitle {
	if len(events) == 0 {
		return nil
	}

	sort.Slice(events, func(i, j int) bool {
		a, b := events[i].candidate.event, events[j].candidate.event
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		if a.End != b.End {
			return a.End < b.End
		}
		return a.Line < b.Line
	})

	kept := make([]*srt.Subtitle, 0, len(events))
	clusterStartIdx := 0
	clusterStart := events[0].candidate.event.Start
	clusterEnd := events[0].candidate.event.End

	for i := 1; i < len(events); i++ {
		ev := events[i].candidate.event
		if ev.Start < clusterEnd {
			if ev.End > clusterEnd {
				clusterEnd = ev.End
			}
			continue
		}
		kept = appendClusterSubtitles(kept, events[clusterStartIdx:i], clusterStart, clusterEnd)
		clusterStartIdx = i
		clusterStart = ev.Start
		clusterEnd = ev.End
	}
	kept = appendClusterSubtitles(kept, events[clusterStartIdx:], clusterStart, clusterEnd)

	return kept
}

func appendClusterSubtitles(out []*srt.Subtitle, cluster []keptEvent, start, end time.Duration) []*srt.Subtitle {
	if !isMixedSignDialogueCluster(cluster) {
		for _, item := range cluster {
			out = append(out, candidateToSubtitle(item.candidate))
		}
		return out
	}

	lines := collectMixedClusterLines(cluster)
	return append(out, &srt.Subtitle{
		Idx:      cluster[0].candidate.event.Line,
		FromTime: start,
		ToTime:   end,
		Text:     strings.Join(lines, "\n"),
	})
}

func isMixedSignDialogueCluster(cluster []keptEvent) bool {
	hasSign := false
	hasDialogue := false
	for _, item := range cluster {
		if item.isSign {
			hasSign = true
		} else {
			hasDialogue = true
		}
		if hasSign && hasDialogue {
			return true
		}
	}
	return false
}

func collectMixedClusterLines(cluster []keptEvent) []string {
	lines := make([]string, 0, len(cluster))
	seenSignText := make(map[string]struct{}, len(cluster))
	for _, item := range cluster {
		if !item.isSign {
			continue
		}
		text := item.candidate.feat.CleanText
		if _, dup := seenSignText[text]; dup {
			continue
		}
		seenSignText[text] = struct{}{}
		lines = append(lines, text)
	}
	for _, item := range cluster {
		if !item.isSign {
			lines = append(lines, item.candidate.feat.CleanText)
		}
	}
	return lines
}

func shouldKeepSign(ev ass.Event, signsMode string, mergedDialogue []timeSpan) (bool, DropReason) {
	switch signsMode {
	case SignsModeStrip:
		return false, DropSignStripped
	case SignsModeAuto:
		if overlapsMergedSpans(mergedDialogue, ev.Start, ev.End) {
			return false, DropSignOverlap
		}
		return true, ""
	default:
		return true, ""
	}
}

func candidateToSubtitle(c candidateEvent) *srt.Subtitle {
	return &srt.Subtitle{
		Idx:      c.event.Line,
		FromTime: c.event.Start,
		ToTime:   c.event.End,
		Text:     c.feat.CleanText,
	}
}

// Run converts an ASS/SSA file to SRT, optionally passing the result through
// the default fix pipeline.
func Run(ctx context.Context, opts Options) (Result, error) {
	opts, err := prepareRunOptions(opts)
	if err != nil {
		return Result{}, err
	}
	if err := validateOutputDestination(opts); err != nil {
		return Result{}, err
	}

	slog.Info("converting subtitles file", "input_path", opts.InputPath)

	doc, err := readASSFile(opts.InputPath)
	if err != nil {
		return Result{}, err
	}

	subs, stats, err := ConvertDocument(doc, opts)
	if err != nil {
		return Result{}, err
	}
	logStats(stats)

	if len(subs) == 0 {
		return Result{}, fmt.Errorf(
			"no subtitles remained after filtering %d event(s) (try -v to inspect styles, or use --keep-songs, --signs keep, or --include-style)",
			stats.TotalEvents,
		)
	}

	namer := run.NewTempNamer(opts.WorkDir, opts.OutputPath)
	rawConvertedPath := namer.Step("converted")
	if err := writeSRT(rawConvertedPath, subs); err != nil {
		return Result{}, err
	}

	stagedPath, err := maybeRunFix(ctx, rawConvertedPath, len(subs), opts, namer)
	if err != nil {
		return Result{}, err
	}

	writtenPath, err := finalizeOutput(stagedPath, opts, namer)
	if err != nil {
		return Result{}, err
	}
	return Result{WrittenPath: writtenPath, Stats: stats}, nil
}

func prepareRunOptions(opts Options) (Options, error) {
	if opts.InputPath == "" {
		return opts, errors.New("input path is required")
	}
	if opts.WorkDir == "" {
		return opts, errors.New("workdir is required (create one with run.NewWorkdir)")
	}
	if opts.OutputPath == "" {
		opts.OutputPath = DefaultOutputPath(opts.InputPath)
	}
	signsMode, err := resolveSignsMode(opts.SignsMode)
	if err != nil {
		return opts, err
	}
	opts.SignsMode = signsMode
	return opts, nil
}

func validateOutputDestination(opts Options) error {
	if opts.DryRun {
		return nil
	}
	if fs.SameFilePath(opts.InputPath, opts.OutputPath) {
		return errors.New("output path must be different from input path")
	}
	if _, err := os.Stat(opts.OutputPath); err == nil {
		if !opts.Overwrite {
			return fmt.Errorf("output file already exists: %s (use --overwrite to replace it)", opts.OutputPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := fs.ValidatePathWritable(opts.OutputPath); err != nil {
		return fmt.Errorf("invalid output path %s: %w", opts.OutputPath, err)
	}
	return nil
}

func readASSFile(path string) (*ass.Document, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	doc, err := ass.Read(f)
	fs.CloseOrLog(f, path)
	return doc, err
}

func maybeRunFix(ctx context.Context, rawPath string, cueCount int, opts Options, namer run.TempNamer) (string, error) {
	if opts.NoFix {
		return rawPath, nil
	}
	fixResult, err := fix.Run(ctx, fix.Options{
		InputPath:      rawPath,
		OutputPath:     namer.Step("fixed"),
		DryRun:         opts.DryRun,
		WorkDir:        opts.WorkDir,
		MaxLineLength:  fix.DefaultMaxLineLength,
		StripStyle:     true,
		CreateBackup:   false,
		SkipTranslator: true,
	})
	if err != nil {
		return "", err
	}
	if fixResult.WasEmpty {
		return "", fmt.Errorf(
			"no subtitles remained after running fix on %d converted cue(s) (try --no-fix or -v to inspect)",
			cueCount,
		)
	}
	return fixResult.WrittenPath, nil
}

func finalizeOutput(stagedPath string, opts Options, namer run.TempNamer) (string, error) {
	if opts.DryRun {
		if !opts.NoFix {
			return stagedPath, nil
		}
		finalDryPath := namer.Step("output")
		if err := fs.MoveFile(stagedPath, finalDryPath); err != nil {
			return "", err
		}
		return finalDryPath, nil
	}
	if err := fs.MoveFile(stagedPath, opts.OutputPath); err != nil {
		return "", err
	}
	return opts.OutputPath, nil
}

func writeSRT(path string, subs []*srt.Subtitle) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer fs.CloseOrLog(out, path)
	return srt.WriteAll(out, subs)
}

func logStats(stats Stats) {
	for _, f := range stats.SongFindings {
		timeRange := formatShortTimestamp(f.Start) + "-" + formatShortTimestamp(f.End)
		if f.Dropped {
			slog.Info("dropped unlabelled song block",
				"style", f.Style,
				"events", f.EventCount,
				"time_range", timeRange,
				"signal", f.Reason,
				"sample", f.Sample,
			)
			continue
		}
		slog.Warn("possible unlabelled song block kept",
			"style", f.Style,
			"events", f.EventCount,
			"time_range", timeRange,
			"reason", f.Reason,
			"sample", f.Sample,
			"hint", fmt.Sprintf("use --exclude-style %s to remove it", f.Style),
		)
	}

	slog.Debug("conversion summary",
		"total_events", stats.TotalEvents,
		"kept_dialogue", stats.KeptDialogue,
		"kept_signs", stats.KeptSigns,
		"dropped_by_reason", stats.DroppedBy,
	)

	styleNames := make([]string, 0, len(stats.StyleSummary))
	for name := range stats.StyleSummary {
		styleNames = append(styleNames, name)
	}
	sort.Strings(styleNames)
	for _, name := range styleNames {
		ss := stats.StyleSummary[name]
		slog.Debug("style summary",
			"style", ss.Style,
			"kept", ss.Kept,
			"dropped", ss.Dropped,
			"reasons", ss.Reasons,
		)
	}
}

func formatShortTimestamp(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSec := int(d / time.Second)
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	s := totalSec % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}
