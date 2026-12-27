package convert

import (
	"fmt"
	"testing"
	"time"

	"github.com/adrianmusante/subtitle-tools/internal/ass"
)

func TestIsOpaqueStyleName(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"Q0", true},
		{"Q4", true},
		{"Q9", true},
		{"q12", true},
		{"S1", true},
		{"C02", true},
		{"Style1", true},
		{"Style_02", true},
		{"Style-3", true},
		{"Class4", true},
		{"Font2", true},
		{"Cue1", true},
		{"Auto1", true},
		{"Gen0", true},
		{"12", true},
		{"", false},
		{"Default", false},
		{"Default2", false},
		{"Main", false},
		{"Main2", false},
		{"Top", false},
		{"Alt", false},
		{"Italics", false},
		{"Flashback", false},
		{"Narrator", false},
		{"Sign1", false},
		{"Dialogue2", false},
	}

	for _, tc := range tests {
		if got := isOpaqueStyleName(tc.name); got != tc.want {
			t.Errorf("isOpaqueStyleName(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func makeEpisodeDialogue(style string, count int) []ass.Event {
	events := make([]ass.Event, 0, count)
	for i := 0; i < count; i++ {
		start := time.Duration(i*15+2) * time.Second
		text := fmt.Sprintf("Spoken dialogue line %d.", i+1)
		if i%5 == 1 {
			text = fmt.Sprintf("Can you hear me now, line %d?", i+1)
		} else if i%5 == 2 {
			text = fmt.Sprintf("Watch out on line %d!", i+1)
		}
		events = append(events, ass.Event{
			Kind:  "Dialogue",
			Start: start,
			End:   start + 2500*time.Millisecond,
			Style: style,
			Text:  text,
			Line:  i + 1,
		})
	}
	return events
}

func makeLyricCluster(style string, start time.Duration, lines []string, step, dur time.Duration, startLine int) []ass.Event {
	events := make([]ass.Event, 0, len(lines))
	for i, text := range lines {
		s := start + time.Duration(i)*step
		events = append(events, ass.Event{
			Kind:  "Dialogue",
			Start: s,
			End:   s + dur,
			Style: style,
			Text:  text,
			Line:  startLine + i,
		})
	}
	return events
}

func standardOpaqueStyleDefs() map[string]ass.StyleDef {
	return map[string]ass.StyleDef{
		"q0": {Name: "Q0", Fontname: "Swis721 BT", Fontsize: 48, PrimaryColour: "&HC3F5F9", Bold: -1, Alignment: 2, MarginV: 20},
		"q1": {Name: "Q1", Fontname: "Times New Roman", Fontsize: 40, PrimaryColour: "&H00FFFFFF", Bold: -1, Alignment: 2, MarginV: 20},
		"q4": {Name: "Q4", Fontname: "Swis721 BT", Fontsize: 40, PrimaryColour: "&H00FFFFFF", Bold: -1, Alignment: 2, MarginV: 20},
		"q7": {Name: "Q7", Fontname: "Swis721 BT", Fontsize: 40, PrimaryColour: "&H00FFFFFF", Bold: -1, Alignment: 2, MarginV: 20},
		"q9": {Name: "Q9", Fontname: "Swis721 BT", Fontsize: 40, PrimaryColour: "&HC3F5F9", Bold: -1, Alignment: 2, MarginV: 20},
	}
}

func sampleUnpunctuatedOP() []string {
	return []string{
		"My heart sunk and I no longer feel hope for the future",
		"It felt like time froze and now it's all over",
		"Brooding and silent",
		"Jiwari kokoro no kasa ga hiraita",
		"The umbrella of my heart began to open",
		"I won't ask you to comfort me",
		"I want to grow strong and focus on what's ahead",
		"But weakness crushes me",
		"Meeting you is what filled my world with light",
		"Can I move forward from here?",
		"O light, come to me",
	}
}

func sampleRomajiED() []string {
	return []string{
		"Love beam!",
		"Shiritai teka shitai furetai",
		"Afuredasu kono omoi wa tomannai janai",
		"Amai amai sono karada de uketomete ne darling",
		"Kainarashite ageru gohoubi no jikan",
		"Kasaneawasu hada to hada kara umareru netsu de",
		"Juuden max",
		"Ima hassha OK!",
		"Kono te kara ima love love beam",
		"Kokoro no kyori mo tobikoeteku",
		"Zero kyori de hanate",
		"Kurayami mo somero heart iro ni",
	}
}

func TestConvertDocument_UnlabelledOpaqueSongAutoDrop(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	// OP in Q4 overlapping dialogue, ED in Q9 standalone.
	opEvents := makeLyricCluster("Q4", 150*time.Second, sampleUnpunctuatedOP(), 5*time.Second, 4*time.Second, 100)
	edEvents := makeLyricCluster("Q9", 1000*time.Second, sampleRomajiED(), 5*time.Second, 4*time.Second, 200)
	// Secondary speaker in Q7 (same visual style as Q4, 1 line) and positioned sign in Q1.
	extra := []ass.Event{
		{Kind: "Dialogue", Start: 400 * time.Second, End: 403 * time.Second, Style: "Q7", Text: "Seriously, she was the real hero.", Line: 300},
		{Kind: "Dialogue", Start: 450 * time.Second, End: 453 * time.Second, Style: "Q1", Text: `{\pos(100,100)}Demon Defense Force`, Line: 301},
	}

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(append(append(events, opEvents...), edEvents...), extra...),
	}

	subs, stats, err := ConvertDocument(doc, Options{SignsMode: SignsModeKeep})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}

	wantDropped := len(opEvents) + len(edEvents)
	if stats.DroppedBy[DropUnlabelledSong] != wantDropped {
		t.Fatalf("DropUnlabelledSong = %d, want %d (findings: %+v)", stats.DroppedBy[DropUnlabelledSong], wantDropped, stats.SongFindings)
	}
	if len(stats.SongFindings) != 2 {
		t.Fatalf("got %d findings, want 2: %+v", len(stats.SongFindings), stats.SongFindings)
	}
	for _, f := range stats.SongFindings {
		if !f.Dropped || f.Reason != "low-punctuation" {
			t.Errorf("unexpected finding: %+v", f)
		}
	}
	// Q0 (60) + Q7 (1) + Q1 (1) should all remain.
	if stats.KeptDialogue != 61 || stats.KeptSigns != 1 {
		t.Errorf("kept = (dialogue %d, signs %d), want (61, 1); subs=%d", stats.KeptDialogue, stats.KeptSigns, len(subs))
	}

	// --keep-songs disables Layer 4.
	_, statsKeep, err := ConvertDocument(doc, Options{KeepSongs: true, SignsMode: SignsModeKeep})
	if err != nil {
		t.Fatalf("ConvertDocument(keepSongs) error: %v", err)
	}
	if statsKeep.DroppedBy[DropUnlabelledSong] != 0 || len(statsKeep.SongFindings) != 0 {
		t.Errorf("expected no Layer 4 drops/findings with --keep-songs, got drops=%d findings=%+v",
			statsKeep.DroppedBy[DropUnlabelledSong], statsKeep.SongFindings)
	}

	// --include-style Q4 preserves Q4 while still dropping Q9.
	_, statsIncl, err := ConvertDocument(doc, Options{IncludeStyles: []string{"Q4"}, SignsMode: SignsModeKeep})
	if err != nil {
		t.Fatalf("ConvertDocument(include Q4) error: %v", err)
	}
	if statsIncl.DroppedBy[DropUnlabelledSong] != len(edEvents) {
		t.Errorf("DropUnlabelledSong with --include-style Q4 = %d, want %d", statsIncl.DroppedBy[DropUnlabelledSong], len(edEvents))
	}
}

func TestConvertDocument_UnlabelledSongPerClusterPreservesStrayDialogue(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	// Shared opaque style Q4 has both an OP cluster, an ED cluster, and 1 real dialogue line.
	opEvents := makeLyricCluster("Q4", 150*time.Second, sampleUnpunctuatedOP(), 5*time.Second, 4*time.Second, 100)
	edEvents := makeLyricCluster("Q4", 1000*time.Second, sampleRomajiED(), 5*time.Second, 4*time.Second, 200)
	strayDialogue := ass.Event{
		Kind:  "Dialogue",
		Start: 500 * time.Second,
		End:   503 * time.Second,
		Style: "Q4",
		Text:  "Hold on, I need to tell you something.",
		Line:  300,
	}

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(append(append(events, opEvents...), edEvents...), strayDialogue),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.DroppedBy[DropUnlabelledSong] != len(opEvents)+len(edEvents) {
		t.Fatalf("DropUnlabelledSong = %d, want %d", stats.DroppedBy[DropUnlabelledSong], len(opEvents)+len(edEvents))
	}
	if stats.KeptDialogue != 61 {
		t.Errorf("KeptDialogue = %d, want 61 (stray dialogue line should survive)", stats.KeptDialogue)
	}
}

func TestConvertDocument_UnlabelledSongIgnoresPositionedSignsUnlessMusicNotes(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	// 10 positioned sign cards without punctuation in opaque style Q1: must NOT be dropped.
	signMontage := make([]ass.Event, 0, 10)
	for i := 0; i < 10; i++ {
		s := 200*time.Second + time.Duration(i)*4*time.Second
		signMontage = append(signMontage, ass.Event{
			Kind:  "Dialogue",
			Start: s,
			End:   s + 3*time.Second,
			Style: "Q1",
			Text:  fmt.Sprintf(`{\pos(120,%d)}Character Card %d`, 100+i*20, i+1),
			Line:  100 + i,
		})
	}
	// 10 positioned lines WITH music notes in opaque style Q4: SHOULD be dropped.
	posMusicLines := make([]string, 10)
	for i := range posMusicLines {
		posMusicLines[i] = fmt.Sprintf(`{\pos(640,40)}♪ Positioned lyric line %d ♪`, i+1)
	}
	posSongs := makeLyricCluster("Q4", 600*time.Second, posMusicLines, 4*time.Second, 3500*time.Millisecond, 200)

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(append(events, signMontage...), posSongs...),
	}

	_, stats, err := ConvertDocument(doc, Options{SignsMode: SignsModeKeep})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.KeptSigns != 10 {
		t.Errorf("KeptSigns = %d, want 10 (positioned sign montage must be preserved)", stats.KeptSigns)
	}
	if stats.DroppedBy[DropUnlabelledSong] != 10 {
		t.Errorf("DropUnlabelledSong = %d, want 10 (positioned ♪ lyrics should be dropped)", stats.DroppedBy[DropUnlabelledSong])
	}
}

func TestConvertDocument_UnlabelledSongSemanticStyleWarnsOnly(t *testing.T) {
	events := makeEpisodeDialogue("Main", 60)
	// Semantic style "Top" with unpunctuated song lyrics -> WARN only, NOT dropped.
	topLyrics := makeLyricCluster("Top", 150*time.Second, sampleUnpunctuatedOP(), 5*time.Second, 4*time.Second, 100)
	// Semantic style "Flashback" with normal punctuated narration -> kept silently, NO warning.
	flashbackLines := make([]string, 10)
	for i := range flashbackLines {
		flashbackLines[i] = fmt.Sprintf("Long ago, something important happened in scene %d.", i+1)
	}
	flashback := makeLyricCluster("Flashback", 500*time.Second, flashbackLines, 4*time.Second, 3500*time.Millisecond, 200)

	doc := &ass.Document{
		StyleDefs: map[string]ass.StyleDef{
			"main":      {Name: "Main", Fontname: "Arial", Fontsize: 48, PrimaryColour: "&H00FFFFFF", Alignment: 2},
			"top":       {Name: "Top", Fontname: "Arial", Fontsize: 40, PrimaryColour: "&H00FFFF00", Alignment: 8},
			"flashback": {Name: "Flashback", Fontname: "Arial", Fontsize: 44, PrimaryColour: "&H00CCCCCC", Italic: -1, Alignment: 2},
		},
		Events: append(append(events, topLyrics...), flashback...),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.DroppedBy[DropUnlabelledSong] != 0 {
		t.Fatalf("semantic styles must never be auto-dropped, got %d drops", stats.DroppedBy[DropUnlabelledSong])
	}
	if len(stats.SongFindings) != 1 {
		t.Fatalf("got %d findings, want 1 (only Top): %+v", len(stats.SongFindings), stats.SongFindings)
	}
	f := stats.SongFindings[0]
	if f.Style != "Top" || f.Dropped || f.Reason != "semantic-style-low-punctuation" {
		t.Errorf("unexpected finding: %+v", f)
	}
}

func TestConvertDocument_UnlabelledSongGuard_BorderlinePunctuated(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	punctLyrics := make([]string, 10)
	for i := range punctLyrics {
		punctLyrics[i] = fmt.Sprintf("Translated song lyric line %d.", i+1)
	}
	songCluster := makeLyricCluster("Q4", 150*time.Second, punctLyrics, 5*time.Second, 4*time.Second, 100)

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(events, songCluster...),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.DroppedBy[DropUnlabelledSong] != 0 {
		t.Fatalf("punctuated cluster must not be auto-dropped, got %d", stats.DroppedBy[DropUnlabelledSong])
	}
	if len(stats.SongFindings) != 1 || stats.SongFindings[0].Reason != "borderline-song" || stats.SongFindings[0].Dropped {
		t.Errorf("expected 1 borderline-song warning, got %+v", stats.SongFindings)
	}
}

func TestConvertDocument_UnlabelledSongGuard_SameTypography(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	songCluster := makeLyricCluster("Q4", 150*time.Second, sampleUnpunctuatedOP(), 5*time.Second, 4*time.Second, 100)
	defs := standardOpaqueStyleDefs()
	defs["q4"] = defs["q0"]

	doc := &ass.Document{
		StyleDefs: defs,
		Events:    append(events, songCluster...),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.DroppedBy[DropUnlabelledSong] != 0 {
		t.Fatalf("same-typography cluster must not be auto-dropped, got %d", stats.DroppedBy[DropUnlabelledSong])
	}
	if len(stats.SongFindings) != 1 || stats.SongFindings[0].Reason != "same-typography" {
		t.Errorf("expected 1 same-typography warning, got %+v", stats.SongFindings)
	}
}

func TestConvertDocument_UnlabelledSongGuard_RecurringSecondarySpeaker(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	// Q4 has an unpunctuated cluster, PLUS 6 punctuated dialogue lines scattered elsewhere.
	cluster := makeLyricCluster("Q4", 150*time.Second, sampleUnpunctuatedOP(), 5*time.Second, 4*time.Second, 100)
	outside := make([]ass.Event, 0, 6)
	for i := 0; i < 6; i++ {
		s := 400*time.Second + time.Duration(i)*60*time.Second
		outside = append(outside, ass.Event{
			Kind:  "Dialogue",
			Start: s,
			End:   s + 2500*time.Millisecond,
			Style: "Q4",
			Text:  fmt.Sprintf("Secondary speaker normal line %d.", i+1),
			Line:  200 + i,
		})
	}

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(append(events, cluster...), outside...),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.DroppedBy[DropUnlabelledSong] != 0 || len(stats.SongFindings) != 0 {
		t.Errorf("recurring secondary dialogue style should be protected, got drops=%d findings=%+v",
			stats.DroppedBy[DropUnlabelledSong], stats.SongFindings)
	}
}

func TestConvertDocument_UnlabelledSongGuard_JapaneseScriptMismatch(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	jpLines := []string{
		"心に光が差した。",
		"止まった時間が動き出す。",
		"弱さに負けそうな夜も。",
		"君と出会えた世界。",
		"希望なんてなかったのに。",
		"普通の会話で笑えた。",
		"ありがとうは言わない。",
		"光よ、ここへ来て。",
	}
	jpCluster := makeLyricCluster("Q9", 1000*time.Second, jpLines, 5*time.Second, 4*time.Second, 100)

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(events, jpCluster...),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.DroppedBy[DropUnlabelledSong] != len(jpLines) {
		t.Fatalf("DropUnlabelledSong = %d, want %d", stats.DroppedBy[DropUnlabelledSong], len(jpLines))
	}
	if len(stats.SongFindings) != 1 || stats.SongFindings[0].Reason != "script-mismatch" {
		t.Errorf("expected script-mismatch drop finding, got %+v", stats.SongFindings)
	}
}

func TestConvertDocument_UnlabelledSongGuard_UnpunctuatedDominant(t *testing.T) {
	// Dominant dialogue has no trailing periods.
	events := make([]ass.Event, 0, 60)
	for i := 0; i < 60; i++ {
		s := time.Duration(i*15+2) * time.Second
		events = append(events, ass.Event{
			Kind:  "Dialogue",
			Start: s,
			End:   s + 2500*time.Millisecond,
			Style: "Q0",
			Text:  fmt.Sprintf("Unpunctuated dialogue line %d", i+1),
			Line:  i + 1,
		})
	}
	cluster := makeLyricCluster("Q4", 150*time.Second, sampleUnpunctuatedOP(), 5*time.Second, 4*time.Second, 100)

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(events, cluster...),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.DroppedBy[DropUnlabelledSong] != 0 {
		t.Errorf("expected 0 drops when dominant track itself is unpunctuated, got %d", stats.DroppedBy[DropUnlabelledSong])
	}
}

func TestConvertDocument_UnlabelledSongBridgesInstrumentalIntroGap(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	// 2-line intro hook followed by a 17s instrumental gap (exceeds 15s core gap,
	// within 25s max gap) before the rest of the ED.
	intro := []ass.Event{
		{Kind: "Dialogue", Start: 1000 * time.Second, End: 1002 * time.Second, Style: "Q9", Text: "Cipher, cipher", Line: 100},
		{Kind: "Dialogue", Start: 1002 * time.Second, End: 1007 * time.Second, Style: "Q9", Text: "Watashi o nozoku hitorikiri", Line: 101},
	}
	body := makeLyricCluster("Q9", 1024*time.Second, sampleRomajiED()[2:], 4*time.Second, 3500*time.Millisecond, 102)

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(append(events, intro...), body...),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	wantDropped := len(intro) + len(body)
	if stats.DroppedBy[DropUnlabelledSong] != wantDropped {
		t.Fatalf("DropUnlabelledSong = %d, want %d (intro + body bridged across 17s gap)", stats.DroppedBy[DropUnlabelledSong], wantDropped)
	}
}

func TestConvertDocument_UnlabelledSongBridgesMidSongInstrumentalBreak(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	lines := sampleUnpunctuatedOP()
	// Two 5-line halves separated by a 20s instrumental break while Q0 dialogue runs.
	firstHalf := makeLyricCluster("Q4", 150*time.Second, lines[:5], 4*time.Second, 3500*time.Millisecond, 100)
	secondHalf := makeLyricCluster("Q4", 190*time.Second, lines[5:10], 4*time.Second, 3500*time.Millisecond, 110)

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(append(events, firstHalf...), secondHalf...),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	wantDropped := len(firstHalf) + len(secondHalf)
	if stats.DroppedBy[DropUnlabelledSong] != wantDropped {
		t.Fatalf("DropUnlabelledSong = %d, want %d (mid-song 20s break should bridge)", stats.DroppedBy[DropUnlabelledSong], wantDropped)
	}
}

func TestConvertDocument_UnlabelledSongEdgeGuardPreservesPunctuatedStray(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	opEvents := makeLyricCluster("Q4", 150*time.Second, sampleUnpunctuatedOP(), 4*time.Second, 3500*time.Millisecond, 100)
	// OP ends at 193.5s; a single punctuated dialogue line in Q4 appears 20s later.
	stray := ass.Event{
		Kind:  "Dialogue",
		Start: 213*time.Second + 500*time.Millisecond,
		End:   216 * time.Second,
		Style: "Q4",
		Text:  "Hold on, I need to talk to you.",
		Line:  200,
	}

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(append(events, opEvents...), stray),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.DroppedBy[DropUnlabelledSong] != len(opEvents) {
		t.Fatalf("DropUnlabelledSong = %d, want %d (stray punctuated line must not merge)", stats.DroppedBy[DropUnlabelledSong], len(opEvents))
	}
	if stats.KeptDialogue != 61 {
		t.Errorf("KeptDialogue = %d, want 61", stats.KeptDialogue)
	}
}

func TestConvertDocument_UnlabelledSongEdgeGuardPreservesExclamationAfterDialogueGap(t *testing.T) {
	events := makeEpisodeDialogue("Q0", 60)
	opEvents := makeLyricCluster("Q4", 150*time.Second, sampleUnpunctuatedOP(), 4*time.Second, 3500*time.Millisecond, 100)
	// OP ends at 193.5s; Q0 dialogue occurs at 197s..199.5s inside the 20s gap,
	// followed by a stray Q4 exclamation at 213.5s.
	stray := ass.Event{
		Kind:  "Dialogue",
		Start: 213*time.Second + 500*time.Millisecond,
		End:   216 * time.Second,
		Style: "Q4",
		Text:  "Watch out!",
		Line:  200,
	}

	doc := &ass.Document{
		StyleDefs: standardOpaqueStyleDefs(),
		Events:    append(append(events, opEvents...), stray),
	}

	_, stats, err := ConvertDocument(doc, Options{})
	if err != nil {
		t.Fatalf("ConvertDocument() error: %v", err)
	}
	if stats.DroppedBy[DropUnlabelledSong] != len(opEvents) {
		t.Fatalf("DropUnlabelledSong = %d, want %d (stray exclamation after dialogue gap must not merge)", stats.DroppedBy[DropUnlabelledSong], len(opEvents))
	}
	if stats.KeptDialogue != 61 {
		t.Errorf("KeptDialogue = %d, want 61", stats.KeptDialogue)
	}
}
