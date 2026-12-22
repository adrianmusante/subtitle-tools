package extract

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adrianmusante/subtitle-tools/internal/ass"
	"github.com/adrianmusante/subtitle-tools/internal/convert"
	"github.com/adrianmusante/subtitle-tools/internal/mkv"
)

func TestNormalizeLangTag(t *testing.T) {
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
		{"es_419", "es-419"},
		{"es-mx", "es-419"},
		{"es-AR", "es-419"},
		{"es-LA", "es-419"},
		{"es-*", "es-419"},
		{"spl", "es-419"},
		{"ea", "es-419"},
		{"latam", "es-419"},
		{"es-latam", "es-419"},
		{"pob", "pt-BR"},
		{"pt_br", "pt-BR"},
		{"en-*", "en"},
		{"zh-hans-cn", "zh-Hans-CN"},
		{"spa-es", "es-ES"},
		{"und", "und"},
		{"", ""},
	}
	for _, tc := range tests {
		if got := NormalizeLangTag(tc.in); got != tc.want {
			t.Errorf("NormalizeLangTag(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestResolveTrackLanguage_SpanishRegionalInference(t *testing.T) {
	tests := []struct {
		name  string
		track mkv.Track
		want  string
	}{
		{
			name:  "IETF es-419 wins over generic spa",
			track: mkv.Track{Language: "spa", LanguageIETF: "es-419", Name: "Spanish"},
			want:  "es-419",
		},
		{
			name:  "IETF es-MX canonicalizes to es-419",
			track: mkv.Track{Language: "spa", LanguageIETF: "es-MX", Name: "Español"},
			want:  "es-419",
		},
		{
			name:  "IETF es-AR canonicalizes to es-419",
			track: mkv.Track{Language: "spa", LanguageIETF: "es-AR", Name: "Español"},
			want:  "es-419",
		},
		{
			name:  "IETF es-LA canonicalizes to es-419",
			track: mkv.Track{Language: "spa", LanguageIETF: "es-LA", Name: "Spanish"},
			want:  "es-419",
		},
		{
			name:  "IETF es-ES preserved",
			track: mkv.Track{Language: "spa", LanguageIETF: "es-ES", Name: "Spanish"},
			want:  "es-ES",
		},
		{
			name:  "Legacy spl alias resolves to es-419",
			track: mkv.Track{Language: "spl", Name: "Spanish"},
			want:  "es-419",
		},
		{
			name:  "Specific legacy spl wins over generic IETF es",
			track: mkv.Track{Language: "spl", LanguageIETF: "es", Name: "Spanish"},
			want:  "es-419",
		},
		{
			name:  "Legacy pob alias resolves to pt-BR",
			track: mkv.Track{Language: "pob", Name: "Portuguese"},
			want:  "pt-BR",
		},
		{
			name:  "Generic spa with Latin America name",
			track: mkv.Track{Language: "spa", Name: "Spanish (Latin America)"},
			want:  "es-419",
		},
		{
			name:  "Generic spa with Latinoamericana name",
			track: mkv.Track{Language: "spa", Name: "Versión Latinoamericana"},
			want:  "es-419",
		},
		{
			name:  "Generic spa with LatAm name",
			track: mkv.Track{Language: "spa", Name: "Español LatAm"},
			want:  "es-419",
		},
		{
			name:  "Generic spa with uppercase LA marker",
			track: mkv.Track{Language: "spa", Name: "Spanish (LA)"},
			want:  "es-419",
		},
		{
			name:  "Generic spa with uppercase LAS marker",
			track: mkv.Track{Language: "spa", Name: "Spanish (LAS)"},
			want:  "es-419",
		},
		{
			name:  "Generic spa with 419 marker",
			track: mkv.Track{Language: "spa", Name: "Spanish (419)"},
			want:  "es-419",
		},
		{
			name:  "Generic spa with SPL marker",
			track: mkv.Track{Language: "spa", Name: "Spanish [SPL]"},
			want:  "es-419",
		},
		{
			name:  "Generic spa with Argentina name",
			track: mkv.Track{Language: "spa", Name: "Español (Argentina)"},
			want:  "es-419",
		},
		{
			name:  "Generic spa with Colombia name",
			track: mkv.Track{Language: "spa", Name: "Español Colombia"},
			want:  "es-419",
		},
		{
			name:  "Generic spa with Chile name",
			track: mkv.Track{Language: "spa", Name: "Español de Chile"},
			want:  "es-419",
		},
		{
			name:  "Lowercase la article must not trigger LatAm",
			track: mkv.Track{Language: "spa", Name: "La versión completa"},
			want:  "es",
		},
		{
			name:  "Lowercase las article must not trigger LatAm",
			track: mkv.Track{Language: "spa", Name: "Las aventuras"},
			want:  "es",
		},
		{
			name:  "Generic spa with Spain name",
			track: mkv.Track{Language: "spa", Name: "Spanish (Spain)"},
			want:  "es-ES",
		},
		{
			name:  "Generic spa with Castellano name",
			track: mkv.Track{Language: "spa", Name: "Castellano"},
			want:  "es-ES",
		},
		{
			name:  "Generic spa with European name",
			track: mkv.Track{Language: "spa", Name: "European Spanish"},
			want:  "es-ES",
		},
		{
			name:  "Generic spa with parenthesized ES",
			track: mkv.Track{Language: "spa", Name: "Spanish (ES)"},
			want:  "es-ES",
		},
		{
			name:  "Ambiguous name mentioning both stays es",
			track: mkv.Track{Language: "spa", Name: "Spain / Latin America"},
			want:  "es",
		},
		{
			name:  "Generic spa with no regional clue stays es",
			track: mkv.Track{Language: "spa", Name: "Full Dialogue"},
			want:  "es",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolveTrackLanguage(tc.track); got != tc.want {
				t.Errorf("ResolveTrackLanguage(%+v) = %q, want %q", tc.track, got, tc.want)
			}
		})
	}
}

func assertFilterMatch(t *testing.T, tr TrackInfo, filters []string, want bool) {
	t.Helper()
	for _, f := range filters {
		if got := MatchesLanguageFilter(tr, []string{f}); got != want {
			t.Errorf("MatchesLanguageFilter(%+v, [%q]) = %v, want %v", tr, f, got, want)
		}
	}
}

func TestMatchesLanguageFilter(t *testing.T) {
	esGeneric := TrackInfo{Language: "es", RawLanguage: "spa"}
	esLatAm := TrackInfo{Language: "es-419", RawLanguage: "spa"}
	esSpain := TrackInfo{Language: "es-ES", RawLanguage: "spa"}
	esMX := TrackInfo{Language: "es-419", RawLanguage: "spa", LanguageIETF: "es-MX"}
	enGeneric := TrackInfo{Language: "en", RawLanguage: "eng"}
	enUS := TrackInfo{Language: "en-US", RawLanguage: "eng", LanguageIETF: "en-US"}
	ptBR := TrackInfo{Language: "pt-BR", RawLanguage: "por", LanguageIETF: "pt-BR"}
	ptGeneric := TrackInfo{Language: "pt", RawLanguage: "por"}

	latAmFilters := []string{"es-419", "es_419", "es-MX", "es-AR", "es-LA", "es-latam", "latam", "spl", "ea", "es-*"}

	cases := []struct {
		tracks  []TrackInfo
		filters []string
		want    bool
	}{
		// Base language matches all regional variants.
		{[]TrackInfo{esGeneric, esLatAm, esSpain, esMX}, []string{"es", "spa"}, true},

		// All LatAm aliases and regional tags match LatAm tracks only.
		{[]TrackInfo{esLatAm, esMX}, latAmFilters, true},
		{[]TrackInfo{esSpain, esGeneric}, latAmFilters, false},

		// Spain filter matches only es-ES.
		{[]TrackInfo{esSpain}, []string{"es-ES", "spa-es"}, true},
		{[]TrackInfo{esLatAm, esGeneric}, []string{"es-ES"}, false},

		// English wildcards and strict regional matching.
		{[]TrackInfo{enGeneric, enUS}, []string{"en-*"}, true},
		{[]TrackInfo{enUS}, []string{"en-US"}, true},
		{[]TrackInfo{enGeneric}, []string{"en-US", "es"}, false},

		// Portuguese alias and strict regional matching.
		{[]TrackInfo{ptBR}, []string{"pob", "pt-BR", "pt-*"}, true},
		{[]TrackInfo{ptGeneric}, []string{"pob", "pt-BR"}, false},
	}

	for _, tc := range cases {
		for _, tr := range tc.tracks {
			assertFilterMatch(t, tr, tc.filters, tc.want)
		}
	}
}

func TestDetectFlags(t *testing.T) {
	if !DetectHI(mkv.Track{FlagHearingImpaired: true}) {
		t.Error("expected FlagHearingImpaired to detect HI")
	}
	if !DetectHI(mkv.Track{Name: "English (SDH)"}) {
		t.Error("expected SDH name to detect HI")
	}
	if !DetectHI(mkv.Track{Name: "English [HI]"}) {
		t.Error("expected uppercase [HI] to detect HI")
	}
	if !DetectHI(mkv.Track{Name: "English CC"}) {
		t.Error("expected uppercase CC to detect HI")
	}
	if DetectHI(mkv.Track{Name: "Hindi"}) {
		t.Error("Hindi must not trigger HI detection")
	}
	if !DetectForced(mkv.Track{FlagForced: true}) {
		t.Error("expected FlagForced to detect forced")
	}
	if !DetectForced(mkv.Track{Name: "Spanish (Forced)"}) {
		t.Error("expected Forced name to detect forced")
	}
}

func TestPlanOutputPaths_NamingAndCollisionDisambiguation(t *testing.T) {
	tracks := []TrackInfo{
		{ID: 2, Number: 3, Language: "en", Extension: ".ass"},
		{ID: 3, Number: 4, Language: "en", Extension: ".ass"},
		{ID: 4, Number: 5, Language: "en", HI: true, Forced: true, Extension: ".srt"},
		{ID: 5, Number: 6, Language: "es-419", Extension: ".srt"},
		{ID: 6, Number: 7, Language: "es-ES", Forced: true, Extension: ".srt"},
	}

	got := PlanOutputPaths("/media/Show - S01E01.mkv", "", "", tracks)
	want := []string{
		filepath.Join("/media", "Show - S01E01.en.track2.ass"),
		filepath.Join("/media", "Show - S01E01.en.track3.ass"),
		filepath.Join("/media", "Show - S01E01.en.hi.forced.srt"),
		filepath.Join("/media", "Show - S01E01.es-419.srt"),
		filepath.Join("/media", "Show - S01E01.es-ES.forced.srt"),
	}
	if len(got) != len(want) {
		t.Fatalf("len(got)=%d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("path[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// --- Minimal MKV generator for integration tests ---

func testEBMLIDBytes(id uint64) []byte {
	switch {
	case id <= 0xFF:
		return []byte{byte(id)}
	case id <= 0xFFFF:
		return []byte{byte(id >> 8), byte(id)}
	case id <= 0xFFFFFF:
		return []byte{byte(id >> 16), byte(id >> 8), byte(id)}
	default:
		return []byte{byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)}
	}
}

func testEBMLSizeVINT(size uint64) []byte {
	switch {
	case size < (1<<7)-1:
		return []byte{byte(size) | 0x80}
	case size < (1<<14)-1:
		return []byte{byte(size>>8) | 0x40, byte(size)}
	default:
		return []byte{byte(size>>16) | 0x20, byte(size >> 8), byte(size)}
	}
}

func testEBMLElem(id uint64, payload []byte) []byte {
	var b bytes.Buffer
	b.Write(testEBMLIDBytes(id))
	b.Write(testEBMLSizeVINT(uint64(len(payload))))
	b.Write(payload)
	return b.Bytes()
}

func testEBMLUint(id uint64, v uint64) []byte {
	if v == 0 {
		return testEBMLElem(id, []byte{0})
	}
	var raw [8]byte
	binary.BigEndian.PutUint64(raw[:], v)
	s := 0
	for s < 7 && raw[s] == 0 {
		s++
	}
	return testEBMLElem(id, raw[s:])
}

func testEBMLString(id uint64, s string) []byte {
	return testEBMLElem(id, []byte(s))
}

func testEBMLJoin(parts ...[]byte) []byte {
	var b bytes.Buffer
	for _, p := range parts {
		b.Write(p)
	}
	return b.Bytes()
}

func testEBMLBlockGroup(trackNum uint64, relTS int16, dur uint64, data []byte) []byte {
	var blk bytes.Buffer
	blk.Write(testEBMLSizeVINT(trackNum))
	var ts [2]byte
	binary.BigEndian.PutUint16(ts[:], uint16(relTS))
	blk.Write(ts[:])
	blk.WriteByte(0)
	blk.Write(data)
	return testEBMLElem(0xA0, testEBMLJoin(testEBMLElem(0xA1, blk.Bytes()), testEBMLUint(0x9B, dur)))
}

func buildTestMKV(t *testing.T) []byte {
	t.Helper()

	assHeader := "[Script Info]\nScriptType: v4.00+\n\n[V4+ Styles]\nFormat: Name, Fontname\nStyle: Main,Arial\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"

	tracks := testEBMLElem(0x1654AE6B, testEBMLJoin(
		// Track 1: Video
		testEBMLElem(0xAE, testEBMLJoin(testEBMLUint(0xD7, 1), testEBMLUint(0x73C5, 101), testEBMLUint(0x83, mkv.TrackTypeVideo), testEBMLString(0x86, "V_MPEG4/ISO/AVC"))),
		// Track 2: English ASS
		testEBMLElem(0xAE, testEBMLJoin(
			testEBMLUint(0xD7, 2), testEBMLUint(0x73C5, 102), testEBMLUint(0x83, mkv.TrackTypeSubtitle),
			testEBMLString(0x22B59C, "eng"), testEBMLString(0x86, mkv.CodecASS), testEBMLElem(0x63A2, []byte(assHeader)),
			testEBMLString(0x536E, "Full Dialogue"),
		)),
		// Track 3: Spanish LatAm SRT
		testEBMLElem(0xAE, testEBMLJoin(
			testEBMLUint(0xD7, 3), testEBMLUint(0x73C5, 103), testEBMLUint(0x83, mkv.TrackTypeSubtitle),
			testEBMLUint(0x88, 0), testEBMLString(0x22B59C, "spa"), testEBMLString(0x86, mkv.CodecSRT),
			testEBMLString(0x536E, "Spanish (Latin America)"),
		)),
		// Track 4: Spanish Spain SRT (Forced)
		testEBMLElem(0xAE, testEBMLJoin(
			testEBMLUint(0xD7, 4), testEBMLUint(0x73C5, 104), testEBMLUint(0x83, mkv.TrackTypeSubtitle),
			testEBMLUint(0x88, 0), testEBMLUint(0x55AA, 1), testEBMLString(0x22B59C, "spa"), testEBMLString(0x86, mkv.CodecSRT),
			testEBMLString(0x536E, "Castellano"),
		)),
		// Track 5: PGS bitmap
		testEBMLElem(0xAE, testEBMLJoin(
			testEBMLUint(0xD7, 5), testEBMLUint(0x73C5, 105), testEBMLUint(0x83, mkv.TrackTypeSubtitle),
			testEBMLUint(0x88, 0), testEBMLString(0x22B59C, "eng"), testEBMLString(0x86, "S_HDMV/PGS"),
			testEBMLString(0x536E, "English SDH"),
		)),
	))

	cluster := testEBMLElem(0x1F43B675, testEBMLJoin(
		testEBMLUint(0xE7, 1000),
		testEBMLBlockGroup(2, 0, 2000, []byte("0,0,Main,,0,0,0,,Hello from MKV!")),
		testEBMLBlockGroup(3, 500, 1500, []byte("Hola Latinoamérica")),
		testEBMLBlockGroup(4, 500, 1500, []byte("Hola España")),
	))

	return testEBMLJoin(
		testEBMLElem(0x1A45DFA3, testEBMLString(0x4282, "matroska")),
		testEBMLElem(0x18538067, testEBMLJoin(
			testEBMLElem(0x1549A966, testEBMLUint(0x2AD7B1, mkv.DefaultTimestampScale)),
			tracks,
			cluster,
		)),
	)
}

func writeTestMKVFile(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buildTestMKV(t), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestInspect_ReturnsSubtitleTracks(t *testing.T) {
	mkvPath := writeTestMKVFile(t, t.TempDir(), "Episode.mkv")

	tracks, err := Inspect(mkvPath)
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	if len(tracks) != 4 {
		t.Fatalf("Inspect returned %d tracks, want 4", len(tracks))
	}
	if tracks[0].ID != 1 || tracks[0].Number != 2 || tracks[0].Language != "en" || !tracks[0].Supported {
		t.Errorf("unexpected track 0: %+v", tracks[0])
	}
	if tracks[1].ID != 2 || tracks[1].Number != 3 || tracks[1].Language != "es-419" ||
		tracks[2].ID != 3 || tracks[2].Number != 4 || tracks[2].Language != "es-ES" || !tracks[2].Forced {
		t.Errorf("unexpected spanish tracks: %+v, %+v", tracks[1], tracks[2])
	}
	if tracks[3].ID != 4 || tracks[3].Number != 5 || tracks[3].Supported || !tracks[3].HI {
		t.Errorf("expected PGS track unsupported + HI: %+v", tracks[3])
	}

	if _, err := Inspect(""); err == nil {
		t.Error("expected error for empty path")
	}
}

func TestRun_DefaultAndConvertRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	mkvPath := writeTestMKVFile(t, tmp, "Episode.mkv")

	res, err := Run(context.Background(), Options{
		InputPath: mkvPath,
		WorkDir:   t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if len(res.Files) != 3 {
		t.Fatalf("extracted %d files, want 3", len(res.Files))
	}

	wantPaths := []string{
		filepath.Join(tmp, "Episode.en.ass"),
		filepath.Join(tmp, "Episode.es-419.srt"),
		filepath.Join(tmp, "Episode.es-ES.forced.srt"),
	}
	for i, wp := range wantPaths {
		if res.Files[i].WrittenPath != wp {
			t.Errorf("file[%d] path = %q, want %q", i, res.Files[i].WrittenPath, wp)
		}
	}

	// Verify extracted ASS parses with internal/ass and converts with internal/convert.
	f, err := os.Open(wantPaths[0])
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ass.Read(f)
	_ = f.Close()
	if err != nil {
		t.Fatalf("ass.Read failed: %v", err)
	}
	subs, _, err := convert.ConvertDocument(doc, convert.Options{})
	if err != nil {
		t.Fatalf("convert.ConvertDocument failed: %v", err)
	}
	if len(subs) != 1 || subs[0].Text != "Hello from MKV!" {
		t.Errorf("unexpected converted cues: %+v", subs)
	}
}

func TestRun_TrackAndLanguageErrors(t *testing.T) {
	tmp := t.TempDir()
	mkvPath := writeTestMKVFile(t, tmp, "Episode.mkv")

	cases := []struct {
		name string
		opts Options
		want string
	}{
		{
			name: "missing input path",
			opts: Options{WorkDir: t.TempDir()},
			want: "input path is required",
		},
		{
			name: "missing workdir",
			opts: Options{InputPath: mkvPath},
			want: "workdir is required",
		},
		{
			name: "output and output-dir conflict",
			opts: Options{InputPath: mkvPath, OutputPath: filepath.Join(tmp, "a.srt"), OutputDir: tmp, WorkDir: t.TempDir()},
			want: "cannot be used together",
		},
		{
			name: "non-existent track",
			opts: Options{InputPath: mkvPath, WorkDir: t.TempDir(), Tracks: []int{99}},
			want: "track 99 not found",
		},
		{
			name: "negative track",
			opts: Options{InputPath: mkvPath, WorkDir: t.TempDir(), Tracks: []int{-1}},
			want: "track -1 not found",
		},
		{
			name: "unsupported PGS track",
			opts: Options{InputPath: mkvPath, WorkDir: t.TempDir(), Tracks: []int{4}},
			want: "S_HDMV/PGS",
		},
		{
			name: "video track",
			opts: Options{InputPath: mkvPath, WorkDir: t.TempDir(), Tracks: []int{0}},
			want: "not a subtitle track",
		},
		{
			name: "unmatched language",
			opts: Options{InputPath: mkvPath, WorkDir: t.TempDir(), Languages: []string{"fr"}},
			want: "matched language filter",
		},
		{
			name: "single output path with multiple matches",
			opts: Options{InputPath: mkvPath, OutputPath: filepath.Join(tmp, "one.srt"), WorkDir: t.TempDir(), Languages: []string{"es"}},
			want: "--output can only be used",
		},
		{
			name: "output path same as input path",
			opts: Options{InputPath: mkvPath, OutputPath: mkvPath, WorkDir: t.TempDir(), Tracks: []int{2}},
			want: "different from input path",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Run(context.Background(), tc.opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got err=%v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestRun_SingleTrackOverwriteAndDryRun(t *testing.T) {
	tmp := t.TempDir()
	mkvPath := writeTestMKVFile(t, tmp, "Episode.mkv")
	singleOut := filepath.Join(tmp, "custom-latam.srt")

	// Extract single regional track to explicit output path.
	res, err := Run(context.Background(), Options{
		InputPath:  mkvPath,
		OutputPath: singleOut,
		WorkDir:    t.TempDir(),
		Languages:  []string{"es-419"},
	})
	if err != nil {
		t.Fatalf("single-track extraction failed: %v", err)
	}
	if len(res.Files) != 1 || res.Files[0].WrittenPath != singleOut {
		t.Fatalf("unexpected result: %+v", res.Files)
	}
	data, err := os.ReadFile(singleOut)
	if err != nil || !strings.Contains(string(data), "Hola Latinoamérica") {
		t.Errorf("unexpected SRT content (err=%v):\n%s", err, string(data))
	}

	// Without --overwrite, must fail upfront.
	_, err = Run(context.Background(), Options{
		InputPath:  mkvPath,
		OutputPath: singleOut,
		WorkDir:    t.TempDir(),
		Tracks:     []int{2, 2}, // also exercises duplicate track deduplication
	})
	if err == nil || !strings.Contains(err.Error(), "--overwrite") {
		t.Errorf("expected overwrite error, got: %v", err)
	}

	// With --overwrite, replaces existing file cleanly.
	res, err = Run(context.Background(), Options{
		InputPath:  mkvPath,
		OutputPath: singleOut,
		Overwrite:  true,
		WorkDir:    t.TempDir(),
		Tracks:     []int{2},
	})
	if err != nil || len(res.Files) != 1 {
		t.Fatalf("overwrite extraction failed: res=%+v err=%v", res, err)
	}

	// Dry-run succeeds even when destination exists and writes into WorkDir.
	dryWork := t.TempDir()
	res, err = Run(context.Background(), Options{
		InputPath:  mkvPath,
		OutputPath: singleOut,
		DryRun:     true,
		WorkDir:    dryWork,
		Tracks:     []int{2},
	})
	if err != nil || !strings.HasPrefix(res.Files[0].WrittenPath, dryWork) {
		t.Fatalf("dry-run failed: res=%+v err=%v", res, err)
	}
}

func TestRun_NonSequentialMatroskaTrackNumber(t *testing.T) {
	// TrackEntry 0 has TrackNumber=1 (video); TrackEntry 1 has TrackNumber=5 (subtitle).
	tracks := testEBMLElem(0x1654AE6B, testEBMLJoin(
		testEBMLElem(0xAE, testEBMLJoin(testEBMLUint(0xD7, 1), testEBMLUint(0x73C5, 101), testEBMLUint(0x83, mkv.TrackTypeVideo), testEBMLString(0x86, "V_MPEG4/ISO/AVC"))),
		testEBMLElem(0xAE, testEBMLJoin(testEBMLUint(0xD7, 5), testEBMLUint(0x73C5, 105), testEBMLUint(0x83, mkv.TrackTypeSubtitle), testEBMLString(0x22B59C, "eng"), testEBMLString(0x86, mkv.CodecSRT))),
	))
	cluster := testEBMLElem(0x1F43B675, testEBMLJoin(
		testEBMLUint(0xE7, 0),
		testEBMLBlockGroup(5, 1000, 1500, []byte("Non-sequential cue")),
	))
	raw := testEBMLJoin(
		testEBMLElem(0x1A45DFA3, testEBMLString(0x4282, "matroska")),
		testEBMLElem(0x18538067, testEBMLJoin(
			testEBMLElem(0x1549A966, testEBMLUint(0x2AD7B1, mkv.DefaultTimestampScale)),
			tracks,
			cluster,
		)),
	)

	tmp := t.TempDir()
	mkvPath := filepath.Join(tmp, "Gaps.mkv")
	if err := os.WriteFile(mkvPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	inspected, err := Inspect(mkvPath)
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	if len(inspected) != 1 || inspected[0].ID != 1 || inspected[0].Number != 5 {
		t.Fatalf("unexpected inspected tracks: %+v", inspected)
	}

	outPath := filepath.Join(tmp, "out.srt")
	res, err := Run(context.Background(), Options{
		InputPath:  mkvPath,
		OutputPath: outPath,
		WorkDir:    t.TempDir(),
		Tracks:     []int{1},
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if len(res.Files) != 1 || res.Files[0].Track.ID != 1 || res.Files[0].Track.Number != 5 {
		t.Fatalf("unexpected extracted files: %+v", res.Files)
	}
	data, err := os.ReadFile(outPath)
	if err != nil || !strings.Contains(string(data), "Non-sequential cue") {
		t.Errorf("unexpected output (err=%v):\n%s", err, string(data))
	}
}
