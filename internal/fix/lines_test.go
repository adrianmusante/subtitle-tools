package fix

import (
	"strings"
	"testing"
)

func TestLayoutSubtitleLines_balancedCases(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "case1 wrap balance",
			in:   "But she defeated the master swordsman of the older generation at only",
			want: "But she defeated the master swordsman\nof the older generation at only",
		},
		{
			name: "case2 merge balance",
			in:   "Por eso me gusta la lluvia, como si con ella viniera el olor del\ncielo.",
			want: "Por eso me gusta la lluvia, como si\ncon ella viniera el olor del cielo.",
		},
		{
			name: "case3 merge balance keep next sentence",
			in: "Tengo una condición por la cual no puedo abordar el tren en mañanas\n" +
				"lluviosas.\n" +
				"Lo que digas, rarito.",
			want: "Tengo una condición por la cual no puedo\n" +
				"abordar el tren en mañanas lluviosas.\n" +
				"Lo que digas, rarito.",
		},
		{
			name: "case4 wrap balance keep following sentence",
			in: "I thought it'd be great to make someone happy by doing something that\n" +
				"I like.",
			want: "I thought it'd be great to make\n" +
				"someone happy by doing something that\n" +
				"I like.",
		},
		{
			name: "case5 merge balance proper noun remainder",
			in: "I sure didn't think you'd last a\n" +
				"whole month at all!\n" +
				"Researcher at the Institute that\n" +
				"supervises and studies Alpha Omega.\n" +
				"Asaka Takatou's boss.\n" +
				"I love that stubbornness!",
			// Prefer-two only when the whole cue would be one line; the first
			// phrase merges into a single fitting line and stays that way.
			want: "I sure didn't think you'd last a whole month at all!\n" +
				"Researcher at the Institute\n" +
				"that supervises and studies Alpha Omega.\n" +
				"Asaka Takatou's boss.\n" +
				"I love that stubbornness!",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := layoutSubtitleLines(tt.in, DefaultMaxLineLength, false)
			if got != tt.want {
				t.Fatalf("layoutSubtitleLines()\ngot:\n%s\nwant:\n%s", got, tt.want)
			}
			for _, line := range strings.Split(got, "\n") {
				if runeLen(line) > DefaultMaxLineLength {
					t.Fatalf("line exceeds maxLen: %q (%d)", line, runeLen(line))
				}
			}
		})
	}
}

func TestLayoutSubtitleLines_runeLen(t *testing.T) {
	const maxLen = 4
	got := layoutSubtitleLines("éééé xx", maxLen, false)
	for _, line := range strings.Split(got, "\n") {
		if runeLen(line) > maxLen {
			t.Fatalf("line exceeds maxLen in runes: %q (%d runes)", line, runeLen(line))
		}
	}
}

func TestLayoutSubtitleLines_skipMerge(t *testing.T) {
	input := "Hello there friend\nand also these extra words"
	const maxLen = 80

	merged := layoutSubtitleLines(input, maxLen, false)
	if strings.Contains(merged, "\n") {
		t.Fatalf("expected merge when skipMerge=false, got %q", merged)
	}

	skipped := layoutSubtitleLines(input, maxLen, true)
	if !strings.Contains(skipped, "\n") {
		t.Fatalf("expected skipMerge to keep lines separate, got %q", skipped)
	}
}

func TestLayoutSubtitleLines_properNounContinuation(t *testing.T) {
	const maxLen = DefaultMaxLineLength

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "es glue de + Tokio",
			in: "mejor conocido como Digihuevo, continua flotando sobre la\n" +
				"torre de\n" +
				"Tokio",
			want: "mejor conocido como Digihuevo, continua\n" +
				"flotando sobre la torre de Tokio",
		},
		{
			name: "es glue el + Comandante stays before Yamato",
			in: "Aunque... Sólo le he visto unas pocas veces, pero el\n" +
				"Comandante\n" +
				"Yamato es realmente un hombre extraño.",
			want: "Aunque... Sólo le he visto unas\n" +
				"pocas veces, pero el Comandante\n" +
				"Yamato es realmente un hombre extraño.",
		},
		{
			name: "es glue toda + Eurasia",
			in: "Después de todo, ha habido una tormenta de separatismos por\n" +
				"toda\n" +
				"Eurasia emulando su independencia.",
			want: "Después de todo, ha habido\n" +
				"una tormenta de separatismos\n" +
				"por toda Eurasia emulando su independencia.",
		},
		{
			name: "es glue la + Federación stays before Euroasiática",
			in: "¡Atención! ¡Libertad, se acerca a territorio de la\n" +
				"Federación\n" +
				"Euroasiática!",
			want: "¡Atención! ¡Libertad, se acerca\n" +
				"a territorio de la Federación\n" +
				"Euroasiática!",
		},
		{
			name: "en glue of + Tokyo",
			in: "still floating over the tower of\n" +
				"Tokyo",
			want: "still floating over the tower of Tokyo",
		},
		{
			name: "en glue the + Commander stays before Yamato",
			in: "Although... I've only seen him a few times, but the\n" +
				"Commander\n" +
				"Yamato is truly a strange man.",
			want: "Although... I've only seen him\n" +
				"a few times, but the Commander\n" +
				"Yamato is truly a strange man.",
		},
		{
			name: "es negative separate capitalized sentences",
			in:   "Voy a casa ahora mismo\nDespués de todo no importa",
			want: "Voy a casa ahora mismo\nDespués de todo no importa",
		},
		{
			name: "en negative separate capitalized sentences",
			in:   "I am going home right now\nTomorrow we leave early",
			want: "I am going home right now\nTomorrow we leave early",
		},
		{
			name: "no merge after sentence end",
			in:   "Esto termina aquí.\nTokio es lejos.",
			want: "Esto termina aquí.\nTokio es lejos.",
		},
		{
			name: "no merge title with credit line",
			in: "Rashomon\n" +
				"Por Akutagawa Ryuunosuke",
			want: "Rashomon\n" +
				"Por Akutagawa Ryuunosuke",
		},
		{
			name: "no merge repeated labels",
			in: "To:\n" +
				"Manager\n" +
				"Manager\n" +
				"Manager",
			want: "To:\n" +
				"Manager\n" +
				"Manager\n" +
				"Manager",
		},
		{
			name: "no merge on-screen name list",
			in: "Mami\n" +
				"Mihochi\n" +
				"Akira\n" +
				"People who liked this post\n" +
				"Akira\n" +
				"Haruka",
			want: "Mami\n" +
				"Mihochi\n" +
				"Akira\n" +
				"People who liked this post\n" +
				"Akira\n" +
				"Haruka",
		},
		{
			name: "no merge capitalized orphan with following sentence",
			in: "Fundación/Federación Euroasiática Línea de Demarcación\n" +
				"Militar\n" +
				"Pero lo mismo ocurre con Compass.",
			want: "Fundación/Federación Euroasiática Línea de Demarcación\n" +
				"Militar\n" +
				"Pero lo mismo ocurre con Compass.",
		},
		{
			name: "no merge dialogue dash",
			in:   "torre de\n- Tokio responde",
			want: "torre de\n- Tokio responde",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := layoutSubtitleLines(tt.in, maxLen, false)
			if got != tt.want {
				t.Fatalf("layoutSubtitleLines()\ngot:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestLayoutSubtitleLines_splitAtSentenceEndOnOverflow(t *testing.T) {
	in := "Una sociedad en la que todo el mundo es necesario para\n" +
		"alguien. Si\n" +
		"podemos presentar una sociedad justa e igualitaria..."
	// Remnant after sentence peel fits on one line; prefer-two does not apply
	// because the cue already has multiple lines.
	want := "Una sociedad en la que todo el mundo\n" +
		"es necesario para alguien.\n" +
		"Si podemos presentar una sociedad justa e igualitaria..."
	got := layoutSubtitleLines(in, DefaultMaxLineLength, false)
	if got != want {
		t.Fatalf("layoutSubtitleLines()\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestSplitAfterLastSentenceEnd(t *testing.T) {
	before, after, ok := splitAfterLastSentenceEnd("alguien. Si")
	if !ok || before != "alguien." || after != "Si" {
		t.Fatalf("got ok=%v before=%q after=%q", ok, before, after)
	}
	if _, _, ok := splitAfterLastSentenceEnd("sin punto final"); ok {
		t.Fatalf("expected no split without sentence end")
	}
	if _, _, ok := splitAfterLastSentenceEnd("solo final."); ok {
		t.Fatalf("expected no split when nothing follows the sentence end")
	}
	before, after, ok = splitAfterLastSentenceEnd("One. Two. Three more")
	if !ok || before != "One. Two." || after != "Three more" {
		t.Fatalf("got ok=%v before=%q after=%q", ok, before, after)
	}
	if _, _, ok := splitAfterLastSentenceEnd("Esta cosa tiene 10.000 sensores"); ok {
		t.Fatalf("expected no split on thousands separator in 10.000")
	}
	if _, _, ok := splitAfterLastSentenceEnd("cuesta 3.14 euros mas"); ok {
		t.Fatalf("expected no split on decimal 3.14")
	}
	before, after, ok = splitAfterLastSentenceEnd("Son 10.000. Mas tarde")
	if !ok || before != "Son 10.000." || after != "Mas tarde" {
		t.Fatalf("got ok=%v before=%q after=%q", ok, before, after)
	}
	// Internal dots only (no '.' followed by space): must not split.
	if _, _, ok := splitAfterLastSentenceEnd("viaja a EE.UU pronto"); ok {
		t.Fatalf("expected no split on internal dots in EE.UU")
	}
	if _, _, ok := splitAfterLastSentenceEnd("viene de U.S.A hoy"); ok {
		t.Fatalf("expected no split on internal dots in U.S.A")
	}
	// Sentence-ending '.' after initialism (space then more text).
	before, after, ok = splitAfterLastSentenceEnd("Llegó de EE.UU. Luego salió")
	if !ok || before != "Llegó de EE.UU." || after != "Luego salió" {
		t.Fatalf("got ok=%v before=%q after=%q", ok, before, after)
	}
}

func TestLayoutSubtitleLines_numericThousandsSeparator(t *testing.T) {
	in := "Esta cosa tiene 10.000 sensores\n" +
		"y no puedes decirme qué pasa."
	want := "Esta cosa tiene 10.000 sensores\n" +
		"y no puedes decirme qué pasa."
	got := layoutSubtitleLines(in, DefaultMaxLineLength, false)
	if got != want {
		t.Fatalf("layoutSubtitleLines()\ngot:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(got, "10.\n000") {
		t.Fatalf("number 10.000 was split across lines:\n%s", got)
	}
}

func TestLayoutSubtitleLines_partialFillAfterSentenceSplit(t *testing.T) {
	in := "El Arcángel estaba caliente hacia abajo. Y las\n" +
		"probabilidades de\n" +
		"supervivencia de la tripulación son bastante terribles."
	got := layoutSubtitleLines(in, DefaultMaxLineLength, false)
	lines := strings.Split(got, "\n")
	if len(lines) < 2 {
		t.Fatalf("expected multiple lines, got %q", got)
	}
	if lines[0] != "El Arcángel estaba caliente hacia abajo." {
		t.Fatalf("expected sentence split on first line, got:\n%s", got)
	}
	for _, line := range lines {
		if runeLen(line) > DefaultMaxLineLength {
			t.Fatalf("line exceeds maxLen: %q (%d)", line, runeLen(line))
		}
	}
	joined := strings.Join(lines[1:], " ")
	if !strings.Contains(joined, "Y las probabilidades") || !strings.Contains(joined, "bastante terribles.") {
		t.Fatalf("expected remaining sentence words preserved, got:\n%s", got)
	}
}

func TestLayoutSubtitleLines_partialFillGlueOrphan(t *testing.T) {
	in := "Las imágenes de satélite también muestran un aumento\n" +
		"repentino del\n" +
		"movimiento de personas y objetos cerca del muelle."
	got := layoutSubtitleLines(in, DefaultMaxLineLength, false)
	if !strings.Contains(got, "repentino del") {
		t.Fatalf("expected glue 'del' to stay with following words, got:\n%s", got)
	}
	for _, line := range strings.Split(got, "\n") {
		if runeLen(line) > DefaultMaxLineLength {
			t.Fatalf("line exceeds maxLen: %q (%d)", line, runeLen(line))
		}
	}
	flat := strings.Join(strings.Fields(got), " ")
	wantFlat := "Las imágenes de satélite también muestran un aumento repentino del movimiento de personas y objetos cerca del muelle."
	if flat != wantFlat {
		t.Fatalf("words changed:\ngot:  %s\nwant: %s", flat, wantFlat)
	}
}

func TestSplitBalancedWords(t *testing.T) {
	words := strings.Fields("But she defeated the master swordsman of the older generation at only")
	got := splitBalancedWords(words, DefaultMaxLineLength)
	if len(got) != 2 {
		t.Fatalf("expected 2 lines, got %v", got)
	}
	diff := absInt(runeLen(got[0]) - runeLen(got[1]))
	if diff > 15 {
		t.Fatalf("expected balanced lines, got diff=%d lines=%v", diff, got)
	}
}

func TestSplitBalancedWords_preferTwoWhenFitsButLong(t *testing.T) {
	// Two short lines merge into one long line (>40, ≤60): prefer-two splits it.
	in := "Sin embargo, sus relaciones\ncon Eurasia no son tan buenas."
	got := layoutSubtitleLines(in, DefaultMaxLineLength, false)
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d:\n%s", len(lines), got)
	}
	for _, line := range lines {
		if runeLen(line) > DefaultMaxLineLength {
			t.Fatalf("line exceeds maxLen: %q", line)
		}
		if len(strings.Fields(line)) < minWordsPerPreferTwoLine {
			t.Fatalf("expected >= %d words per line, got %q", minWordsPerPreferTwoLine, line)
		}
	}
	flat := strings.Join(strings.Fields(got), " ")
	wantFlat := "Sin embargo, sus relaciones con Eurasia no son tan buenas."
	if flat != wantFlat {
		t.Fatalf("words changed:\ngot:  %s\nwant: %s", flat, wantFlat)
	}
}

func TestLayoutSubtitleLines_preferTwoSingleSourceCue(t *testing.T) {
	// Whole cue is one long-but-fitting line: prefer-two applies.
	in := "Sin embargo, sus relaciones con Eurasia no son tan buenas."
	got := layoutSubtitleLines(in, DefaultMaxLineLength, false)
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("expected prefer-two on single-source cue, got %d:\n%s", len(lines), got)
	}
}

func TestLayoutSubtitleLines_noPreferTwoOnUntouchedMultiCueLine(t *testing.T) {
	// First line is long enough for prefer-two (>40) but was not merged; leave it.
	in := "The train for platform 2 is now arriving.\nYou'd better head home. It's cold."
	want := in
	got := layoutSubtitleLines(in, DefaultMaxLineLength, false)
	if got != want {
		t.Fatalf("layoutSubtitleLines()\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestSplitBalancedWords_keepSingleWhenUnderThreshold(t *testing.T) {
	// 38 runes < preferTwoMin (40): stay on one line.
	in := "still floating over the tower of\nTokyo"
	got := layoutSubtitleLines(in, DefaultMaxLineLength, false)
	if strings.Contains(got, "\n") {
		t.Fatalf("expected single line under threshold, got %q", got)
	}
}

func TestSplitBalancedWords_keepSingleWhenSecondLineTooShort(t *testing.T) {
	// Fits under max and is long enough, but any 2-line split leaves a short side.
	words := strings.Fields("abcdefghij klmnopqrst uvwxyzabc defghijklm")
	// Force a phrase that is long in runes but only 4 words total → cannot satisfy 3+3.
	joined := joinWords(words)
	if wordsRuneLen(words) <= DefaultMaxLineLength*2/3 {
		t.Skipf("fixture too short for prefer-two threshold: %d", wordsRuneLen(words))
	}
	if wordsRuneLen(words) > DefaultMaxLineLength {
		t.Skipf("fixture exceeds maxLineLen: %d", wordsRuneLen(words))
	}
	got := splitBalancedWords(words, DefaultMaxLineLength)
	if len(got) != 1 || got[0] != joined {
		t.Fatalf("expected single line when cannot meet min words, got %v", got)
	}
}

func TestLayoutSubtitleLines_overflowRemnantNotPreferTwo(t *testing.T) {
	// Two valid lines that join past maxLineLen: leave them (idempotent).
	// Must not re-merge/overflow into a different split or a 3rd line.
	in := "On the day akari and I were to meet\nthe rain turned to snow in the afternoon."
	want := "On the day akari and I were to meet\nthe rain turned to snow in the afternoon."
	got := layoutSubtitleLines(in, DefaultMaxLineLength, false)
	if got != want {
		t.Fatalf("layoutSubtitleLines()\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestLayoutSubtitleLines_idempotentAlreadyWrapped(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{
			name: "mr abbreviation wrap",
			in: "(Mr. Hero, Dark Lord)\n" +
				"(I should marry Mr. Hero after he saves the world, shouldn't I?)",
		},
		{
			name: "exclamation mid cue",
			in: "¡Alto y claro! ¿Estás preparado\n" +
				"para recibir los datos de la conciencia?",
		},
		{
			name: "ellipsis mid cue",
			in: "Y de todos modos... últimamente he\n" +
				"perdido el contacto con un número de",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			first := layoutSubtitleLines(tt.in, DefaultMaxLineLength, false)
			second := layoutSubtitleLines(first, DefaultMaxLineLength, false)
			if second != first {
				t.Fatalf("not idempotent\n1st:\n%s\n2nd:\n%s", first, second)
			}
			for _, line := range strings.Split(first, "\n") {
				if runeLen(line) > DefaultMaxLineLength {
					t.Fatalf("line exceeds maxLen: %q (%d)", line, runeLen(line))
				}
			}
		})
	}
}

func TestLayoutSubtitleLines_preferTwoIdempotent(t *testing.T) {
	in := "Sin embargo, sus relaciones con Eurasia no son tan buenas."
	first := layoutSubtitleLines(in, DefaultMaxLineLength, false)
	second := layoutSubtitleLines(first, DefaultMaxLineLength, false)
	if second != first {
		t.Fatalf("prefer-two not idempotent\n1st:\n%s\n2nd:\n%s", first, second)
	}
	if len(strings.Split(first, "\n")) != 2 {
		t.Fatalf("expected 2 lines after prefer-two, got:\n%s", first)
	}
}

func TestLayoutSubtitleLines_rebalanceUnbalancedTwoLines(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "orphan last word",
			in: "Ni a nosotros. Sobre todo cuando se incurre en sospechas tan\n" +
				"infundadas.",
			want: "Ni a nosotros. Sobre todo cuando se\n" +
				"incurre en sospechas tan infundadas.",
		},
		{
			name: "short second line after question",
			in: "Están muy por detrás del ejército euroasiático. ¿Qué están\n" +
				"haciendo allí...?",
			want: "Están muy por detrás del ejército\n" +
				"euroasiático. ¿Qué están haciendo allí...?",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := layoutSubtitleLines(tt.in, DefaultMaxLineLength, false)
			if got != tt.want {
				t.Fatalf("layoutSubtitleLines()\ngot:\n%s\nwant:\n%s", got, tt.want)
			}
			second := layoutSubtitleLines(got, DefaultMaxLineLength, false)
			if second != got {
				t.Fatalf("not idempotent\n1st:\n%s\n2nd:\n%s", got, second)
			}
			if len(strings.Split(got, "\n")) != 2 {
				t.Fatalf("expected exactly 2 lines, got %d:\n%s", len(strings.Split(got, "\n")), got)
			}
		})
	}
}

func TestRebalanceFewLines_keepWhenWouldNeedThree(t *testing.T) {
	// Both sides fit under a larger display width, but under max=9 the three
	// words need three lines — keep the unbalanced original.
	in := []string{"aaaaa bbbbb", "ccccc"}
	const maxLen = 9
	got := rebalanceFewLines(in, maxLen, true)
	if len(got) != 2 || got[0] != in[0] || got[1] != in[1] {
		t.Fatalf("expected original lines preserved, got %v", got)
	}
}

func TestRebalanceFewLines_noMergeSeparateSentences(t *testing.T) {
	in := []string{"Voy a casa ahora mismo", "Después de todo no importa"}
	got := rebalanceFewLines(in, DefaultMaxLineLength, true)
	if len(got) != 2 || got[0] != in[0] || got[1] != in[1] {
		t.Fatalf("expected no merge across sentences, got %v", got)
	}
}

func TestRebalanceFewLines_skipMergeDoesNotJoin(t *testing.T) {
	in := []string{"Hello there friend", "and also these extra words"}
	got := rebalanceFewLines(in, 80, false)
	if len(got) != 2 || got[0] != in[0] || got[1] != in[1] {
		t.Fatalf("expected skipMerge to keep lines separate, got %v", got)
	}
}
