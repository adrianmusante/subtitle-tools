package ass

import (
	"strings"
	"testing"
	"time"
)

func TestParseTimestamp(t *testing.T) {
	tests := []struct {
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{"0:00:41.79", 41*time.Second + 790*time.Millisecond, false},
		{"1:02:03.04", 1*time.Hour + 2*time.Minute + 3*time.Second + 40*time.Millisecond, false},
		{"0:00:05.5", 5*time.Second + 500*time.Millisecond, false},
		{"0:00:05.125", 5*time.Second + 125*time.Millisecond, false},
		{"0:00:05", 5 * time.Second, false},
		{"", 0, true},
		{"00:05.00", 0, true},
		{"0:00:xx.00", 0, true},
		{"0:00:05.ab", 0, true},
	}

	for _, tc := range tests {
		got, err := ParseTimestamp(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseTimestamp(%q) = %v, want error", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseTimestamp(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseTimestamp(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestRead_ASSAndSSA(t *testing.T) {
	input := "\uFEFF[Script Info]\r\n" +
		"; comment line\r\n" +
		"ScriptType: v4.00+\r\n\r\n" +
		"[V4+ Styles]\r\n" +
		"Format: Name, Fontname, Fontsize\r\n" +
		"Style: Main,Cabin,75\r\n" +
		"Style: Sign,Arial,50\r\n\r\n" +
		"[Events]\r\n" +
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\r\n" +
		"Comment: 10,0:00:01.00,0:00:02.00,Main,,0,0,0,,Ignored comment\r\n" +
		"Dialogue: 10,0:00:03.50,0:00:05.25,Main,Alpha,0,0,0,,Hello, world, again!\r\n" +
		"Dialogue: 0,0:00:06.00,0:00:07.00,Sign,,0,0,0,fx,{\\pos(10,20)}A\r\n"

	doc, err := Read(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Read() error: %v", err)
	}

	if len(doc.Styles) != 2 || doc.Styles[0] != "Main" || doc.Styles[1] != "Sign" {
		t.Fatalf("unexpected styles: %#v", doc.Styles)
	}
	mainDef, ok := doc.StyleDefs["main"]
	if !ok || mainDef.Fontname != "Cabin" || mainDef.Fontsize != 75 {
		t.Fatalf("unexpected Main StyleDef: %+v (ok=%v)", mainDef, ok)
	}
	if len(doc.Events) != 3 {
		t.Fatalf("got %d events, want 3", len(doc.Events))
	}

	ev := doc.Events[1]
	if ev.Kind != "Dialogue" || ev.Style != "Main" || ev.Name != "Alpha" {
		t.Errorf("unexpected event metadata: %+v", ev)
	}
	if ev.Start != 3500*time.Millisecond || ev.End != 5250*time.Millisecond {
		t.Errorf("unexpected times: %v -> %v", ev.Start, ev.End)
	}
	if ev.Text != "Hello, world, again!" {
		t.Errorf("commas in text not preserved: got %q", ev.Text)
	}
}

func TestRead_CustomEventFormatOrder(t *testing.T) {
	// SSA v4 uses Marked and Actor instead of Layer and Name.
	input := `[Events]
Format: Marked, Start, End, Style, Actor, MarginL, MarginR, MarginV, Effect, Text
Dialogue: Marked=0,0:00:01.00,0:00:03.00,Default,Hero,0,0,0,,Line one
`
	doc, err := Read(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Read() error: %v", err)
	}
	if len(doc.Events) != 1 {
		t.Fatalf("got %d events, want 1", len(doc.Events))
	}
	if doc.Events[0].Name != "Hero" || doc.Events[0].Text != "Line one" {
		t.Fatalf("unexpected event: %+v", doc.Events[0])
	}
}

func TestRead_MissingEventsSection(t *testing.T) {
	_, err := Read(strings.NewReader("[Script Info]\nTitle: Test\n"))
	if err == nil {
		t.Fatal("expected error for missing [Events] section")
	}
}

func TestRead_EventsMisplacedAfterTrailingSection(t *testing.T) {
	input := `[Script Info]
ScriptType: v4.00+
Comment: non-event metadata before [Events]

[V4+ Styles]
Format: Name, Fontname, Fontsize
Style: Default,Cabin,75

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Comment: 0,0:22:04.97,0:22:05.01,OP_eng,,0,0,0,,First frame of ED

[Aegisub Extradata]
Data: 2,a-mo,e{"uuid"#3A"abc"}
Comment: non-event line in extradata
Dialogue: 20,0:00:06.24,0:00:08.90,Default,,0,0,0,,Handler One to Undertaker:
Dialogue: 20,0:00:08.90,0:00:13.56,Default,,0,0,0,,Enemy interception forces detected.
`
	doc, err := Read(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Read() error: %v", err)
	}
	if len(doc.Events) != 3 {
		t.Fatalf("got %d events, want 3: %+v", len(doc.Events), doc.Events)
	}
	if doc.Events[0].Kind != "Comment" {
		t.Errorf("event 0 kind = %q, want Comment", doc.Events[0].Kind)
	}
	if doc.Events[1].Kind != "Dialogue" || doc.Events[1].Text != "Handler One to Undertaker:" {
		t.Errorf("unexpected event 1: %+v", doc.Events[1])
	}
	if doc.Events[2].Kind != "Dialogue" || doc.Events[2].Text != "Enemy interception forces detected." {
		t.Errorf("unexpected event 2: %+v", doc.Events[2])
	}
}

type analyzeTextCase struct {
	name      string
	raw       string
	wantClean string
	drawing   bool
	karaoke   bool
	pos       bool
	anim      bool
}

func assertTextFeatures(t *testing.T, feat TextFeatures, tc analyzeTextCase) {
	t.Helper()
	if feat.CleanText != tc.wantClean {
		t.Errorf("CleanText = %q, want %q", feat.CleanText, tc.wantClean)
	}
	if feat.DrawingOnly != tc.drawing {
		t.Errorf("DrawingOnly = %v, want %v", feat.DrawingOnly, tc.drawing)
	}
	if feat.HasKaraokeTag != tc.karaoke {
		t.Errorf("HasKaraokeTag = %v, want %v", feat.HasKaraokeTag, tc.karaoke)
	}
	if feat.HasPositioningTag != tc.pos {
		t.Errorf("HasPositioningTag = %v, want %v", feat.HasPositioningTag, tc.pos)
	}
	if feat.HasAnimationTag != tc.anim {
		t.Errorf("HasAnimationTag = %v, want %v", feat.HasAnimationTag, tc.anim)
	}
}

func TestAnalyzeText(t *testing.T) {
	tests := []analyzeTextCase{
		{
			name:      "italics and inline editor comment",
			raw:       `{\i1}He{\i0} is the one who put \Nthe counterfeit bills in circulation.{He's the one!}`,
			wantClean: "He is the one who put\nthe counterfeit bills in circulation.",
		},
		{
			name:      "soft break and hard space",
			raw:       `Hello\nworld\hagain`,
			wantClean: "Hello world again",
		},
		{
			name:      "chapter marker comment only",
			raw:       `{chptr}`,
			wantClean: "",
		},
		{
			name:      "vector drawing p1",
			raw:       `{\fad(540,540)\an7\pos(1805,841.4)\p1\iclip(m 0 0)}m 0 0 l 100 0 100 100`,
			wantClean: "",
			drawing:   true,
			pos:       true,
		},
		{
			name:      "drawing switched off with p0",
			raw:       `{\p1}m 0 0 l 10 10{\p0}Visible text`,
			wantClean: "Visible text",
			drawing:   false,
		},
		{
			name:      "karaoke tags",
			raw:       `{\k35}Shin{\kf40}ji{\ko20}te`,
			wantClean: "Shinjite",
			karaoke:   true,
		},
		{
			name:      "positioned and animated sign",
			raw:       `{\an5\pos(824.2,1015)\t(-50,-50,\alpha&HFF&)}That`,
			wantClean: "That",
			pos:       true,
			anim:      true,
		},
		{
			name:      "move sets both pos and anim",
			raw:       `{\move(10,10,200,200)}Title`,
			wantClean: "Title",
			pos:       true,
			anim:      true,
		},
		{
			name:      "pbo tag is not drawing",
			raw:       `{\pbo-10}Regular text`,
			wantClean: "Regular text",
			drawing:   false,
		},
		{
			name:      "unclosed brace kept literally",
			raw:       `Value {not closed`,
			wantClean: "Value {not closed",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertTextFeatures(t, AnalyzeText(tc.raw), tc)
		})
	}
}
