package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

const updateConvertGoldenEnv = "UPDATE_CONVERT_GOLDEN"

func newConvertTestCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:           convertCmd.Use,
		Short:         convertCmd.Short,
		Args:          convertCmd.Args,
		RunE:          convertCmd.RunE,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	registerConvertFlags(cmd)
	return cmd
}

func TestConvertCLI_RegressionCases(t *testing.T) {
	runGoldenRegressionSuite(t, goldenSuiteSpec{
		casesRoot:     filepath.Join("testdata", "convert", "cases"),
		updateEnv:     updateConvertGoldenEnv,
		inputFilename: "input.ass",
		defaultTarget: "default",
		validTargets:  []string{"default", "output"},
		newCommand:    newConvertTestCommand,
		resolveActualPath: func(target, runDir, _ string, outputPath string) string {
			if target == "output" {
				return outputPath
			}
			return filepath.Join(runDir, "input.srt")
		},
	})
}

func TestConvertCLI_DefaultAndFlags(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "sample.ass")
	assData := `[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:01.00,0:00:03.00,Main,,0,0,0,,Hello world!
Dialogue: 0,0:00:04.00,0:00:06.00,Shadow-OP-ENG,,0,0,0,,Opening lyric
`
	if err := os.WriteFile(inPath, []byte(assData), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := newConvertTestCommand()
	cmd.SetContext(context.Background())
	cmd.SetArgs([]string{inPath})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("convert command failed: %v", err)
	}

	outPath := filepath.Join(tmp, "sample.srt")
	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	text := string(got)
	if !strings.Contains(text, "Hello world!") {
		t.Errorf("expected dialogue in output, got:\n%s", text)
	}
	if strings.Contains(text, "Opening lyric") {
		t.Errorf("expected opening lyric to be filtered, got:\n%s", text)
	}

	// Dry-run with --keep-songs should succeed even though sample.srt already exists.
	workDir := filepath.Join(tmp, "work")
	cmdDry := newConvertTestCommand()
	cmdDry.SetContext(context.Background())
	cmdDry.SetArgs([]string{"--dry-run", "--keep-songs", "-w", workDir, inPath})
	if err := cmdDry.Execute(); err != nil {
		t.Fatalf("dry-run convert failed: %v", err)
	}
}
