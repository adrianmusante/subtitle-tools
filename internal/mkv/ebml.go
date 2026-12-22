package mkv

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
)

const readerBufSize = 32 * 1024

// seekableReader provides buffered reading over an io.ReadSeeker while tracking
// the logical byte offset and skipping large elements via Seek.
type seekableReader struct {
	rs  io.ReadSeeker
	br  *bufio.Reader
	pos int64
	end int64 // total stream size, -1 if unknown
}

func newSeekableReader(rs io.ReadSeeker) (*seekableReader, error) {
	cur, err := rs.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, fmt.Errorf("seek current: %w", err)
	}
	end, err := rs.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, fmt.Errorf("seek end: %w", err)
	}
	if _, err := rs.Seek(cur, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek restore: %w", err)
	}
	return &seekableReader{
		rs:  rs,
		br:  bufio.NewReaderSize(rs, readerBufSize),
		pos: cur,
		end: end,
	}, nil
}

func (r *seekableReader) Pos() int64 {
	return r.pos
}

func (r *seekableReader) SeekTo(offset int64) error {
	if offset == r.pos {
		return nil
	}
	// If moving forward within the current buffer, discard instead of issuing a syscall.
	if offset > r.pos {
		delta := offset - r.pos
		if delta <= int64(r.br.Buffered()) {
			if _, err := r.br.Discard(int(delta)); err != nil {
				return err
			}
			r.pos = offset
			return nil
		}
	}
	if _, err := r.rs.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	r.br.Reset(r.rs)
	r.pos = offset
	return nil
}

func (r *seekableReader) ReadByte() (byte, error) {
	b, err := r.br.ReadByte()
	if err != nil {
		return 0, err
	}
	r.pos++
	return b, nil
}

func (r *seekableReader) ReadFull(p []byte) error {
	n, err := io.ReadFull(r.br, p)
	r.pos += int64(n)
	return err
}

func (r *seekableReader) ReadBytes(n int64) ([]byte, error) {
	if n < 0 {
		return nil, fmt.Errorf("invalid negative length: %d", n)
	}
	if r.end >= 0 && r.pos+n > r.end {
		return nil, io.ErrUnexpectedEOF
	}
	if n == 0 {
		return nil, nil
	}
	buf := make([]byte, n)
	if err := r.ReadFull(buf); err != nil {
		return nil, err
	}
	return buf, nil
}

type elementHeader struct {
	ID          uint64
	Size        int64
	UnknownSize bool
	HeaderPos   int64
	DataPos     int64
}

func (h elementHeader) EndPos() int64 {
	if h.UnknownSize {
		return -1
	}
	return h.DataPos + h.Size
}

func (r *seekableReader) readElementHeader() (elementHeader, error) {
	headerPos := r.pos
	id, err := r.readElementID()
	if err != nil {
		return elementHeader{}, err
	}
	size, unknown, err := r.readVINT(true)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return elementHeader{}, io.ErrUnexpectedEOF
		}
		return elementHeader{}, err
	}
	if !unknown && size > math.MaxInt64 {
		return elementHeader{}, fmt.Errorf("element size overflow: %d", size)
	}
	return elementHeader{
		ID:          id,
		Size:        int64(size),
		UnknownSize: unknown,
		HeaderPos:   headerPos,
		DataPos:     r.pos,
	}, nil
}

// readElementID reads an EBML Element ID (1 to 4 bytes, preserving the marker bit).
func (r *seekableReader) readElementID() (uint64, error) {
	b0, err := r.ReadByte()
	if err != nil {
		return 0, err
	}
	if b0 == 0 {
		return 0, fmt.Errorf("invalid EBML element ID leading byte 0x00 at offset %d", r.pos-1)
	}
	lz := bits.LeadingZeros8(b0)
	if lz > 3 {
		return 0, fmt.Errorf("EBML element ID exceeds 4 bytes (0x%02X) at offset %d", b0, r.pos-1)
	}
	id := uint64(b0)
	if lz > 0 {
		var extra [3]byte
		if err := r.ReadFull(extra[:lz]); err != nil {
			if errors.Is(err, io.EOF) {
				return 0, io.ErrUnexpectedEOF
			}
			return 0, err
		}
		for i := 0; i < lz; i++ {
			id = (id << 8) | uint64(extra[i])
		}
	}
	return id, nil
}

// readVINT reads an EBML variable-length unsigned integer (1 to 8 bytes, stripping the marker bit).
// When checkUnknown is true, all-ones values are reported with unknown=true.
func (r *seekableReader) readVINT(checkUnknown bool) (uint64, bool, error) {
	b0, err := r.ReadByte()
	if err != nil {
		return 0, false, err
	}
	if b0 == 0 {
		return 0, false, fmt.Errorf("invalid EBML VINT leading byte 0x00 at offset %d", r.pos-1)
	}
	lz := bits.LeadingZeros8(b0)
	length := lz + 1
	mask := byte(0xFF >> uint(length))
	val := uint64(b0 & mask)

	if lz > 0 {
		var extra [7]byte
		if err := r.ReadFull(extra[:lz]); err != nil {
			if errors.Is(err, io.EOF) {
				return 0, false, io.ErrUnexpectedEOF
			}
			return 0, false, err
		}
		for i := 0; i < lz; i++ {
			val = (val << 8) | uint64(extra[i])
		}
	}

	unknown := false
	if checkUnknown {
		allOnes := (uint64(1) << uint(7*length)) - 1
		unknown = (val == allOnes)
	}
	return val, unknown, nil
}

func (r *seekableReader) readUint(size int64) (uint64, error) {
	if size < 0 || size > 8 {
		return 0, fmt.Errorf("invalid EBML uint size: %d", size)
	}
	if size == 0 {
		return 0, nil
	}
	var buf [8]byte
	if err := r.ReadFull(buf[8-size:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(buf[:]), nil
}

func (r *seekableReader) readFloat(size int64) (float64, error) {
	switch size {
	case 0:
		return 0, nil
	case 4:
		var buf [4]byte
		if err := r.ReadFull(buf[:]); err != nil {
			return 0, err
		}
		return float64(math.Float32frombits(binary.BigEndian.Uint32(buf[:]))), nil
	case 8:
		var buf [8]byte
		if err := r.ReadFull(buf[:]); err != nil {
			return 0, err
		}
		return math.Float64frombits(binary.BigEndian.Uint64(buf[:])), nil
	default:
		return 0, fmt.Errorf("invalid EBML float size: %d", size)
	}
}

func (r *seekableReader) readString(size int64) (string, error) {
	b, err := r.ReadBytes(size)
	if err != nil {
		return "", err
	}
	// Strip trailing NUL padding per EBML string rules.
	for len(b) > 0 && b[len(b)-1] == 0 {
		b = b[:len(b)-1]
	}
	return string(b), nil
}

func decodeVINTFromSlice(data []byte) (val uint64, n int, err error) {
	if len(data) == 0 {
		return 0, 0, io.ErrUnexpectedEOF
	}
	b0 := data[0]
	if b0 == 0 {
		return 0, 0, errors.New("invalid VINT leading byte 0x00")
	}
	lz := bits.LeadingZeros8(b0)
	length := lz + 1
	if length > len(data) {
		return 0, 0, io.ErrUnexpectedEOF
	}
	mask := byte(0xFF >> uint(length))
	val = uint64(b0 & mask)
	for i := 1; i < length; i++ {
		val = (val << 8) | uint64(data[i])
	}
	return val, length, nil
}
