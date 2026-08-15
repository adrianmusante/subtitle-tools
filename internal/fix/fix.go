package fix

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/adrianmusante/subtitle-tools/internal/fs"
	"github.com/adrianmusante/subtitle-tools/internal/run"
	"github.com/adrianmusante/subtitle-tools/internal/srt"
)

// defaultMinSubtitleDurationForDedup is the max duration (and max gap from the
// previous cue) for absorbing a super-short adjacent cue that only repeats
// previous text (exact cue text or exact line containment — not substring).
const defaultMinSubtitleDurationForDedup = 150 * time.Millisecond

var translatorPattern = regexp.MustCompile(`(?i)traductor|traducción|traduccion|translate|translator`)

var decorativeLineSymbols = map[rune]struct{}{
	'-': {},
	':': {},
	'.': {},
	'_': {},
	'♪': {},
	'♫': {},
}

var ErrSubtitlesOutOfOrder = errors.New("subtitles are out of order")

type Options struct {
	InputPath  string
	OutputPath string
	DryRun     bool
	WorkDir    string

	MaxLineLength  int
	SkipWordsMerge bool

	StripStyle     bool
	StripHI        bool
	StripHIMode    string
	SkipTranslator bool
	CreateBackup   bool
	BackupExt      string
	ShiftTime      time.Duration
}

type Result struct {
	WrittenPath string
	// WasEmpty is true when processing produced an empty output; in that case
	// the original input file is left untouched and WrittenPath points to it.
	WasEmpty bool
}

func Run(ctx context.Context, opts Options) (Result, error) {
	_ = ctx
	wasEmptyOutput := false
	if opts.InputPath == "" {
		return Result{}, errors.New("input path is required")
	}
	if opts.MaxLineLength <= 0 {
		opts.MaxLineLength = DefaultMaxLineLength
	}
	if opts.CreateBackup && opts.BackupExt == "" {
		return Result{}, errors.New("backup ext is required")
	}
	if opts.StripHIMode == "" {
		opts.StripHIMode = DefaultStripHIMode
	}
	opts.StripHIMode = normalizeStripHIMode(opts.StripHIMode)
	if !isValidStripHIMode(opts.StripHIMode) {
		return Result{}, fmt.Errorf("invalid strip-hi mode %q (supported: %s, %s, %s, %s)", opts.StripHIMode, StripHIModeSafe, StripHIModeSafePlus, StripHIModeStandard, StripHIModeStandardPlus)
	}
	if opts.WorkDir == "" {
		return Result{}, errors.New("workdir is required (create one with run.NewWorkdir)")
	}

	slog.Info("fixing subtitles file", "input_path", opts.InputPath)

	namer := run.NewTempNamer(opts.WorkDir, opts.InputPath)

	f, err := os.Open(opts.InputPath)
	if err != nil {
		return Result{}, err
	}
	subs, err := srt.ReadAll(f)
	fs.CloseOrLog(f, opts.InputPath)
	if err != nil {
		return Result{}, err
	}

	srt.Sort(subs)
	if err := dumpStep(opts.DryRun, namer, "sorted", subs); err != nil {
		return Result{}, err
	}

	// Run twice to ensure the merged subtitles reach a stable, idempotent state
	for i := range 2 {
		subs, err = mergeSubtitles(subs, opts)
		if err != nil {
			return Result{}, err
		}
		stepName := fmt.Sprintf("merge-%d", i+1)
		if err := dumpStep(opts.DryRun, namer, stepName, subs); err != nil {
			return Result{}, err
		}
	}

	if opts.ShiftTime != 0 {
		subs, err = shiftTimeSubtitles(subs, opts.ShiftTime)
		if err != nil {
			return Result{}, err
		}
		if err := dumpStep(opts.DryRun, namer, "shift-time", subs); err != nil {
			return Result{}, err
		}
	}

	tmpOutputPath := namer.Step("staged")
	// Guard: if all subtitles were stripped, preserve original content as fallback
	// and keep the regular output flow so alternate destinations still get a file.
	if len(subs) == 0 {
		wasEmptyOutput = true
		slog.Warn("processing produced an empty output; using original input as fallback",
			"input_path", opts.InputPath)
		fallbackOutputPath := namer.Step("empty-fallback")
		if err := fs.CopyFile(opts.InputPath, fallbackOutputPath); err != nil {
			return Result{}, err
		}
		tmpOutputPath = fallbackOutputPath
	} else {
		if err := writeSubtitlesFile(tmpOutputPath, subs); err != nil {
			return Result{}, err
		}
	}

	outputPath := opts.OutputPath
	if opts.DryRun {
		// In dry-run, always write to temp file.
		outputPath = namer.Step("output")
	} else if outputPath == "" {
		// Non-dry-run default is in-place overwrite.
		outputPath = opts.InputPath
	}

	// If the destination already exists and has the same content as what we
	// generated, don't overwrite it (avoids unnecessary file replacement / trash).
	// Missing destination yields an error from FilesEqual; treat as not equal.
	outputEquals, _ := fs.FilesEqual(outputPath, tmpOutputPath)
	if outputEquals {
		slog.Info("output identical to existing file; not overwriting", "path", outputPath)
	} else {
		// If output overwrites input, do atomic-ish replace with optional backup.
		if opts.CreateBackup && fs.SameFilePath(outputPath, opts.InputPath) {
			backupFilePath := opts.InputPath + opts.BackupExt
			_ = os.Remove(backupFilePath)
			if err := fs.MoveFile(opts.InputPath, backupFilePath); err != nil {
				return Result{}, err
			}
		}
		if err := fs.MoveFile(tmpOutputPath, outputPath); err != nil {
			return Result{}, err
		}
	}

	return Result{WrittenPath: outputPath, WasEmpty: wasEmptyOutput}, nil
}

func dumpStep(dryRun bool, namer run.TempNamer, step string, subs []*srt.Subtitle) error {
	if !dryRun {
		return nil
	}
	return writeSubtitlesFile(namer.Step(step), subs)
}

func writeSubtitlesFile(path string, subs []*srt.Subtitle) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer fs.CloseOrLog(out, path)
	return srt.WriteAll(out, subs)
}

func normalizeSubtitleText(text string, opts Options) string {
	text = srt.CleanText(text)
	if opts.StripStyle {
		text = stripSubtitleStyles(text)
	}
	if opts.StripHI {
		text = stripSubtitleHI(text, opts.StripHIMode)
	}
	text = removeDecorativeLines(text)
	return srt.CleanText(text)
}

func removeDecorativeLines(text string) string {
	lines := strings.Split(text, "\n")
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		if isDecorativeLine(line) {
			continue
		}
		filtered = append(filtered, line)
	}
	return strings.Join(filtered, "\n")
}

func isDecorativeLine(line string) bool {
	// isDecorativeLine returns true only if the line consists entirely of repetitions
	// of a single decorative symbol (-, :, ., _, ♪, ♫). Mixed symbols are not considered
	// decorative (e.g., "♪ ♫" will return false).
	line = strings.TrimSpace(line)
	if line == "" {
		return false
	}

	var base rune
	hasSymbol := false

	for _, r := range line {
		if unicode.IsSpace(r) {
			continue
		}
		if _, ok := decorativeLineSymbols[r]; !ok {
			return false
		}
		if !hasSymbol {
			base = r
			hasSymbol = true
			continue
		}
		if r != base {
			return false
		}
	}

	return hasSymbol
}

// shouldAbsorbShortDuplicate reports whether next is a flash cue that only
// repeats last's text and should be folded into last by extending ToTime.
// Requires: next duration < defaultMinSubtitleDurationForDedup, gap from last
// end < that same threshold, and text match by full equality or exact line
// containment (not substring Contains).
func shouldAbsorbShortDuplicate(last, next *srt.Subtitle) bool {
	if last == nil || next == nil {
		return false
	}
	if next.ToTime-next.FromTime >= defaultMinSubtitleDurationForDedup {
		return false
	}
	if next.FromTime-last.ToTime >= defaultMinSubtitleDurationForDedup {
		return false
	}
	return cueTextRepeatedByLines(last.Text, next.Text)
}

func cueTextRepeatedByLines(lastText, nextText string) bool {
	lastLines := nonEmptyTrimmedLines(strings.Split(lastText, "\n"))
	nextLines := nonEmptyTrimmedLines(strings.Split(nextText, "\n"))
	if len(lastLines) == 0 || len(nextLines) == 0 {
		return false
	}
	if strings.Join(lastLines, "\n") == strings.Join(nextLines, "\n") {
		return true
	}
	seen := make(map[string]struct{}, len(lastLines))
	for _, line := range lastLines {
		seen[line] = struct{}{}
	}
	for _, line := range nextLines {
		if _, ok := seen[line]; !ok {
			return false
		}
	}
	return true
}

func mergeSubtitles(subs []*srt.Subtitle, opts Options) ([]*srt.Subtitle, error) {
	var lastSubtitle *srt.Subtitle
	var processed []*srt.Subtitle
	out := make([]*srt.Subtitle, 0, len(subs))
	outOfOrder := false

	flushLast := func() {
		if lastSubtitle == nil {
			return
		}
		s := lastSubtitle
		lastSubtitle = nil // After flushing, the last subtitle is no longer valid
		// Drop non-displayable cues (nil, zero/inverted duration, empty text).
		// Overlapping zero-duration cues are already folded into last earlier in the loop.
		if err := srt.ValidateSubtitle(s); err != nil {
			return
		}
		text := srt.CleanText(s.Text)
		text = dedupeCueLines(text)
		text = layoutSubtitleLines(text, opts.MaxLineLength, opts.SkipWordsMerge)
		// Layout may split a single line into identical lines (e.g. a repeated
		// phrase that only becomes duplicate after wrap). Re-dedupe so one pass
		// matches what a second fix would do; re-layout if the text changed.
		if after := dedupeCueLines(text); after != text {
			text = layoutSubtitleLines(after, opts.MaxLineLength, opts.SkipWordsMerge)
		}
		// Final CleanText is a safety net if dedupe/layout leave whitespace or empty lines.
		text = srt.CleanText(text)
		if len(text) != 0 {
			s.Text = text
			out = append(out, s)
		}
	}

	for i := 0; i <= len(subs); i++ {
		var subtitle *srt.Subtitle
		if i < len(subs) {
			// Copy so normalize/merge mutations don't alias the input slice entries.
			cp := *subs[i]
			subtitle = &cp
			normalizedText := normalizeSubtitleText(subtitle.Text, opts)
			if normalizedText != subtitle.Text {
				subtitle.Text = normalizedText
			}
		}

		if lastSubtitle == nil {
			if subtitle != nil && opts.SkipTranslator && translatorPattern.MatchString(subtitle.Text) {
				slog.Debug("skipping translator subtitle", "subtitle", subtitle)
				continue
			}
		} else {
			if subtitle != nil {
				if len(subtitle.Text) == 0 {
					continue
				}
				if subtitle.FromTime > subtitle.ToTime {
					continue
				}
				duplicate := false
				for _, s := range processed {
					if subtitle.Text == s.Text && subtitle.FromTime == s.FromTime && subtitle.ToTime == s.ToTime {
						duplicate = true
						break
					}
				}
				if duplicate {
					continue
				}
				processed = append(processed, &srt.Subtitle{FromTime: subtitle.FromTime, ToTime: subtitle.ToTime, Text: subtitle.Text})

				if subtitle.ToTime < lastSubtitle.FromTime { // Subtitles may not be synchronized when translations or descriptions are added that appear on the screen (tag: hi).
					outOfOrder = true
				} else { // Check for overlapping subtitles
					if subtitle.FromTime-lastSubtitle.ToTime < 0 {
						// Merge overlapping text; keep the later end so a shorter (or zero-duration)
						// overlapping cue cannot shrink the covering interval.
						lastSubtitle.Text = strings.Join([]string{lastSubtitle.Text, subtitle.Text}, "\n")
						if subtitle.ToTime > lastSubtitle.ToTime {
							lastSubtitle.ToTime = subtitle.ToTime
						}
						continue
					}
					// Absorb super-short adjacent cues that only repeat previous text.
					if shouldAbsorbShortDuplicate(lastSubtitle, subtitle) {
						lastSubtitle.ToTime = subtitle.ToTime
						continue
					}
				}
			}

			flushLast()
		}

		if subtitle == nil {
			break
		}
		lastSubtitle = subtitle
	}

	if outOfOrder {
		return out, ErrSubtitlesOutOfOrder
	}
	return out, nil
}

func shiftTimeSubtitles(subs []*srt.Subtitle, shiftTime time.Duration) ([]*srt.Subtitle, error) {
	if shiftTime == 0 {
		return subs, nil
	}

	slog.Info("shifting subtitle times", "shift_time", shiftTime)

	for i, subtitle := range subs {
		origFrom := subtitle.FromTime
		origTo := subtitle.ToTime
		shiftedFrom := origFrom + shiftTime
		shiftedTo := origTo + shiftTime

		if shiftedFrom < 0 || shiftedTo < 0 {
			slog.Debug("negative subtitle time after shift", "subtitle", subtitle,
				"shifted_from", shiftedFrom, "shifted_to", shiftedTo,
				"shift_time", shiftTime)
			return subs, fmt.Errorf(
				"negative subtitle time after shift for cue %d: original [%v --> %v], shifted [%v --> %v], shift %v",
				i+1, origFrom, origTo, shiftedFrom, shiftedTo, shiftTime,
			)
		}

		subtitle.FromTime = shiftedFrom
		subtitle.ToTime = shiftedTo
	}
	return subs, nil
}
