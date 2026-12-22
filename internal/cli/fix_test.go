package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adrianmusante/subtitle-tools/internal/fs"
	"github.com/spf13/cobra"
)

const (
	updateCLIGoldenEnv         = "UPDATE_CLI_GOLDEN"
	updateFixGoldenEnv         = "UPDATE_FIX_GOLDEN"
	mismatchContextBeforeLines = 10
	mismatchContextAfterLines  = 2
)

type cliRegressionCase struct {
	Args           []string `json:"args"`
	ExpectedTarget string   `json:"expected_target"`
}

type goldenSuiteSpec struct {
	casesRoot         string
	updateEnv         string
	inputFilename     string
	defaultTarget     string
	validTargets      []string
	newCommand        func() *cobra.Command
	resolveActualPath func(target, runDir, inputPath, outputPath string) string
}

func TestFixCLI_RegressionCases(t *testing.T) {
	runGoldenRegressionSuite(t, goldenSuiteSpec{
		casesRoot:     filepath.Join("testdata", "fix", "cases"),
		updateEnv:     updateFixGoldenEnv,
		inputFilename: "input.srt",
		defaultTarget: "input",
		validTargets:  []string{"input", "output"},
		newCommand:    newFixTestCommand,
		resolveActualPath: func(target, _ string, inputPath, outputPath string) string {
			return resolveActualPath(target, inputPath, outputPath)
		},
	})
}

func runGoldenRegressionSuite(t *testing.T, spec goldenSuiteSpec) {
	t.Helper()

	entries, err := os.ReadDir(spec.casesRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			t.Skipf("no regression cases found under %s", spec.casesRoot)
		}
		t.Fatalf("ReadDir(%s): %v", spec.casesRoot, err)
	}

	updateGolden := os.Getenv(spec.updateEnv) == "1" || os.Getenv(updateCLIGoldenEnv) == "1"

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		caseDir := filepath.Join(spec.casesRoot, entry.Name())
		t.Run(entry.Name(), func(t *testing.T) {
			t.Parallel()
			runSingleGoldenCase(t, spec, caseDir, updateGolden)
		})
	}
}

func runSingleGoldenCase(t *testing.T, spec goldenSuiteSpec, caseDir string, updateGolden bool) {
	t.Helper()

	cfg, err := loadCLIRegressionCase(filepath.Join(caseDir, "case.json"), spec.defaultTarget, spec.validTargets)
	if err != nil {
		t.Fatalf("load case config: %v", err)
	}

	runDir := t.TempDir()
	workDir := filepath.Join(runDir, "workdir")
	inputRunPath := filepath.Join(runDir, spec.inputFilename)
	outputRunPath := filepath.Join(runDir, "output.srt")

	if err := fs.CopyFile(filepath.Join(caseDir, spec.inputFilename), inputRunPath); err != nil {
		t.Fatalf("copy input fixture: %v", err)
	}

	cmd := spec.newCommand()
	cmd.SetContext(context.Background())
	cmd.SetArgs(materializeArgs(cfg.Args, inputRunPath, outputRunPath, workDir))
	if err := cmd.Execute(); err != nil {
		t.Fatalf("command execution failed: %v", err)
	}

	actualPath := spec.resolveActualPath(cfg.ExpectedTarget, runDir, inputRunPath, outputRunPath)
	compareOrUpdateGolden(t, actualPath, filepath.Join(caseDir, "expected.srt"), updateGolden)
}

func compareOrUpdateGolden(t *testing.T, actualPath, expectedPath string, updateGolden bool) {
	t.Helper()

	if updateGolden {
		if err := fs.CopyFile(actualPath, expectedPath); err != nil {
			t.Fatalf("update golden expected: %v", err)
		}
		return
	}

	actualB, readActualErr := os.ReadFile(actualPath)
	expectedB, readExpectedErr := os.ReadFile(expectedPath)
	if readActualErr != nil || readExpectedErr != nil {
		t.Fatalf("failed to read files for comparison (actualErr=%v, expectedErr=%v)", readActualErr, readExpectedErr)
	}

	if !bytes.Equal(normalizeLineEndings(expectedB), normalizeLineEndings(actualB)) {
		t.Fatalf("output mismatch\n%s", buildMismatchReport(expectedPath, actualPath, expectedB, actualB))
	}
}

func loadCLIRegressionCase(path, defaultTarget string, validTargets []string) (cliRegressionCase, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return cliRegressionCase{}, err
	}
	var cfg cliRegressionCase
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cliRegressionCase{}, err
	}
	if len(cfg.Args) == 0 {
		return cliRegressionCase{}, fmt.Errorf("case has no args: %s", path)
	}
	cfg.ExpectedTarget = strings.ToLower(strings.TrimSpace(cfg.ExpectedTarget))
	if cfg.ExpectedTarget == "" {
		cfg.ExpectedTarget = defaultTarget
	}
	if !containsString(validTargets, cfg.ExpectedTarget) {
		return cliRegressionCase{}, fmt.Errorf("invalid expected_target %q in %s", cfg.ExpectedTarget, path)
	}
	return cfg, nil
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func buildMismatchReport(expectedPath, actualPath string, expectedB, actualB []byte) string {
	expectedLines := strings.Split(string(normalizeLineEndings(expectedB)), "\n")
	actualLines := strings.Split(string(normalizeLineEndings(actualB)), "\n")

	diffIdx := firstDifferentLine(expectedLines, actualLines)
	if diffIdx < 0 {
		return fmt.Sprintf("files differ but no line-level mismatch found\nexpected: %s\nactual: %s", expectedPath, actualPath)
	}

	lineNumber := diffIdx + 1
	start := diffIdx - mismatchContextBeforeLines
	if start < 0 {
		start = 0
	}
	endExpected := windowEnd(expectedLines, diffIdx, mismatchContextAfterLines)
	endActual := windowEnd(actualLines, diffIdx, mismatchContextAfterLines)

	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "first difference at line %d\n", lineNumber)
	_, _ = fmt.Fprintf(&b, "expected (%s), showing lines %d-%d:\n%s\n", expectedPath, start+1, endExpected+1, formatLineWindow(expectedLines, start, diffIdx, endExpected))
	_, _ = fmt.Fprintf(&b, "actual (%s), showing lines %d-%d:\n%s", actualPath, start+1, endActual+1, formatLineWindow(actualLines, start, diffIdx, endActual))
	return b.String()
}

func normalizeLineEndings(b []byte) []byte {
	// Normalize CRLF to LF so fixture checks remain stable across OS defaults.
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}

func firstDifferentLine(expectedLines, actualLines []string) int {
	maxShared := len(expectedLines)
	if len(actualLines) < maxShared {
		maxShared = len(actualLines)
	}
	for i := 0; i < maxShared; i++ {
		if expectedLines[i] != actualLines[i] {
			return i
		}
	}
	if len(expectedLines) != len(actualLines) {
		return maxShared
	}
	return -1
}

func windowEnd(lines []string, diffIdx, contextAfter int) int {
	if diffIdx >= len(lines) {
		// Length mismatch where this side already ended; only show a single EOF marker line.
		return diffIdx
	}
	end := diffIdx + contextAfter
	if end >= len(lines) {
		return len(lines) - 1
	}
	return end
}

func formatLineWindow(lines []string, start, diffIdx, end int) string {
	var b strings.Builder
	for i := start; i <= end; i++ {
		lineContent := "<EOF>"
		if i < len(lines) {
			lineContent = strings.TrimSuffix(lines[i], "\r")
		}

		prefix := " "
		if i == diffIdx {
			prefix = ">"
		}
		_, _ = fmt.Fprintf(&b, "%s %6d | %s\n", prefix, i+1, lineContent)
	}
	return strings.TrimRight(b.String(), "\n")
}

func materializeArgs(args []string, inputPath, outputPath, workdir string) []string {
	replacer := strings.NewReplacer(
		"{{input}}", inputPath,
		"{{output}}", outputPath,
		"{{workdir}}", workdir,
	)
	resolved := make([]string, 0, len(args))
	for _, arg := range args {
		resolved = append(resolved, replacer.Replace(arg))
	}
	return resolved
}

func resolveActualPath(expectedTarget, inputPath, outputPath string) string {
	if expectedTarget == "output" {
		return outputPath
	}
	return inputPath
}

func newFixTestCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:           fixCmd.Use,
		Short:         fixCmd.Short,
		Args:          fixCmd.Args,
		RunE:          fixCmd.RunE,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	registerFixFlags(cmd)

	return cmd
}
