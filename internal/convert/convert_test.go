package convert

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adrianmusante/subtitle-tools/internal/ass"
	"github.com/adrianmusante/subtitle-tools/internal/srt"
)

func TestConvertDocument_ThreeLayerSongFiltering(t *testing.T) {
	doc := &ass.Document{
		Events: []ass.Event{
			// Layer 1: Comment, drawing, FX effect, karaoke tag, empty chapter marker.
			{Kind: "Comment", Start: 1 * time.Second, End: 2 * time.Second, Style: "Main", Text: "Editor note", Line: 1},
			{Kind: "Dialogue", Start: 2 * time.Second, End: 4 * time.Second, Style: "Sign", Text: `{\p1\pos(10,10)}m 0 0 l 10 10`, Line: 2},
			{Kind: "Dialogue", Start: 5 * time.Second, End: 7 * time.Second, Style: "Main", Effect: "fx", Text: `{\pos(10,10)}A`, Line: 3},
			{Kind: "Dialogue", Start: 8 * time.Second, End: 10 * time.Second, Style: "Main", Text: `{\k30}La {\kf40}la`, Line: 4},
			{Kind: "Dialogue", Start: 11 * time.Second, End: 12 * time.Second, Style: "Main", Effect: "Part B", Text: `{chptr}`, Line: 5},
			// Layer 2: Song style / actor names (without FX or \k).
			{Kind: "Dialogue", Start: 13 * time.Second, End: 16 * time.Second, Style: "Shadow-OP-ENG", Text: "Opening line", Line: 6},
			{Kind: "Dialogue", Start: 17 * time.Second, End: 20 * time.Second, Style: "INS07-JP", Text: "Insert song", Line: 7},
			{Kind: "Dialogue", Start: 21 * time.Second, End: 24 * time.Second, Style: "ED2_Romaji", Text: "Ending line", Line: 8},
			{Kind: "Dialogue", Start: 25 * time.Second, End: 28 * time.Second, Style: "Default", Name: "Lyrics", Text: "Actor lyrics", Line: 9},
			// Character named "Ed" in Actor field must NOT be dropped.
			{Kind: "Dialogue", Start: 30 * time.Second, End: 33 * time.Second, Style: "Default", Name: "Ed", Text: "Alphonse, let's go!", Line: 10},
			// Normal dialogue styles must NOT be dropped.
			{Kind: "Dialogue", Start: 35 * time.Second, End: 38 * time.Second, Style: "Main", Text: "Hello there.{alternate}", Line: 11},
			{Kind: "Dialogue", Start: 40 * time.Second, End: 43 * time.Second, Style: "Subtitle-Alt", Text: "Secondary speaker.", Line: 12},
		},
	}

	subs, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}

	if len(subs) != 3 {
		t.Fatalf("got %d cues, want 3: %+v", len(subs), subs)
	}
	wantTexts := []string{"Alphonse, let's go!", "Hello there.", "Secondary speaker."}
	for i, want := range wantTexts {
		if subs[i].Text != want {
			t.Errorf("cue %d text = %q, want %q", i, subs[i].Text, want)
		}
	}

	if stats.DroppedBy[DropComment] != 1 {
		t.Errorf("DropComment = %d, want 1", stats.DroppedBy[DropComment])
	}
	if stats.DroppedBy[DropDrawing] != 1 {
		t.Errorf("DropDrawing = %d, want 1", stats.DroppedBy[DropDrawing])
	}
	if stats.DroppedBy[DropFXEffect] != 1 {
		t.Errorf("DropFXEffect = %d, want 1", stats.DroppedBy[DropFXEffect])
	}
	if stats.DroppedBy[DropKaraokeTag] != 1 {
		t.Errorf("DropKaraokeTag = %d, want 1", stats.DroppedBy[DropKaraokeTag])
	}
	if stats.DroppedBy[DropSongStyle] != 4 {
		t.Errorf("DropSongStyle = %d, want 4", stats.DroppedBy[DropSongStyle])
	}
}

func TestConvertDocument_AnimationBurstLayer3(t *testing.T) {
	doc := &ass.Document{}
	// Normal dialogue line.
	doc.Events = append(doc.Events, ass.Event{
		Kind:  "Dialogue",
		Start: 1 * time.Second,
		End:   3 * time.Second,
		Style: "Main",
		Text:  "Real dialogue.",
		Line:  1,
	})

	// Unlabelled style "Glow" with 20 overlapping positioned single-character events (no fx, no \k).
	for i := 0; i < 20; i++ {
		start := 10*time.Second + time.Duration(i)*30*time.Millisecond
		doc.Events = append(doc.Events, ass.Event{
			Kind:  "Dialogue",
			Start: start,
			End:   start + 2*time.Second,
			Style: "Glow",
			Text:  `{\pos(100,50)\t(0,200,\alpha&HFF&)}` + string(rune('A'+(i%26))),
			Line:  i + 2,
		})
	}

	subs, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if len(subs) != 1 || subs[0].Text != "Real dialogue." {
		t.Fatalf("expected only real dialogue, got %+v", subs)
	}
	if stats.DroppedBy[DropAnimationBurst] != 20 {
		t.Errorf("DropAnimationBurst = %d, want 20", stats.DroppedBy[DropAnimationBurst])
	}

	// With --include-style Glow, burst detection is bypassed for Glow.
	subsIncl, _, err := ConvertDocument(doc, Options{IncludeStyles: []string{"glow"}})
	if err != nil {
		t.Fatalf("ConvertDocument(include) error: %v", err)
	}
	if len(subsIncl) != 21 {
		t.Errorf("got %d cues with --include-style Glow, want 21", len(subsIncl))
	}
}

func TestConvertDocument_AnimationBurstPreservesReadableSignsInSameStyle(t *testing.T) {
	doc := &ass.Document{
		Events: []ass.Event{
			// Standalone readable sign using the shared sign style.
			{Kind: "Dialogue", Start: 1 * time.Second, End: 4 * time.Second, Style: "MixedSigns", Text: `{\pos(960,930)}May 13th, Stellar Year 2148`, Line: 1},
			// Dialogue overlapping another readable sign in the same style.
			{Kind: "Dialogue", Start: 20 * time.Second, End: 23 * time.Second, Style: "Default", Text: "Good morning.", Line: 2},
			{Kind: "Dialogue", Start: 21 * time.Second, End: 22 * time.Second, Style: "MixedSigns", Text: `{\pos(500,200)}Military HQ`, Line: 3},
		},
	}

	// Frame-by-frame burst later in the episode using the same "MixedSigns" style.
	for i := 0; i < 20; i++ {
		start := 60*time.Second + time.Duration(i)*40*time.Millisecond
		doc.Events = append(doc.Events, ass.Event{
			Kind:  "Dialogue",
			Start: start,
			End:   start + 40*time.Millisecond,
			Style: "MixedSigns",
			Text:  `{\pos(100,50)}S`,
			Line:  i + 10,
		})
	}

	// With --signs auto, the burst is dropped, the overlapping sign is dropped,
	// and the standalone readable sign is kept.
	subsAuto, statsAuto, err := ConvertDocument(doc, Options{SignsMode: SignsModeAuto})
	if err != nil {
		t.Fatalf("ConvertDocument(auto) error: %v", err)
	}
	if statsAuto.DroppedBy[DropAnimationBurst] != 20 {
		t.Errorf("auto DropAnimationBurst = %d, want 20", statsAuto.DroppedBy[DropAnimationBurst])
	}
	if statsAuto.DroppedBy[DropSignOverlap] != 1 {
		t.Errorf("auto DropSignOverlap = %d, want 1", statsAuto.DroppedBy[DropSignOverlap])
	}
	if len(subsAuto) != 2 {
		t.Fatalf("auto got %d cues, want 2: %+v", len(subsAuto), subsAuto)
	}
	if subsAuto[0].Text != "May 13th, Stellar Year 2148" || subsAuto[1].Text != "Good morning." {
		t.Errorf("auto cues = (%q, %q), want standalone sign and dialogue", subsAuto[0].Text, subsAuto[1].Text)
	}

	// With --signs keep, the burst is still dropped while both readable signs survive.
	subsKeep, statsKeep, err := ConvertDocument(doc, Options{SignsMode: SignsModeKeep})
	if err != nil {
		t.Fatalf("ConvertDocument(keep) error: %v", err)
	}
	if statsKeep.DroppedBy[DropAnimationBurst] != 20 {
		t.Errorf("keep DropAnimationBurst = %d, want 20", statsKeep.DroppedBy[DropAnimationBurst])
	}
	if statsKeep.KeptSigns != 2 {
		t.Errorf("keep KeptSigns = %d, want 2", statsKeep.KeptSigns)
	}
	if len(subsKeep) != 2 {
		t.Fatalf("keep got %d cues, want 2: %+v", len(subsKeep), subsKeep)
	}
	if subsKeep[0].Text != "May 13th, Stellar Year 2148" {
		t.Errorf("keep cue 0 = %q, want standalone sign", subsKeep[0].Text)
	}
	if subsKeep[1].Text != "Military HQ\nGood morning." {
		t.Errorf("keep cue 1 = %q, want sign above dialogue", subsKeep[1].Text)
	}
}

func TestConvertDocument_DeduplicatesLayeredASSRenderCopies(t *testing.T) {
	doc := &ass.Document{
		Events: []ass.Event{
			// 3 stacked ASS render layers (glow, outline, fill) for a standalone sign.
			{Kind: "Dialogue", Layer: 0, Start: 1 * time.Second, End: 4 * time.Second, Style: "Signs", Text: `{\pos(960,930)\blur6}May 13th, Stellar Year 2148`, Line: 1},
			{Kind: "Dialogue", Layer: 1, Start: 1 * time.Second, End: 4 * time.Second, Style: "Signs", Text: `{\pos(960,930)\bord1.2}May 13th, Stellar Year 2148`, Line: 2},
			{Kind: "Dialogue", Layer: 2, Start: 1 * time.Second, End: 4 * time.Second, Style: "Signs", Text: `{\pos(960,930)}May 13th, Stellar Year 2148`, Line: 3},

			// 3 stacked ASS render layers for a sign overlapping spoken dialogue,
			// plus one layer with a slightly staggered end time.
			{Kind: "Dialogue", Layer: 0, Start: 10 * time.Second, End: 13 * time.Second, Style: "Signs", Text: `{\pos(960,930)\blur6}May 20th, Stellar Year 2148`, Line: 4},
			{Kind: "Dialogue", Layer: 1, Start: 10 * time.Second, End: 13 * time.Second, Style: "Signs", Text: `{\pos(960,930)\bord1.2}May 20th, Stellar Year 2148`, Line: 5},
			{Kind: "Dialogue", Layer: 2, Start: 10 * time.Second, End: 13*time.Second + 10*time.Millisecond, Style: "Signs", Text: `{\pos(960,930)}May 20th, Stellar Year 2148`, Line: 6},
			{Kind: "Dialogue", Layer: 20, Start: 10*time.Second + 300*time.Millisecond, End: 12 * time.Second, Style: "Default", Text: "What's wrong, Pleiades?", Line: 7},
			{Kind: "Dialogue", Layer: 20, Start: 12 * time.Second, End: 13 * time.Second, Style: "Default", Text: "Please respond!", Line: 8},
		},
	}

	subs, stats, err := ConvertDocument(doc, Options{SignsMode: SignsModeKeep})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.DroppedBy[DropDuplicate] != 3 {
		t.Errorf("DropDuplicate = %d, want 3", stats.DroppedBy[DropDuplicate])
	}
	if len(subs) != 2 {
		t.Fatalf("got %d cues, want 2: %+v", len(subs), subs)
	}
	if subs[0].Text != "May 13th, Stellar Year 2148" {
		t.Errorf("cue 0 = %q, want single standalone sign", subs[0].Text)
	}
	wantMixed := "May 20th, Stellar Year 2148\nWhat's wrong, Pleiades?\nPlease respond!"
	if subs[1].Text != wantMixed {
		t.Errorf("cue 1 =\n%s\nwant:\n%s", subs[1].Text, wantMixed)
	}
}

func TestConvertDocument_SignsModes(t *testing.T) {
	doc := &ass.Document{
		Events: []ass.Event{
			// Standalone sign (does not overlap dialogue).
			{Kind: "Dialogue", Start: 1 * time.Second, End: 4 * time.Second, Style: "Sign", Text: `{\pos(500,500)}Episode Title`, Line: 1},
			// Dialogue.
			{Kind: "Dialogue", Start: 10 * time.Second, End: 15 * time.Second, Style: "Subtitle", Text: "Good morning.", Line: 2},
			// Caption overlapping dialogue.
			{Kind: "Dialogue", Start: 11 * time.Second, End: 16 * time.Second, Style: "Caption", Text: `{\an8}2038 CE`, Line: 3},
			// Positioned event in regular style overlapping dialogue.
			{Kind: "Dialogue", Start: 12 * time.Second, End: 14 * time.Second, Style: "Subtitle", Text: `{\pos(200,80)}Newspaper`, Line: 4},
		},
	}

	t.Run("auto keeps non-overlapping signs only", func(t *testing.T) {
		assertSignsModeAuto(t, doc)
	})
	t.Run("keep retains all legible signs and groups mixed overlaps", func(t *testing.T) {
		assertSignsModeKeep(t, doc)
	})
	t.Run("strip drops all signs", func(t *testing.T) {
		assertSignsModeStrip(t, doc)
	})
}

func assertSignsModeAuto(t *testing.T, doc *ass.Document) {
	t.Helper()
	subs, stats, err := ConvertDocument(doc, Options{SignsMode: SignsModeAuto})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(subs) != 2 {
		t.Fatalf("got %d cues, want 2: %+v", len(subs), subs)
	}
	if subs[0].Text != "Episode Title" || subs[1].Text != "Good morning." {
		t.Errorf("unexpected cues: %q, %q", subs[0].Text, subs[1].Text)
	}
	if stats.DroppedBy[DropSignOverlap] != 2 {
		t.Errorf("DropSignOverlap = %d, want 2", stats.DroppedBy[DropSignOverlap])
	}
}

func assertSignsModeKeep(t *testing.T, doc *ass.Document) {
	t.Helper()
	subs, stats, err := ConvertDocument(doc, Options{SignsMode: SignsModeKeep})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if stats.KeptDialogue != 1 || stats.KeptSigns != 3 {
		t.Fatalf("stats kept = (dialogue %d, signs %d), want (1, 3)", stats.KeptDialogue, stats.KeptSigns)
	}
	if len(subs) != 2 {
		t.Fatalf("got %d cues, want 2: %+v", len(subs), subs)
	}
	if subs[0].Text != "Episode Title" {
		t.Errorf("cue 0 text = %q, want %q", subs[0].Text, "Episode Title")
	}
	wantMerged := "2038 CE\nNewspaper\nGood morning."
	if subs[1].Text != wantMerged {
		t.Errorf("cue 1 text = %q, want %q", subs[1].Text, wantMerged)
	}
	if subs[1].FromTime != 10*time.Second || subs[1].ToTime != 16*time.Second {
		t.Errorf("cue 1 span = [%v, %v], want [10s, 16s]", subs[1].FromTime, subs[1].ToTime)
	}
}

func assertSignsModeStrip(t *testing.T, doc *ass.Document) {
	t.Helper()
	subs, stats, err := ConvertDocument(doc, Options{SignsMode: SignsModeStrip})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(subs) != 1 || subs[0].Text != "Good morning." {
		t.Fatalf("got %+v, want only Good morning.", subs)
	}
	if stats.DroppedBy[DropSignStripped] != 3 {
		t.Errorf("DropSignStripped = %d, want 3", stats.DroppedBy[DropSignStripped])
	}
}

func TestConvertDocument_KeepSongsAndOverrides(t *testing.T) {
	doc := &ass.Document{
		Events: []ass.Event{
			{Kind: "Dialogue", Start: 1 * time.Second, End: 3 * time.Second, Style: "OP-ENG", Text: `{\k20}Fly {\k20}away`, Line: 1},
			{Kind: "Dialogue", Start: 4 * time.Second, End: 6 * time.Second, Style: "Main", Text: "Normal line", Line: 2},
			{Kind: "Dialogue", Start: 7 * time.Second, End: 9 * time.Second, Style: "Notes", Text: "Some note", Line: 3},
		},
	}

	subs, _, err := ConvertDocument(doc, Options{
		KeepSongs:     true,
		ExcludeStyles: []string{"notes"},
	})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(subs) != 2 {
		t.Fatalf("got %d cues, want 2: %+v", len(subs), subs)
	}
	if subs[0].Text != "Fly away" || subs[1].Text != "Normal line" {
		t.Errorf("unexpected texts: %q, %q", subs[0].Text, subs[1].Text)
	}

	// Conflicting include and exclude returns error.
	_, _, err = ConvertDocument(doc, Options{
		IncludeStyles: []string{"Main"},
		ExcludeStyles: []string{"main"},
	})
	if err == nil {
		t.Fatal("expected error when style is in both include and exclude")
	}
}

func TestRun_EndToEndAndGuards(t *testing.T) {
	tmp := t.TempDir()
	workDir := filepath.Join(tmp, "work")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	assContent := `[Script Info]
ScriptType: v4.00+

[V4+ Styles]
Format: Name, Fontname, Fontsize
Style: Main,Arial,40
Style: OP-ENG,Arial,40

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:05.00,0:00:08.00,Main,,0,0,0,,{\i1}Second line{\i0}
Dialogue: 0,0:00:01.00,0:00:03.00,Main,,0,0,0,,First line\Ncontinued.{editor note}
Dialogue: 0,0:00:01.00,0:00:03.00,OP-ENG,,0,0,0,,Opening song
`
	inPath := filepath.Join(tmp, "episode.ass")
	if err := os.WriteFile(inPath, []byte(assContent), 0o644); err != nil {
		t.Fatal(err)
	}

	// Default run writes episode.srt next to episode.ass and applies fix.
	res, err := Run(context.Background(), Options{
		InputPath: inPath,
		WorkDir:   workDir,
	})
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	wantOut := filepath.Join(tmp, "episode.srt")
	if res.WrittenPath != wantOut {
		t.Fatalf("WrittenPath = %q, want %q", res.WrittenPath, wantOut)
	}

	f, err := os.Open(wantOut)
	if err != nil {
		t.Fatalf("open output: %v", err)
	}
	subs, err := srt.ReadAll(f)
	_ = f.Close()
	if err != nil {
		t.Fatalf("ReadAll output: %v", err)
	}
	if len(subs) != 2 {
		t.Fatalf("got %d cues, want 2", len(subs))
	}
	if subs[0].Text != "First line continued." || subs[1].Text != "Second line" {
		t.Errorf("unexpected fixed SRT texts: %q | %q", subs[0].Text, subs[1].Text)
	}

	// Running again without --overwrite must fail.
	_, err = Run(context.Background(), Options{
		InputPath: inPath,
		WorkDir:   workDir,
	})
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected already-exists error, got: %v", err)
	}

	// Running with --overwrite and --no-fix succeeds and keeps raw \N break.
	_, err = Run(context.Background(), Options{
		InputPath: inPath,
		WorkDir:   workDir,
		Overwrite: true,
		NoFix:     true,
	})
	if err != nil {
		t.Fatalf("Run(overwrite, no-fix) error: %v", err)
	}
	f2, err := os.Open(wantOut)
	if err != nil {
		t.Fatal(err)
	}
	subsRaw, err := srt.ReadAll(f2)
	_ = f2.Close()
	if err != nil {
		t.Fatal(err)
	}
	if subsRaw[0].Text != "First line\ncontinued." {
		t.Errorf("expected raw line break with --no-fix, got %q", subsRaw[0].Text)
	}
}

func TestRun_ZeroCuesError(t *testing.T) {
	tmp := t.TempDir()
	workDir := filepath.Join(tmp, "work")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	inPath := filepath.Join(tmp, "songs_only.ass")
	content := `[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:01.00,0:00:03.00,OP-ENG,,0,0,0,,Only opening lyrics
`
	if err := os.WriteFile(inPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Run(context.Background(), Options{
		InputPath: inPath,
		WorkDir:   workDir,
	})
	if err == nil || !strings.Contains(err.Error(), "no subtitles remained") {
		t.Fatalf("expected zero-cues error, got: %v", err)
	}

	outPath := filepath.Join(tmp, "songs_only.srt")
	if _, statErr := os.Stat(outPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected output file not to be created on zero cues")
	}
}

func TestConvertDocument_SignsKeepGroupsMixedOverlaps(t *testing.T) {
	doc := &ass.Document{
		Events: []ass.Event{
			// Spoken sentence split across two consecutive cues, with a multi-line
			// sign starting at the exact same timestamp as the first dialogue half.
			{Kind: "Dialogue", Start: 25*time.Second + 460*time.Millisecond, End: 26*time.Second + 960*time.Millisecond, Style: "Q0", Text: `{\an8\fs20}Te dije que había una probabilidad`, Line: 215},
			{Kind: "Dialogue", Start: 26*time.Second + 960*time.Millisecond, End: 28*time.Second + 380*time.Millisecond, Style: "Q0", Text: `{\an8\fs20}de que siguiera viva, ¿no?`, Line: 216},
			{Kind: "Dialogue", Start: 25*time.Second + 460*time.Millisecond, End: 28*time.Second + 330*time.Millisecond, Style: "Q10", Text: `{\an7\pos(275.2,266.4)}Clase: (Héroe)`, Line: 413},
			{Kind: "Dialogue", Start: 25*time.Second + 460*time.Millisecond, End: 28*time.Second + 330*time.Millisecond, Style: "Q11", Text: `{\an7\pos(275.2,284.4)}Capacidad ofensiva y defensiva general.`, Line: 414},
			{Kind: "Dialogue", Start: 25*time.Second + 460*time.Millisecond, End: 28*time.Second + 330*time.Millisecond, Style: "Q11", Text: `{\an7\pos(275.2,302.4)}Puede usar magia básica y equipar todo tipo de armas.`, Line: 415},

			// Touching dialogue right at 28.38s must remain a separate cue.
			{Kind: "Dialogue", Start: 28*time.Second + 380*time.Millisecond, End: 30 * time.Second, Style: "Q0", Text: "Siguiente frase.", Line: 217},

			// Pure sign overlap (no dialogue) stays separate in ConvertDocument.
			{Kind: "Dialogue", Start: 40 * time.Second, End: 42 * time.Second, Style: "Q10", Text: `{\pos(100,100)}Banner A`, Line: 416},
			{Kind: "Dialogue", Start: 40*time.Second + 500*time.Millisecond, End: 42 * time.Second, Style: "Q10", Text: `{\pos(100,130)}Banner B`, Line: 417},
		},
	}

	subs, stats, err := ConvertDocument(doc, Options{SignsMode: SignsModeKeep})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.KeptDialogue != 3 || stats.KeptSigns != 5 {
		t.Fatalf("stats kept = (dialogue %d, signs %d), want (3, 5)", stats.KeptDialogue, stats.KeptSigns)
	}
	if len(subs) != 4 {
		t.Fatalf("got %d cues, want 4: %+v", len(subs), subs)
	}

	wantMixed := strings.Join([]string{
		"Clase: (Héroe)",
		"Capacidad ofensiva y defensiva general.",
		"Puede usar magia básica y equipar todo tipo de armas.",
		"Te dije que había una probabilidad",
		"de que siguiera viva, ¿no?",
	}, "\n")
	if subs[0].Text != wantMixed {
		t.Errorf("cue 0 text =\n%s\nwant:\n%s", subs[0].Text, wantMixed)
	}
	if subs[0].FromTime != 25*time.Second+460*time.Millisecond || subs[0].ToTime != 28*time.Second+380*time.Millisecond {
		t.Errorf("cue 0 span = [%v, %v], want [25.46s, 28.38s]", subs[0].FromTime, subs[0].ToTime)
	}
	if subs[1].Text != "Siguiente frase." {
		t.Errorf("cue 1 text = %q, want %q", subs[1].Text, "Siguiente frase.")
	}
	if subs[2].Text != "Banner A" || subs[3].Text != "Banner B" {
		t.Errorf("pure sign cues = (%q, %q), want (Banner A, Banner B)", subs[2].Text, subs[3].Text)
	}
}

func TestRun_SignsKeepPreservesSentenceWithAndWithoutFix(t *testing.T) {
	tmp := t.TempDir()
	workDir := filepath.Join(tmp, "work")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	assContent := `[Script Info]
ScriptType: v4.00+

[V4+ Styles]
Format: Name, Fontname, Fontsize
Style: Q0,Arial,26
Style: Q10,Arial,21
Style: Q11,Arial,13

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:12:25.46,0:12:26.96,Q0,,0,0,0,,{\an8\fs20}Te dije que había una probabilidad
Dialogue: 0,0:12:26.96,0:12:28.38,Q0,,0,0,0,,{\an8\fs20}de que siguiera viva, ¿no?
Dialogue: 0,0:12:25.46,0:12:28.33,Q10,,0,0,0,,{\an7\pos(275.2,266.4)}Clase: (Héroe)
Dialogue: 0,0:12:25.46,0:12:28.33,Q11,,0,0,0,,{\an7\pos(275.2,284.4)}Capacidad ofensiva y defensiva general.
Dialogue: 0,0:12:25.46,0:12:28.33,Q11,,0,0,0,,{\an7\pos(275.2,302.4)}Puede usar magia básica y equipar todo tipo de armas.
`
	inPath := filepath.Join(tmp, "episode.ass")
	if err := os.WriteFile(inPath, []byte(assContent), 0o644); err != nil {
		t.Fatal(err)
	}

	// With default fix enabled, the two dialogue halves stay together below the sign
	// and fix joins them into one balanced sentence.
	outFixed := filepath.Join(tmp, "fixed.srt")
	if _, err := Run(context.Background(), Options{
		InputPath:  inPath,
		OutputPath: outFixed,
		WorkDir:    workDir,
		SignsMode:  SignsModeKeep,
	}); err != nil {
		t.Fatalf("Run(fix) error: %v", err)
	}
	fFixed, err := os.Open(outFixed)
	if err != nil {
		t.Fatal(err)
	}
	subsFixed, err := srt.ReadAll(fFixed)
	_ = fFixed.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(subsFixed) != 1 {
		t.Fatalf("fixed: got %d cues, want 1", len(subsFixed))
	}
	wantFixed := strings.Join([]string{
		"Clase: (Héroe)",
		"Capacidad ofensiva y defensiva general.",
		"Puede usar magia básica y equipar todo tipo de armas.",
		"Te dije que había una probabilidad",
		"de que siguiera viva, ¿no?",
	}, "\n")
	if subsFixed[0].Text != wantFixed {
		t.Errorf("fixed cue text =\n%s\nwant:\n%s", subsFixed[0].Text, wantFixed)
	}

	// With --no-fix, the mixed overlap cluster is still grouped in convert so a
	// subsequent fix pass keeps the same sign-above-dialogue order.
	outRaw := filepath.Join(tmp, "raw.srt")
	if _, err := Run(context.Background(), Options{
		InputPath:  inPath,
		OutputPath: outRaw,
		WorkDir:    workDir,
		SignsMode:  SignsModeKeep,
		NoFix:      true,
	}); err != nil {
		t.Fatalf("Run(no-fix) error: %v", err)
	}
	fRaw, err := os.Open(outRaw)
	if err != nil {
		t.Fatal(err)
	}
	subsRaw, err := srt.ReadAll(fRaw)
	_ = fRaw.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(subsRaw) != 1 || subsRaw[0].Text != wantFixed {
		t.Errorf("no-fix cue = %+v, want 1 cue with text:\n%s", subsRaw, wantFixed)
	}
}
