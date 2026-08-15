package fix

import (
	"testing"
	"time"

	"github.com/adrianmusante/subtitle-tools/internal/srt"
)

func TestShouldAbsorbShortDuplicate(t *testing.T) {
	base := 10 * time.Second
	tests := []struct {
		name string
		last *srt.Subtitle
		next *srt.Subtitle
		want bool
	}{
		{
			name: "identical flash abutted",
			last: &srt.Subtitle{FromTime: base, ToTime: base + 80*time.Millisecond, Text: "Las afueras de Kanazi"},
			next: &srt.Subtitle{FromTime: base + 80*time.Millisecond, ToTime: base + 160*time.Millisecond, Text: "Las afueras de Kanazi"},
			want: true,
		},
		{
			name: "identical flash small gap under threshold",
			last: &srt.Subtitle{FromTime: base, ToTime: base + 40*time.Millisecond, Text: "fuminijirareru dake no hana"},
			next: &srt.Subtitle{FromTime: base + 130*time.Millisecond, ToTime: base + 130*time.Millisecond, Text: "fuminijirareru dake no hana"},
			want: true,
		},
		{
			name: "identical text but gap too large",
			last: &srt.Subtitle{FromTime: base, ToTime: base + 100*time.Millisecond, Text: "Hello"},
			next: &srt.Subtitle{FromTime: base + time.Second, ToTime: base + time.Second + 50*time.Millisecond, Text: "Hello"},
			want: false,
		},
		{
			name: "Her substring of Here after layout join",
			last: &srt.Subtitle{
				FromTime: base,
				ToTime:   base + 250*time.Millisecond,
				Text:     "I Was a Here you go.\nI Was a H",
			},
			next: &srt.Subtitle{
				FromTime: base + 250*time.Millisecond,
				ToTime:   base + 370*time.Millisecond,
				Text:     "I Was a Her",
			},
			want: false,
		},
		{
			name: "short word substring of previous phrase",
			last: &srt.Subtitle{FromTime: base, ToTime: base + time.Second, Text: "Shall we go then?"},
			next: &srt.Subtitle{FromTime: base + time.Second, ToTime: base + time.Second + 50*time.Millisecond, Text: "a"},
			want: false,
		},
		{
			name: "next lines are exact subset of last lines",
			last: &srt.Subtitle{FromTime: base, ToTime: base + 200*time.Millisecond, Text: "Title A\nTitle B"},
			next: &srt.Subtitle{FromTime: base + 200*time.Millisecond, ToTime: base + 280*time.Millisecond, Text: "Title A"},
			want: true,
		},
		{
			name: "duration too long even if text matches",
			last: &srt.Subtitle{FromTime: base, ToTime: base + 200*time.Millisecond, Text: "Same"},
			next: &srt.Subtitle{FromTime: base + 200*time.Millisecond, ToTime: base + 400*time.Millisecond, Text: "Same"},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldAbsorbShortDuplicate(tt.last, tt.next)
			if got != tt.want {
				t.Fatalf("shouldAbsorbShortDuplicate() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCueTextRepeatedByLines(t *testing.T) {
	tests := []struct {
		name string
		last string
		next string
		want bool
	}{
		{name: "equal multiline", last: "A\nB", next: "A\nB", want: true},
		{name: "subset lines", last: "A\nB\nC", next: "B", want: true},
		{name: "substring not line", last: "I Was a Here you go.", next: "I Was a Her", want: false},
		{name: "empty next", last: "A", next: "", want: false},
		{name: "extra next line", last: "A", next: "A\nB", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cueTextRepeatedByLines(tt.last, tt.next)
			if got != tt.want {
				t.Fatalf("cueTextRepeatedByLines() = %v, want %v", got, tt.want)
			}
		})
	}
}
