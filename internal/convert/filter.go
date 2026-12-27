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
	// Animation burst detection thresholds (Layer 3).
	burstMinEvents         = 15
	burstClusterMaxGap     = 500 * time.Millisecond
	burstMinPosOrAnimRatio = 0.70
	burstMinFrameRatio     = 0.50
	burstMaxFrameDuration  = 120 * time.Millisecond
	burstMinOverlapRatio   = 0.60
	burstMinShortTextRatio = 0.70
	burstMaxShortTextRunes = 12
)

// DropReason identifies why an ASS event was excluded from SRT output.
type DropReason string

const (
	DropComment        DropReason = "comment"
	DropInvalidTime    DropReason = "invalid-time"
	DropDrawing        DropReason = "drawing"
	DropEmpty          DropReason = "empty"
	DropExcludedStyle  DropReason = "excluded-style"
	DropFXEffect       DropReason = "fx-effect"
	DropKaraokeTag     DropReason = "karaoke-tag"
	DropSongStyle      DropReason = "song-style"
	DropAnimationBurst DropReason = "animation-burst"
	DropUnlabelledSong DropReason = "unlabelled-song"
	DropDuplicate      DropReason = "duplicate"
	DropSignStripped   DropReason = "sign-stripped"
	DropSignOverlap    DropReason = "sign-overlap"
)

// StyleSummary records conversion statistics for a single ASS style name.
type StyleSummary struct {
	Style   string
	Kept    int
	Dropped int
	Reasons map[DropReason]int
}

// SongClusterFinding describes a heuristic unlabelled song cluster that was
// either auto-dropped or flagged with a warning for review.
type SongClusterFinding struct {
	Style      string
	Start      time.Duration
	End        time.Duration
	EventCount int
	Dropped    bool
	Reason     string
	Sample     string
}

// Stats summarizes event counts across the conversion pipeline.
type Stats struct {
	TotalEvents  int
	KeptDialogue int
	KeptSigns    int
	DroppedBy    map[DropReason]int
	StyleSummary map[string]*StyleSummary
	SongFindings []SongClusterFinding
}

func newStats(total int) Stats {
	return Stats{
		TotalEvents:  total,
		DroppedBy:    make(map[DropReason]int),
		StyleSummary: make(map[string]*StyleSummary),
	}
}

func (s *Stats) recordDrop(style string, reason DropReason) {
	s.DroppedBy[reason]++
	ss := s.styleEntry(style)
	ss.Dropped++
	ss.Reasons[reason]++
}

func (s *Stats) recordKeep(style string, isSign bool) {
	if isSign {
		s.KeptSigns++
	} else {
		s.KeptDialogue++
	}
	ss := s.styleEntry(style)
	ss.Kept++
}

func (s *Stats) styleEntry(style string) *StyleSummary {
	key := style
	if key == "" {
		key = "(default)"
	}
	ss, ok := s.StyleSummary[key]
	if !ok {
		ss = &StyleSummary{
			Style:   key,
			Reasons: make(map[DropReason]int),
		}
		s.StyleSummary[key] = ss
	}
	return ss
}

// Style tokens associated with OP/ED, insert songs, karaoke, and credits (Layer 2).
var songStyleTokens = map[string]struct{}{
	"op":       {},
	"ed":       {},
	"oped":     {},
	"opening":  {},
	"ending":   {},
	"song":     {},
	"songs":    {},
	"lyric":    {},
	"lyrics":   {},
	"karaoke":  {},
	"kfx":      {},
	"ins":      {},
	"insert":   {},
	"romaji":   {},
	"kanji":    {},
	"furigana": {},
	"credit":   {},
	"credits":  {},
	"staff":    {},
	"chorus":   {},
	"choir":    {},
	"theme":    {},
	"optheme":  {},
	"edtheme":  {},
	"opsub":    {},
	"edsub":    {},
	"intro":    {},
	"outro":    {},
}

// Actor/Name field song tokens. Omits bare "ed" and "ins" to avoid false positives
// on character names such as "Ed".
var songActorTokens = map[string]struct{}{
	"op":       {},
	"oped":     {},
	"opening":  {},
	"ending":   {},
	"song":     {},
	"songs":    {},
	"lyric":    {},
	"lyrics":   {},
	"karaoke":  {},
	"kfx":      {},
	"insert":   {},
	"romaji":   {},
	"kanji":    {},
	"furigana": {},
	"credit":   {},
	"credits":  {},
	"staff":    {},
	"chorus":   {},
	"choir":    {},
	"optheme":  {},
	"edtheme":  {},
	"intro":    {},
	"outro":    {},
}

// Style tokens associated with on-screen signs, captions, and typesetting.
var signStyleTokens = map[string]struct{}{
	"sign":        {},
	"signs":       {},
	"signage":     {},
	"caption":     {},
	"captions":    {},
	"title":       {},
	"titles":      {},
	"typeset":     {},
	"typesetting": {},
	"ts":          {},
	"onscreen":    {},
	"screen":      {},
	"note":        {},
	"notes":       {},
	"tn":          {},
	"label":       {},
	"board":       {},
	"card":        {},
	"banner":      {},
	"logo":        {},
	"eyecatch":    {},
	"chapter":     {},
	"chptr":       {},
}

// Actor/Name tokens associated with on-screen signs and translator notes.
var signActorTokens = map[string]struct{}{
	"sign":        {},
	"signs":       {},
	"signage":     {},
	"caption":     {},
	"captions":    {},
	"title":       {},
	"titles":      {},
	"typeset":     {},
	"typesetting": {},
	"ts":          {},
	"onscreen":    {},
	"eyecatch":    {},
	"tn":          {},
}

// Tokens that commonly carry trailing numeric suffixes (e.g. OP1, ED2, INS07, Sign3).
var numberedSongPrefixes = map[string]struct{}{
	"op":    {},
	"ed":    {},
	"ins":   {},
	"song":  {},
	"kfx":   {},
	"opsub": {},
	"edsub": {},
}

var numberedSignPrefixes = map[string]struct{}{
	"sign":    {},
	"caption": {},
	"title":   {},
	"note":    {},
	"ts":      {},
	"card":    {},
}

// isFXEffect reports whether the ASS Effect column denotes templater/FX output
// or scrolling/banner animation that cannot be rendered cleanly as SRT.
func isFXEffect(effect string) bool {
	e := strings.ToLower(strings.TrimSpace(effect))
	if e == "" {
		return false
	}
	if e == "fx" || e == "karaoke" {
		return true
	}
	for _, prefix := range []string{"template", "code", "scroll up;", "scroll down;", "banner;"} {
		if strings.HasPrefix(e, prefix) {
			return true
		}
	}
	return false
}

func isSongStyleOrActor(style, actor string) bool {
	if matchesTokenSet(style, songStyleTokens, numberedSongPrefixes) {
		return true
	}
	if matchesTokenSet(actor, songActorTokens, nil) {
		return true
	}
	return false
}

func isSignEvent(ev ass.Event, feat ass.TextFeatures) bool {
	if feat.HasPositioningTag {
		return true
	}
	if matchesTokenSet(ev.Style, signStyleTokens, numberedSignPrefixes) {
		return true
	}
	if matchesTokenSet(ev.Name, signActorTokens, nil) {
		return true
	}
	return false
}

func matchesTokenSet(raw string, exact map[string]struct{}, numbered map[string]struct{}) bool {
	for _, tok := range tokenizeIdentifier(raw) {
		if _, ok := exact[tok]; ok {
			return true
		}
		if numbered != nil {
			if prefix, hasDigits := splitTrailingDigits(tok); hasDigits {
				if _, ok := numbered[prefix]; ok {
					return true
				}
			}
		}
	}
	return false
}

// tokenizeIdentifier splits an ASS style or actor name into lowercase tokens
// on non-alphanumeric delimiters and camelCase boundaries.
// Examples:
//
//	"Shadow-OP-ENG" -> ["shadow", "op", "eng"]
//	"INS07-ENG"     -> ["ins07", "eng"]
//	"EndCredits"    -> ["end", "credits"]
//	"OPSub"         -> ["op", "sub"]
func tokenizeIdentifier(s string) []string {
	runes := []rune(s)
	var tokens []string
	var cur []rune

	flush := func() {
		if len(cur) > 0 {
			tokens = append(tokens, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}

	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if len(cur) > 0 {
			prev := cur[len(cur)-1]
			// Split lower/digit -> upper (e.g. "ShadowOP" -> "shadow", "op").
			if (unicode.IsLower(prev) || unicode.IsDigit(prev)) && unicode.IsUpper(r) {
				flush()
			} else if unicode.IsUpper(prev) && unicode.IsUpper(r) && i+1 < len(runes) && unicode.IsLower(runes[i+1]) {
				// Split acronym before TitleCase word (e.g. "OPSub" -> "op", "sub").
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return tokens
}

func splitTrailingDigits(tok string) (string, bool) {
	end := len(tok)
	for end > 0 && tok[end-1] >= '0' && tok[end-1] <= '9' {
		end--
	}
	if end == 0 || end == len(tok) {
		return tok, false
	}
	return tok[:end], true
}

type candidateEvent struct {
	event ass.Event
	feat  ass.TextFeatures
}

// detectAnimationBurstEvents identifies temporal clusters within each style
// that behave like unlabelled per-character, per-word, or frame-by-frame
// animated effects (Layer 3). Evaluating per temporal cluster prevents a
// shared sign style from dropping unrelated readable signs elsewhere in the file.
func detectAnimationBurstEvents(candidates []candidateEvent, includeSet map[string]struct{}) []bool {
	byStyle := groupCandidateIndicesByStyle(candidates, includeSet)
	burstMask := make([]bool, len(candidates))
	for _, indices := range byStyle {
		markBurstClustersForStyle(candidates, indices, burstMask)
	}
	return burstMask
}

func groupCandidateIndicesByStyle(candidates []candidateEvent, includeSet map[string]struct{}) map[string][]int {
	byStyle := make(map[string][]int)
	for i, c := range candidates {
		key := strings.ToLower(strings.TrimSpace(c.event.Style))
		if _, forced := includeSet[key]; forced {
			continue
		}
		byStyle[key] = append(byStyle[key], i)
	}
	return byStyle
}

func markBurstClustersForStyle(candidates []candidateEvent, indices []int, burstMask []bool) {
	if len(indices) < burstMinEvents {
		return
	}
	for _, cluster := range splitTemporalClusters(candidates, indices, burstClusterMaxGap) {
		if len(cluster) < burstMinEvents {
			continue
		}
		if isAnimationBurstGroup(selectCandidates(candidates, cluster)) {
			for _, idx := range cluster {
				burstMask[idx] = true
			}
		}
	}
}

func selectCandidates(candidates []candidateEvent, indices []int) []candidateEvent {
	group := make([]candidateEvent, len(indices))
	for i, idx := range indices {
		group[i] = candidates[idx]
	}
	return group
}

// splitTemporalClusters sorts candidate indices by start time and groups events
// whose time spans overlap or are separated by at most maxGap.
func splitTemporalClusters(candidates []candidateEvent, indices []int, maxGap time.Duration) [][]int {
	if len(indices) == 0 {
		return nil
	}
	sorted := make([]int, len(indices))
	copy(sorted, indices)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := candidates[sorted[i]].event, candidates[sorted[j]].event
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		if a.End != b.End {
			return a.End < b.End
		}
		return a.Line < b.Line
	})

	var clusters [][]int
	clusterStart := 0
	clusterEnd := candidates[sorted[0]].event.End

	for i := 1; i < len(sorted); i++ {
		ev := candidates[sorted[i]].event
		if ev.Start > clusterEnd+maxGap {
			clusters = append(clusters, sorted[clusterStart:i])
			clusterStart = i
			clusterEnd = ev.End
			continue
		}
		if ev.End > clusterEnd {
			clusterEnd = ev.End
		}
	}
	clusters = append(clusters, sorted[clusterStart:])
	return clusters
}

func isAnimationBurstGroup(group []candidateEvent) bool {
	total := len(group)
	posOrAnim := 0
	frameByFrame := 0
	shortText := 0

	for _, c := range group {
		if c.feat.HasPositioningTag || c.feat.HasAnimationTag {
			posOrAnim++
		}
		if c.event.End-c.event.Start <= burstMaxFrameDuration {
			frameByFrame++
		}
		if isShortBurstText(c.feat.CleanText) {
			shortText++
		}
	}

	n := float64(total)
	if float64(posOrAnim)/n < burstMinPosOrAnimRatio {
		return false
	}
	if float64(frameByFrame)/n >= burstMinFrameRatio {
		return true
	}

	if float64(shortText)/n < burstMinShortTextRatio {
		return false
	}
	overlapping := countOverlappingInGroup(group)
	return float64(overlapping)/n >= burstMinOverlapRatio
}

func isShortBurstText(text string) bool {
	if utf8.RuneCountInString(text) > burstMaxShortTextRunes {
		return false
	}
	return len(strings.Fields(text)) <= 1
}

type timeSpan struct {
	start time.Duration
	end   time.Duration
}

// countOverlappingInGroup returns how many events overlap at least one other
// event in the same style group.
func countOverlappingInGroup(group []candidateEvent) int {
	if len(group) < 2 {
		return 0
	}
	spans := make([]timeSpan, len(group))
	for i, c := range group {
		spans[i] = timeSpan{start: c.event.Start, end: c.event.End}
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].start != spans[j].start {
			return spans[i].start < spans[j].start
		}
		return spans[i].end < spans[j].end
	})

	overlapped := make([]bool, len(spans))
	maxEnd := spans[0].end
	maxEndIdx := 0

	for i := 1; i < len(spans); i++ {
		if spans[i].start < maxEnd {
			overlapped[i] = true
			overlapped[maxEndIdx] = true
		}
		if spans[i].end > maxEnd {
			maxEnd = spans[i].end
			maxEndIdx = i
		}
	}

	count := 0
	for _, ov := range overlapped {
		if ov {
			count++
		}
	}
	return count
}

// mergeSpans builds sorted, disjoint time intervals for fast overlap checks.
func mergeSpans(spans []timeSpan) []timeSpan {
	if len(spans) <= 1 {
		return spans
	}
	sorted := make([]timeSpan, len(spans))
	copy(sorted, spans)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].start != sorted[j].start {
			return sorted[i].start < sorted[j].start
		}
		return sorted[i].end < sorted[j].end
	})

	merged := make([]timeSpan, 0, len(sorted))
	cur := sorted[0]
	for i := 1; i < len(sorted); i++ {
		if sorted[i].start <= cur.end {
			if sorted[i].end > cur.end {
				cur.end = sorted[i].end
			}
			continue
		}
		merged = append(merged, cur)
		cur = sorted[i]
	}
	merged = append(merged, cur)
	return merged
}

// overlapsMergedSpans reports whether [start, end) overlaps any interval in a
// sorted, disjoint slice of timeSpan.
func overlapsMergedSpans(merged []timeSpan, start, end time.Duration) bool {
	if len(merged) == 0 {
		return false
	}
	// First span whose end > start.
	idx := sort.Search(len(merged), func(i int) bool {
		return merged[i].end > start
	})
	if idx >= len(merged) {
		return false
	}
	return merged[idx].start < end
}
