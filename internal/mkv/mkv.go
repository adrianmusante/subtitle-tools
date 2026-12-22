package mkv

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"
)

// FileInfo holds container-level metadata and track definitions from an MKV file.
type FileInfo struct {
	DocType        string
	TimestampScale uint64
	Duration       time.Duration
	Tracks         []Track
}

// SubtitleTracks returns only the tracks with TrackTypeSubtitle.
func (fi *FileInfo) SubtitleTracks() []Track {
	var subs []Track
	for _, t := range fi.Tracks {
		if t.Type == TrackTypeSubtitle {
			subs = append(subs, t)
		}
	}
	return subs
}

// Track describes a Matroska TrackEntry.
type Track struct {
	Index               int    // 0-based stream index across all tracks in the container
	Number              uint64 // Native 1-based Matroska TrackNumber (EBML 0xD7)
	UID                 uint64
	Type                uint64
	CodecID             string
	CodecPrivate        []byte
	Name                string
	Language            string // ISO 639-2 (Matroska default: "eng")
	LanguageIETF        string // BCP-47 (optional)
	FlagEnabled         bool
	FlagDefault         bool
	FlagForced          bool
	FlagHearingImpaired bool
	FlagOriginal        bool
	FlagCommentary      bool
	DefaultDuration     time.Duration
	Encodings           []ContentEncoding
}

// ContentEncoding describes a Matroska ContentEncoding entry for a track.
type ContentEncoding struct {
	Order        uint64
	Scope        uint64
	Type         uint64
	CompAlgo     uint64
	CompSettings []byte
}

// SubtitleCue represents a single extracted subtitle block from a track.
type SubtitleCue struct {
	Start      time.Duration
	End        time.Duration
	Data       []byte
	Additional []byte // BlockAdditions data (used by WebVTT)
	Order      int    // Arrival order in the MKV stream
}

// TrackSubtitles pairs a parsed Track with its extracted SubtitleCues.
type TrackSubtitles struct {
	Track Track
	Cues  []SubtitleCue
}

type seekEntry struct {
	id  uint64
	pos uint64
}

type segmentMeta struct {
	info            FileInfo
	segmentDataPos  int64
	segmentEndPos   int64 // -1 if unknown size
	firstClusterPos int64 // -1 if not encountered yet
}

// ReadInfo reads the EBML header, Segment Info, and Tracks from an MKV stream
// without scanning Clusters.
func ReadInfo(rs io.ReadSeeker) (*FileInfo, error) {
	r, err := newSeekableReader(rs)
	if err != nil {
		return nil, err
	}
	meta, err := readSegmentMeta(r)
	if err != nil {
		return nil, err
	}
	return &meta.info, nil
}

// ExtractSubtitles demuxes all subtitle cues for the given Matroska TrackNumbers
// in a single sequential pass over Clusters, skipping non-selected track payloads.
func ExtractSubtitles(rs io.ReadSeeker, trackNumbers []uint64) (*FileInfo, map[uint64]*TrackSubtitles, error) {
	if len(trackNumbers) == 0 {
		return nil, nil, errors.New("at least one track number is required")
	}

	r, err := newSeekableReader(rs)
	if err != nil {
		return nil, nil, err
	}
	meta, err := readSegmentMeta(r)
	if err != nil {
		return nil, nil, err
	}

	selected, err := prepareSelectedTracks(meta.info.Tracks, trackNumbers)
	if err != nil {
		return nil, nil, err
	}

	startPos := meta.firstClusterPos
	if startPos < 0 {
		startPos = meta.segmentDataPos
	}
	if err := r.SeekTo(startPos); err != nil {
		return nil, nil, err
	}

	demuxer := &clusterDemuxer{
		r:              r,
		segmentEnd:     meta.segmentEndPos,
		timestampScale: meta.info.TimestampScale,
		selected:       selected,
	}
	if err := demuxer.scan(); err != nil {
		return nil, nil, err
	}

	return &meta.info, selected, nil
}

func prepareSelectedTracks(allTracks []Track, trackNumbers []uint64) (map[uint64]*TrackSubtitles, error) {
	trackMap := make(map[uint64]Track, len(allTracks))
	for _, t := range allTracks {
		trackMap[t.Number] = t
	}

	selected := make(map[uint64]*TrackSubtitles, len(trackNumbers))
	for _, num := range trackNumbers {
		t, ok := trackMap[num]
		if !ok {
			return nil, fmt.Errorf("track %d not found in MKV", num)
		}
		if len(t.CodecPrivate) > 0 && len(t.Encodings) > 0 {
			decoded, err := decodeContent(t.CodecPrivate, t.Encodings, encodingScopeCodecPrivate)
			if err != nil {
				return nil, fmt.Errorf("decode CodecPrivate for track %d: %w", num, err)
			}
			t.CodecPrivate = decoded
		}
		selected[num] = &TrackSubtitles{Track: t}
	}
	return selected, nil
}

type segmentScanner struct {
	r          *seekableReader
	meta       *segmentMeta
	seeks      []seekEntry
	haveInfo   bool
	haveTracks bool
}

func readSegmentMeta(r *seekableReader) (*segmentMeta, error) {
	docType, segHdr, err := readContainerHeader(r)
	if err != nil {
		return nil, err
	}

	s := &segmentScanner{
		r: r,
		meta: &segmentMeta{
			info: FileInfo{
				DocType:        docType,
				TimestampScale: DefaultTimestampScale,
			},
			segmentDataPos:  segHdr.DataPos,
			segmentEndPos:   segHdr.EndPos(),
			firstClusterPos: -1,
		},
	}

	if err := s.scanHeaders(); err != nil {
		return nil, err
	}
	if !s.haveTracks {
		if err := s.resolveViaSeekHead(); err != nil {
			return nil, err
		}
	}
	return s.meta, nil
}

func readContainerHeader(r *seekableReader) (string, elementHeader, error) {
	if err := r.SeekTo(0); err != nil {
		return "", elementHeader{}, err
	}

	ebmlHdr, err := r.readElementHeader()
	if err != nil {
		return "", elementHeader{}, fmt.Errorf("invalid MKV file: failed to read EBML header: %w", err)
	}
	if ebmlHdr.ID != idEBML {
		return "", elementHeader{}, fmt.Errorf("invalid MKV file: expected EBML header (0x%X), got 0x%X", idEBML, ebmlHdr.ID)
	}
	if ebmlHdr.UnknownSize {
		return "", elementHeader{}, errors.New("invalid MKV file: EBML header cannot have unknown size")
	}

	docType, err := parseEBMLHeader(r, ebmlHdr.EndPos())
	if err != nil {
		return "", elementHeader{}, err
	}
	if docType != "" && docType != "matroska" && docType != "webm" {
		return "", elementHeader{}, fmt.Errorf("unsupported EBML DocType %q (expected matroska or webm)", docType)
	}

	segHdr, err := findSegmentHeader(r)
	if err != nil {
		return "", elementHeader{}, err
	}
	return docType, segHdr, nil
}

func (s *segmentScanner) scanHeaders() error {
	for !atLimit(s.r, s.meta.segmentEndPos) {
		hdr, err := s.r.readElementHeader()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}

		done, err := s.handleSegmentElement(hdr)
		if err != nil {
			return err
		}
		if done || (s.haveInfo && s.haveTracks && s.meta.firstClusterPos >= 0) {
			return nil
		}
	}
	return nil
}

func (s *segmentScanner) handleSegmentElement(hdr elementHeader) (bool, error) {
	switch hdr.ID {
	case idSeekHead:
		return false, s.readSeekHeadElement(hdr)
	case idInfo:
		return false, s.readInfoElement(hdr)
	case idTracks:
		return false, s.readTracksElement(hdr)
	case idCluster:
		return s.handleClusterDuringHeaderScan(hdr)
	default:
		if hdr.UnknownSize {
			return true, nil
		}
		return false, s.r.SeekTo(hdr.EndPos())
	}
}

func (s *segmentScanner) readSeekHeadElement(hdr elementHeader) error {
	if hdr.UnknownSize {
		return errors.New("invalid MKV: SeekHead has unknown size")
	}
	entries, err := parseSeekHead(s.r, hdr.EndPos())
	if err != nil {
		return err
	}
	s.seeks = append(s.seeks, entries...)
	return nil
}

func (s *segmentScanner) readInfoElement(hdr elementHeader) error {
	if hdr.UnknownSize {
		return errors.New("invalid MKV: Info has unknown size")
	}
	if err := parseInfo(s.r, hdr.EndPos(), &s.meta.info); err != nil {
		return err
	}
	s.haveInfo = true
	return nil
}

func (s *segmentScanner) readTracksElement(hdr elementHeader) error {
	if hdr.UnknownSize {
		return errors.New("invalid MKV: Tracks has unknown size")
	}
	tracks, err := parseTracks(s.r, hdr.EndPos())
	if err != nil {
		return err
	}
	s.meta.info.Tracks = tracks
	s.haveTracks = true
	return nil
}

func (s *segmentScanner) handleClusterDuringHeaderScan(hdr elementHeader) (bool, error) {
	if s.meta.firstClusterPos < 0 {
		s.meta.firstClusterPos = hdr.HeaderPos
	}
	if s.haveInfo && s.haveTracks {
		return true, nil
	}
	if err := s.resolveViaSeekHead(); err != nil {
		return false, err
	}
	if s.haveInfo && s.haveTracks {
		return true, nil
	}
	if hdr.UnknownSize {
		return false, skipUnknownCluster(s.r, s.meta.segmentEndPos)
	}
	return false, s.r.SeekTo(hdr.EndPos())
}

func (s *segmentScanner) resolveViaSeekHead() error {
	if len(s.seeks) == 0 {
		return nil
	}
	savedPos := s.r.Pos()
	visited := make(map[int64]bool)

	queue := append([]seekEntry(nil), s.seeks...)
	for len(queue) > 0 {
		entry := queue[0]
		queue = queue[1:]

		more, err := s.visitSeekEntry(entry, visited)
		if err != nil {
			return err
		}
		queue = append(queue, more...)
	}

	return s.r.SeekTo(savedPos)
}

func (s *segmentScanner) needsSeekTarget(id uint64) bool {
	switch id {
	case idInfo:
		return !s.haveInfo
	case idTracks:
		return !s.haveTracks
	case idSeekHead:
		return true
	default:
		return false
	}
}

func (s *segmentScanner) visitSeekEntry(entry seekEntry, visited map[int64]bool) ([]seekEntry, error) {
	if !s.needsSeekTarget(entry.id) {
		return nil, nil
	}

	target := s.meta.segmentDataPos + int64(entry.pos)
	if target < s.meta.segmentDataPos || (s.r.end >= 0 && target >= s.r.end) || visited[target] {
		return nil, nil
	}
	visited[target] = true

	if err := s.r.SeekTo(target); err != nil {
		return nil, err
	}
	hdr, err := s.r.readElementHeader()
	if err != nil {
		return nil, err
	}
	if hdr.UnknownSize {
		return nil, nil
	}

	switch hdr.ID {
	case idInfo:
		return nil, s.readInfoElement(hdr)
	case idTracks:
		return nil, s.readTracksElement(hdr)
	case idSeekHead:
		return parseSeekHead(s.r, hdr.EndPos())
	default:
		return nil, nil
	}
}

func parseEBMLHeader(r *seekableReader, endPos int64) (string, error) {
	docType := ""
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return "", err
		}
		if hdr.ID == idDocType {
			docType, err = r.readString(hdr.Size)
			if err != nil {
				return "", err
			}
		} else if err := r.SeekTo(hdr.EndPos()); err != nil {
			return "", err
		}
	}
	return docType, nil
}

func findSegmentHeader(r *seekableReader) (elementHeader, error) {
	for {
		hdr, err := r.readElementHeader()
		if err != nil {
			return elementHeader{}, fmt.Errorf("invalid MKV file: Segment element not found: %w", err)
		}
		if hdr.ID == idSegment {
			return hdr, nil
		}
		if hdr.UnknownSize {
			return elementHeader{}, fmt.Errorf("invalid MKV file: unexpected unknown-size element 0x%X before Segment", hdr.ID)
		}
		if err := r.SeekTo(hdr.EndPos()); err != nil {
			return elementHeader{}, err
		}
	}
}

func parseSeekHead(r *seekableReader, endPos int64) ([]seekEntry, error) {
	var entries []seekEntry
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return nil, err
		}
		if hdr.ID == idSeek && !hdr.UnknownSize {
			entry, ok, err := parseSeekEntry(r, hdr.EndPos())
			if err != nil {
				return nil, err
			}
			if ok {
				entries = append(entries, entry)
			}
		} else if !hdr.UnknownSize {
			if err := r.SeekTo(hdr.EndPos()); err != nil {
				return nil, err
			}
		}
	}
	return entries, nil
}

func parseSeekEntry(r *seekableReader, endPos int64) (seekEntry, bool, error) {
	var entry seekEntry
	hasID := false
	hasPos := false
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return entry, false, err
		}
		switch hdr.ID {
		case idSeekID:
			b, err := r.ReadBytes(hdr.Size)
			if err != nil {
				return entry, false, err
			}
			if len(b) > 0 && len(b) <= 8 {
				var id uint64
				for _, v := range b {
					id = (id << 8) | uint64(v)
				}
				entry.id = id
				hasID = true
			}
		case idSeekPosition:
			v, err := r.readUint(hdr.Size)
			if err != nil {
				return entry, false, err
			}
			entry.pos = v
			hasPos = true
		default:
			if err := r.SeekTo(hdr.EndPos()); err != nil {
				return entry, false, err
			}
		}
	}
	return entry, hasID && hasPos, nil
}

func parseInfo(r *seekableReader, endPos int64, info *FileInfo) error {
	var rawDuration float64
	hasDuration := false
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return err
		}
		switch hdr.ID {
		case idTimestampScale:
			v, err := r.readUint(hdr.Size)
			if err != nil {
				return err
			}
			if v > 0 {
				info.TimestampScale = v
			}
		case idDuration:
			f, err := r.readFloat(hdr.Size)
			if err != nil {
				return err
			}
			rawDuration = f
			hasDuration = true
		default:
			if err := r.SeekTo(hdr.EndPos()); err != nil {
				return err
			}
		}
	}
	if hasDuration && rawDuration > 0 {
		info.Duration = time.Duration(rawDuration * float64(info.TimestampScale))
	}
	return nil
}

func parseTracks(r *seekableReader, endPos int64) ([]Track, error) {
	var tracks []Track
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return nil, err
		}
		if hdr.ID == idTrackEntry && !hdr.UnknownSize {
			t, err := parseTrackEntry(r, hdr.EndPos())
			if err != nil {
				return nil, err
			}
			t.Index = len(tracks)
			tracks = append(tracks, t)
		} else if !hdr.UnknownSize {
			if err := r.SeekTo(hdr.EndPos()); err != nil {
				return nil, err
			}
		}
	}
	return tracks, nil
}

func parseTrackEntry(r *seekableReader, endPos int64) (Track, error) {
	// Matroska spec defaults: FlagEnabled=1, FlagDefault=1, Language="eng".
	t := Track{
		FlagEnabled: true,
		FlagDefault: true,
		Language:    "eng",
	}
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return t, err
		}
		if err := parseTrackField(r, hdr, &t); err != nil {
			return t, err
		}
	}
	return t, nil
}

func parseTrackField(r *seekableReader, hdr elementHeader, t *Track) error {
	switch hdr.ID {
	case idTrackNumber:
		v, err := r.readUint(hdr.Size)
		t.Number = v
		return err
	case idTrackUID:
		v, err := r.readUint(hdr.Size)
		t.UID = v
		return err
	case idTrackType:
		v, err := r.readUint(hdr.Size)
		t.Type = v
		return err
	case idFlagEnabled:
		v, err := r.readUint(hdr.Size)
		t.FlagEnabled = v != 0
		return err
	case idFlagDefault:
		v, err := r.readUint(hdr.Size)
		t.FlagDefault = v != 0
		return err
	case idFlagForced:
		v, err := r.readUint(hdr.Size)
		t.FlagForced = v != 0
		return err
	case idFlagHearingImpaired:
		v, err := r.readUint(hdr.Size)
		t.FlagHearingImpaired = v != 0
		return err
	case idFlagOriginal:
		v, err := r.readUint(hdr.Size)
		t.FlagOriginal = v != 0
		return err
	case idFlagCommentary:
		v, err := r.readUint(hdr.Size)
		t.FlagCommentary = v != 0
		return err
	case idDefaultDuration:
		v, err := r.readUint(hdr.Size)
		t.DefaultDuration = time.Duration(v)
		return err
	case idTrackName:
		v, err := r.readString(hdr.Size)
		t.Name = v
		return err
	case idLanguage:
		v, err := r.readString(hdr.Size)
		t.Language = v
		return err
	case idLanguageIETF:
		v, err := r.readString(hdr.Size)
		t.LanguageIETF = v
		return err
	case idCodecID:
		v, err := r.readString(hdr.Size)
		t.CodecID = v
		return err
	case idCodecPrivate:
		v, err := r.ReadBytes(hdr.Size)
		t.CodecPrivate = v
		return err
	case idContentEncodings:
		if hdr.UnknownSize {
			return nil
		}
		encs, err := parseContentEncodings(r, hdr.EndPos())
		t.Encodings = encs
		return err
	default:
		if hdr.UnknownSize {
			return nil
		}
		return r.SeekTo(hdr.EndPos())
	}
}

func parseContentEncodings(r *seekableReader, endPos int64) ([]ContentEncoding, error) {
	var encs []ContentEncoding
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return nil, err
		}
		if hdr.ID == idContentEncoding && !hdr.UnknownSize {
			enc, err := parseContentEncoding(r, hdr.EndPos())
			if err != nil {
				return nil, err
			}
			encs = append(encs, enc)
		} else if !hdr.UnknownSize {
			if err := r.SeekTo(hdr.EndPos()); err != nil {
				return nil, err
			}
		}
	}
	// Sort by order ascending; decoding reverses the slice.
	sort.SliceStable(encs, func(i, j int) bool {
		return encs[i].Order < encs[j].Order
	})
	return encs, nil
}

func parseContentEncoding(r *seekableReader, endPos int64) (ContentEncoding, error) {
	// Matroska spec defaults: Order=0, Scope=1 (all frame contents), Type=0 (compression), Algo=0 (zlib).
	enc := ContentEncoding{
		Order:    0,
		Scope:    encodingScopeFrame,
		Type:     encodingTypeCompression,
		CompAlgo: compAlgoZlib,
	}
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return enc, err
		}
		switch hdr.ID {
		case idContentEncodingOrder:
			enc.Order, err = r.readUint(hdr.Size)
		case idContentEncodingScope:
			enc.Scope, err = r.readUint(hdr.Size)
		case idContentEncodingType:
			enc.Type, err = r.readUint(hdr.Size)
		case idContentCompression:
			if !hdr.UnknownSize {
				err = parseContentCompression(r, hdr.EndPos(), &enc)
			}
		default:
			if !hdr.UnknownSize {
				err = r.SeekTo(hdr.EndPos())
			}
		}
		if err != nil {
			return enc, err
		}
	}
	return enc, nil
}

func parseContentCompression(r *seekableReader, endPos int64, enc *ContentEncoding) error {
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return err
		}
		switch hdr.ID {
		case idContentCompAlgo:
			enc.CompAlgo, err = r.readUint(hdr.Size)
		case idContentCompSettings:
			enc.CompSettings, err = r.ReadBytes(hdr.Size)
		default:
			if !hdr.UnknownSize {
				err = r.SeekTo(hdr.EndPos())
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

type clusterDemuxer struct {
	r              *seekableReader
	segmentEnd     int64
	timestampScale uint64
	selected       map[uint64]*TrackSubtitles
	order          int
}

type blockPayload struct {
	trackNum    uint64
	clusterTS   uint64
	relTS       int16
	duration    uint64
	hasDuration bool
	frames      [][]byte
	additional  []byte
}

func (d *clusterDemuxer) scan() error {
	for !atLimit(d.r, d.segmentEnd) {
		hdr, err := d.r.readElementHeader()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if hdr.ID == idCluster {
			if err := d.parseCluster(hdr.EndPos()); err != nil {
				return err
			}
			continue
		}
		if hdr.ID == idSegment || hdr.ID == idEBML || hdr.UnknownSize {
			return nil
		}
		if err := d.r.SeekTo(hdr.EndPos()); err != nil {
			return err
		}
	}
	return nil
}

func skipUnknownCluster(r *seekableReader, segmentEnd int64) error {
	for !atLimit(r, segmentEnd) {
		hdr, err := r.readElementHeader()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if isTopLevelOrSegmentChild(hdr.ID) {
			return r.SeekTo(hdr.HeaderPos)
		}
		if hdr.UnknownSize {
			continue
		}
		if err := r.SeekTo(hdr.EndPos()); err != nil {
			return err
		}
	}
	return nil
}

func (d *clusterDemuxer) parseCluster(clusterEnd int64) error {
	var clusterTS uint64
	limit := clusterEnd
	if limit < 0 {
		limit = d.segmentEnd
	}

	for !atLimit(d.r, limit) {
		hdr, err := d.r.readElementHeader()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}

		// For unknown-size clusters, a new top-level or Segment child ends the cluster.
		if clusterEnd < 0 && isTopLevelOrSegmentChild(hdr.ID) {
			return d.r.SeekTo(hdr.HeaderPos)
		}

		if err := d.handleClusterElement(hdr, &clusterTS); err != nil {
			return err
		}
	}
	return nil
}

func (d *clusterDemuxer) handleClusterElement(hdr elementHeader, clusterTS *uint64) error {
	switch hdr.ID {
	case idClusterTimestamp:
		ts, err := d.r.readUint(hdr.Size)
		*clusterTS = ts
		return err
	case idSimpleBlock:
		return d.handleSimpleBlock(hdr, *clusterTS)
	case idBlockGroup:
		if hdr.UnknownSize {
			return errors.New("invalid MKV: BlockGroup has unknown size")
		}
		return d.parseBlockGroup(hdr.EndPos(), *clusterTS)
	default:
		if hdr.UnknownSize {
			return nil
		}
		return d.r.SeekTo(hdr.EndPos())
	}
}

func (d *clusterDemuxer) parseBlockGroup(endPos int64, clusterTS uint64) error {
	blk := blockPayload{clusterTS: clusterTS}
	hasBlock := false

	for d.r.Pos() < endPos {
		hdr, err := d.r.readElementHeader()
		if err != nil {
			return err
		}
		skipRest, gotBlock, err := d.handleBlockGroupElement(hdr, endPos, &blk)
		if err != nil {
			return err
		}
		if gotBlock {
			hasBlock = true
		}
		if skipRest {
			return nil
		}
	}

	if !hasBlock {
		return nil
	}
	return d.appendBlockCues(blk)
}

func (d *clusterDemuxer) handleBlockGroupElement(hdr elementHeader, groupEnd int64, blk *blockPayload) (skipRest bool, gotBlock bool, err error) {
	switch hdr.ID {
	case idBlock:
		matched, err := d.readBlockInto(hdr, blk)
		if err != nil {
			return false, false, err
		}
		if !matched {
			// Track is not wanted; skip the rest of this BlockGroup immediately.
			return true, false, d.r.SeekTo(groupEnd)
		}
		return false, true, nil
	case idBlockDuration:
		dur, err := d.r.readUint(hdr.Size)
		blk.duration = dur
		blk.hasDuration = true
		return false, false, err
	case idBlockAdditions:
		if hdr.UnknownSize {
			return false, false, nil
		}
		add, err := parseBlockAdditions(d.r, hdr.EndPos())
		blk.additional = add
		return false, false, err
	default:
		if hdr.UnknownSize {
			return false, false, nil
		}
		return false, false, d.r.SeekTo(hdr.EndPos())
	}
}

func parseBlockAdditions(r *seekableReader, endPos int64) ([]byte, error) {
	var result []byte
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return nil, err
		}
		if hdr.ID == idBlockMore && !hdr.UnknownSize {
			addID, data, err := parseBlockMore(r, hdr.EndPos())
			if err != nil {
				return nil, err
			}
			// WebVTT uses BlockAddID == 1 (the Matroska default).
			if addID == 1 && len(data) > 0 {
				result = data
			}
		} else if !hdr.UnknownSize {
			if err := r.SeekTo(hdr.EndPos()); err != nil {
				return nil, err
			}
		}
	}
	return result, nil
}

func parseBlockMore(r *seekableReader, endPos int64) (uint64, []byte, error) {
	var addID uint64 = 1 // Matroska default
	var data []byte
	for r.Pos() < endPos {
		hdr, err := r.readElementHeader()
		if err != nil {
			return 0, nil, err
		}
		switch hdr.ID {
		case idBlockAddID:
			addID, err = r.readUint(hdr.Size)
		case idBlockAdditional:
			data, err = r.ReadBytes(hdr.Size)
		default:
			if !hdr.UnknownSize {
				err = r.SeekTo(hdr.EndPos())
			}
		}
		if err != nil {
			return 0, nil, err
		}
	}
	return addID, data, nil
}

func (d *clusterDemuxer) handleSimpleBlock(hdr elementHeader, clusterTS uint64) error {
	blk := blockPayload{clusterTS: clusterTS}
	matched, err := d.readBlockInto(hdr, &blk)
	if err != nil || !matched {
		return err
	}
	return d.appendBlockCues(blk)
}

// readBlockInto peeks only the Block's TrackNumber VINT first. If the track is
// not in d.selected, the remainder of the block is skipped via Seek without
// reading or allocating payload bytes.
func (d *clusterDemuxer) readBlockInto(hdr elementHeader, out *blockPayload) (bool, error) {
	if hdr.UnknownSize {
		return false, errors.New("invalid MKV: block element has unknown size")
	}
	blockEnd := hdr.EndPos()
	if hdr.Size < 4 {
		return false, d.r.SeekTo(blockEnd)
	}

	trackNum, _, err := d.r.readVINT(false)
	if err != nil {
		return false, err
	}
	if _, ok := d.selected[trackNum]; !ok {
		return false, d.r.SeekTo(blockEnd)
	}

	var headerTail [3]byte
	if err := d.r.ReadFull(headerTail[:]); err != nil {
		return false, err
	}
	relTS := int16(binary.BigEndian.Uint16(headerTail[0:2]))
	flags := headerTail[2]

	payloadSize := blockEnd - d.r.Pos()
	if payloadSize < 0 {
		return false, errors.New("invalid MKV block header exceeds element size")
	}
	payload, err := d.r.ReadBytes(payloadSize)
	if err != nil {
		return false, err
	}

	frames, err := splitLacedFrames(payload, flags)
	if err != nil {
		return false, fmt.Errorf("parse block lacing for track %d: %w", trackNum, err)
	}

	out.trackNum = trackNum
	out.relTS = relTS
	out.frames = frames
	return true, nil
}

func (d *clusterDemuxer) appendBlockCues(blk blockPayload) error {
	ts := d.selected[blk.trackNum]

	startTicks := int64(blk.clusterTS) + int64(blk.relTS)
	if startTicks < 0 {
		startTicks = 0
	}
	start := time.Duration(startTicks) * time.Duration(d.timestampScale)

	var dur time.Duration
	if blk.hasDuration {
		dur = time.Duration(blk.duration) * time.Duration(d.timestampScale)
	} else if ts.Track.DefaultDuration > 0 {
		dur = ts.Track.DefaultDuration
	}
	end := start + dur

	for _, frame := range blk.frames {
		data := frame
		if len(ts.Track.Encodings) > 0 {
			var err error
			data, err = decodeContent(frame, ts.Track.Encodings, encodingScopeFrame)
			if err != nil {
				return fmt.Errorf("decode subtitle frame for track %d: %w", ts.Track.Number, err)
			}
		}
		d.order++
		ts.Cues = append(ts.Cues, SubtitleCue{
			Start:      start,
			End:        end,
			Data:       data,
			Additional: blk.additional,
			Order:      d.order,
		})
	}
	return nil
}

func splitLacedFrames(payload []byte, flags byte) ([][]byte, error) {
	lacing := (flags >> 1) & 0x03
	if lacing == 0 {
		return [][]byte{payload}, nil
	}
	if len(payload) < 1 {
		return nil, errors.New("laced block missing frame count")
	}
	numFrames := int(payload[0]) + 1
	body := payload[1:]

	switch lacing {
	case 1:
		return splitXiphLacing(body, numFrames)
	case 2:
		return splitFixedLacing(body, numFrames)
	case 3:
		return splitEBMLLacing(body, numFrames)
	default:
		return nil, fmt.Errorf("unknown lacing mode: %d", lacing)
	}
}

func splitXiphLacing(body []byte, numFrames int) ([][]byte, error) {
	sizes := make([]int, numFrames)
	pos := 0
	for i := 0; i < numFrames-1; i++ {
		size, nextPos, err := readXiphFrameSize(body, pos)
		if err != nil {
			return nil, err
		}
		sizes[i] = size
		pos = nextPos
	}
	return sliceFramesBySize(body[pos:], sizes)
}

func readXiphFrameSize(body []byte, pos int) (int, int, error) {
	size := 0
	for {
		if pos >= len(body) {
			return 0, 0, io.ErrUnexpectedEOF
		}
		b := int(body[pos])
		pos++
		size += b
		if b < 255 {
			return size, pos, nil
		}
	}
}

func splitFixedLacing(body []byte, numFrames int) ([][]byte, error) {
	if len(body)%numFrames != 0 {
		return nil, fmt.Errorf("fixed-size lacing payload %d not divisible by %d frames", len(body), numFrames)
	}
	frameSize := len(body) / numFrames
	frames := make([][]byte, numFrames)
	for i := 0; i < numFrames; i++ {
		frames[i] = body[i*frameSize : (i+1)*frameSize]
	}
	return frames, nil
}

func splitEBMLLacing(body []byte, numFrames int) ([][]byte, error) {
	sizes := make([]int, numFrames)
	first, pos, err := decodeVINTFromSlice(body)
	if err != nil {
		return nil, err
	}
	prev := int64(first)
	sizes[0] = int(prev)

	for i := 1; i < numFrames-1; i++ {
		raw, n, err := decodeVINTFromSlice(body[pos:])
		if err != nil {
			return nil, err
		}
		pos += n
		bias := (int64(1) << uint(7*n-1)) - 1
		prev += int64(raw) - bias
		if prev < 0 {
			return nil, fmt.Errorf("negative EBML laced frame size: %d", prev)
		}
		sizes[i] = int(prev)
	}
	return sliceFramesBySize(body[pos:], sizes)
}

func sliceFramesBySize(data []byte, sizes []int) ([][]byte, error) {
	frames := make([][]byte, len(sizes))
	offset := 0
	for i := 0; i < len(sizes)-1; i++ {
		if offset+sizes[i] > len(data) {
			return nil, io.ErrUnexpectedEOF
		}
		frames[i] = data[offset : offset+sizes[i]]
		offset += sizes[i]
	}
	frames[len(sizes)-1] = data[offset:]
	return frames, nil
}

func decodeContent(data []byte, encodings []ContentEncoding, scope uint64) ([]byte, error) {
	out := data
	// Reverse order: highest ContentEncodingOrder was applied last during muxing.
	for i := len(encodings) - 1; i >= 0; i-- {
		enc := encodings[i]
		if enc.Scope&scope == 0 {
			continue
		}
		var err error
		out, err = applyContentEncoding(out, enc)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func applyContentEncoding(data []byte, enc ContentEncoding) ([]byte, error) {
	if enc.Type != encodingTypeCompression {
		return nil, fmt.Errorf("unsupported ContentEncodingType %d (encrypted tracks are not supported)", enc.Type)
	}
	switch enc.CompAlgo {
	case compAlgoZlib:
		return decompressZlib(data)
	case compAlgoHeaderStripping:
		if len(enc.CompSettings) == 0 {
			return data, nil
		}
		buf := make([]byte, len(enc.CompSettings)+len(data))
		copy(buf, enc.CompSettings)
		copy(buf[len(enc.CompSettings):], data)
		return buf, nil
	default:
		return nil, fmt.Errorf("unsupported ContentCompAlgo %d", enc.CompAlgo)
	}
}

func decompressZlib(data []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("zlib open: %w", err)
	}
	decoded, readErr := io.ReadAll(zr)
	closeErr := zr.Close()
	if readErr != nil {
		return nil, fmt.Errorf("zlib read: %w", readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("zlib close: %w", closeErr)
	}
	return decoded, nil
}

func atLimit(r *seekableReader, limit int64) bool {
	if limit >= 0 && r.Pos() >= limit {
		return true
	}
	return r.end >= 0 && r.Pos() >= r.end
}
