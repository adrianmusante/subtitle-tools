package convert

import (
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/adrianmusante/subtitle-tools/internal/ass"
)

const (
	// Dominant dialogue baseline thresholds (Layer 4).
	songBaselineMinEvents    = 40
	songBaselineMinShare     = 0.45
	songBaselineMinLatinRate = 0.70

	// Style-wide guards to protect recurring secondary-speaker styles.
	songMaxStyleDialogueShare = 0.35
	songMaxOutsidePunctEvents = 5
	songMaxOutsidePunctRatio  = 0.50

	// Temporal cluster shape thresholds for unlabelled song blocks.
	songClusterCoreGap           = 15 * time.Second
	songClusterMaxGap            = 25 * time.Second
	songClusterMaxStrayEdgeLines = 3
	songClusterMinEvents         = 8
	songClusterMaxEvents         = 45
	songClusterMinSpan           = 25 * time.Second
	songClusterMaxSpan           = 180 * time.Second
	songClusterMinAvgDur         = 2000 * time.Millisecond

	// Content signal thresholds.
	songMinMusicNoteRatio     = 0.50
	songMinCJKRatio           = 0.50
	songBaselineMinPunctRatio = 0.70
	songBaselineMinDotRatio   = 0.35
	songClusterMaxPunctRatio  = 0.25
	songClusterMaxDotRatio    = 0.05
	songBorderlineMinOverlap  = 0.40

	songSampleMaxRunes = 60
)

var opaqueStylePrefixes = []string{
	"style",
	"class",
	"font",
	"cue",
	"gen",
	"auto",
}

type dialogueBaseline struct {
	styleKey     string
	totalNonSign int
	punctRatio   float64
	periodRatio  float64
	latinRatio   float64
	avgDur       time.Duration
	mergedSpans  []timeSpan
	styleDef     ass.StyleDef
	hasStyleDef  bool
}

type clusterMetrics struct {
	start          time.Duration
	end            time.Duration
	avgDur         time.Duration
	musicNoteRatio float64
	cjkRatio       float64
	punctRatio     float64
	periodRatio    float64
	overlapRatio   float64
	sample         string
}

// detectUnlabelledSongClusters identifies unlabelled OP/ED/insert song blocks
// (Layer 4) using conservative multi-signal gating. Auto-drops apply only to
// opaque/auto-generated style names; semantic style names and borderline blocks
// are kept and returned as warning findings.
func detectUnlabelledSongClusters(
	candidates []candidateEvent,
	burstMask []bool,
	styleDefs map[string]ass.StyleDef,
	includeSet map[string]struct{},
) ([]bool, []SongClusterFinding) {
	dropMask := make([]bool, len(candidates))
	baseline, ok := buildDialogueBaseline(candidates, burstMask, styleDefs)
	if !ok {
		return dropMask, nil
	}

	styleGroups, styleNonSignCounts := collectSongCandidateStyles(candidates, burstMask, baseline.styleKey, includeSet)
	if len(styleGroups) == 0 {
		return dropMask, nil
	}

	styleKeys := make([]string, 0, len(styleGroups))
	for k := range styleGroups {
		styleKeys = append(styleKeys, k)
	}
	sort.Strings(styleKeys)

	var findings []SongClusterFinding
	for _, key := range styleKeys {
		indices := styleGroups[key]
		styleFindings := evaluateStyleSongClusters(
			indices,
			styleNonSignCounts[key],
			candidates,
			baseline,
			styleDefs,
			dropMask,
		)
		findings = append(findings, styleFindings...)
	}

	return dropMask, findings
}

type styleEvalContext struct {
	style           string
	opaque          bool
	visualDiff      bool
	hasBothDefs     bool
	strongVisualCue bool
	blockedByGuard  bool
}

func buildDialogueBaseline(
	candidates []candidateEvent,
	burstMask []bool,
	styleDefs map[string]ass.StyleDef,
) (dialogueBaseline, bool) {
	byStyle, totalNonSign := groupNonSignByStyle(candidates, burstMask)
	bestKey, bestIndices, ok := selectDominantStyle(byStyle, totalNonSign)
	if !ok {
		return dialogueBaseline{}, false
	}
	return measureDialogueBaseline(bestKey, bestIndices, totalNonSign, candidates, styleDefs), true
}

func groupNonSignByStyle(candidates []candidateEvent, burstMask []bool) (map[string][]int, int) {
	byStyle := make(map[string][]int)
	totalNonSign := 0
	for i, c := range candidates {
		if len(burstMask) > i && burstMask[i] {
			continue
		}
		if isSignEvent(c.event, c.feat) {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(c.event.Style))
		byStyle[key] = append(byStyle[key], i)
		totalNonSign++
	}
	return byStyle, totalNonSign
}

func selectDominantStyle(byStyle map[string][]int, totalNonSign int) (string, []int, bool) {
	if totalNonSign < songBaselineMinEvents {
		return "", nil, false
	}
	var bestKey string
	var bestIndices []int
	for key, indices := range byStyle {
		if len(indices) > len(bestIndices) || (len(indices) == len(bestIndices) && key < bestKey) {
			bestKey = key
			bestIndices = indices
		}
	}
	if len(bestIndices) < songBaselineMinEvents {
		return "", nil, false
	}
	if float64(len(bestIndices))/float64(totalNonSign) < songBaselineMinShare {
		return "", nil, false
	}
	return bestKey, bestIndices, true
}

func measureDialogueBaseline(
	styleKey string,
	indices []int,
	totalNonSign int,
	candidates []candidateEvent,
	styleDefs map[string]ass.StyleDef,
) dialogueBaseline {
	punctCount := 0
	periodCount := 0
	latinCount := 0
	var totalDur time.Duration
	spans := make([]timeSpan, 0, len(indices))

	for _, idx := range indices {
		c := candidates[idx]
		if endsWithSentencePunct(c.feat.CleanText) {
			punctCount++
		}
		if endsWithPeriod(c.feat.CleanText) {
			periodCount++
		}
		if isPredominantlyLatin(c.feat.CleanText) {
			latinCount++
		}
		totalDur += c.event.End - c.event.Start
		spans = append(spans, timeSpan{start: c.event.Start, end: c.event.End})
	}

	n := float64(len(indices))
	def, hasDef := styleDefs[styleKey]
	return dialogueBaseline{
		styleKey:     styleKey,
		totalNonSign: totalNonSign,
		punctRatio:   float64(punctCount) / n,
		periodRatio:  float64(periodCount) / n,
		latinRatio:   float64(latinCount) / n,
		avgDur:       totalDur / time.Duration(len(indices)),
		mergedSpans:  mergeSpans(spans),
		styleDef:     def,
		hasStyleDef:  hasDef,
	}
}

func collectSongCandidateStyles(
	candidates []candidateEvent,
	burstMask []bool,
	dominantKey string,
	includeSet map[string]struct{},
) (map[string][]int, map[string]int) {
	groups := make(map[string][]int)
	nonSignCounts := make(map[string]int)

	for i, c := range candidates {
		if len(burstMask) > i && burstMask[i] {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(c.event.Style))
		if key == dominantKey {
			continue
		}
		if _, forced := includeSet[key]; forced {
			continue
		}
		if matchesTokenSet(c.event.Style, signStyleTokens, numberedSignPrefixes) ||
			matchesTokenSet(c.event.Name, signActorTokens, nil) {
			continue
		}
		if !c.feat.HasPositioningTag {
			nonSignCounts[key]++
			groups[key] = append(groups[key], i)
			continue
		}
		// Positioned events are treated as signs unless they carry explicit music symbols.
		if hasMusicNote(c.feat.CleanText) {
			groups[key] = append(groups[key], i)
		}
	}

	return groups, nonSignCounts
}

func evaluateStyleSongClusters(
	indices []int,
	styleNonSignCount int,
	candidates []candidateEvent,
	baseline dialogueBaseline,
	styleDefs map[string]ass.StyleDef,
	dropMask []bool,
) []SongClusterFinding {
	if len(indices) < songClusterMinEvents {
		return nil
	}

	clusters := splitSongClusters(candidates, indices, baseline.mergedSpans)
	shapeClusters, outsideIndices := partitionSongShapeClusters(candidates, clusters)
	if len(shapeClusters) == 0 {
		return nil
	}

	evalCtx := buildStyleEvalContext(
		candidates[indices[0]].event.Style,
		styleNonSignCount,
		outsideIndices,
		candidates,
		baseline,
		styleDefs,
	)

	var findings []SongClusterFinding
	for _, cl := range shapeClusters {
		m := measureCluster(candidates, cl, baseline.mergedSpans)
		finding, shouldDrop, emit := classifySongCluster(evalCtx, len(cl), m, baseline)
		if !emit {
			continue
		}
		if shouldDrop {
			markClusterDropped(dropMask, cl)
		}
		findings = append(findings, finding)
	}

	return findings
}

func partitionSongShapeClusters(candidates []candidateEvent, clusters [][]int) ([][]int, []int) {
	var shapeClusters [][]int
	var outsideIndices []int
	for _, cl := range clusters {
		if isSongClusterShape(candidates, cl) {
			shapeClusters = append(shapeClusters, cl)
		} else {
			outsideIndices = append(outsideIndices, cl...)
		}
	}
	return shapeClusters, outsideIndices
}

func buildStyleEvalContext(
	rawStyleName string,
	styleNonSignCount int,
	outsideIndices []int,
	candidates []candidateEvent,
	baseline dialogueBaseline,
	styleDefs map[string]ass.StyleDef,
) styleEvalContext {
	styleKey := strings.ToLower(strings.TrimSpace(rawStyleName))
	exceedsShare := float64(styleNonSignCount)/float64(baseline.totalNonSign) > songMaxStyleDialogueShare
	hasRecurringDialogue := hasRecurringPunctuatedDialogue(candidates, outsideIndices)
	candDef, candHasDef := styleDefs[styleKey]
	hasBothDefs := baseline.hasStyleDef && candHasDef
	return styleEvalContext{
		style:           rawStyleName,
		opaque:          isOpaqueStyleName(rawStyleName),
		visualDiff:      !hasBothDefs || differsVisuallyFrom(candDef, baseline.styleDef),
		hasBothDefs:     hasBothDefs,
		strongVisualCue: hasBothDefs && hasStrongSongTypographyCue(candDef, baseline.styleDef),
		blockedByGuard:  exceedsShare || hasRecurringDialogue,
	}
}

func markClusterDropped(dropMask []bool, cluster []int) {
	for _, idx := range cluster {
		dropMask[idx] = true
	}
}

// splitSongClusters builds core clusters at songClusterCoreGap (15s) and bridges
// adjacent sub-clusters separated by up to songClusterMaxGap (25s) to absorb
// instrumental intros and mid-song breaks, while refusing to bridge across a
// small punctuated dialogue fragment at either side of the gap.
func splitSongClusters(candidates []candidateEvent, indices []int, dominantSpans []timeSpan) [][]int {
	core := splitTemporalClusters(candidates, indices, songClusterCoreGap)
	if len(core) <= 1 {
		return core
	}

	merged := make([][]int, 0, len(core))
	cur := append([]int(nil), core[0]...)
	_, curEnd := clusterBounds(candidates, cur)

	for i := 1; i < len(core); i++ {
		next := core[i]
		nextStart, nextEnd := clusterBounds(candidates, next)
		gap := timeSpan{start: curEnd, end: nextStart}
		if canBridgeSongClusters(candidates, cur, next, gap, dominantSpans) {
			cur = append(cur, next...)
			if nextEnd > curEnd {
				curEnd = nextEnd
			}
			continue
		}
		merged = append(merged, cur)
		cur = append([]int(nil), next...)
		curEnd = nextEnd
	}
	merged = append(merged, cur)
	return merged
}

func clusterBounds(candidates []candidateEvent, cluster []int) (time.Duration, time.Duration) {
	start := candidates[cluster[0]].event.Start
	end := candidates[cluster[0]].event.End
	for _, idx := range cluster[1:] {
		ev := candidates[idx].event
		if ev.Start < start {
			start = ev.Start
		}
		if ev.End > end {
			end = ev.End
		}
	}
	return start, end
}

func canBridgeSongClusters(
	candidates []candidateEvent,
	left, right []int,
	gap timeSpan,
	dominantSpans []timeSpan,
) bool {
	if gap.end > gap.start+songClusterMaxGap {
		return false
	}
	gapHasDialogue := gap.end > gap.start && overlapsMergedSpans(dominantSpans, gap.start, gap.end)
	return !isStrayDialogueFragment(candidates, left, gapHasDialogue) &&
		!isStrayDialogueFragment(candidates, right, gapHasDialogue)
}

func isStrayDialogueFragment(candidates []candidateEvent, cluster []int, gapHasDialogue bool) bool {
	if len(cluster) > songClusterMaxStrayEdgeLines {
		return false
	}
	periodCount := 0
	punctCount := 0
	for _, idx := range cluster {
		text := candidates[idx].feat.CleanText
		if endsWithPeriod(text) {
			periodCount++
		}
		if endsWithSentencePunct(text) {
			punctCount++
		}
	}
	if periodCount > 0 {
		return true
	}
	return gapHasDialogue && punctCount*2 >= len(cluster)
}

func isSongClusterShape(candidates []candidateEvent, cluster []int) bool {
	n := len(cluster)
	if n < songClusterMinEvents || n > songClusterMaxEvents {
		return false
	}
	start := candidates[cluster[0]].event.Start
	end := candidates[cluster[0]].event.End
	var totalDur time.Duration
	for _, idx := range cluster {
		ev := candidates[idx].event
		if ev.Start < start {
			start = ev.Start
		}
		if ev.End > end {
			end = ev.End
		}
		totalDur += ev.End - ev.Start
	}
	span := end - start
	if span < songClusterMinSpan || span > songClusterMaxSpan {
		return false
	}
	avgDur := totalDur / time.Duration(n)
	return avgDur >= songClusterMinAvgDur
}

func hasRecurringPunctuatedDialogue(candidates []candidateEvent, outsideIndices []int) bool {
	if len(outsideIndices) < songMaxOutsidePunctEvents {
		return false
	}
	punctCount := 0
	for _, idx := range outsideIndices {
		if endsWithSentencePunct(candidates[idx].feat.CleanText) {
			punctCount++
		}
	}
	return float64(punctCount)/float64(len(outsideIndices)) >= songMaxOutsidePunctRatio
}

func measureCluster(candidates []candidateEvent, cluster []int, dominantSpans []timeSpan) clusterMetrics {
	first := candidates[cluster[0]]
	m := clusterMetrics{
		start:  first.event.Start,
		end:    first.event.End,
		sample: formatSampleText(first.feat.CleanText),
	}

	musicCount := 0
	cjkCount := 0
	punctCount := 0
	periodCount := 0
	overlapCount := 0
	var totalDur time.Duration

	for _, idx := range cluster {
		c := candidates[idx]
		if c.event.Start < m.start {
			m.start = c.event.Start
		}
		if c.event.End > m.end {
			m.end = c.event.End
		}
		totalDur += c.event.End - c.event.Start

		if hasMusicNote(c.feat.CleanText) {
			musicCount++
		}
		if hasJapaneseOrCJK(c.feat.CleanText) {
			cjkCount++
		}
		if endsWithSentencePunct(c.feat.CleanText) {
			punctCount++
		}
		if endsWithPeriod(c.feat.CleanText) {
			periodCount++
		}
		if overlapsMergedSpans(dominantSpans, c.event.Start, c.event.End) {
			overlapCount++
		}
	}

	n := float64(len(cluster))
	m.avgDur = totalDur / time.Duration(len(cluster))
	m.musicNoteRatio = float64(musicCount) / n
	m.cjkRatio = float64(cjkCount) / n
	m.punctRatio = float64(punctCount) / n
	m.periodRatio = float64(periodCount) / n
	m.overlapRatio = float64(overlapCount) / n
	return m
}

func classifySongCluster(
	ctx styleEvalContext,
	eventCount int,
	m clusterMetrics,
	baseline dialogueBaseline,
) (SongClusterFinding, bool, bool) {
	baseFinding := SongClusterFinding{
		Style:      ctx.style,
		Start:      m.start,
		End:        m.end,
		EventCount: eventCount,
		Sample:     m.sample,
	}

	// Explicit content signals (music notes or Japanese/CJK script inside Latin dialogue)
	// bypass the recurring-dialogue style guard.
	if explicit := detectExplicitSongContent(m, baseline); explicit != "" {
		return classifyExplicitSongCluster(ctx, baseFinding, explicit)
	}
	if ctx.blockedByGuard {
		return SongClusterFinding{}, false, false
	}
	if isLowPunctuationCluster(m, baseline) {
		return classifyLowPunctuationCluster(ctx, baseFinding)
	}

	// Borderline warning for opaque styles whose lyrics carry normal punctuation
	// (e.g. translated songs with periods) when strong visual or overlap cues match.
	if ctx.opaque && ctx.visualDiff && (m.overlapRatio >= songBorderlineMinOverlap || ctx.strongVisualCue) {
		baseFinding.Dropped = false
		baseFinding.Reason = "borderline-song"
		return baseFinding, false, true
	}

	return SongClusterFinding{}, false, false
}

func classifyExplicitSongCluster(
	ctx styleEvalContext,
	finding SongClusterFinding,
	signal string,
) (SongClusterFinding, bool, bool) {
	if ctx.opaque {
		finding.Dropped = true
		finding.Reason = signal
		return finding, true, true
	}
	finding.Dropped = false
	finding.Reason = "semantic-style-" + signal
	return finding, false, true
}

func isLowPunctuationCluster(m clusterMetrics, baseline dialogueBaseline) bool {
	return baseline.punctRatio >= songBaselineMinPunctRatio &&
		baseline.periodRatio >= songBaselineMinDotRatio &&
		m.punctRatio <= songClusterMaxPunctRatio &&
		m.periodRatio <= songClusterMaxDotRatio
}

func classifyLowPunctuationCluster(
	ctx styleEvalContext,
	finding SongClusterFinding,
) (SongClusterFinding, bool, bool) {
	if !ctx.visualDiff {
		if ctx.opaque && ctx.hasBothDefs {
			finding.Dropped = false
			finding.Reason = "same-typography"
			return finding, false, true
		}
		return SongClusterFinding{}, false, false
	}
	if ctx.opaque {
		finding.Dropped = true
		finding.Reason = "low-punctuation"
		return finding, true, true
	}
	finding.Dropped = false
	finding.Reason = "semantic-style-low-punctuation"
	return finding, false, true
}

func detectExplicitSongContent(m clusterMetrics, baseline dialogueBaseline) string {
	if m.musicNoteRatio >= songMinMusicNoteRatio {
		return "music-notes"
	}
	if baseline.latinRatio >= songBaselineMinLatinRate && m.cjkRatio >= songMinCJKRatio {
		return "script-mismatch"
	}
	return ""
}

// isOpaqueStyleName reports whether an ASS style name looks auto-generated by a
// subtitle converter rather than authored with a semantic role (e.g. Q0..Q9,
// S1, C2, Style1, Style_02, or pure digits).
func isOpaqueStyleName(style string) bool {
	s := strings.ToLower(strings.TrimSpace(style))
	if s == "" {
		return false
	}
	if isAllDigits(s) {
		return true
	}
	// Single ASCII letter followed by one or more digits (e.g. Q0, Q4, Q9, S1, C2).
	if len(s) >= 2 && s[0] >= 'a' && s[0] <= 'z' && isAllDigits(s[1:]) {
		return true
	}
	for _, prefix := range opaqueStylePrefixes {
		if !strings.HasPrefix(s, prefix) {
			continue
		}
		rest := strings.TrimLeft(s[len(prefix):], "_- ")
		if rest != "" && isAllDigits(rest) {
			return true
		}
	}
	return false
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func differsVisuallyFrom(cand, dom ass.StyleDef) bool {
	if !strings.EqualFold(cand.Fontname, dom.Fontname) {
		return true
	}
	if cand.Fontsize != dom.Fontsize {
		return true
	}
	if !strings.EqualFold(cand.PrimaryColour, dom.PrimaryColour) {
		return true
	}
	if cand.Italic != dom.Italic || cand.Bold != dom.Bold {
		return true
	}
	if cand.Alignment != dom.Alignment || cand.MarginV != dom.MarginV {
		return true
	}
	return false
}

func hasStrongSongTypographyCue(cand, dom ass.StyleDef) bool {
	if dom.Fontsize > 0 && cand.Fontsize > 0 && cand.Fontsize < dom.Fontsize {
		return true
	}
	if cand.Italic != 0 && dom.Italic == 0 {
		return true
	}
	// Top-aligned styles (ASS alignments 7, 8, 9) when dominant dialogue is bottom-aligned (1, 2, 3).
	if cand.Alignment >= 7 && cand.Alignment <= 9 && dom.Alignment >= 1 && dom.Alignment <= 3 {
		return true
	}
	return false
}

func hasMusicNote(text string) bool {
	for _, r := range text {
		switch r {
		case '♪', '♫', '♬', '♩':
			return true
		}
	}
	return false
}

func hasJapaneseOrCJK(text string) bool {
	for _, r := range text {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han) {
			return true
		}
	}
	return false
}

func isPredominantlyLatin(text string) bool {
	latin := 0
	other := 0
	for _, r := range text {
		if !unicode.IsLetter(r) {
			continue
		}
		if unicode.In(r, unicode.Latin) {
			latin++
		} else {
			other++
		}
	}
	return latin > 0 && latin >= other
}

func trimTrailingClosers(text string) string {
	return strings.TrimRightFunc(strings.TrimSpace(text), func(r rune) bool {
		switch r {
		case '"', '\'', '”', '’', '»', ')', ']', '}', '♪', '♫', '♬', '♩':
			return true
		default:
			return unicode.IsSpace(r)
		}
	})
}

func endsWithSentencePunct(text string) bool {
	trimmed := trimTrailingClosers(text)
	if trimmed == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(trimmed)
	switch r {
	case '.', '!', '?', '…', '。', '！', '？':
		return true
	default:
		return false
	}
}

func endsWithPeriod(text string) bool {
	trimmed := trimTrailingClosers(text)
	if trimmed == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(trimmed)
	return r == '.' || r == '…' || r == '。'
}

func formatSampleText(text string) string {
	line := strings.ReplaceAll(strings.TrimSpace(text), "\n", " / ")
	runes := []rune(line)
	if len(runes) <= songSampleMaxRunes {
		return line
	}
	return string(runes[:songSampleMaxRunes-3]) + "..."
}
