package localplayback

import (
	"encoding/binary"
	"io"
	"strings"
	"unsafe"
)

type streamKind uint8

const (
	streamUnknown streamKind = iota
	streamGeneric
	streamMP3
	streamM4A
	streamADTS
)

func (kind streamKind) hint() uint32 {
	switch kind {
	case streamMP3:
		return audioCode("MPG3")
	case streamADTS:
		return audioCode("adts")
	default:
		return 0 // Let AudioFileStream distinguish MP4 and M4A.
	}
}

func (kind streamKind) accepts(format audioFormat) bool {
	switch kind {
	case streamMP3:
		return format.id == audioCode(".mp3")
	case streamM4A, streamADTS:
		return format.id == audioCode("aac ") && format.packetFrames == 1024 && format.rate >= 8000 && format.rate <= 96000 && (format.channels == 1 || format.channels == 2)
	}
	return false
}

func mediaKind(contentType string) streamKind {
	kind, _, _ := strings.Cut(contentType, ";")
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "audio/mpeg", "audio/mp3", "audio/x-mp3":
		return streamMP3
	case "audio/mp4", "audio/m4a", "audio/x-m4a":
		return streamM4A
	case "audio/aac", "audio/aacp", "audio/x-aac":
		return streamADTS
	case "", "application/octet-stream", "binary/octet-stream", "audio/octet-stream":
		return streamGeneric
	}
	return streamUnknown
}

func adtsHeaderSize(b []byte) int {
	if len(b) >= 2 && b[1]&1 == 0 {
		return 9 // Includes CRC.
	}
	return 7
}

func adtsLengthField(b []byte) int {
	return int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5]>>5)
}

// Identify ADTS for afplay even when its AAC profile cannot be streamed.
func adtsFrameSize(b []byte) int {
	if len(b) < 7 || b[0] != 0xff || b[1]&0xf6 != 0xf0 || (b[2]>>2)&15 > 12 {
		return 0
	}
	frameSize := adtsLengthField(b)
	if frameSize <= adtsHeaderSize(b) {
		return 0
	}
	return frameSize
}

// Limit streaming to AAC-LC with one raw block per ADTS frame.
func streamableADTSSize(b []byte) int {
	size := adtsFrameSize(b)
	if size == 0 || b[2]>>6 != 1 || b[6]&3 != 0 {
		return 0
	}
	return size
}

// Only use the header to choose a parser. AudioFileStream handles the
// container layout and rejects files that require a seek to the end.
func (kind streamKind) probe(b []byte) streamKind {
	if kind == streamGeneric && possibleMP3(b) {
		return streamMP3
	}
	if (kind == streamM4A || kind == streamGeneric) && len(b) >= 16 && string(b[4:8]) == "ftyp" {
		size := binary.BigEndian.Uint32(b)
		if size >= 16 && size <= uint32(len(b)) && size%4 == 0 {
			return streamM4A
		}
	}
	if (kind == streamADTS || kind == streamGeneric) && streamableADTSSize(b) != 0 {
		return streamADTS
	}
	return streamUnknown
}

// Stream only a contiguous audio payload whose native sample table agrees
// with its mdat box. Other layouts keep the original file for afplay.
func (s *audioStream) checkM4A(prefix []byte, length int64) error {
	var offset, payload, packets uint64
	for _, p := range []struct {
		key   string
		value *uint64
	}{{"doff", &offset}, {"bcnt", &payload}, {"pcnt", &packets}} {
		size := uint32(8)
		if s.api.get(s.parser, audioCode(p.key), &size, unsafe.Pointer(p.value)) != 0 || size != 8 || *p.value == 0 {
			return errAudio
		}
	}
	if offset < 8 || offset > uint64(len(prefix)) || string(prefix[offset-4:offset]) != "mdat" || packets > payload || packets < s.parsedPackets {
		return errAudio
	}
	boxSize := binary.BigEndian.Uint32(prefix[offset-8 : offset-4])
	if boxSize <= 8 || uint64(boxSize-8) != payload {
		return errAudio
	}
	if length >= 0 && (offset > uint64(length) || payload > uint64(length)-offset) {
		return io.ErrUnexpectedEOF
	}
	s.expectedPackets = packets
	return nil
}

// AudioFileStream may silently discard an incomplete final ADTS frame.
// Track boundaries across HTTP blocks without retaining the audio payload.
type adtsBoundary struct {
	header          [7]byte
	used, remaining int
}

func (a *adtsBoundary) partial() bool { return a.used != 0 || a.remaining != 0 }

// Even a split header may prove a frame cannot fit before handoff.
// The first six bytes include the complete 13-bit frame length.
func (a *adtsBoundary) canFinish(left int64) bool {
	needed := a.remaining
	if a.used != 0 {
		// Missing low bits contribute zero to the minimum frame length.
		var header [7]byte
		copy(header[:], a.header[:a.used])
		minimum := adtsHeaderSize(header[:a.used]) + 1
		needed = max(minimum, adtsLengthField(header[:])) - a.used
		if a.used < 6 {
			return left >= int64(needed)
		}
		if adtsLengthField(header[:]) < minimum {
			return false
		}
	}
	// The bytes after a known frame must fit at least one more frame.
	tail := left - int64(needed)
	return tail == 0 || tail >= 8
}

func (a *adtsBoundary) consume(b []byte) bool {
	for len(b) > 0 {
		if a.remaining > 0 {
			n := min(a.remaining, len(b))
			a.remaining -= n
			b = b[n:]
			continue
		}
		n := copy(a.header[a.used:], b)
		a.used += n
		b = b[n:]
		if a.used == len(a.header) {
			size := streamableADTSSize(a.header[:])
			if size == 0 {
				return false
			}
			a.remaining = size - a.used
			a.used = 0
		}
	}
	return true
}
