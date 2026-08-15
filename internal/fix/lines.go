package fix

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/adrianmusante/subtitle-tools/internal/srt"
)

const DefaultMaxLineLength = 60

const (
	minWordsPerPreferTwoLine = 3
	preferTwoLineCount       = 2
	// maxSentenceStarterWords is how many words may follow sentence-ending
	// punctuation and still be peeled off to reattach to the next line
	// (e.g. "alguien. Si" → after has 1 word).
	maxSentenceStarterWords = 2
)

// lineGlueWords are weak line endings (articles, prepositions, conjunctions)
// in Spanish and English. A wrap that leaves one of these at the end of a line
// almost always continues with the next line, even if that line starts with a
// capital (proper noun).
var lineGlueWords = map[string]struct{}{
	// Spanish
	"a": {}, "al": {}, "con": {}, "de": {}, "del": {}, "desde": {}, "e": {},
	"el": {}, "en": {}, "entre": {}, "hacia": {}, "la": {}, "las": {}, "los": {},
	"o": {}, "para": {}, "pero": {}, "por": {}, "sin": {}, "sobre": {}, "toda": {},
	"todo": {}, "u": {}, "un": {}, "una": {}, "y": {},
	// English
	"an": {}, "and": {}, "as": {}, "at": {}, "by": {}, "for": {}, "from": {},
	"in": {}, "into": {}, "of": {}, "on": {}, "onto": {}, "or": {}, "over": {},
	"the": {}, "to": {}, "under": {}, "with": {}, "but": {},
}

// weakWrapEndWords are additional words that should not end a wrapped line when
// a better split exists. Unlike lineGlueWords, they do not force merging with a
// following capitalized line (e.g. "something that" / "I like.").
var weakWrapEndWords = map[string]struct{}{
	"that": {},
}

func isContinueLine(s string) bool {
	if len(s) == 0 {
		return true
	}
	r := []rune(s)[0]
	return r == '&' || r == ',' || unicode.IsLower(r)
}

func isEndLine(s string) bool {
	if len(s) == 0 {
		return false
	}
	runes := []rune(s)
	r := runes[len(runes)-1]
	return r == '.' || r == '>' || r == '?' || r == '!' || r == '…'
}

func isDialogueLine(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	r := []rune(s)[0]
	return r == '-' || r == '–' || r == '—'
}

// isExclamationLine reports whether s looks like a short shout/echo that may
// intentionally repeat (e.g. "¡Mamá!" or "Mom!"), as opposed to a long ASS
// duplicate that happens to end with "!".
func isExclamationLine(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	runes := []rune(s)
	if runes[0] == '¡' {
		return true
	}
	return runes[len(runes)-1] == '!' && len(strings.Fields(s)) <= 3
}

// lastNormalizedWord returns the last word of s lowercased and stripped of
// surrounding punctuation/symbols. Labels like "To:" / "From:" are rejected.
func lastNormalizedWord(s string) (string, bool) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return "", false
	}
	raw := fields[len(fields)-1]
	if strings.HasSuffix(raw, ":") {
		return "", false
	}
	w := strings.ToLower(strings.TrimFunc(raw, func(r rune) bool {
		return unicode.IsPunct(r) || unicode.IsSymbol(r)
	}))
	if w == "" {
		return "", false
	}
	return w, true
}

func endsWithGlueWord(s string) bool {
	w, ok := lastNormalizedWord(s)
	if !ok {
		return false
	}
	_, ok = lineGlueWords[w]
	return ok
}

func endsWithWeakWrapWord(s string) bool {
	w, ok := lastNormalizedWord(s)
	if !ok {
		return false
	}
	if _, ok := lineGlueWords[w]; ok {
		return true
	}
	_, ok = weakWrapEndWords[w]
	return ok
}

// canMergeWithBuffer reports whether line may be appended to buffer as a
// continuation of the same phrase (lowercase/glue). Capitalized orphans are
// not merged: that heuristic falsely joined titles, credits, and on-screen names.
func canMergeWithBuffer(buffer, line string) bool {
	if buffer == "" {
		return true
	}
	if isEndLine(buffer) || isDialogueLine(line) {
		return false
	}
	if isContinueLine(line) {
		return true
	}
	return endsWithGlueWord(buffer)
}

func runeLen(s string) int {
	return utf8.RuneCountInString(s)
}

func isSentenceEndRune(r rune) bool {
	return r == '.' || r == '?' || r == '!' || r == '…'
}

// isInternalDot reports whether runes[i] is a '.' followed immediately by a
// non-space character (e.g. 10.000, EE.UU., U.S.A., 3.14), which must not be
// treated as sentence-ending punctuation. A sentence-ending '.' is followed by
// space (or end of string).
func isInternalDot(runes []rune, i int) bool {
	if i < 0 || i >= len(runes)-1 || runes[i] != '.' {
		return false
	}
	return !unicode.IsSpace(runes[i+1])
}

// splitAfterLastSentenceEnd splits s after the last sentence-ending punctuation
// that still has trailing text (e.g. "alguien. Si" → "alguien.", "Si").
// Internal dots (numbers, initialisms like EE.UU.) are ignored.
func splitAfterLastSentenceEnd(s string) (before, after string, ok bool) {
	runes := []rune(s)
	lastEnd := -1
	for i, r := range runes {
		if !isSentenceEndRune(r) {
			continue
		}
		if isInternalDot(runes, i) {
			continue
		}
		j := i + 1
		for j < len(runes) && unicode.IsSpace(runes[j]) {
			j++
		}
		if j < len(runes) {
			lastEnd = i
		}
	}
	if lastEnd < 0 {
		return "", "", false
	}
	before = strings.TrimSpace(string(runes[:lastEnd+1]))
	after = strings.TrimSpace(string(runes[lastEnd+1:]))
	if before == "" || after == "" {
		return "", "", false
	}
	return before, after, true
}

func joinWords(words []string) string {
	return strings.Join(words, " ")
}

func wordsRuneLen(words []string) int {
	if len(words) == 0 {
		return 0
	}
	n := len(words) - 1 // spaces between words
	for _, w := range words {
		n += runeLen(w)
	}
	return n
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// minLinesNeeded returns how many lines are required to fit words under maxLineLen.
func minLinesNeeded(words []string, maxLineLen int) int {
	if len(words) == 0 {
		return 0
	}
	lines := 0
	cur := 0
	for _, w := range words {
		wLen := runeLen(w)
		if cur == 0 {
			lines++
			cur = wLen
			continue
		}
		if cur+1+wLen > maxLineLen {
			lines++
			cur = wLen
			continue
		}
		cur += 1 + wLen
	}
	return lines
}

func restFitsInLines(words []string, maxLineLen, n int) bool {
	if n <= 0 {
		return len(words) == 0
	}
	return minLinesNeeded(words, maxLineLen) <= n
}

// splitTwoBalanced finds the most balanced valid split of words into two lines.
// Prefer splits that do not end the first line on a glue word; only fall back
// to glue endings when no other valid split exists.
func splitTwoBalanced(words []string, maxLineLen int) []string {
	pick := func(allowGlue bool) int {
		bestI := 0
		bestScore := int(^uint(0) >> 1)
		for i := 1; i < len(words); i++ {
			left := words[:i]
			right := words[i:]
			lLen := wordsRuneLen(left)
			rLen := wordsRuneLen(right)
			if lLen > maxLineLen || rLen > maxLineLen {
				continue
			}
			if !allowGlue && endsWithWeakWrapWord(joinWords(left)) {
				continue
			}
			score := absInt(lLen - rLen)
			if score < bestScore {
				bestScore = score
				bestI = i
			}
		}
		return bestI
	}
	bestI := pick(false)
	if bestI == 0 {
		bestI = pick(true)
	}
	if bestI == 0 {
		return splitGreedy(words, maxLineLen)
	}
	return []string{joinWords(words[:bestI]), joinWords(words[bestI:])}
}

func splitGreedy(words []string, maxLineLen int) []string {
	var out []string
	var cur []string
	curLen := 0
	for _, w := range words {
		wLen := runeLen(w)
		extra := 0
		if curLen > 0 {
			extra = 1
		}
		if curLen > 0 && curLen+wLen+extra > maxLineLen {
			out = append(out, joinWords(cur))
			cur = []string{w}
			curLen = wLen
			continue
		}
		cur = append(cur, w)
		curLen += wLen + extra
	}
	if len(cur) > 0 {
		out = append(out, joinWords(cur))
	}
	return out
}

// splitBalancedWords splits words into the minimum number of lines under
// maxLineLen, preferring even lengths and avoiding glue-word endings.
// Phrases that already fit on one line are left as a single line; prefer-two
// / two-line rebalance is applied only at the cue level (see rebalanceFewLines).
func splitBalancedWords(words []string, maxLineLen int) []string {
	if len(words) == 0 {
		return nil
	}
	totalLen := wordsRuneLen(words)
	if totalLen <= maxLineLen {
		return []string{joinWords(words)}
	}
	n := minLinesNeeded(words, maxLineLen)
	if n <= 1 {
		return []string{joinWords(words)}
	}
	if n == preferTwoLineCount {
		return splitTwoBalanced(words, maxLineLen)
	}

	total := totalLen
	target := total / n
	pick := func(allowGlue bool) int {
		bestI := 0
		bestScore := int(^uint(0) >> 1)
		for i := 1; i < len(words); i++ {
			left := words[:i]
			lLen := wordsRuneLen(left)
			if lLen > maxLineLen {
				break
			}
			if !restFitsInLines(words[i:], maxLineLen, n-1) {
				continue
			}
			if !allowGlue && endsWithWeakWrapWord(joinWords(left)) {
				continue
			}
			score := absInt(lLen - target)
			if score < bestScore {
				bestScore = score
				bestI = i
			}
		}
		return bestI
	}
	bestI := pick(false)
	if bestI == 0 {
		bestI = pick(true)
	}
	if bestI == 0 {
		return splitGreedy(words, maxLineLen)
	}
	out := []string{joinWords(words[:bestI])}
	out = append(out, splitBalancedWords(words[bestI:], maxLineLen)...)
	return out
}

// flushPhrase appends layout lines for a completed phrase buffer.
// A phrase that fits under maxLineLen is kept as a single line.
func flushPhrase(out []string, phrase string, maxLineLen int) []string {
	phrase = strings.TrimSpace(phrase)
	if phrase == "" {
		return out
	}
	if isHtmlTagLine(phrase) {
		return append(out, phrase)
	}
	words := strings.Fields(phrase)
	if wordsRuneLen(words) <= maxLineLen {
		return append(out, joinWords(words))
	}
	return append(out, splitBalancedWords(words, maxLineLen)...)
}

func nonEmptyTrimmedLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// qualifiesPreferTwo reports whether a single fitting phrase should be split
// into two balanced lines (>2/3 of maxLineLen, enough words per side).
func qualifiesPreferTwo(phrase string, maxLineLen int) bool {
	words := strings.Fields(phrase)
	totalLen := wordsRuneLen(words)
	preferTwoMin := maxLineLen * 2 / 3
	if totalLen <= preferTwoMin || totalLen > maxLineLen {
		return false
	}
	if len(words) < minWordsPerPreferTwoLine*preferTwoLineCount {
		return false
	}
	two := splitTwoBalanced(words, maxLineLen)
	return len(two) == preferTwoLineCount &&
		len(strings.Fields(two[0])) >= minWordsPerPreferTwoLine &&
		len(strings.Fields(two[1])) >= minWordsPerPreferTwoLine
}

// rebalanceFewLines rebalances a cue that has one or two lines of the same
// phrase. Never returns more than two lines: if the text would need three,
// the original lines are kept (prefer unbalanced over a third line).
// When allowMerge is false (skipMerge mode), only the single-line prefer-two
// path runs — separate source lines are not joined.
func rebalanceFewLines(lines []string, maxLineLen int, allowMerge bool) []string {
	switch len(lines) {
	case 0:
		return lines
	case 1:
		if !qualifiesPreferTwo(lines[0], maxLineLen) {
			return lines
		}
		return splitTwoBalanced(strings.Fields(lines[0]), maxLineLen)
	case 2:
		if !allowMerge || !canMergeWithBuffer(lines[0], lines[1]) {
			return lines
		}
		words := append(strings.Fields(lines[0]), strings.Fields(lines[1])...)
		if minLinesNeeded(words, maxLineLen) > preferTwoLineCount {
			return lines
		}
		totalLen := wordsRuneLen(words)
		if totalLen <= maxLineLen {
			joined := joinWords(words)
			if qualifiesPreferTwo(joined, maxLineLen) {
				return splitTwoBalanced(words, maxLineLen)
			}
			return []string{joined}
		}
		two := splitTwoBalanced(words, maxLineLen)
		if len(two) != preferTwoLineCount {
			return lines
		}
		for _, line := range two {
			if runeLen(line) > maxLineLen {
				return lines
			}
		}
		return two
	default:
		return lines
	}
}

// needsSubtitleLayout reports whether merge/wrap should run. Already-valid
// wraps (every line ≤ max, no compactable/glue-forced pair, not a single-line
// prefer-two candidate) are left untouched so fix stays idempotent.
//
// Continuable pairs whose join exceeds max are skipped unless the left line
// ends with a glue word (orphan "el"/"de"/… that must reattach even if the
// combined phrase needs rewrapping). Plain wrap remnants (join > max, no glue)
// must not be re-merged via the overflow/peel path — cue-level rebalanceFewLines
// handles 1–2 line rebalancing without that peel.
func needsSubtitleLayout(lines []string, maxLineLen int, skipMerge bool) bool {
	nonEmpty := nonEmptyTrimmedLines(lines)
	for _, line := range nonEmpty {
		if runeLen(line) > maxLineLen {
			return true
		}
	}
	if skipMerge {
		return false
	}
	if len(nonEmpty) == 1 && qualifiesPreferTwo(nonEmpty[0], maxLineLen) {
		return true
	}
	for i := 0; i < len(nonEmpty)-1; i++ {
		left, right := nonEmpty[i], nonEmpty[i+1]
		if !canMergeWithBuffer(left, right) {
			continue
		}
		joinLen := runeLen(left + " " + right)
		if joinLen <= maxLineLen || endsWithGlueWord(left) {
			return true
		}
	}
	return false
}

// layoutSubtitleLines merges continuable lines from the original cue text and
// wraps each phrase with balanced line breaks under maxLineLen.
// When skipMerge is true, lines are wrapped independently without joining.
//
// Cues that end as one or two lines of the same phrase are rebalanced, but
// never expanded to three lines. Already-valid multi-line wraps are not
// re-merged through the overflow/peel path when joining would exceed maxLineLen.
func layoutSubtitleLines(text string, maxLineLen int, skipMerge bool) string {
	if maxLineLen <= 0 {
		maxLineLen = DefaultMaxLineLength
	}
	lines := strings.Split(text, "\n")
	if !needsSubtitleLayout(lines, maxLineLen, skipMerge) {
		kept := rebalanceFewLines(nonEmptyTrimmedLines(lines), maxLineLen, !skipMerge)
		return srt.CleanText(strings.Join(kept, "\n"))
	}

	var out []string

	if skipMerge {
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			out = flushPhrase(out, line, maxLineLen)
		}
		out = rebalanceFewLines(out, maxLineLen, false)
		return srt.CleanText(strings.Join(out, "\n"))
	}

	var buffer string
	flushBuffer := func() {
		out = flushPhrase(out, buffer, maxLineLen)
		buffer = ""
	}

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if isHtmlTagLine(line) || !canMergeWithBuffer(buffer, line) {
			flushBuffer()
			buffer = line
			continue
		}
		if buffer == "" {
			buffer = line
			continue
		}
		candidate := buffer + " " + line
		if runeLen(candidate) <= maxLineLen {
			buffer = candidate
			continue
		}
		// Overflow: peel a trailing short sentence starter from the buffer so
		// it can reattach to the incoming line, then lay out the combined words.
		start := buffer
		if before, after, ok := splitAfterLastSentenceEnd(start); ok &&
			len(strings.Fields(after)) <= maxSentenceStarterWords {
			out = flushPhrase(out, before, maxLineLen)
			start = after
		}
		if start == "" {
			buffer = line
			continue
		}
		words := append(strings.Fields(start), strings.Fields(line)...)
		laid := splitBalancedWords(words, maxLineLen)
		if len(laid) == 0 {
			buffer = ""
			continue
		}
		out = append(out, laid[:len(laid)-1]...)
		buffer = laid[len(laid)-1]
	}
	flushBuffer()
	out = rebalanceFewLines(out, maxLineLen, true)
	return srt.CleanText(strings.Join(out, "\n"))
}
