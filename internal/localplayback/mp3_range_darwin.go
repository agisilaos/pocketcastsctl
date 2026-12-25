package localplayback

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"time"
)

// Smaller tags rarely justify a second connection. Only accept simple
// ID3v2.3/4 headers without footer, extended header or unsynchronisation.
const minID3Size = 128 << 10

func mp3Offset(header []byte, length int64) int64 {
	if len(header) < 10 || string(header[:3]) != "ID3" || (header[3] != 3 && header[3] != 4) || header[4] != 0 || header[5] != 0 {
		return 0
	}
	var size int64
	for _, b := range header[6:10] {
		if b >= 128 {
			return 0
		}
		size = size<<7 | int64(b)
	}
	if size < minID3Size || length-size-10 < 2*audioBlock {
		return 0
	}
	return size + 10
}

// The longest Layer III frame uses 320 kbps at 32 kHz (or 160 kbps
// at 8 kHz for MPEG-2.5), plus one padding byte.
const mp3Lookbehind = 1441

func mp3FrameSize(b []byte) int {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe6 != 0xe2 || b[3]&3 == 2 {
		return 0
	}
	version, frequency, index := b[1]>>3&3, b[2]>>2&3, b[2]>>4
	if version == 1 || frequency == 3 || index == 0 || index == 15 {
		return 0
	}
	rate := [...]int{44100, 48000, 32000}[frequency]
	kbps := [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[index]
	if version != 3 {
		kbps = [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[index]
		// MPEG-2 halves both samples per frame and sample rate. MPEG-2.5
		// halves the rate once more.
		if version == 0 {
			rate /= 2
		}
	}
	return 144000*kbps/rate + int(b[2]>>1&1)
}

func mp3FramePair(b []byte) bool {
	size := mp3FrameSize(b)
	return size > 0 && size <= len(b) && mp3FrameSize(b[size:]) > 0 &&
		b[size+1]&0xfe == b[1]&0xfe && b[size+2]&0x0c == b[2]&0x0c
}

// A corrupt tag size can land exactly on a later frame. If another
// frame ends here, let the original decoder handle the ambiguous file.
func skipTagTail(partial *http.Response) bool {
	var tail [mp3Lookbehind]byte
	n, err := readAudioBlock(partial.Body, tail[:])
	if err != nil || n != len(tail) {
		return false
	}
	for i, b := range tail {
		if b == 0xff && mp3FrameSize(tail[i:]) == len(tail)-i {
			return false
		}
	}
	partial.ContentLength -= int64(n)
	return true
}

// Leave the complete original response available until the second response
// passes both HTTP validation and native decoder priming.
func primeMP3Range(ctx context.Context, original *http.Response) (*audioStream, *http.Response, error) {
	if original.ContentLength < minID3Size+10+2*audioBlock {
		return nil, nil, nil
	}
	tag := rangeTag(original, streamMP3)
	if tag == "" {
		return nil, nil, nil
	}
	header := make([]byte, 10)
	n, err := readAudioBlock(original.Body, header)
	if err != nil && err != io.EOF {
		return nil, nil, err
	}
	if n != len(header) || err == io.EOF {
		return nil, nil, io.ErrUnexpectedEOF
	}
	original.Body = replayBody{io.MultiReader(bytes.NewReader(header), original.Body), original.Body}
	offset := mp3Offset(header, original.ContentLength)
	if offset == 0 {
		return nil, nil, nil
	}

	offset -= mp3Lookbehind

	// Bound speculative work independently of the full worker deadline.
	probe, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(2*time.Second, cancel)
	var partial *http.Response
	var decoder *audioStream
	accepted := false
	defer func() {
		if !accepted {
			timer.Stop()
			cancel()
			if partial != nil {
				partial.Body.Close()
			}
			if decoder != nil {
				decoder.close()
			}
		}
	}()
	partial = requestSuffix(probe, original, offset, tag, streamMP3)
	if partial == nil || !skipTagTail(partial) {
		return nil, nil, ctx.Err()
	}
	decoder = new(audioStream)
	_, ready, err := decoder.prime(partial)
	if err != nil || !ready || !timer.Stop() || ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	accepted = true
	return decoder, partial, nil
}
