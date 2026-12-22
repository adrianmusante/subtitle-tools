package mkv

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// WriteTrackSubtitles writes extracted subtitle cues in the track's native text format.
func WriteTrackSubtitles(w io.Writer, ts *TrackSubtitles) error {
	if ts == nil {
		return fmt.Errorf("track subtitles is nil")
	}
	switch ts.Track.CodecID {
	case CodecSRT:
		return writeSRT(w, ts.Cues)
	case CodecASS:
		return writeASS(w, ts.Track.CodecPrivate, ts.Cues, false)
	case CodecSSA:
		return writeASS(w, ts.Track.CodecPrivate, ts.Cues, true)
	case CodecWebVTT:
		return writeWebVTT(w, ts.Track.CodecPrivate, ts.Cues)
	default:
		return fmt.Errorf("unsupported subtitle codec %q", ts.Track.CodecID)
	}
}

func sortCuesByStart(cues []SubtitleCue) []SubtitleCue {
	sorted := append([]SubtitleCue(nil), cues...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Start != sorted[j].Start {
			return sorted[i].Start < sorted[j].Start
		}
		return sorted[i].Order < sorted[j].Order
	})
	return sorted
}

func writeSRT(w io.Writer, cues []SubtitleCue) error {
	sorted := sortCuesByStart(cues)

	idx := 0
	for _, cue := range sorted {
		text := cleanPayloadText(cue.Data)
		if text == "" {
			continue
		}
		idx++
		if _, err := fmt.Fprintf(
			w,
			"%d\n%s --> %s\n%s\n\n",
			idx,
			formatSRTTime(cue.Start),
			formatSRTTime(cue.End),
			text,
		); err != nil {
			return err
		}
	}
	return nil
}

type assDialogueRow struct {
	readOrder    int
	hasReadOrder bool
	arrivalOrder int
	line         string
}

func writeASS(w io.Writer, codecPrivate []byte, cues []SubtitleCue, isSSA bool) error {
	prefix, suffix := splitASSEventsHeader(codecPrivate, isSSA)

	rows := make([]assDialogueRow, 0, len(cues))
	for _, cue := range cues {
		raw := strings.TrimRight(normalizeNewlines(trimTrailingNUL(string(cue.Data))), "\n")
		if raw == "" {
			continue
		}
		rows = append(rows, buildASSDialogueRow(raw, cue, isSSA))
	}

	// Restore original authoring order using Matroska's ReadOrder field.
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].hasReadOrder && rows[j].hasReadOrder && rows[i].readOrder != rows[j].readOrder {
			return rows[i].readOrder < rows[j].readOrder
		}
		return rows[i].arrivalOrder < rows[j].arrivalOrder
	})

	if _, err := io.WriteString(w, prefix+"\n"); err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := io.WriteString(w, row.line+"\n"); err != nil {
			return err
		}
	}
	if suffix != "" {
		if _, err := io.WriteString(w, "\n"+suffix+"\n"); err != nil {
			return err
		}
	}
	return nil
}

func buildASSDialogueRow(raw string, cue SubtitleCue, isSSA bool) assDialogueRow {
	startStr := formatASSTime(cue.Start)
	endStr := formatASSTime(cue.End)

	// Matroska stores ASS/SSA blocks as:
	//   ReadOrder,Layer(or Marked),Style,Name,MarginL,MarginR,MarginV,Effect,Text
	parts := strings.SplitN(raw, ",", 9)
	if len(parts) < 9 {
		layer := "0"
		if isSSA {
			layer = "Marked=0"
		}
		return assDialogueRow{
			arrivalOrder: cue.Order,
			line:         fmt.Sprintf("Dialogue: %s,%s,%s,Default,,0,0,0,,%s", layer, startStr, endStr, raw),
		}
	}

	readOrder, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	hasReadOrder := err == nil

	line := fmt.Sprintf(
		"Dialogue: %s,%s,%s,%s,%s,%s,%s,%s,%s,%s",
		parts[1], startStr, endStr, parts[2], parts[3], parts[4], parts[5], parts[6], parts[7], parts[8],
	)

	return assDialogueRow{
		readOrder:    readOrder,
		hasReadOrder: hasReadOrder,
		arrivalOrder: cue.Order,
		line:         line,
	}
}

// splitASSEventsHeader prepares CodecPrivate for appending Dialogue lines.
// Any sections that appear after [Events] (such as [Aegisub Extradata]) are
// returned as suffix so they are written after the Dialogue lines instead of
// closing [Events] prematurely.
func splitASSEventsHeader(codecPrivate []byte, isSSA bool) (prefix, suffix string) {
	formatLine := "Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text"
	scriptType := "v4.00+"
	if isSSA {
		formatLine = "Format: Marked, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text"
		scriptType = "v4.00"
	}

	header := strings.TrimRight(normalizeNewlines(trimTrailingNUL(string(codecPrivate))), "\n")
	if header == "" {
		return fmt.Sprintf("[Script Info]\nScriptType: %s\n\n[Events]\n%s", scriptType, formatLine), ""
	}

	lines := strings.Split(header, "\n")
	eventsIdx, afterEventsIdx, hasEventsFormat := scanEventsSection(lines)
	if eventsIdx == -1 {
		return header + "\n\n[Events]\n" + formatLine, ""
	}

	prefixLines := lines
	if afterEventsIdx != -1 {
		prefixLines = trimTrailingBlankLines(lines[:afterEventsIdx])
		suffix = strings.Trim(strings.Join(lines[afterEventsIdx:], "\n"), "\n")
	}

	prefix = strings.Join(prefixLines, "\n")
	if !hasEventsFormat {
		prefix += "\n" + formatLine
	}
	return prefix, suffix
}

func scanEventsSection(lines []string) (lastEventsIdx, afterEventsIdx int, hasFormat bool) {
	lastEventsIdx = -1
	afterEventsIdx = -1
	inEvents := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if isASSSectionHeader(trimmed) {
			if strings.EqualFold(trimmed, "[Events]") {
				lastEventsIdx = i
				afterEventsIdx = -1
				hasFormat = false
				inEvents = true
			} else {
				if inEvents {
					afterEventsIdx = i
				}
				inEvents = false
			}
			continue
		}
		if inEvents && strings.HasPrefix(strings.ToLower(trimmed), "format:") {
			hasFormat = true
		}
	}
	return lastEventsIdx, afterEventsIdx, hasFormat
}

func isASSSectionHeader(trimmed string) bool {
	return len(trimmed) > 2 && strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")
}

func trimTrailingBlankLines(lines []string) []string {
	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return lines[:end]
}

func writeWebVTT(w io.Writer, codecPrivate []byte, cues []SubtitleCue) error {
	header := strings.TrimRight(normalizeNewlines(trimTrailingNUL(string(codecPrivate))), "\n")
	if header == "" {
		header = "WEBVTT"
	}
	if _, err := io.WriteString(w, header+"\n\n"); err != nil {
		return err
	}

	for _, cue := range sortCuesByStart(cues) {
		if err := writeWebVTTCue(w, cue); err != nil {
			return err
		}
	}
	return nil
}

func writeWebVTTCue(w io.Writer, cue SubtitleCue) error {
	text := cleanPayloadText(cue.Data)
	if text == "" {
		return nil
	}

	settings, identifier, comment := parseWebVTTAdditional(cue.Additional)
	if comment != "" {
		if _, err := io.WriteString(w, comment+"\n\n"); err != nil {
			return err
		}
	}
	if identifier != "" {
		if _, err := io.WriteString(w, identifier+"\n"); err != nil {
			return err
		}
	}

	timing := fmt.Sprintf("%s --> %s", formatVTTTime(cue.Start), formatVTTTime(cue.End))
	if settings != "" {
		timing += " " + settings
	}
	_, err := fmt.Fprintf(w, "%s\n%s\n\n", timing, text)
	return err
}

// parseWebVTTAdditional extracts cue settings, identifier, and comments from
// Matroska's WebVTT BlockAdditional payload.
func parseWebVTTAdditional(raw []byte) (settings, identifier, comment string) {
	if len(raw) == 0 {
		return "", "", ""
	}
	add := normalizeNewlines(trimTrailingNUL(string(raw)))
	lines := strings.SplitN(add, "\n", 3)
	settings = strings.TrimSpace(lines[0])
	if len(lines) >= 2 {
		identifier = strings.TrimSpace(lines[1])
	}
	if len(lines) >= 3 {
		comment = strings.TrimRight(lines[2], "\n")
	}
	return settings, identifier, comment
}

func formatSRTTime(d time.Duration) string {
	hours, minutes, sec, ms := splitDurationMillis(d)
	return fmt.Sprintf("%02d:%02d:%02d,%03d", hours, minutes, sec, ms)
}

func formatVTTTime(d time.Duration) string {
	hours, minutes, sec, ms := splitDurationMillis(d)
	return fmt.Sprintf("%02d:%02d:%02d.%03d", hours, minutes, sec, ms)
}

func splitDurationMillis(d time.Duration) (hours, minutes, sec, ms time.Duration) {
	if d < 0 {
		d = 0
	}
	totalMs := (d + time.Millisecond/2) / time.Millisecond
	ms = totalMs % 1000
	totalSec := totalMs / 1000
	sec = totalSec % 60
	totalMin := totalSec / 60
	minutes = totalMin % 60
	hours = totalMin / 60
	return hours, minutes, sec, ms
}

func formatASSTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	// Round to nearest centisecond (10ms), matching mkvextract.
	totalCs := (d + 5*time.Millisecond) / (10 * time.Millisecond)
	cs := totalCs % 100
	totalSec := totalCs / 100
	sec := totalSec % 60
	totalMin := totalSec / 60
	minutes := totalMin % 60
	hours := totalMin / 60
	return fmt.Sprintf("%d:%02d:%02d.%02d", hours, minutes, sec, cs)
}

func trimTrailingNUL(s string) string {
	return strings.TrimRight(s, "\x00")
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

func cleanPayloadText(data []byte) string {
	s := normalizeNewlines(trimTrailingNUL(string(data)))
	return strings.TrimRight(s, "\n")
}
