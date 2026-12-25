package localplayback

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"slices"
	"time"
)

// Only relocate a single trailing moov following a contiguous, explicitly
// sized mdat. Extended sizes, fragments and additional boxes stay on the
// original path. Leave room in the native prefix budget for audio packets.
func tailLayout(first []byte, total int64) (int, int64) {
	if total < 64<<10 || total > 1<<32-1 || streamM4A.probe(first) != streamM4A {
		return 0, 0
	}
	pos := int(binary.BigEndian.Uint32(first))
	if pos+8 <= len(first) && string(first[pos+4:pos+8]) == "free" {
		size := int(binary.BigEndian.Uint32(first[pos:]))
		if size < 8 || size > len(first)-pos {
			return 0, 0
		}
		pos += size
	}
	if pos+8 > len(first) || string(first[pos+4:pos+8]) != "mdat" {
		return 0, 0
	}
	end := int64(pos) + int64(binary.BigEndian.Uint32(first[pos:]))
	if end-int64(pos)-8 < 32<<10 || total-end < 8 || total-end > 1<<20 {
		return 0, 0
	}
	return pos, end
}

// Each supported child appears at most once. Walk only fixed-depth paths,
// never search arbitrary metadata or sample bytes for offset signatures.
func childBoxes(b []byte, allowed ...string) map[string][]byte {
	boxes := make(map[string][]byte)
	for len(b) > 0 {
		if len(b) < 8 {
			return nil
		}
		size := int(binary.BigEndian.Uint32(b))
		key := string(b[4:8])
		if size < 8 || size > len(b) || !slices.Contains(allowed, key) || boxes[key] != nil {
			return nil
		}
		boxes[key] = b[8:size]
		b = b[size:]
	}
	return boxes
}

func tableWords(b []byte, words ...uint32) bool {
	if len(b) != 4*len(words) {
		return false
	}
	for i, w := range words {
		if binary.BigEndian.Uint32(b[i*4:]) != w {
			return false
		}
	}
	return true
}

// Return a private copy with its sole absolute chunk offset adjusted.
// AudioFileStream still checks the decoder format, cookie and packet count.
func relocateMovie(tail []byte, dataOffset, payload uint32) ([]byte, uint32) {
	if uint64(dataOffset)+uint64(payload)+uint64(len(tail)) > 1<<32-1 {
		return nil, 0
	}
	movie := bytes.Clone(tail)
	tables := audioTables(movie)
	offset := dataOffset + uint32(len(movie))
	count := sampleCount(tables, offset, payload)
	if count == 0 || !tableWords(tables["stco"], 0, 1, dataOffset) {
		return nil, 0
	}
	binary.BigEndian.PutUint32(tables["stco"][8:], offset)
	return movie, count
}

func audioTables(movie []byte) map[string][]byte {
	moov := childBoxes(movie, "moov")["moov"]
	root := childBoxes(moov, "mvhd", "trak", "udta")
	track := childBoxes(root["trak"], "tkhd", "edts", "mdia")
	media := childBoxes(track["mdia"], "mdhd", "hdlr", "minf")
	handler := media["hdlr"]
	if !versionZero(root["mvhd"], 100) || !versionZero(track["tkhd"], 84) || !versionZero(media["mdhd"], 24) {
		return nil
	}
	if !tableWords(root["mvhd"][:4], 0) || !tableWords(media["mdhd"][:4], 0) || !tableWords(track["tkhd"][:4], 3) ||
		len(handler) < 24 || !tableWords(handler[:4], 0) || string(handler[8:12]) != "soun" {
		return nil
	}
	info := childBoxes(media["minf"], "smhd", "dinf", "stbl")
	// Only self-contained audio with one local data reference.
	ref := childBoxes(info["dinf"], "dref")["dref"]
	if !tableWords(info["smhd"], 0, 0) || !tableWords(ref, 0, 1, 12, 0x75726c20, 1) {
		return nil
	}
	tables := childBoxes(info["stbl"], "stsd", "stts", "stsc", "stsz", "stco", "sgpd", "sbgp")
	desc := tables["stsd"]
	if len(desc) < 44 || !tableWords(desc[:8], 0, 1) {
		return nil
	}
	entry := childBoxes(desc[8:], "mp4a")["mp4a"]
	if len(entry) < 28 || !tableWords(entry[:16], 0, 1, 0, 0) || binary.BigEndian.Uint16(entry[18:]) != 16 || !tableWords(entry[20:24], 0) {
		return nil
	}
	channels := binary.BigEndian.Uint16(entry[16:])
	codec := childBoxes(entry[28:], "esds", "btrt")
	esds := codec["esds"]
	if (channels != 1 && channels != 2) || len(esds) < 5 || !tableWords(esds[:4], 0) || esds[4] != 3 || (codec["btrt"] != nil && len(codec["btrt"]) != 12) {
		return nil
	}
	if !validTimeline(root["mvhd"], track["tkhd"], media["mdhd"], track["edts"], entry, tables["stts"]) {
		return nil
	}
	return tables
}

// Restrict relocation to a single clock and at most one priming edit.
// Account for encoder padding without accepting arbitrary trims.
func validTimeline(movie, track, media, edits, entry, times []byte) bool {
	u32 := binary.BigEndian.Uint32
	rate, duration := u32(movie[12:]), u32(movie[16:])
	samples := u32(media[16:])
	if rate < 8000 || rate > 65535 || rate != u32(media[12:]) || rate<<16 != u32(entry[24:]) ||
		duration == 0 || duration != u32(track[20:]) || samples == 0 || samples == 0xffffffff {
		return false
	}
	if len(times) != 16 && len(times) != 24 {
		return false
	}
	// validSampleTimes checks the run counts and deltas against stsz.
	total := uint64(u32(times[8:])) * 1024
	if len(times) == 24 {
		total += uint64(u32(times[20:]))
	}
	if total != uint64(samples) {
		return false
	}
	if edits == nil {
		return duration == samples
	}
	list := childBoxes(edits, "elst")["elst"]
	if len(list) != 20 || !tableWords(list[:12], 0, 1, duration) || !tableWords(list[16:], 65536) {
		return false
	}
	start := u32(list[12:])
	end := uint64(start) + uint64(duration)
	return start <= 1024 && end <= total && total-end < 1024
}

func versionZero(b []byte, size int) bool { return len(b) == size && b[0] == 0 }

func sampleCount(tables map[string][]byte, offset, payload uint32) uint32 {
	sizes := tables["stsz"]
	if len(sizes) < 12 || !tableWords(sizes[:8], 0, 0) {
		return 0
	}
	count := binary.BigEndian.Uint32(sizes[8:])
	if count == 0 || uint64(count)*4 != uint64(len(sizes)-12) || !tableWords(tables["stsc"], 0, 1, 1, count, 1) {
		return 0
	}
	var sum, block uint64
	var packets, size uint32
	for b := sizes[12:]; len(b) > 0; b = b[4:] {
		n := binary.BigEndian.Uint32(b)
		if n == 0 || n > maxPacketBytes {
			return 0
		}
		sum += uint64(n)
		// AudioFileStream delivers complete packets per feed. Bound later
		// batches too, before committing to playback.
		next := (uint64(offset) + sum - 1) / audioBlock
		if next != block {
			block, packets, size = next, 0, 0
		}
		packets++
		size += n
		if packets > maxBatchPackets || size > maxPacketBytes {
			return 0
		}
	}
	if sum != uint64(payload) || !validSampleTimes(tables["stts"], count) {
		return 0
	}
	// Permit the common AAC roll recovery group, never encryption groups.
	if tables["sgpd"] != nil || tables["sbgp"] != nil {
		group := tables["sgpd"]
		const roll = 0x726f6c6c
		if len(group) != 18 || binary.BigEndian.Uint16(group[16:]) != 0xffff || !tableWords(group[:16], 1<<24, roll, 2, 1) || !tableWords(tables["sbgp"], 0, roll, 1, count, 1) {
			return 0
		}
	}
	return count
}

func validSampleTimes(b []byte, count uint32) bool {
	if tableWords(b, 0, 1, count, 1024) {
		return true
	}
	if len(b) != 24 || count < 2 || !tableWords(b[:20], 0, 2, count-1, 1024, 1) {
		return false
	}
	last := binary.BigEndian.Uint32(b[20:])
	return last > 0 && last < 1024
}

func fetchMovie(ctx context.Context, r *http.Response, end int64, tag string) []byte {
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	suffix := requestSuffix(probe, r, end, tag, streamM4A)
	if suffix == nil {
		return nil
	}
	defer suffix.Body.Close()
	data, err := io.ReadAll(io.LimitReader(suffix.Body, suffix.ContentLength+1))
	if err != nil || int64(len(data)) != suffix.ContentLength || probe.Err() != nil {
		return nil
	}
	return data
}

// Compare the trailing bytes from the original connection before reporting
// EOF. A short transfer must never be treated as a successful drain.
type movieEnd struct {
	source   io.Reader
	expected []byte
}

func (m *movieEnd) Read(_ []byte) (int, error) {
	data, err := io.ReadAll(io.LimitReader(m.source, int64(len(m.expected))+1))
	if err != nil {
		return 0, err
	}
	if !bytes.Equal(data, m.expected) {
		return 0, io.ErrUnexpectedEOF
	}
	return 0, io.EOF
}

func primeTailMovie(ctx context.Context, r *http.Response) (*audioStream, error) {
	if r.ContentLength < 64<<10 {
		return nil, nil
	}
	tag := rangeTag(r, streamM4A)
	if tag == "" {
		return nil, nil
	}
	source := r.Body
	first := make([]byte, audioBlock)
	n, err := readAudioBlock(source, first)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if n != len(first) || err == io.EOF {
		return nil, io.ErrUnexpectedEOF
	}
	r.Body = replayBody{io.MultiReader(bytes.NewReader(first), source), source}
	pos, end := tailLayout(first, r.ContentLength)
	if end == 0 {
		return nil, nil
	}
	tail := fetchMovie(ctx, r, end, tag)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	movie, count := relocateMovie(tail, uint32(pos+8), uint32(end-int64(pos)-8))
	if movie == nil {
		return nil, nil
	}

	return primeRelocated(ctx, r, source, first, pos, tail, movie, count)
}

func primeRelocated(ctx context.Context, r *http.Response, source io.ReadCloser, first []byte, pos int, tail, movie []byte, count uint32) (*audioStream, error) {
	end := r.ContentLength - int64(len(tail))
	// Only the native parser sees the rearrangement. Record original bytes
	// consumed during bounded priming, then disconnect the recorder.
	var consumed bytes.Buffer
	payload := &io.LimitedReader{R: io.TeeReader(source, &consumed), N: end - int64(len(first))}
	virtual := io.MultiReader(bytes.NewReader(first[:pos]), bytes.NewReader(movie), bytes.NewReader(first[pos:]), payload)
	probe := *r
	probe.Body = io.NopCloser(virtual)
	q := new(audioStream)
	_, ready, err := q.prime(&probe)
	payload.R = source
	if err != nil || ctx.Err() != nil {
		q.close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if !ready || q.expectedPackets != uint64(count) {
		q.close()
		r.Body = replayBody{io.MultiReader(bytes.NewReader(first), &consumed, source), source}
		return nil, nil
	}
	r.Body = replayBody{io.MultiReader(virtual, &movieEnd{source, tail}), source}
	return q, nil
}
