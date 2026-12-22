package mkv

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"math"
	"strings"
	"testing"
	"time"
)

// --- Synthetic EBML/Matroska builder helpers for tests ---

func ebmlIDBytes(id uint64) []byte {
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

func ebmlSizeVINT(size uint64) []byte {
	switch {
	case size < (1<<7)-1:
		return []byte{byte(size) | 0x80}
	case size < (1<<14)-1:
		return []byte{byte(size>>8) | 0x40, byte(size)}
	case size < (1<<21)-1:
		return []byte{byte(size>>16) | 0x20, byte(size >> 8), byte(size)}
	default:
		return []byte{byte(size>>24) | 0x10, byte(size >> 16), byte(size >> 8), byte(size)}
	}
}

func ebmlElem(id uint64, payload []byte) []byte {
	var buf bytes.Buffer
	buf.Write(ebmlIDBytes(id))
	buf.Write(ebmlSizeVINT(uint64(len(payload))))
	buf.Write(payload)
	return buf.Bytes()
}

func ebmlUnknownMaster(id uint64, payload []byte) []byte {
	var buf bytes.Buffer
	buf.Write(ebmlIDBytes(id))
	// 8-byte unknown size VINT.
	buf.Write([]byte{0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF})
	buf.Write(payload)
	return buf.Bytes()
}

func ebmlUint(id uint64, v uint64) []byte {
	if v == 0 {
		return ebmlElem(id, []byte{0})
	}
	var raw [8]byte
	binary.BigEndian.PutUint64(raw[:], v)
	start := 0
	for start < 7 && raw[start] == 0 {
		start++
	}
	return ebmlElem(id, raw[start:])
}

func ebmlFloat64(id uint64, v float64) []byte {
	var raw [8]byte
	binary.BigEndian.PutUint64(raw[:], math.Float64bits(v))
	return ebmlElem(id, raw[:])
}

func ebmlString(id uint64, s string) []byte {
	return ebmlElem(id, []byte(s))
}

func ebmlJoin(parts ...[]byte) []byte {
	var buf bytes.Buffer
	for _, p := range parts {
		buf.Write(p)
	}
	return buf.Bytes()
}

func ebmlHeader(docType string) []byte {
	return ebmlElem(idEBML, ebmlString(idDocType, docType))
}

func makeBlockPayload(trackNum uint64, relTS int16, flags byte, data []byte) []byte {
	var buf bytes.Buffer
	buf.Write(ebmlSizeVINT(trackNum))
	var ts [2]byte
	binary.BigEndian.PutUint16(ts[:], uint16(relTS))
	buf.Write(ts[:])
	buf.WriteByte(flags)
	buf.Write(data)
	return buf.Bytes()
}

func makeBlockGroup(trackNum uint64, relTS int16, duration uint64, data []byte, additional []byte) []byte {
	parts := [][]byte{
		ebmlElem(idBlock, makeBlockPayload(trackNum, relTS, 0, data)),
		ebmlUint(idBlockDuration, duration),
	}
	if len(additional) > 0 {
		blockMore := ebmlElem(idBlockMore, ebmlJoin(
			ebmlUint(idBlockAddID, 1),
			ebmlElem(idBlockAdditional, additional),
		))
		parts = append(parts, ebmlElem(idBlockAdditions, blockMore))
	}
	return ebmlElem(idBlockGroup, ebmlJoin(parts...))
}

func zlibCompress(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildAllTextCodecsMKV(t *testing.T) []byte {
	t.Helper()

	assHeader := "[Script Info]\nTitle: Test\nScriptType: v4.00+\n\n[V4+ Styles]\nFormat: Name, Fontname\nStyle: Default,Arial\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"
	vttHeader := "WEBVTT\n\nSTYLE\n::cue { color: white; }"

	tracks := ebmlElem(idTracks, ebmlJoin(
		// Track 1: Video (should be skipped)
		ebmlElem(idTrackEntry, ebmlJoin(
			ebmlUint(idTrackNumber, 1),
			ebmlUint(idTrackUID, 1001),
			ebmlUint(idTrackType, TrackTypeVideo),
			ebmlString(idCodecID, "V_MPEG4/ISO/AVC"),
		)),
		// Track 2: SRT (English, default omitted => true, language omitted => "eng")
		ebmlElem(idTrackEntry, ebmlJoin(
			ebmlUint(idTrackNumber, 2),
			ebmlUint(idTrackUID, 2002),
			ebmlUint(idTrackType, TrackTypeSubtitle),
			ebmlString(idCodecID, CodecSRT),
			ebmlString(idTrackName, "English"),
		)),
		// Track 3: ASS (Spanish Latin America via LanguageIETF, zlib compressed frames)
		ebmlElem(idTrackEntry, ebmlJoin(
			ebmlUint(idTrackNumber, 3),
			ebmlUint(idTrackUID, 3003),
			ebmlUint(idTrackType, TrackTypeSubtitle),
			ebmlUint(idFlagDefault, 0),
			ebmlUint(idFlagForced, 1),
			ebmlString(idLanguage, "spa"),
			ebmlString(idLanguageIETF, "es-419"),
			ebmlString(idCodecID, CodecASS),
			ebmlElem(idCodecPrivate, []byte(assHeader)),
			ebmlString(idTrackName, "Spanish (Latin America)"),
			ebmlElem(idContentEncodings, ebmlElem(idContentEncoding, ebmlJoin(
				ebmlUint(idContentEncodingOrder, 0),
				ebmlUint(idContentEncodingScope, encodingScopeFrame),
				ebmlUint(idContentEncodingType, encodingTypeCompression),
				ebmlElem(idContentCompression, ebmlUint(idContentCompAlgo, compAlgoZlib)),
			))),
		)),
		// Track 4: WebVTT (HI flag set)
		ebmlElem(idTrackEntry, ebmlJoin(
			ebmlUint(idTrackNumber, 4),
			ebmlUint(idTrackUID, 4004),
			ebmlUint(idTrackType, TrackTypeSubtitle),
			ebmlUint(idFlagDefault, 0),
			ebmlUint(idFlagHearingImpaired, 1),
			ebmlString(idLanguage, "eng"),
			ebmlString(idCodecID, CodecWebVTT),
			ebmlElem(idCodecPrivate, []byte(vttHeader)),
		)),
		// Track 5: PGS bitmap subtitle (unsupported for text extraction)
		ebmlElem(idTrackEntry, ebmlJoin(
			ebmlUint(idTrackNumber, 5),
			ebmlUint(idTrackUID, 5005),
			ebmlUint(idTrackType, TrackTypeSubtitle),
			ebmlUint(idFlagDefault, 0),
			ebmlString(idLanguage, "jpn"),
			ebmlString(idCodecID, "S_HDMV/PGS"),
		)),
	))

	info := ebmlElem(idInfo, ebmlJoin(
		ebmlUint(idTimestampScale, DefaultTimestampScale),
		ebmlFloat64(idDuration, 60000),
	))

	// Big fake video frame to verify fast seeking skips it.
	videoPayload := bytes.Repeat([]byte{0xAB}, 64*1024)

	// ASS cues deliberately placed out of ReadOrder in the cluster.
	assCue2 := zlibCompress(t, []byte("2,0,Default,Hero,0,0,0,,Second line, with comma"))
	assCue1 := zlibCompress(t, []byte("1,0,Default,Hero,0,0,0,,First line"))

	cluster1 := ebmlElem(idCluster, ebmlJoin(
		ebmlUint(idClusterTimestamp, 1000),
		ebmlElem(idSimpleBlock, makeBlockPayload(1, 0, 0x80, videoPayload)),
		makeBlockGroup(2, 500, 2000, []byte("Hello\r\nworld\x00"), nil),
		makeBlockGroup(3, 1000, 1500, assCue2, nil),
		makeBlockGroup(3, 0, 1000, assCue1, nil),
		makeBlockGroup(4, 200, 1800, []byte("[music plays]"), []byte("align:start\ncue-1\nNOTE intro")),
	))

	cluster2 := ebmlElem(idCluster, ebmlJoin(
		ebmlUint(idClusterTimestamp, 5000),
		// Negative relative timestamp: 5000 + (-200) = 4800ms.
		makeBlockGroup(2, -200, 1200, []byte("Second cue"), nil),
	))

	return ebmlJoin(
		ebmlHeader("matroska"),
		ebmlElem(idSegment, ebmlJoin(info, tracks, cluster1, cluster2)),
	)
}

func assertAllTextCodecsReadInfo(t *testing.T, mkvData []byte) {
	t.Helper()

	fi, err := ReadInfo(bytes.NewReader(mkvData))
	if err != nil {
		t.Fatalf("ReadInfo failed: %v", err)
	}
	if fi.DocType != "matroska" {
		t.Errorf("DocType = %q, want matroska", fi.DocType)
	}
	if fi.Duration != 60*time.Second {
		t.Errorf("Duration = %v, want 60s", fi.Duration)
	}
	if len(fi.Tracks) != 5 {
		t.Fatalf("got %d total tracks, want 5", len(fi.Tracks))
	}
	for i, tr := range fi.Tracks {
		if tr.Index != i {
			t.Errorf("track %d Index = %d, want %d", i, tr.Index, i)
		}
	}
	assertAllTextCodecsSubtitleTracks(t, fi.SubtitleTracks())
}

func assertAllTextCodecsSubtitleTracks(t *testing.T, subs []Track) {
	t.Helper()

	if len(subs) != 4 {
		t.Fatalf("got %d subtitle tracks, want 4", len(subs))
	}
	if subs[0].Index != 1 || subs[0].Number != 2 {
		t.Errorf("sub 0 Index/Number = (%d, %d), want (1, 2)", subs[0].Index, subs[0].Number)
	}
	if subs[3].Index != 4 || subs[3].Number != 5 {
		t.Errorf("sub 3 Index/Number = (%d, %d), want (4, 5)", subs[3].Index, subs[3].Number)
	}
	if !subs[0].FlagDefault || subs[0].Language != "eng" {
		t.Errorf("track 2 defaults wrong: default=%v lang=%q", subs[0].FlagDefault, subs[0].Language)
	}
	if subs[1].FlagDefault || !subs[1].FlagForced || subs[1].LanguageIETF != "es-419" {
		t.Errorf("track 3 flags wrong: %+v", subs[1])
	}
	if !subs[2].FlagHearingImpaired {
		t.Errorf("track 4 expected FlagHearingImpaired=true")
	}
}

func assertAllTextCodecsExtract(t *testing.T, mkvData []byte) {
	t.Helper()

	_, extracted, err := ExtractSubtitles(bytes.NewReader(mkvData), []uint64{2, 3, 4})
	if err != nil {
		t.Fatalf("ExtractSubtitles failed: %v", err)
	}

	// Verify SRT formatting
	var srtBuf bytes.Buffer
	if err := WriteTrackSubtitles(&srtBuf, extracted[2]); err != nil {
		t.Fatalf("WriteTrackSubtitles SRT failed: %v", err)
	}
	wantSRT := "1\n00:00:01,500 --> 00:00:03,500\nHello\nworld\n\n2\n00:00:04,800 --> 00:00:06,000\nSecond cue\n\n"
	if srtBuf.String() != wantSRT {
		t.Errorf("SRT mismatch:\ngot:\n%q\nwant:\n%q", srtBuf.String(), wantSRT)
	}

	// Verify ASS formatting and ReadOrder restoration
	var assBuf bytes.Buffer
	if err := WriteTrackSubtitles(&assBuf, extracted[3]); err != nil {
		t.Fatalf("WriteTrackSubtitles ASS failed: %v", err)
	}
	gotASS := assBuf.String()
	idx1 := strings.Index(gotASS, "Dialogue: 0,0:00:01.00,0:00:02.00,Default,Hero,0,0,0,,First line")
	idx2 := strings.Index(gotASS, "Dialogue: 0,0:00:02.00,0:00:03.50,Default,Hero,0,0,0,,Second line, with comma")
	if idx1 < 0 || idx2 < 0 || idx1 >= idx2 {
		t.Errorf("ASS ReadOrder or formatting wrong:\n%s", gotASS)
	}

	// Verify WebVTT formatting with BlockAdditions
	var vttBuf bytes.Buffer
	if err := WriteTrackSubtitles(&vttBuf, extracted[4]); err != nil {
		t.Fatalf("WriteTrackSubtitles WebVTT failed: %v", err)
	}
	gotVTT := vttBuf.String()
	for _, want := range []string{
		"WEBVTT",
		"NOTE intro",
		"cue-1",
		"00:00:01.200 --> 00:00:03.000 align:start",
		"[music plays]",
	} {
		if !strings.Contains(gotVTT, want) {
			t.Errorf("WebVTT missing %q in:\n%s", want, gotVTT)
		}
	}
}

func TestReadInfoAndExtract_AllTextCodecs(t *testing.T) {
	mkvData := buildAllTextCodecsMKV(t)
	assertAllTextCodecsReadInfo(t, mkvData)
	assertAllTextCodecsExtract(t, mkvData)
}

func TestUnknownSizeSegmentAndCluster(t *testing.T) {
	info := ebmlElem(idInfo, ebmlUint(idTimestampScale, DefaultTimestampScale))
	tracks := ebmlElem(idTracks, ebmlElem(idTrackEntry, ebmlJoin(
		ebmlUint(idTrackNumber, 1),
		ebmlUint(idTrackType, TrackTypeSubtitle),
		ebmlString(idCodecID, CodecSRT),
		ebmlUint(idDefaultDuration, uint64(2*time.Second)),
	)))

	c1 := ebmlUnknownMaster(idCluster, ebmlJoin(
		ebmlUint(idClusterTimestamp, 0),
		// SimpleBlock without BlockDuration uses DefaultDuration (2s).
		ebmlElem(idSimpleBlock, makeBlockPayload(1, 500, 0x80, []byte("Streaming cue 1"))),
	))
	c2 := ebmlUnknownMaster(idCluster, ebmlJoin(
		ebmlUint(idClusterTimestamp, 3000),
		makeBlockGroup(1, 0, 1000, []byte("Streaming cue 2"), nil),
	))

	mkvData := ebmlJoin(
		ebmlHeader("matroska"),
		ebmlUnknownMaster(idSegment, ebmlJoin(info, tracks, c1, c2)),
	)

	_, extracted, err := ExtractSubtitles(bytes.NewReader(mkvData), []uint64{1})
	if err != nil {
		t.Fatalf("ExtractSubtitles unknown-size failed: %v", err)
	}
	if len(extracted[1].Cues) != 2 {
		t.Fatalf("got %d cues, want 2", len(extracted[1].Cues))
	}
	if extracted[1].Cues[0].Start != 500*time.Millisecond || extracted[1].Cues[0].End != 2500*time.Millisecond {
		t.Errorf("cue 0 timing = %v..%v, want 500ms..2500ms", extracted[1].Cues[0].Start, extracted[1].Cues[0].End)
	}
	if extracted[1].Cues[1].Start != 3*time.Second || extracted[1].Cues[1].End != 4*time.Second {
		t.Errorf("cue 1 timing = %v..%v, want 3s..4s", extracted[1].Cues[1].Start, extracted[1].Cues[1].End)
	}
}

func TestSeekHeadLocatesTrailingTracks(t *testing.T) {
	// Put Cluster BEFORE Info and Tracks, and reference them from SeekHead.
	cluster := ebmlElem(idCluster, ebmlJoin(
		ebmlUint(idClusterTimestamp, 1000),
		makeBlockGroup(1, 0, 1000, []byte("After seekhead"), nil),
	))
	info := ebmlElem(idInfo, ebmlUint(idTimestampScale, DefaultTimestampScale))
	tracks := ebmlElem(idTracks, ebmlElem(idTrackEntry, ebmlJoin(
		ebmlUint(idTrackNumber, 1),
		ebmlUint(idTrackType, TrackTypeSubtitle),
		ebmlString(idCodecID, CodecSRT),
		ebmlString(idLanguage, "spa"),
	)))

	// Build SeekHead with exact offsets relative to Segment data start.
	// Iterate twice so SeekHead's own size stabilizes.
	var seekHead []byte
	for i := 0; i < 3; i++ {
		infoPos := uint64(len(seekHead) + len(cluster))
		tracksPos := infoPos + uint64(len(info))
		seekHead = ebmlElem(idSeekHead, ebmlJoin(
			ebmlElem(idSeek, ebmlJoin(
				ebmlElem(idSeekID, ebmlIDBytes(idInfo)),
				ebmlUint(idSeekPosition, infoPos),
			)),
			ebmlElem(idSeek, ebmlJoin(
				ebmlElem(idSeekID, ebmlIDBytes(idTracks)),
				ebmlUint(idSeekPosition, tracksPos),
			)),
		))
	}

	mkvData := ebmlJoin(
		ebmlHeader("matroska"),
		ebmlElem(idSegment, ebmlJoin(seekHead, cluster, info, tracks)),
	)

	fi, err := ReadInfo(bytes.NewReader(mkvData))
	if err != nil {
		t.Fatalf("ReadInfo with trailing Tracks failed: %v", err)
	}
	subs := fi.SubtitleTracks()
	if len(subs) != 1 || subs[0].Language != "spa" {
		t.Fatalf("unexpected tracks from SeekHead: %+v", subs)
	}

	_, extracted, err := ExtractSubtitles(bytes.NewReader(mkvData), []uint64{1})
	if err != nil {
		t.Fatalf("ExtractSubtitles with trailing Tracks failed: %v", err)
	}
	if len(extracted[1].Cues) != 1 || string(extracted[1].Cues[0].Data) != "After seekhead" {
		t.Errorf("unexpected cues: %+v", extracted[1].Cues)
	}
}

func TestContentEncodings_HeaderStrippingAndChained(t *testing.T) {
	// Order 0: header stripping (prefix "Hello "), Order 1: zlib.
	// Muxer applies order 0 first (strips "Hello "), then order 1 (zlib compresses "world!").
	// Demuxer must undo order 1 (zlib decompress) first, then order 0 (prepend "Hello ").
	compressed := zlibCompress(t, []byte("world!"))
	compressedHeader := zlibCompress(t, []byte("WEBVTT"))

	tracks := ebmlElem(idTracks, ebmlElem(idTrackEntry, ebmlJoin(
		ebmlUint(idTrackNumber, 1),
		ebmlUint(idTrackType, TrackTypeSubtitle),
		ebmlString(idCodecID, CodecWebVTT),
		ebmlElem(idCodecPrivate, compressedHeader),
		ebmlElem(idContentEncodings, ebmlJoin(
			ebmlElem(idContentEncoding, ebmlJoin(
				ebmlUint(idContentEncodingOrder, 0),
				ebmlUint(idContentEncodingScope, encodingScopeFrame),
				ebmlUint(idContentEncodingType, encodingTypeCompression),
				ebmlElem(idContentCompression, ebmlJoin(
					ebmlUint(idContentCompAlgo, compAlgoHeaderStripping),
					ebmlElem(idContentCompSettings, []byte("Hello ")),
				)),
			)),
			ebmlElem(idContentEncoding, ebmlJoin(
				ebmlUint(idContentEncodingOrder, 1),
				ebmlUint(idContentEncodingScope, encodingScopeFrame|encodingScopeCodecPrivate),
				ebmlUint(idContentEncodingType, encodingTypeCompression),
				ebmlElem(idContentCompression, ebmlUint(idContentCompAlgo, compAlgoZlib)),
			)),
		)),
	)))

	cluster := ebmlElem(idCluster, ebmlJoin(
		ebmlUint(idClusterTimestamp, 0),
		makeBlockGroup(1, 0, 1000, compressed, nil),
	))

	mkvData := ebmlJoin(
		ebmlHeader("matroska"),
		ebmlElem(idSegment, ebmlJoin(tracks, cluster)),
	)

	_, extracted, err := ExtractSubtitles(bytes.NewReader(mkvData), []uint64{1})
	if err != nil {
		t.Fatalf("ExtractSubtitles chained encoding failed: %v", err)
	}
	if string(extracted[1].Track.CodecPrivate) != "WEBVTT" {
		t.Errorf("CodecPrivate = %q, want WEBVTT", string(extracted[1].Track.CodecPrivate))
	}
	if len(extracted[1].Cues) != 1 || string(extracted[1].Cues[0].Data) != "Hello world!" {
		t.Errorf("decoded cue = %q, want %q", string(extracted[1].Cues[0].Data), "Hello world!")
	}
}

func TestSplitLacedFrames(t *testing.T) {
	// Xiph lacing: 3 frames of lengths 2, 3, 2
	xiphPayload := append([]byte{2, 2, 3}, []byte("abCDEfg")...)
	frames, err := splitLacedFrames(xiphPayload, 1<<1)
	if err != nil || len(frames) != 3 || string(frames[0]) != "ab" || string(frames[1]) != "CDE" || string(frames[2]) != "fg" {
		t.Errorf("xiph lacing failed: frames=%q err=%v", frames, err)
	}

	// Fixed-size lacing: 2 frames of 3 bytes
	fixedPayload := append([]byte{1}, []byte("abcdef")...)
	frames, err = splitLacedFrames(fixedPayload, 2<<1)
	if err != nil || len(frames) != 2 || string(frames[0]) != "abc" || string(frames[1]) != "def" {
		t.Errorf("fixed lacing failed: frames=%q err=%v", frames, err)
	}

	// EBML lacing: 3 frames of lengths 2, 3 (delta +1 => 0x80 | (1+63)=0xC0), 2
	ebmlPayload := append([]byte{2, 0x82, 0xC0}, []byte("abCDEfg")...)
	frames, err = splitLacedFrames(ebmlPayload, 3<<1)
	if err != nil || len(frames) != 3 || string(frames[0]) != "ab" || string(frames[1]) != "CDE" || string(frames[2]) != "fg" {
		t.Errorf("ebml lacing failed: frames=%q err=%v", frames, err)
	}
}

func TestInvalidFiles(t *testing.T) {
	if _, err := ReadInfo(bytes.NewReader([]byte("not an mkv file"))); err == nil {
		t.Error("expected error for non-MKV data")
	}
	badDocType := ebmlHeader("unknown-doc")
	if _, err := ReadInfo(bytes.NewReader(badDocType)); err == nil || !strings.Contains(err.Error(), "unsupported EBML DocType") {
		t.Errorf("expected unsupported DocType error, got: %v", err)
	}
	// EBML header with unknown size must fail.
	unknownEBML := ebmlUnknownMaster(idEBML, ebmlString(idDocType, "matroska"))
	if _, err := ReadInfo(bytes.NewReader(unknownEBML)); err == nil {
		t.Error("expected error for unknown-size EBML header")
	}
	// Missing Segment must fail.
	if _, err := ReadInfo(bytes.NewReader(ebmlHeader("matroska"))); err == nil {
		t.Error("expected error when Segment is missing")
	}
}

func TestCodecHelpers(t *testing.T) {
	supported := map[string]string{
		CodecSRT:    ".srt",
		CodecASS:    ".ass",
		CodecSSA:    ".ssa",
		CodecWebVTT: ".vtt",
	}
	for codec, wantExt := range supported {
		if !IsSupportedTextCodec(codec) {
			t.Errorf("IsSupportedTextCodec(%q) = false, want true", codec)
		}
		ext, ok := CodecExtension(codec)
		if !ok || ext != wantExt {
			t.Errorf("CodecExtension(%q) = (%q, %v), want (%q, true)", codec, ext, ok, wantExt)
		}
	}
	for _, codec := range []string{"S_HDMV/PGS", "S_VOBSUB", ""} {
		if IsSupportedTextCodec(codec) {
			t.Errorf("IsSupportedTextCodec(%q) = true, want false", codec)
		}
	}
}

func TestFormatEdgeCases(t *testing.T) {
	if err := WriteTrackSubtitles(&bytes.Buffer{}, nil); err == nil {
		t.Error("expected error for nil TrackSubtitles")
	}
	if err := WriteTrackSubtitles(&bytes.Buffer{}, &TrackSubtitles{Track: Track{CodecID: "S_HDMV/PGS"}}); err == nil {
		t.Error("expected error for unsupported codec")
	}

	// SSA with empty CodecPrivate, malformed short block, and negative duration clamp.
	var ssaBuf bytes.Buffer
	err := WriteTrackSubtitles(&ssaBuf, &TrackSubtitles{
		Track: Track{CodecID: CodecSSA},
		Cues: []SubtitleCue{
			{Start: -time.Second, End: 2 * time.Second, Data: []byte("plain fallback text"), Order: 1},
			{Start: 3 * time.Second, End: 4 * time.Second, Data: []byte(""), Order: 2},
		},
	})
	if err != nil {
		t.Fatalf("WriteTrackSubtitles SSA failed: %v", err)
	}
	gotSSA := ssaBuf.String()
	if !strings.Contains(gotSSA, "ScriptType: v4.00") || !strings.Contains(gotSSA, "Dialogue: Marked=0,0:00:00.00,0:00:02.00,Default,,0,0,0,,plain fallback text") {
		t.Errorf("unexpected SSA output:\n%s", gotSSA)
	}

	// ASS with [Events] missing Format line, and ASS with no [Events] section.
	var assNoFormat bytes.Buffer
	err = WriteTrackSubtitles(&assNoFormat, &TrackSubtitles{
		Track: Track{CodecID: CodecASS, CodecPrivate: []byte("[Script Info]\n[Events]\n")},
		Cues:  []SubtitleCue{{Start: time.Second, End: 2 * time.Second, Data: []byte("1,0,Main,,0,0,0,,Hi"), Order: 1}},
	})
	if err != nil || !strings.Contains(assNoFormat.String(), "Format: Layer, Start, End") {
		t.Errorf("expected Format line added, err=%v out:\n%s", err, assNoFormat.String())
	}

	var assNoEvents bytes.Buffer
	err = WriteTrackSubtitles(&assNoEvents, &TrackSubtitles{
		Track: Track{CodecID: CodecASS, CodecPrivate: []byte("[Script Info]\nTitle: X\n")},
		Cues:  []SubtitleCue{{Start: time.Second, End: 2 * time.Second, Data: []byte("1,0,Main,,0,0,0,,Hi"), Order: 1}},
	})
	if err != nil || !strings.Contains(assNoEvents.String(), "[Events]\nFormat: Layer") {
		t.Errorf("expected [Events] added, err=%v out:\n%s", err, assNoEvents.String())
	}

	// ASS with trailing sections after [Events] (e.g. [Aegisub Extradata]) must
	// place Dialogue lines inside [Events] before the trailing sections.
	codecPrivateWithExtradata := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Comment: 0,0:22:04.97,0:22:05.01,OP_eng,,0,0,0,,First frame of ED",
		"",
		"",
		"[Aegisub Extradata]",
		"Data: 2,a-mo,e{\"uuid\"#3A\"abc\"}",
		"",
		"[Fonts]",
		"fontname: test.ttf",
		"",
	}, "\n")
	var assExtradata bytes.Buffer
	err = WriteTrackSubtitles(&assExtradata, &TrackSubtitles{
		Track: Track{CodecID: CodecASS, CodecPrivate: []byte(codecPrivateWithExtradata)},
		Cues: []SubtitleCue{
			{Start: 6*time.Second + 240*time.Millisecond, End: 8*time.Second + 900*time.Millisecond, Data: []byte("1,20,Default,,0,0,0,,Hello"), Order: 1},
		},
	})
	if err != nil {
		t.Fatalf("WriteTrackSubtitles ASS with extradata failed: %v", err)
	}
	gotExtradata := assExtradata.String()
	idxEvents := strings.Index(gotExtradata, "[Events]")
	idxComment := strings.Index(gotExtradata, "Comment: 0,0:22:04.97")
	idxDialogue := strings.Index(gotExtradata, "Dialogue: 20,0:00:06.24,0:00:08.90,Default,,0,0,0,,Hello")
	idxExtra := strings.Index(gotExtradata, "[Aegisub Extradata]")
	idxFonts := strings.Index(gotExtradata, "[Fonts]")
	if idxEvents < 0 || idxComment <= idxEvents || idxDialogue <= idxComment || idxExtra <= idxDialogue || idxFonts <= idxExtra {
		t.Errorf("unexpected section order for ASS with trailing extradata:\n%s", gotExtradata)
	}

	// ASS with [Events] missing Format line AND trailing [Aegisub Extradata].
	var assNoFormatWithExtra bytes.Buffer
	err = WriteTrackSubtitles(&assNoFormatWithExtra, &TrackSubtitles{
		Track: Track{CodecID: CodecASS, CodecPrivate: []byte("[Script Info]\n[Events]\n\n[Aegisub Extradata]\nData: 1,k,v\n")},
		Cues:  []SubtitleCue{{Start: time.Second, End: 2 * time.Second, Data: []byte("1,0,Main,,0,0,0,,Hi"), Order: 1}},
	})
	if err != nil {
		t.Fatalf("WriteTrackSubtitles ASS missing Format with extradata failed: %v", err)
	}
	gotNoFmt := assNoFormatWithExtra.String()
	if idxFmt, idxDlg, idxEx := strings.Index(gotNoFmt, "Format: Layer"), strings.Index(gotNoFmt, "Dialogue: 0,0:00:01.00"), strings.Index(gotNoFmt, "[Aegisub Extradata]"); idxFmt < 0 || idxDlg <= idxFmt || idxEx <= idxDlg {
		t.Errorf("unexpected order when Format missing with trailing extradata:\n%s", gotNoFmt)
	}

	// WebVTT with empty CodecPrivate and no BlockAdditions.
	var vttBuf bytes.Buffer
	err = WriteTrackSubtitles(&vttBuf, &TrackSubtitles{
		Track: Track{CodecID: CodecWebVTT},
		Cues:  []SubtitleCue{{Start: -time.Second, End: 1500 * time.Millisecond, Data: []byte("Cue text"), Order: 1}},
	})
	if err != nil {
		t.Fatalf("WriteTrackSubtitles VTT failed: %v", err)
	}
	if !strings.HasPrefix(vttBuf.String(), "WEBVTT\n\n00:00:00.000 --> 00:00:01.500\nCue text\n") {
		t.Errorf("unexpected VTT output:\n%s", vttBuf.String())
	}
}

func TestUnknownClusterBeforeTracksAndFloat32Duration(t *testing.T) {
	// Unknown-size Cluster appears BEFORE Info and Tracks without a SeekHead,
	// exercising skipUnknownCluster, float32 Duration, and extra track flags.
	var durBytes [4]byte
	binary.BigEndian.PutUint32(durBytes[:], math.Float32bits(12000))
	info := ebmlElem(idInfo, ebmlJoin(
		ebmlElem(idVoid, []byte{0, 0}),
		ebmlUint(idTimestampScale, DefaultTimestampScale),
		ebmlElem(idDuration, durBytes[:]),
	))
	tracks := ebmlElem(idTracks, ebmlJoin(
		ebmlElem(idVoid, []byte{0}),
		ebmlElem(idTrackEntry, ebmlJoin(
			ebmlUint(idTrackNumber, 1),
			ebmlUint(idTrackType, TrackTypeSubtitle),
			ebmlUint(idFlagEnabled, 1),
			ebmlUint(idFlagOriginal, 1),
			ebmlUint(idFlagCommentary, 1),
			ebmlString(idCodecID, CodecSRT),
			ebmlElem(idVoid, []byte{0}),
		)),
	))
	cluster := ebmlUnknownMaster(idCluster, ebmlJoin(
		ebmlUint(idClusterTimestamp, 0),
		ebmlElem(idVoid, []byte{0, 0}),
		makeBlockGroup(1, 500, 1000, []byte("Found after unknown cluster"), nil),
	))

	mkvData := ebmlJoin(
		ebmlHeader("webm"),
		ebmlElem(idSegment, ebmlJoin(ebmlElem(idVoid, []byte{0}), cluster, info, tracks, ebmlElem(idCues, []byte{0}))),
	)

	fi, extracted, err := ExtractSubtitles(bytes.NewReader(mkvData), []uint64{1})
	if err != nil {
		t.Fatalf("ExtractSubtitles failed: %v", err)
	}
	if fi.Duration != 12*time.Second {
		t.Errorf("Duration = %v, want 12s", fi.Duration)
	}
	if !fi.Tracks[0].FlagOriginal || !fi.Tracks[0].FlagCommentary {
		t.Errorf("expected FlagOriginal and FlagCommentary set: %+v", fi.Tracks[0])
	}
	if len(extracted[1].Cues) != 1 || string(extracted[1].Cues[0].Data) != "Found after unknown cluster" {
		t.Errorf("unexpected cues: %+v", extracted[1].Cues)
	}
}

func TestExtractErrorsAndLacingErrors(t *testing.T) {
	if _, _, err := ExtractSubtitles(bytes.NewReader(nil), nil); err == nil {
		t.Error("expected error when trackNumbers is empty")
	}

	// Track with encryption (ContentEncodingType=1) must fail.
	tracks := ebmlElem(idTracks, ebmlElem(idTrackEntry, ebmlJoin(
		ebmlUint(idTrackNumber, 1),
		ebmlUint(idTrackType, TrackTypeSubtitle),
		ebmlString(idCodecID, CodecSRT),
		ebmlElem(idContentEncodings, ebmlElem(idContentEncoding, ebmlJoin(
			ebmlUint(idContentEncodingType, encodingTypeEncryption),
		))),
	)))
	cluster := ebmlElem(idCluster, ebmlJoin(
		ebmlUint(idClusterTimestamp, 0),
		makeBlockGroup(1, 0, 1000, []byte("secret"), nil),
	))
	encryptedMKV := ebmlJoin(ebmlHeader("matroska"), ebmlElem(idSegment, ebmlJoin(tracks, cluster)))

	if _, _, err := ExtractSubtitles(bytes.NewReader(encryptedMKV), []uint64{99}); err == nil {
		t.Error("expected error for missing track 99")
	}
	if _, _, err := ExtractSubtitles(bytes.NewReader(encryptedMKV), []uint64{1}); err == nil || !strings.Contains(err.Error(), "encrypted") {
		t.Errorf("expected encryption error, got: %v", err)
	}

	// Unsupported compression algo and corrupt zlib data.
	if _, err := decodeContent([]byte("abc"), []ContentEncoding{{Scope: encodingScopeFrame, Type: encodingTypeCompression, CompAlgo: 99}}, encodingScopeFrame); err == nil {
		t.Error("expected error for unsupported compression algo")
	}
	if _, err := decodeContent([]byte("not-zlib"), []ContentEncoding{{Scope: encodingScopeFrame, Type: encodingTypeCompression, CompAlgo: compAlgoZlib}}, encodingScopeFrame); err == nil {
		t.Error("expected error for corrupt zlib")
	}

	// Lacing error paths.
	if _, err := splitLacedFrames(nil, 1<<1); err == nil {
		t.Error("expected error for empty laced payload")
	}
	if _, err := splitLacedFrames([]byte{1, 1, 2, 3}, 2<<1); err == nil {
		t.Error("expected error for indivisible fixed lacing")
	}
	if _, err := splitLacedFrames([]byte{1, 255}, 1<<1); err == nil {
		t.Error("expected error for truncated xiph lacing")
	}
	if _, err := splitLacedFrames([]byte{2, 0x81, 0x80, 'a'}, 3<<1); err == nil {
		t.Error("expected error for negative EBML lacing delta")
	}
	if _, _, err := decodeVINTFromSlice([]byte{0x00}); err == nil {
		t.Error("expected error for 0x00 VINT")
	}
}
