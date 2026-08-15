package fix

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adrianmusante/subtitle-tools/internal/run"
)

func TestDedupeCueLines(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "exact consecutive duplicate",
			in:   "I love you (can you hear me?)\nI love you (can you hear me?)",
			want: "I love you (can you hear me?)",
		},
		{
			name: "preserve dialogue dash echoes",
			in:   "- ¡Panter!\n- ¡Panter!",
			want: "- ¡Panter!\n- ¡Panter!",
		},
		{
			name: "preserve hola dialogue",
			in:   "- Hola.\n- Hola.",
			want: "- Hola.\n- Hola.",
		},
		{
			name: "preserve spanish exclamation echo",
			in:   "¡Mamá!\n¡Mamá!",
			want: "¡Mamá!\n¡Mamá!",
		},
		{
			name: "preserve short english exclamation echo",
			in:   "Mom!\nMom!",
			want: "Mom!\nMom!",
		},
		{
			name: "echo overflow forces strict single line",
			in:   "Mom!\nMom!\nMom!",
			want: "Mom!",
		},
		{
			name: "dialogue overflow forces strict single line",
			in:   "- Hola.\n- Hola.\n- Hola.",
			want: "- Hola.",
		},
		{
			name: "normal spam forces strict and collapses dialogue echo",
			in:   "Manager\nManager\n- Hola.\n- Hola.",
			want: "Manager\n- Hola.",
		},
		{
			name: "dedupe long sentence ending with bang",
			in:   "Everyone has pretty different abilities!\nEveryone has pretty different abilities!",
			want: "Everyone has pretty different abilities!",
		},
		{
			name: "label and repeated manager",
			in:   "To:\nManager\nManager\nManager\nTo:\nManager",
			want: "To:\nManager",
		},
		{
			name: "hero profile interleaved with dialogue",
			in: "(Hero)\n" +
				"Offensive and defensive all-rounder.\n" +
				"Can equip all weapons and use basic magic.\n" +
				"I told you there was a chance\n" +
				"(Hero)\n" +
				"Offensive and defensive all-rounder.\n" +
				"Can equip all weapons and use basic magic.\n" +
				"she'd be alive, didn't I?",
			want: "(Hero)\n" +
				"Offensive and defensive all-rounder.\n" +
				"Can equip all weapons and use basic magic.\n" +
				"I told you there was a chance\n" +
				"she'd be alive, didn't I?",
		},
		{
			name: "name list with non-consecutive repeats",
			in: "Mami\n" +
				"Mihochi\n" +
				"Akira\n" +
				"People who liked this post\n" +
				"Mami\n" +
				"Mihochi\n" +
				"Akira\n" +
				"Akira\n" +
				"Haruka\n" +
				"Akira\n" +
				"Haruka",
			want: "Mami\n" +
				"Mihochi\n" +
				"Akira\n" +
				"People who liked this post\n" +
				"Haruka",
		},
		{
			name: "empty and whitespace lines ignored",
			in:   "Hello\n\n  \nHello\nWorld",
			want: "Hello\nWorld",
		},
		{
			name: "pure spelling preserved without dedupe",
			in:   "H\nE\nL\nL\nO",
			want: "H\nE\nL\nL\nO",
		},
		{
			name: "pure short spelling preserved without dedupe",
			in:   "A\nN\nN\nA",
			want: "A\nN\nN\nA",
		},
		{
			name: "short noise with phrase kept",
			in:   "A\nB\nC\nHello",
			want: "A\nB\nC\nHello",
		},
		{
			name: "interleaved short numeric runs kept",
			in:   "1\n2\n- Este es el final\n3\n4",
			want: "1\n2\n- Este es el final\n3\n4",
		},
		{
			name: "leading long run stripped trailing short kept",
			in:   "1\n2\n3\n4\n- Este es el final\n3\n4",
			want: "- Este es el final\n3\n4",
		},
		{
			name: "long runs on both sides of phrase stripped",
			in:   "1\n2\n3\n4\n- Este es el final\n1\n2\n3\n4",
			want: "- Este es el final",
		},
		{
			name: "long spelling noise stripped leaving phrase",
			in: "7\n" +
				"T\nH\nS\nQ\nU\nA\nD\nR\nO\nN\n" +
				"Z\nU\nM\nH\nI\nR\n" +
				"C-Can you believe it?",
			want: "C-Can you believe it?",
		},
		{
			name: "long spelling noise stripped leaving deduped phrase",
			in:   "H\nE\nL\nL\nO\nManager\nManager",
			want: "Manager",
		},
		{
			name: "empty input",
			in:   "",
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := dedupeCueLines(tt.in)
			if got != tt.want {
				t.Fatalf("dedupeCueLines()\ngot:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestFixFile_OverlapIdenticalText_DedupesLines(t *testing.T) {
	workdir, cleanup, err := run.NewWorkdir("", "test")
	if err != nil {
		t.Fatalf("NewWorkdir: %v", err)
	}
	defer cleanup()

	input := filepath.Join(workdir, "in.srt")
	orig := strings.Join([]string{
		"1",
		"00:00:01,000 --> 00:00:02,000",
		"I love you (can you hear me?)",
		"",
		"2",
		"00:00:01,500 --> 00:00:03,000",
		"I love you (can you hear me?)",
		"",
	}, "\n")
	if err := os.WriteFile(input, []byte(orig), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	opts := Options{
		InputPath:      input,
		OutputPath:     input,
		DryRun:         false,
		WorkDir:        workdir,
		MaxLineLength:  DefaultMaxLineLength,
		SkipWordsMerge: false,
		SkipTranslator: true,
		CreateBackup:   false,
	}

	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatalf("Run: %v", err)
	}

	got, err := os.ReadFile(input)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	want := strings.Join([]string{
		"1",
		"00:00:01,000 --> 00:00:03,000",
		"I love you (can you hear me?)",
		"",
		"",
	}, "\n")
	if string(got) != want {
		t.Fatalf("overlap identical text dedupe mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestFixFile_SameLineRepeatedPhrase_DedupesAfterLayout covers the case where a
// repeated phrase lives on one line (so pre-layout dedupe is a no-op), layout
// splits it into two identical lines, and post-layout dedupe must collapse them
// in a single fix pass.
func TestFixFile_SameLineRepeatedPhrase_DedupesAfterLayout(t *testing.T) {
	workdir, cleanup, err := run.NewWorkdir("", "test")
	if err != nil {
		t.Fatalf("NewWorkdir: %v", err)
	}
	defer cleanup()

	phrase := "Why do you need to protect me?"
	sameLine := phrase + " " + phrase
	// Sanity: layout alone must produce the duplicate-line intermediate form.
	if got := layoutSubtitleLines(sameLine, DefaultMaxLineLength, false); got != phrase+"\n"+phrase {
		t.Fatalf("precondition layoutSubtitleLines()\ngot:\n%q\nwant:\n%q", got, phrase+"\n"+phrase)
	}

	input := filepath.Join(workdir, "in.srt")
	orig := strings.Join([]string{
		"1",
		"00:00:01,000 --> 00:00:03,000",
		sameLine,
		"",
	}, "\n")
	if err := os.WriteFile(input, []byte(orig), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	opts := Options{
		InputPath:      input,
		OutputPath:     input,
		DryRun:         false,
		WorkDir:        workdir,
		MaxLineLength:  DefaultMaxLineLength,
		SkipWordsMerge: false,
		SkipTranslator: true,
		CreateBackup:   false,
	}

	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatalf("Run: %v", err)
	}

	got, err := os.ReadFile(input)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	want := strings.Join([]string{
		"1",
		"00:00:01,000 --> 00:00:03,000",
		phrase,
		"",
		"",
	}, "\n")
	if string(got) != want {
		t.Fatalf("same-line repeated phrase post-layout dedupe mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}

	// Second pass must be a no-op (idempotent).
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatalf("Run second pass: %v", err)
	}
	got2, err := os.ReadFile(input)
	if err != nil {
		t.Fatalf("ReadFile second pass: %v", err)
	}
	if string(got2) != want {
		t.Fatalf("second pass not idempotent\ngot:\n%s\nwant:\n%s", got2, want)
	}
}
