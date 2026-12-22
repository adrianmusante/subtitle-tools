package extract

import (
	"regexp"
	"strings"

	"github.com/adrianmusante/subtitle-tools/internal/lang"
	"github.com/adrianmusante/subtitle-tools/internal/mkv"
)

var (
	reLatAmName = regexp.MustCompile(`(?i)(?:^|[^a-z0-9áéíóúüñ])(latin(?:\s+americ(?:a|an))?|latino(?:am[eé]rica|american[oa])?|latam|hispanoam[eé]rica(?:n[oa])?|m[eé]xico|mexican[oa]?|argentin[ao]?|colombia(?:n[oa])?|chile(?:n[oa])?|419|spl|es[-_]419|es[-_]la|es[-_]mx|es[-_]ar|es[-_]cl|es[-_]co|es[-_]latam)(?:$|[^a-z0-9áéíóúüñ])`)
	reLatAmCode = regexp.MustCompile(`(?:^|[^A-Za-z0-9])(LA|LAS)(?:$|[^A-Za-z0-9])`)

	reSpainName = regexp.MustCompile(`(?i)(?:^|[^a-z0-9áéíóúüñ])(spain|espa[nñ]a|castilian|castellano|european|europeo|iberian|ib[eé]rico|peninsular|es[-_]es)(?:$|[^a-z0-9áéíóúüñ])`)
	reSpainTag  = regexp.MustCompile(`[\(\[\s\-_]ES[\)\]\s\-_]?$|[\(\[]ES[\)\]]`)
)

// NormalizeLangTag converts an ISO 639-2, BCP-47, or subtitle alias tag to a
// canonical short BCP-47 form (for example, "eng" -> "en", "spa" -> "es",
// "es_mx" -> "es-419", "spl" -> "es-419", "pob" -> "pt-BR").
func NormalizeLangTag(raw string) string {
	return lang.Canonicalize(raw)
}

// ResolveTrackLanguage resolves a Matroska track's language to a canonical
// short BCP-47 tag. It prefers LanguageIETF when present, falls back to
// Language, collapses Latin American Spanish variants to es-419, and infers
// es-419 or es-ES from Track.Name when the track only specifies generic Spanish.
func ResolveTrackLanguage(t mkv.Track) string {
	ietf := lang.Canonicalize(t.LanguageIETF)
	legacy := lang.Canonicalize(t.Language)

	tag := ietf
	if tag == "" || tag == "und" {
		tag = legacy
	} else if !strings.Contains(tag, lang.Separator) &&
		strings.Contains(legacy, lang.Separator) &&
		lang.PrimarySubtag(legacy) == tag {
		tag = legacy
	}
	if tag == "" {
		return "und"
	}

	if tag == "es" {
		if region := inferSpanishRegion(t.Name); region != "" {
			return region
		}
	}
	return tag
}

func inferSpanishRegion(trackName string) string {
	name := strings.TrimSpace(trackName)
	if name == "" {
		return ""
	}
	isLatAm := reLatAmName.MatchString(name) || reLatAmCode.MatchString(name)
	isSpain := reSpainName.MatchString(name) || reSpainTag.MatchString(name)

	if isLatAm && !isSpain {
		return "es-419"
	}
	if isSpain && !isLatAm {
		return "es-ES"
	}
	return ""
}

type trackLangMatcher struct {
	resolvedLower   string
	resolvedPrimary string
	rawLower        string
	ietfCanonLower  string
}

func newTrackLangMatcher(info TrackInfo) trackLangMatcher {
	resolvedLower := strings.ToLower(lang.Canonicalize(info.Language))
	return trackLangMatcher{
		resolvedLower:   resolvedLower,
		resolvedPrimary: lang.PrimarySubtag(resolvedLower),
		rawLower:        strings.ToLower(strings.TrimSpace(info.RawLanguage)),
		ietfCanonLower:  strings.ToLower(lang.Canonicalize(info.LanguageIETF)),
	}
}

func (m trackLangMatcher) matches(rawFilter string) bool {
	canon := strings.ToLower(lang.Canonicalize(rawFilter))
	if canon == "" {
		return false
	}
	if !strings.Contains(canon, lang.Separator) {
		return m.resolvedPrimary == canon || m.rawLower == strings.ToLower(strings.TrimSpace(rawFilter))
	}
	return matchesTagOrPrefix(m.resolvedLower, canon) || matchesTagOrPrefix(m.ietfCanonLower, canon)
}

func matchesTagOrPrefix(candidate, target string) bool {
	if candidate == "" {
		return false
	}
	return candidate == target || strings.HasPrefix(candidate, target+lang.Separator)
}

// MatchesLanguageFilter reports whether info matches any of the requested
// language filters. A primary-only filter (e.g. "es", "spa", "en", "en-*")
// matches any regional variant of that language. A regional filter (e.g.
// "es-419", "es-MX", "spl", "ea", "latam", "es-*", "es-ES", "pob", "pt-BR")
// matches only that canonical regional variant and does not match generic
// regionless tracks.
func MatchesLanguageFilter(info TrackInfo, filters []string) bool {
	if len(filters) == 0 {
		return true
	}
	matcher := newTrackLangMatcher(info)
	for _, f := range filters {
		if matcher.matches(f) {
			return true
		}
	}
	return false
}
