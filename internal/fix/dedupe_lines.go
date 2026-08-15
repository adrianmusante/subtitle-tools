package fix

import (
	"strings"
	"unicode"
)

const maxEchoLineRepeats = 2

// maxKeepSpellingNoiseLines is the max consecutive single-letter/numeric noise
// lines kept when a cue also has a real phrase. Longer consecutive runs are stripped.
const maxKeepSpellingNoiseLines = 3

// dedupeCueLines keeps the first occurrence of each exact line within a cue.
// Dialogue lines (leading -, –, or —) and short exclamation lines may repeat up
// to maxEchoLineRepeats times when the cue shows no other spam. If a non-echo
// duplicate is dropped or an echo exceeds maxEchoLineRepeats, the cue is
// re-deduped in strict mode (first occurrence only, no dialogue/exclamation
// exception).
//
// Pure spelling cues (only single-letter/numeric lines) are returned unchanged.
// If the cue has a real phrase (≥2 letters), consecutive noise runs longer than
// maxKeepSpellingNoiseLines are stripped before dedupe; shorter runs are kept.
func dedupeCueLines(text string) string {
	if text == "" {
		return text
	}
	raw := strings.Split(text, "\n")
	lines := make([]string, 0, len(raw))
	for _, line := range raw {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}

	if !hasPhraseLine(lines) {
		// Pure spelling / numeric noise: leave as-is, no dedupe.
		return strings.Join(lines, "\n")
	}
	lines = stripLongSpellingNoiseRuns(lines)
	if len(lines) == 0 {
		return ""
	}

	out, sawSpam := dedupeCueLinesPass(lines, true)
	if sawSpam {
		out, _ = dedupeCueLinesPass(lines, false)
	}
	return strings.Join(out, "\n")
}

func letterCount(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

func isSingleLetterLine(s string) bool {
	runes := []rune(s)
	return len(runes) == 1 && unicode.IsLetter(runes[0])
}

func isNumericLine(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func isSpellingNoiseLine(s string) bool {
	return isSingleLetterLine(s) || isNumericLine(s)
}

func hasPhraseLine(lines []string) bool {
	for _, line := range lines {
		if letterCount(line) >= 2 {
			return true
		}
	}
	return false
}

// stripLongSpellingNoiseRuns drops consecutive spelling-noise runs longer than
// maxKeepSpellingNoiseLines; shorter runs and non-noise lines are kept.
func stripLongSpellingNoiseRuns(lines []string) []string {
	out := make([]string, 0, len(lines))
	i := 0
	for i < len(lines) {
		if !isSpellingNoiseLine(lines[i]) {
			out = append(out, lines[i])
			i++
			continue
		}
		j := i + 1
		for j < len(lines) && isSpellingNoiseLine(lines[j]) {
			j++
		}
		if j-i <= maxKeepSpellingNoiseLines {
			out = append(out, lines[i:j]...)
		}
		i = j
	}
	return out
}

func dedupeCueLinesPass(lines []string, allowEchoes bool) (out []string, sawSpam bool) {
	out = make([]string, 0, len(lines))
	seen := make(map[string]struct{}, len(lines))
	echoCount := make(map[string]int, len(lines))
	for _, line := range lines {
		if allowEchoes && (isDialogueLine(line) || isExclamationLine(line)) {
			if echoCount[line] >= maxEchoLineRepeats {
				sawSpam = true
				continue
			}
			echoCount[line]++
			out = append(out, line)
			continue
		}
		if _, ok := seen[line]; ok {
			sawSpam = true
			continue
		}
		seen[line] = struct{}{}
		out = append(out, line)
	}
	return out, sawSpam
}
