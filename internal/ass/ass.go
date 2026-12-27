package ass

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	scannerInitialBuf = 64 * 1024
	scannerMaxBuf     = 4 * 1024 * 1024
)

// Event represents a single line in the [Events] section of an ASS/SSA file.
type Event struct {
	Kind   string // "Dialogue" or "Comment"
	Layer  int
	Start  time.Duration
	End    time.Duration
	Style  string
	Name   string // Actor or speaker field
	Effect string
	Text   string // Raw ASS text (may contain override tags and escapes)
	Line   int    // 1-based line number in the source file
}

// StyleDef holds parsed typography attributes for a style defined in
// [V4+ Styles] or [V4 Styles].
type StyleDef struct {
	Name          string
	Fontname      string
	Fontsize      float64
	PrimaryColour string
	Bold          int
	Italic        int
	Alignment     int
	MarginV       int
}

// Document represents the parsed structure of an ASS/SSA subtitle file.
type Document struct {
	Styles    []string
	StyleDefs map[string]StyleDef // keyed by lowercase style name
	Events    []Event
}

// Default [V4+ Styles] column order for ASS v4+.
var defaultStyleFields = []string{
	"name", "fontname", "fontsize", "primarycolour", "secondarycolour",
	"outlinecolour", "backcolour", "bold", "italic", "underline",
	"strikeout", "scalex", "scaley", "spacing", "angle", "borderstyle",
	"outline", "shadow", "alignment", "marginl", "marginr", "marginv",
	"encoding",
}

// Default [Events] column order for ASS v4+.
var defaultEventFields = []string{
	"layer", "start", "end", "style", "name",
	"marginl", "marginr", "marginv", "effect", "text",
}

type documentParser struct {
	doc              *Document
	section          string
	hasEventsSection bool
	styleCols        map[string]int
	eventFormat      []string
	eventCols        map[string]int
}

func newDocumentParser() *documentParser {
	return &documentParser{
		doc: &Document{
			StyleDefs: make(map[string]StyleDef),
		},
		styleCols:   buildColumnMap(defaultStyleFields),
		eventFormat: defaultEventFields,
		eventCols:   buildColumnMap(defaultEventFields),
	}
}

// Read parses an ASS or SSA subtitle stream into a Document.
func Read(r io.Reader) (*Document, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, scannerInitialBuf), scannerMaxBuf)

	p := newDocumentParser()
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		if lineNum == 1 {
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		if err := p.processLine(strings.TrimRight(line, "\r"), lineNum); err != nil {
			return nil, err
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if !p.hasEventsSection {
		return nil, errors.New("invalid ASS/SSA file: missing [Events] section")
	}
	return p.doc, nil
}

func (p *documentParser) processLine(line string, lineNum int) error {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, ";") {
		return nil
	}

	if name, ok := parseSectionHeader(trimmed); ok {
		p.section = name
		if name == "events" {
			p.hasEventsSection = true
		}
		return nil
	}

	switch p.section {
	case "v4+ styles", "v4 styles":
		p.parseStyleLine(trimmed)
	case "events":
		return p.parseEventSectionLine(trimmed, lineNum)
	default:
		// Recover events misplaced after a trailing section (such as
		// [Aegisub Extradata]) when [Events] was already declared.
		if p.hasEventsSection {
			p.tryParseMisplacedEventLine(trimmed, lineNum)
		}
	}
	return nil
}

func parseSectionHeader(trimmed string) (string, bool) {
	if !strings.HasPrefix(trimmed, "[") || !strings.HasSuffix(trimmed, "]") {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(trimmed[1 : len(trimmed)-1])), true
}

func (p *documentParser) parseStyleLine(trimmed string) {
	if rest, ok := cutDirective(trimmed, "Format:"); ok {
		if fields := splitFormatFields(rest); len(fields) > 0 {
			p.styleCols = buildColumnMap(fields)
		}
		return
	}
	rest, ok := cutDirective(trimmed, "Style:")
	if !ok {
		return
	}
	parts := strings.Split(rest, ",")
	name := strings.TrimSpace(getEventField(parts, p.styleCols, "name"))
	if name == "" {
		return
	}
	p.doc.Styles = append(p.doc.Styles, name)
	p.doc.StyleDefs[strings.ToLower(name)] = StyleDef{
		Name:          name,
		Fontname:      strings.TrimSpace(getEventField(parts, p.styleCols, "fontname")),
		Fontsize:      parseOptionalFloat(strings.TrimSpace(getEventField(parts, p.styleCols, "fontsize"))),
		PrimaryColour: strings.ToUpper(strings.TrimSpace(getEventField(parts, p.styleCols, "primarycolour"))),
		Bold:          parseOptionalInt(strings.TrimSpace(getEventField(parts, p.styleCols, "bold"))),
		Italic:        parseOptionalInt(strings.TrimSpace(getEventField(parts, p.styleCols, "italic"))),
		Alignment:     parseOptionalInt(strings.TrimSpace(getEventField(parts, p.styleCols, "alignment"))),
		MarginV:       parseOptionalInt(strings.TrimSpace(getEventField(parts, p.styleCols, "marginv"))),
	}
}

func (p *documentParser) parseEventSectionLine(trimmed string, lineNum int) error {
	if rest, ok := cutDirective(trimmed, "Format:"); ok {
		if fields := splitFormatFields(rest); len(fields) > 0 {
			p.eventFormat = fields
			p.eventCols = buildColumnMap(fields)
		}
		return nil
	}

	kind, rest, ok := splitEventDirective(trimmed)
	if !ok {
		return nil
	}

	ev, err := parseEventLine(kind, rest, p.eventFormat, p.eventCols, lineNum)
	if err != nil {
		return fmt.Errorf("line %d: %w", lineNum, err)
	}
	p.doc.Events = append(p.doc.Events, ev)
	return nil
}

func (p *documentParser) tryParseMisplacedEventLine(trimmed string, lineNum int) {
	kind, rest, ok := splitEventDirective(trimmed)
	if !ok {
		return
	}
	ev, err := parseEventLine(kind, rest, p.eventFormat, p.eventCols, lineNum)
	if err != nil {
		return
	}
	p.doc.Events = append(p.doc.Events, ev)
}

func splitEventDirective(trimmed string) (string, string, bool) {
	if rest, ok := cutDirective(trimmed, "Dialogue:"); ok {
		return "Dialogue", rest, true
	}
	if rest, ok := cutDirective(trimmed, "Comment:"); ok {
		return "Comment", rest, true
	}
	return "", "", false
}

func cutDirective(line, prefix string) (string, bool) {
	if len(line) < len(prefix) {
		return "", false
	}
	if !strings.EqualFold(line[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimLeft(line[len(prefix):], " \t"), true
}

func splitFormatFields(raw string) []string {
	parts := strings.Split(raw, ",")
	fields := make([]string, 0, len(parts))
	for _, p := range parts {
		fields = append(fields, strings.ToLower(strings.TrimSpace(p)))
	}
	return fields
}

func buildColumnMap(fields []string) map[string]int {
	m := make(map[string]int, len(fields))
	for i, f := range fields {
		m[f] = i
	}
	return m
}

func parseEventLine(kind, rest string, format []string, cols map[string]int, lineNum int) (Event, error) {
	parts := strings.SplitN(rest, ",", len(format))
	if len(parts) < len(format) {
		return Event{}, fmt.Errorf("malformed %s event: expected %d fields, got %d", kind, len(format), len(parts))
	}

	startRaw := strings.TrimSpace(getEventField(parts, cols, "start"))
	endRaw := strings.TrimSpace(getEventField(parts, cols, "end"))
	start, err := ParseTimestamp(startRaw)
	if err != nil {
		return Event{}, fmt.Errorf("invalid start time %q: %w", startRaw, err)
	}
	end, err := ParseTimestamp(endRaw)
	if err != nil {
		return Event{}, fmt.Errorf("invalid end time %q: %w", endRaw, err)
	}

	layer := parseOptionalInt(strings.TrimSpace(getEventField(parts, cols, "layer")))

	return Event{
		Kind:   kind,
		Layer:  layer,
		Start:  start,
		End:    end,
		Style:  strings.TrimSpace(getEventField(parts, cols, "style")),
		Name:   strings.TrimSpace(getEventField(parts, cols, "name", "actor")),
		Effect: strings.TrimSpace(getEventField(parts, cols, "effect")),
		Text:   getEventField(parts, cols, "text"),
		Line:   lineNum,
	}, nil
}

func getEventField(parts []string, cols map[string]int, names ...string) string {
	for _, n := range names {
		if idx, ok := cols[n]; ok && idx < len(parts) {
			return parts[idx]
		}
	}
	return ""
}

func parseOptionalInt(raw string) int {
	if raw == "" {
		return 0
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return v
}

func parseOptionalFloat(raw string) float64 {
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}
	return v
}

// ParseTimestamp parses an ASS/SSA timestamp (H:MM:SS.cc or H:MM:SS.ccc).
func ParseTimestamp(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, errors.New("empty timestamp")
	}

	parts := strings.Split(raw, ":")
	if len(parts) != 3 {
		return 0, fmt.Errorf("expected H:MM:SS.cc format")
	}

	hours, err := parseNonNegativeInt(parts[0], "hours")
	if err != nil {
		return 0, err
	}
	minutes, err := parseNonNegativeInt(parts[1], "minutes")
	if err != nil {
		return 0, err
	}

	secStr, fracStr := splitSecondsFraction(parts[2])
	seconds, err := parseNonNegativeInt(secStr, "seconds")
	if err != nil {
		return 0, err
	}
	millis, err := parseFractionalMillis(fracStr)
	if err != nil {
		return 0, err
	}

	return time.Duration(hours)*time.Hour +
		time.Duration(minutes)*time.Minute +
		time.Duration(seconds)*time.Second +
		time.Duration(millis)*time.Millisecond, nil
}

func parseNonNegativeInt(raw, label string) (int, error) {
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("invalid %s %q", label, raw)
	}
	return v, nil
}

func splitSecondsFraction(secPart string) (string, string) {
	sep := strings.IndexAny(secPart, ".,")
	if sep == -1 {
		return secPart, ""
	}
	return secPart[:sep], secPart[sep+1:]
}

func parseFractionalMillis(fracStr string) (int, error) {
	if fracStr == "" {
		return 0, nil
	}
	if !isAllASCIIDigits(fracStr) {
		return 0, fmt.Errorf("invalid fractional seconds %q", fracStr)
	}
	switch len(fracStr) {
	case 1:
		fracStr += "00"
	case 2:
		fracStr += "0"
	default:
		fracStr = fracStr[:3]
	}
	millis, err := strconv.Atoi(fracStr)
	if err != nil {
		return 0, fmt.Errorf("invalid fractional seconds %q", fracStr)
	}
	return millis, nil
}

func isAllASCIIDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// TextFeatures summarizes ASS override tags and cleaned text extracted from an event.
type TextFeatures struct {
	CleanText         string
	HasDrawing        bool // Contains vector drawing commands (\p1 or higher)
	DrawingOnly       bool // All non-empty content was vector drawing commands
	HasKaraokeTag     bool // Contains \k, \K, \kf, \ko, or \kt
	HasPositioningTag bool // Contains \pos(, \move(, or \org(
	HasAnimationTag   bool // Contains \t( or \move(
}

// AnalyzeText inspects ASS override blocks, strips all {...} blocks and drawing
// segments, converts ASS line/space escapes, and returns cleaned plain text with
// detected tag features.
func AnalyzeText(raw string) TextFeatures {
	var feat TextFeatures
	var out strings.Builder

	drawingMode := false
	hasVisibleText := false

	for i := 0; i < len(raw); {
		if next, ok := consumeOverrideBlock(raw, i, &drawingMode, &feat); ok {
			i = next
			continue
		}
		if drawingMode {
			i++
			continue
		}
		if ch, ok := decodeEscape(raw, i); ok {
			out.WriteByte(ch)
			i += 2
			continue
		}

		out.WriteByte(raw[i])
		if !unicode.IsSpace(rune(raw[i])) {
			hasVisibleText = true
		}
		i++
	}

	feat.CleanText = normalizeCleanLines(out.String())
	feat.DrawingOnly = feat.HasDrawing && (!hasVisibleText || feat.CleanText == "")
	return feat
}

func consumeOverrideBlock(raw string, i int, drawingMode *bool, feat *TextFeatures) (int, bool) {
	if raw[i] != '{' {
		return i, false
	}
	end := strings.IndexByte(raw[i+1:], '}')
	if end == -1 {
		return i, false
	}
	inspectOverrideBlock(raw[i+1:i+1+end], drawingMode, feat)
	return i + 1 + end + 1, true
}

func decodeEscape(raw string, i int) (byte, bool) {
	if raw[i] != '\\' || i+1 >= len(raw) {
		return 0, false
	}
	switch raw[i+1] {
	case 'N':
		return '\n', true
	case 'n', 'h':
		return ' ', true
	default:
		return 0, false
	}
}

// CleanText strips all ASS override blocks, inline comments, and drawing commands,
// returning plain text suitable for SRT cues.
func CleanText(raw string) string {
	return AnalyzeText(raw).CleanText
}

// inspectOverrideBlock scans backslash-prefixed tags inside a single {...} block.
// Blocks without backslash tags are treated as inline editor comments and ignored.
func inspectOverrideBlock(block string, drawingMode *bool, feat *TextFeatures) {
	for i := 0; i < len(block); i++ {
		if block[i] != '\\' || i+1 >= len(block) {
			continue
		}
		tagStart := i + 1
		tagEnd := scanTagName(block, tagStart)
		if tagEnd == tagStart {
			continue
		}

		applyOverrideTag(strings.ToLower(block[tagStart:tagEnd]), block[tagEnd:], drawingMode, feat)
		i = tagEnd - 1
	}
}

func scanTagName(block string, start int) int {
	j := start
	for j < len(block) && isASCIILetter(block[j]) {
		j++
	}
	return j
}

func applyOverrideTag(lowerName, rest string, drawingMode *bool, feat *TextFeatures) {
	switch lowerName {
	case "p":
		applyDrawingTag(rest, drawingMode, feat)
	case "k", "kf", "ko", "kt":
		if _, ok := readLeadingInt(rest); ok {
			feat.HasKaraokeTag = true
		}
	case "pos", "org":
		if hasLeadingParen(rest) {
			feat.HasPositioningTag = true
		}
	case "move":
		if hasLeadingParen(rest) {
			feat.HasPositioningTag = true
			feat.HasAnimationTag = true
		}
	case "t":
		if hasLeadingParen(rest) {
			feat.HasAnimationTag = true
		}
	}
}

func applyDrawingTag(rest string, drawingMode *bool, feat *TextFeatures) {
	num, ok := readLeadingInt(rest)
	if !ok {
		return
	}
	if num > 0 {
		*drawingMode = true
		feat.HasDrawing = true
	} else {
		*drawingMode = false
	}
}

func hasLeadingParen(s string) bool {
	return strings.HasPrefix(strings.TrimLeft(s, " \t"), "(")
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func readLeadingInt(s string) (int, bool) {
	s = strings.TrimLeft(s, " \t")
	if s == "" {
		return 0, false
	}
	start := 0
	if s[0] == '-' || s[0] == '+' {
		start = 1
	}
	end := start
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == start {
		return 0, false
	}
	v, err := strconv.Atoi(s[:end])
	if err != nil {
		return 0, false
	}
	return v, true
}

func normalizeCleanLines(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = collapseHorizontalSpaces(strings.TrimSpace(line))
		if line == "" {
			continue
		}
		cleaned = append(cleaned, line)
	}
	return strings.Join(cleaned, "\n")
}

func collapseHorizontalSpaces(s string) string {
	if !strings.Contains(s, "  ") && !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		b.WriteRune(r)
		prevSpace = false
	}
	return b.String()
}
