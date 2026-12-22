package extract

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/adrianmusante/subtitle-tools/internal/mkv"
)

var (
	reHINameInsensitive = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(sdh|hearing[\s\-]+impaired|closed[\s\-]+captions?)(?:$|[^a-z0-9])`)
	reHINameUppercase   = regexp.MustCompile(`(?:^|[^A-Za-z0-9])(HI|CC)(?:$|[^A-Za-z0-9])`)
	reForcedName        = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])forced(?:$|[^a-z0-9])`)
)

// DetectHI reports whether a subtitle track is hearing-impaired (SDH/CC/HI),
// checking both Matroska's FlagHearingImpaired and common track title markers.
func DetectHI(t mkv.Track) bool {
	if t.FlagHearingImpaired {
		return true
	}
	name := strings.TrimSpace(t.Name)
	if name == "" {
		return false
	}
	return reHINameInsensitive.MatchString(name) || reHINameUppercase.MatchString(name)
}

// DetectForced reports whether a subtitle track is forced, checking both
// Matroska's FlagForced and explicit "Forced" markers in the track title.
func DetectForced(t mkv.Track) bool {
	if t.FlagForced {
		return true
	}
	name := strings.TrimSpace(t.Name)
	if name == "" {
		return false
	}
	return reForcedName.MatchString(name)
}

// PlanOutputPaths computes the output file path for each selected track.
//
// If outputPath is non-empty, it is used directly (caller ensures len(tracks) == 1).
// Otherwise, filenames follow <stem>.<lang>[.hi][.forced]<ext>, adding .track<N>
// (using the 0-based track ID) before <ext> only for tracks whose generated
// filenames collide.
func PlanOutputPaths(inputPath, outputDir, outputPath string, tracks []TrackInfo) []string {
	if outputPath != "" {
		return []string{outputPath}
	}

	dir := outputDir
	if dir == "" {
		dir = filepath.Dir(inputPath)
	}
	base := filepath.Base(inputPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))

	candidates := make([]string, len(tracks))
	counts := make(map[string]int, len(tracks))
	for i, tr := range tracks {
		name := buildBaseFilename(stem, tr, false)
		candidates[i] = name
		counts[strings.ToLower(name)]++
	}

	paths := make([]string, len(tracks))
	for i, tr := range tracks {
		name := candidates[i]
		if counts[strings.ToLower(name)] > 1 {
			name = buildBaseFilename(stem, tr, true)
		}
		paths[i] = filepath.Join(dir, name)
	}
	return paths
}

func buildBaseFilename(stem string, tr TrackInfo, includeTrackID bool) string {
	lang := tr.Language
	if lang == "" {
		lang = "und"
	}

	var b strings.Builder
	b.WriteString(stem)
	b.WriteByte('.')
	b.WriteString(lang)
	if tr.HI {
		b.WriteString(".hi")
	}
	if tr.Forced {
		b.WriteString(".forced")
	}
	if includeTrackID {
		fmt.Fprintf(&b, ".track%d", tr.ID)
	}
	b.WriteString(tr.Extension)
	return b.String()
}
