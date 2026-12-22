package lang

import "strings"

const (
	Separator = "-"

	tagSpanishLatAm = "es-419"
)

// iso639_2To1 maps common ISO 639-2 bibliographic and terminologic codes to
// ISO 639-1 two-letter BCP-47 primary language subtags.
var iso639_2To1 = parseISO639Map(`
afr=af alb=sq sqi=sq amh=am ara=ar arm=hy hye=hy aze=az baq=eu eus=eu
bel=be ben=bn bos=bs bul=bg bur=my mya=my cat=ca chi=zh zho=zh cze=cs ces=cs
dan=da dut=nl nld=nl eng=en est=et fin=fi fre=fr fra=fr geo=ka kat=ka
ger=de deu=de glg=gl gre=el ell=el guj=gu heb=he hin=hi hrv=hr hun=hu
ice=is isl=is ind=id ita=it jpn=ja kan=kn kaz=kk khm=km kor=ko lav=lv
lit=lt mac=mk mkd=mk mal=ml mar=mr may=ms msa=ms mon=mn nob=nb nno=nn
nor=no pan=pa per=fa fas=fa pol=pl por=pt rum=ro ron=ro rus=ru sin=si
slo=sk slk=sk slv=sl spa=es srp=sr swa=sw swe=sv tam=ta tel=te tgl=tl
tha=th tur=tr ukr=uk urd=ur uzb=uz vie=vi wel=cy cym=cy
`)

func parseISO639Map(table string) map[string]string {
	entries := strings.Fields(table)
	m := make(map[string]string, len(entries))
	for _, entry := range entries {
		if k, v, ok := strings.Cut(entry, "="); ok {
			m[k] = v
		}
	}
	return m
}

// canonicalAliases maps common subtitle-ecosystem shorthand codes (lowercase)
// to canonical BCP-47 tags.
var canonicalAliases = map[string]string{
	"spl":      tagSpanishLatAm,
	"ea":       tagSpanishLatAm,
	"latam":    tagSpanishLatAm,
	"es-latam": tagSpanishLatAm,
	"pob":      "pt-BR",
}

// Normalize cleans and formats a language tag into short BCP-47 form
// (for example, "eng" -> "en", "spa" -> "es", "es_mx" -> "es-MX",
// "zh-hans-cn" -> "zh-Hans-CN") without collapsing regional variants or
// expanding ecosystem aliases.
func Normalize(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "_", Separator)
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", Separator)
	}
	s = strings.Trim(s, Separator)
	if s == "" {
		return ""
	}

	parts := strings.Split(s, Separator)
	primary := strings.ToLower(parts[0])
	if mapped, ok := iso639_2To1[primary]; ok {
		primary = mapped
	}
	parts[0] = primary

	for i := 1; i < len(parts); i++ {
		p := parts[i]
		switch {
		case isScriptSubtag(p):
			parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
		case isAlphaRegionSubtag(p):
			parts[i] = strings.ToUpper(p)
		default:
			parts[i] = strings.ToLower(p)
		}
	}

	return strings.Join(parts, Separator)
}

// Canonicalize normalizes a language tag and resolves subtitle aliases,
// wildcards, and Spanish regional variants into a canonical BCP-47 tag:
//   - Subtitle aliases: "spl", "ea", "latam", "es-latam" -> "es-419"; "pob" -> "pt-BR".
//   - Spanish: "es-ES" stays "es-ES", generic "es"/"spa" stays "es", and any other
//     regional Spanish tag or "es-*" (e.g. "es-MX", "es-AR", "es-LA", "es-419")
//     collapses to "es-419".
//   - Other wildcards: "<lang>-*" (e.g. "en-*", "pt-*") collapses to "<lang>".
func Canonicalize(raw string) string {
	norm := Normalize(raw)
	if norm == "" {
		return ""
	}

	if mapped, ok := canonicalAliases[strings.ToLower(norm)]; ok {
		return mapped
	}

	parts := strings.Split(norm, Separator)
	if len(parts) == 1 {
		return norm
	}

	if parts[0] == "es" {
		if region := findRegionOrWildcard(parts[1:]); region != "" {
			if region == "ES" {
				return "es-ES"
			}
			return tagSpanishLatAm
		}
		return norm
	}

	// Collapse trailing wildcards for non-Spanish languages (e.g. "en-*" -> "en").
	end := len(parts)
	for end > 1 && parts[end-1] == "*" {
		end--
	}
	return strings.Join(parts[:end], Separator)
}

// PrimarySubtag returns the primary language subtag before the first hyphen.
func PrimarySubtag(tag string) string {
	if idx := strings.IndexByte(tag, '-'); idx >= 0 {
		return tag[:idx]
	}
	return tag
}

// findRegionOrWildcard returns the first region subtag (2 ASCII letters or 3
// ASCII digits) or wildcard ("*") in subtags, skipping script subtags and
// stopping before private-use ("x") extensions.
func findRegionOrWildcard(subtags []string) string {
	for _, p := range subtags {
		if p == "x" {
			return ""
		}
		if p == "*" || isAlphaRegionSubtag(p) || isNumericRegionSubtag(p) {
			return p
		}
	}
	return ""
}

func isScriptSubtag(s string) bool {
	return len(s) == 4 && isASCIIAlpha(s)
}

func isAlphaRegionSubtag(s string) bool {
	return len(s) == 2 && isASCIIAlpha(s)
}

func isNumericRegionSubtag(s string) bool {
	return len(s) == 3 && isASCIIDigit(s)
}

func isASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			return false
		}
	}
	return len(s) > 0
}

func isASCIIDigit(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(s) > 0
}
