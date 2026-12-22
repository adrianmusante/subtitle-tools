package cli

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adrianmusante/subtitle-tools/internal/extract"
	"github.com/adrianmusante/subtitle-tools/internal/mkv"
	"github.com/spf13/cobra"
)

func newExtractTestCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:           extractCmd.Use,
		Short:         extractCmd.Short,
		Args:          extractCmd.Args,
		RunE:          extractCmd.RunE,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	registerExtractFlags(cmd)
	return cmd
}

func writeSampleMKVForCLI(t *testing.T, path string) {
	t.Helper()

	idBytes := func(id uint64) []byte {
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
	sizeVINT := func(size uint64) []byte {
		switch {
		case size < (1<<7)-1:
			return []byte{byte(size) | 0x80}
		case size < (1<<14)-1:
			return []byte{byte(size>>8) | 0x40, byte(size)}
		default:
			return []byte{byte(size>>16) | 0x20, byte(size >> 8), byte(size)}
		}
	}
	elem := func(id uint64, payload []byte) []byte {
		var b bytes.Buffer
		b.Write(idBytes(id))
		b.Write(sizeVINT(uint64(len(payload))))
		b.Write(payload)
		return b.Bytes()
	}
	uElem := func(id uint64, v uint64) []byte {
		if v == 0 {
			return elem(id, []byte{0})
		}
		var raw [8]byte
		binary.BigEndian.PutUint64(raw[:], v)
		s := 0
		for s < 7 && raw[s] == 0 {
			s++
		}
		return elem(id, raw[s:])
	}
	sElem := func(id uint64, s string) []byte { return elem(id, []byte(s)) }
	join := func(parts ...[]byte) []byte {
		var b bytes.Buffer
		for _, p := range parts {
			b.Write(p)
		}
		return b.Bytes()
	}
	blockGroup := func(trackNum uint64, relTS int16, dur uint64, data []byte) []byte {
		var blk bytes.Buffer
		blk.Write(sizeVINT(trackNum))
		var ts [2]byte
		binary.BigEndian.PutUint16(ts[:], uint16(relTS))
		blk.Write(ts[:])
		blk.WriteByte(0)
		blk.Write(data)
		return elem(0xA0, join(elem(0xA1, blk.Bytes()), uElem(0x9B, dur)))
	}

	tracks := elem(0x1654AE6B, join(
		elem(0xAE, join(
			uElem(0xD7, 2), uElem(0x73C5, 200), uElem(0x83, mkv.TrackTypeSubtitle),
			sElem(0x22B59C, "eng"), sElem(0x86, mkv.CodecSRT), sElem(0x536E, "English SDH"),
		)),
		elem(0xAE, join(
			uElem(0xD7, 3), uElem(0x73C5, 300), uElem(0x83, mkv.TrackTypeSubtitle),
			uElem(0x88, 0), sElem(0x22B59C, "spa"), sElem(0x86, mkv.CodecSRT), sElem(0x536E, "Spanish (Latin America)"),
		)),
	))

	cluster := elem(0x1F43B675, join(
		uElem(0xE7, 0),
		blockGroup(2, 1000, 2000, []byte("Hello CLI")),
		blockGroup(3, 1000, 2000, []byte("Hola CLI")),
	))

	data := join(
		elem(0x1A45DFA3, sElem(0x4282, "matroska")),
		elem(0x18538067, join(
			elem(0x1549A966, uElem(0x2AD7B1, mkv.DefaultTimestampScale)),
			tracks,
			cluster,
		)),
	)

	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExtractCLI_List(t *testing.T) {
	tmp := t.TempDir()
	mkvPath := filepath.Join(tmp, "Movie.mkv")
	writeSampleMKVForCLI(t, mkvPath)

	var tableOut bytes.Buffer
	cmd := newExtractTestCommand()
	cmd.SetContext(context.Background())
	cmd.SetOut(&tableOut)
	cmd.SetArgs([]string{"--list", mkvPath})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("--list failed: %v", err)
	}
	table := tableOut.String()
	for _, want := range []string{"TRACK_ID", "S_TEXT/UTF8", "en", "default,hi", "es-419", "Spanish (Latin America)"} {
		if !strings.Contains(table, want) {
			t.Errorf("table output missing %q:\n%s", want, table)
		}
	}

	var jsonOut bytes.Buffer
	cmdJSON := newExtractTestCommand()
	cmdJSON.SetContext(context.Background())
	cmdJSON.SetOut(&jsonOut)
	cmdJSON.SetArgs([]string{"--list", "--json", mkvPath})
	if err := cmdJSON.Execute(); err != nil {
		t.Fatalf("--list --json failed: %v", err)
	}
	rawJSON := jsonOut.String()
	for _, key := range []string{`"track_id"`, `"track_number"`} {
		if !strings.Contains(rawJSON, key) {
			t.Errorf("JSON output missing %s:\n%s", key, rawJSON)
		}
	}
	var parsed []extract.TrackInfo
	if err := json.Unmarshal(jsonOut.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, rawJSON)
	}
	if len(parsed) != 2 || parsed[0].ID != 0 || parsed[0].Number != 2 || parsed[1].ID != 1 || parsed[1].Number != 3 || parsed[1].Language != "es-419" {
		t.Errorf("unexpected JSON tracks: %+v", parsed)
	}
}

func TestExtractCLI_ExtractAndDryRun(t *testing.T) {
	tmp := t.TempDir()
	mkvPath := filepath.Join(tmp, "Movie.mkv")
	writeSampleMKVForCLI(t, mkvPath)

	outDir := filepath.Join(tmp, "subs")
	cmdExtract := newExtractTestCommand()
	cmdExtract.SetContext(context.Background())
	cmdExtract.SetArgs([]string{"-d", outDir, mkvPath})
	if err := cmdExtract.Execute(); err != nil {
		t.Fatalf("extract -d failed: %v", err)
	}
	for _, name := range []string{"Movie.en.hi.srt", "Movie.es-419.srt"} {
		if _, err := os.Stat(filepath.Join(outDir, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}

	singleOut := filepath.Join(tmp, "only-en.srt")
	cmdSingle := newExtractTestCommand()
	cmdSingle.SetContext(context.Background())
	cmdSingle.SetArgs([]string{"--track", "0", "-o", singleOut, mkvPath})
	if err := cmdSingle.Execute(); err != nil {
		t.Fatalf("extract -o failed: %v", err)
	}
	if _, err := os.Stat(singleOut); err != nil {
		t.Errorf("expected %s to exist: %v", singleOut, err)
	}

	dryDir := filepath.Join(tmp, "dry-dest")
	workDir := filepath.Join(tmp, "work")
	cmdDry := newExtractTestCommand()
	cmdDry.SetContext(context.Background())
	cmdDry.SetArgs([]string{"--dry-run", "-d", dryDir, "-w", workDir, "--track", "1", mkvPath})
	if err := cmdDry.Execute(); err != nil {
		t.Fatalf("extract --dry-run failed: %v", err)
	}
	if _, err := os.Stat(dryDir); !os.IsNotExist(err) {
		t.Errorf("expected dry-run not to create %s", dryDir)
	}
}

func TestExtractCLI_ValidationErrors(t *testing.T) {
	tmp := t.TempDir()
	mkvPath := filepath.Join(tmp, "Movie.mkv")
	writeSampleMKVForCLI(t, mkvPath)
	outDir := filepath.Join(tmp, "subs")

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"stdin unsupported", []string{"-"}, "stdin is not supported"},
		{"json without list", []string{"--json", mkvPath}, "--json can only be used with --list"},
		{"output and output-dir", []string{"-o", filepath.Join(tmp, "a.srt"), "-d", outDir, mkvPath}, "cannot be used together"},
		{"invalid track negative", []string{"--track", "-1", mkvPath}, "invalid track ID"},
		{"invalid track alpha", []string{"--track", "abc", mkvPath}, "invalid track ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newExtractTestCommand()
			c.SetContext(context.Background())
			c.SetArgs(tc.args)
			err := c.Execute()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got err=%v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestExtractCLI_FormatHelpers(t *testing.T) {
	var emptyTable bytes.Buffer
	if err := writeTrackListTable(&emptyTable, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(emptyTable.String(), "No subtitle tracks found.") {
		t.Errorf("unexpected empty table: %q", emptyTable.String())
	}

	var emptyJSON bytes.Buffer
	if err := writeTrackListJSON(&emptyJSON, nil); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(emptyJSON.String()) != "[]" {
		t.Errorf("unexpected empty JSON: %q", emptyJSON.String())
	}

	if got := formatTrackFlags(extract.TrackInfo{Supported: true}); got != "-" {
		t.Errorf("formatTrackFlags(none) = %q, want -", got)
	}
	if got := formatTrackFlags(extract.TrackInfo{Forced: true, Supported: false}); got != "forced,unsupported" {
		t.Errorf("formatTrackFlags(forced,unsupported) = %q", got)
	}
}
