package mkv

// EBML and Matroska element IDs (RFC 8794 / RFC 9559).
const (
	// Top-level elements.
	idEBML    uint64 = 0x1A45DFA3
	idSegment uint64 = 0x18538067

	// EBML header children.
	idDocType uint64 = 0x4282

	// Global elements (valid anywhere).
	idVoid  uint64 = 0xEC
	idCRC32 uint64 = 0xBF

	// Segment children.
	idSeekHead    uint64 = 0x114D9B74
	idInfo        uint64 = 0x1549A966
	idCluster     uint64 = 0x1F43B675
	idTracks      uint64 = 0x1654AE6B
	idCues        uint64 = 0x1C53BB6B
	idAttachments uint64 = 0x1941A469
	idChapters    uint64 = 0x1043A770
	idTags        uint64 = 0x1254C367

	// SeekHead children.
	idSeek         uint64 = 0x4DBB
	idSeekID       uint64 = 0x53AB
	idSeekPosition uint64 = 0x53AC

	// Info children.
	idTimestampScale uint64 = 0x2AD7B1
	idDuration       uint64 = 0x4489

	// Tracks children.
	idTrackEntry          uint64 = 0xAE
	idTrackNumber         uint64 = 0xD7
	idTrackUID            uint64 = 0x73C5
	idTrackType           uint64 = 0x83
	idFlagEnabled         uint64 = 0xB9
	idFlagDefault         uint64 = 0x88
	idFlagForced          uint64 = 0x55AA
	idFlagHearingImpaired uint64 = 0x55AB
	idFlagOriginal        uint64 = 0x55AE
	idFlagCommentary      uint64 = 0x55AF
	idDefaultDuration     uint64 = 0x23E383
	idTrackName           uint64 = 0x536E
	idLanguage            uint64 = 0x22B59C
	idLanguageIETF        uint64 = 0x22B59D
	idCodecID             uint64 = 0x86
	idCodecPrivate        uint64 = 0x63A2
	idContentEncodings    uint64 = 0x6D80

	// ContentEncodings children.
	idContentEncoding      uint64 = 0x6240
	idContentEncodingOrder uint64 = 0x5031
	idContentEncodingScope uint64 = 0x5032
	idContentEncodingType  uint64 = 0x5033
	idContentCompression   uint64 = 0x5034
	idContentCompAlgo      uint64 = 0x4254
	idContentCompSettings  uint64 = 0x4255

	// Cluster children.
	idClusterTimestamp uint64 = 0xE7
	idSimpleBlock      uint64 = 0xA3
	idBlockGroup       uint64 = 0xA0

	// BlockGroup children.
	idBlock           uint64 = 0xA1
	idBlockDuration   uint64 = 0x9B
	idBlockAdditions  uint64 = 0x75A1
	idBlockMore       uint64 = 0xA6
	idBlockAddID      uint64 = 0xEE
	idBlockAdditional uint64 = 0xA5
)

// Matroska track types.
const (
	TrackTypeVideo    uint64 = 0x01
	TrackTypeAudio    uint64 = 0x02
	TrackTypeSubtitle uint64 = 0x11
)

// Matroska subtitle codec IDs.
const (
	CodecSRT    = "S_TEXT/UTF8"
	CodecASS    = "S_TEXT/ASS"
	CodecSSA    = "S_TEXT/SSA"
	CodecWebVTT = "S_TEXT/WEBVTT"
)

// ContentEncoding types and compression algorithms.
const (
	encodingTypeCompression uint64 = 0
	encodingTypeEncryption  uint64 = 1

	compAlgoZlib            uint64 = 0
	compAlgoHeaderStripping uint64 = 3

	encodingScopeFrame        uint64 = 1
	encodingScopeCodecPrivate uint64 = 2
)

// DefaultTimestampScale is the Matroska default (1,000,000 ns = 1 ms).
const DefaultTimestampScale uint64 = 1_000_000

// IsSupportedTextCodec reports whether codecID is a supported text subtitle codec.
func IsSupportedTextCodec(codecID string) bool {
	_, ok := CodecExtension(codecID)
	return ok
}

// CodecExtension returns the file extension (including leading dot) for supported
// text subtitle codecs.
func CodecExtension(codecID string) (string, bool) {
	switch codecID {
	case CodecSRT:
		return ".srt", true
	case CodecASS:
		return ".ass", true
	case CodecSSA:
		return ".ssa", true
	case CodecWebVTT:
		return ".vtt", true
	default:
		return "", false
	}
}

// isTopLevelOrSegmentChild reports whether an element ID ends an unknown-size
// Cluster (either another Segment child or a new top-level element).
func isTopLevelOrSegmentChild(id uint64) bool {
	switch id {
	case idEBML, idSegment,
		idSeekHead, idInfo, idCluster, idTracks,
		idCues, idAttachments, idChapters, idTags:
		return true
	default:
		return false
	}
}
