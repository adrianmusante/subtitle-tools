package fix

import (
	"strings"
	"testing"
	"time"

	"github.com/adrianmusante/subtitle-tools/internal/srt"
)

func TestMergeSubtitles_ZeroDurationInsideLast_MergesTextKeepsEnd(t *testing.T) {
	subs := []*srt.Subtitle{
		{FromTime: time.Second, ToTime: 3 * time.Second, Text: "Hello"},
		{FromTime: 2 * time.Second, ToTime: 2 * time.Second, Text: "World"},
	}
	got, err := mergeSubtitles(subs, Options{MaxLineLength: DefaultMaxLineLength})
	if err != nil {
		t.Fatalf("mergeSubtitles: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 cue, got %d", len(got))
	}
	if got[0].FromTime != time.Second || got[0].ToTime != 3*time.Second {
		t.Fatalf("expected [1s, 3s], got [%v, %v]", got[0].FromTime, got[0].ToTime)
	}
	if !strings.Contains(got[0].Text, "Hello") || !strings.Contains(got[0].Text, "World") {
		t.Fatalf("expected merged text to keep both lines, got %q", got[0].Text)
	}
}

func TestMergeSubtitles_ZeroDurationOrphan_Dropped(t *testing.T) {
	subs := []*srt.Subtitle{
		{FromTime: 5 * time.Second, ToTime: 5 * time.Second, Text: "Ghost"},
	}
	got, err := mergeSubtitles(subs, Options{MaxLineLength: DefaultMaxLineLength})
	if err != nil {
		t.Fatalf("mergeSubtitles: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected orphan zero-duration cue dropped, got %d cues: %+v", len(got), got)
	}
}

func TestMergeSubtitles_OverlapShorterEnd_DoesNotShrinkCover(t *testing.T) {
	subs := []*srt.Subtitle{
		{FromTime: time.Second, ToTime: 3 * time.Second, Text: "Cover"},
		{FromTime: 2 * time.Second, ToTime: 2500 * time.Millisecond, Text: "Inner"},
	}
	got, err := mergeSubtitles(subs, Options{MaxLineLength: DefaultMaxLineLength})
	if err != nil {
		t.Fatalf("mergeSubtitles: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 cue, got %d", len(got))
	}
	if got[0].ToTime != 3*time.Second {
		t.Fatalf("expected cover ToTime preserved at 3s, got %v", got[0].ToTime)
	}
	if !strings.Contains(got[0].Text, "Cover") || !strings.Contains(got[0].Text, "Inner") {
		t.Fatalf("expected merged text, got %q", got[0].Text)
	}
}

func TestMergeSubtitles_ZeroDurationAbutted_DroppedUnlessAbsorb(t *testing.T) {
	// next.From == last.To → not overlap (< 0); unique text → orphan drop at flush.
	subs := []*srt.Subtitle{
		{FromTime: time.Second, ToTime: 2 * time.Second, Text: "Keep"},
		{FromTime: 2 * time.Second, ToTime: 2 * time.Second, Text: "UniqueFlash"},
	}
	got, err := mergeSubtitles(subs, Options{MaxLineLength: DefaultMaxLineLength})
	if err != nil {
		t.Fatalf("mergeSubtitles: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected only covering cue, got %d", len(got))
	}
	if got[0].Text != "Keep" {
		t.Fatalf("expected only Keep, got %q", got[0].Text)
	}
	if got[0].ToTime != 2*time.Second {
		t.Fatalf("expected ToTime 2s, got %v", got[0].ToTime)
	}
}
