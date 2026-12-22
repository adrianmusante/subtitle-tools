package translate

import (
	"strings"

	"github.com/adrianmusante/subtitle-tools/internal/lang"
)

const (
	LanguageEnglish        = "English"
	LanguageEnglishUS      = "English (US)"
	LanguageEnglishUK      = "English (UK)"
	LanguageSpanishLatin   = "Spanish (Neutral Latin American)"
	LanguageSpanishSpain   = "Spanish (Spain)"
	LanguageSpanishNeutral = "Spanish (Neutral)"
)

const LanguageSeparator = lang.Separator

// languageLabels maps canonical lowercase BCP-47 tags to human-friendly prompt labels.
var languageLabels = map[string]string{
	"en":     LanguageEnglish,
	"en-us":  LanguageEnglishUS,
	"en-gb":  LanguageEnglishUK,
	"es":     LanguageSpanishNeutral,
	"es-es":  LanguageSpanishSpain,
	"es-419": LanguageSpanishLatin,
}

// normalizeTargetLanguage canonicalizes user input (BCP-47 tags, ISO 639-2 codes,
// subtitle aliases like "spl"/"ea", or wildcards like "es-*") and returns:
//   - tag: canonical language tag for traceability
//   - label: human-friendly variant for translation prompts, falling back to tag
func normalizeTargetLanguage(input string) (tag string, label string) {
	tag = lang.Canonicalize(input)
	if tag == "" {
		return "", ""
	}

	lower := strings.ToLower(tag)
	if label, ok := languageLabels[lower]; ok {
		return tag, label
	}

	if primary := lang.PrimarySubtag(lower); primary != lower {
		if label, ok := languageLabels[primary]; ok {
			return tag, label
		}
	}

	return tag, tag
}

func normalizeTargetLanguageLabel(input string) (label string) {
	_, label = normalizeTargetLanguage(input)
	if label == "" {
		label = input
	}
	return label
}
