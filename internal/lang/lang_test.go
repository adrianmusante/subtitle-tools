package lang

import "testing"

func TestNormalize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want string
	}{
		{"eng", "en"},
		{"ENG", "en"},
		{"spa", "es"},
		{"fre", "fr"},
		{"fra", "fr"},
		{"ger", "de"},
		{"deu", "de"},
		{"jpn", "ja"},
		{"por", "pt"},
		{"es_419", "es-419"},
		{"  es_mx  ", "es-MX"},
		{"pt_br", "pt-BR"},
		{"zh-hans-cn", "zh-Hans-CN"},
		{"spa-es", "es-ES"},
		{"es--mx", "es-MX"},
		{"-en-us-", "en-US"},
		{"es-*", "es-*"},
		{"und", "und"},
		{"", ""},
		{"   ---   ", ""},
	}

	for _, tc := range tests {
		if got := Normalize(tc.in); got != tc.want {
			t.Errorf("Normalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCanonicalize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want string
	}{
		// Generic and ISO 639-2
		{"", ""},
		{"und", "und"},
		{"eng", "en"},
		{"en", "en"},
		{"spa", "es"},
		{"es", "es"},
		{"por", "pt"},

		// Spanish LatAm variants and aliases
		{"es-419", "es-419"},
		{"es_419", "es-419"},
		{"es-MX", "es-419"},
		{"  es_mx  ", "es-419"},
		{"ES-AR", "es-419"},
		{"es-CL", "es-419"},
		{"es-CO", "es-419"},
		{"es-US", "es-419"},
		{"es-LA", "es-419"},
		{"es-latam", "es-419"},
		{"es_LATAM", "es-419"},
		{"spa-mx", "es-419"},
		{"spa-419", "es-419"},
		{"es-Latn-MX", "es-419"},
		{"es-Latn-419", "es-419"},
		{"es-*", "es-419"},
		{"spa-*", "es-419"},
		{"spl", "es-419"},
		{"SPL", "es-419"},
		{"ea", "es-419"},
		{"EA", "es-419"},
		{"latam", "es-419"},
		{"LATAM", "es-419"},

		// Spanish Spain
		{"es-ES", "es-ES"},
		{"es_es", "es-ES"},
		{"spa-es", "es-ES"},
		{"es-Latn-ES", "es-ES"},

		// Spanish script-only (no region)
		{"es-Latn", "es-Latn"},

		// Portuguese alias and regional
		{"pob", "pt-BR"},
		{"POB", "pt-BR"},
		{"pt-BR", "pt-BR"},
		{"pt_br", "pt-BR"},
		{"pt-PT", "pt-PT"},
		{"pt-*", "pt"},

		// English and other languages
		{"en-US", "en-US"},
		{"en_gb", "en-GB"},
		{"en-AU", "en-AU"},
		{"en-*", "en"},
		{"eng-*", "en"},
		{"fr-CA", "fr-CA"},
		{"FR_ca", "fr-CA"},
		{"fr-*", "fr"},
		{"zh-hans-cn", "zh-Hans-CN"},
		{"zh-hans-*", "zh-Hans"},
	}

	for _, tc := range tests {
		if got := Canonicalize(tc.in); got != tc.want {
			t.Errorf("Canonicalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPrimarySubtag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want string
	}{
		{"es-419", "es"},
		{"en-US", "en"},
		{"zh-Hans-CN", "zh"},
		{"es", "es"},
		{"", ""},
	}

	for _, tc := range tests {
		if got := PrimarySubtag(tc.in); got != tc.want {
			t.Errorf("PrimarySubtag(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
