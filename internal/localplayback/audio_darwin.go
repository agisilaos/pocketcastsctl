package localplayback

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// AudioToolbox lives only in the detached player. No framework startup in
// status/control commands, no cgo requirement in the distribution binary.
// These mirror the 64-bit SDK's AudioStreamBasicDescription, packet
// description and the leading fields of AudioQueueBuffer.
type audioFormat struct {
	rate                      float64
	id, flags                 uint32
	packetBytes, packetFrames uint32
	frameBytes, channels      uint32
	bits, reserved            uint32
}
type audioPacket struct {
	offset       int64
	frames, size uint32
}
type audioBuffer struct {
	capacity uint32
	data     *byte
	size     uint32
}

type audioAPI struct {
	open     func(uintptr, uintptr, uintptr, uint32, *uintptr) int32
	parse    func(uintptr, uint32, *byte, uint32) int32
	get      func(uintptr, uint32, *uint32, unsafe.Pointer) int32
	info     func(uintptr, uint32, *uint32, *uint8) int32
	set      func(uintptr, uint32, *byte, uint32) int32
	close    func(uintptr) int32
	output   func(*audioFormat, uintptr, uintptr, uintptr, uintptr, uint32, *uintptr) int32
	allocate func(uintptr, uint32, **audioBuffer) int32
	enqueue  func(uintptr, *audioBuffer, uint32, *audioPacket) int32
	prime    func(uintptr, uint32, *uint32) int32
	start    func(uintptr, uintptr) int32
	pause    func(uintptr) int32
	stop     func(uintptr, uint8) int32
	property func(uintptr, uint32, *uint32, *uint32) int32
	dispose  func(uintptr, uint8) int32
}

func loadAudio(kind streamKind) *audioAPI {
	h, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_LAZY)
	if err != nil {
		return nil
	}
	a := new(audioAPI)
	symbols := map[string]any{
		"AudioFileStreamOpen": &a.open, "AudioFileStreamParseBytes": &a.parse,
		"AudioFileStreamGetProperty": &a.get, "AudioFileStreamClose": &a.close,
		"AudioQueueNewOutput": &a.output, "AudioQueueAllocateBuffer": &a.allocate,
		"AudioQueueEnqueueBuffer": &a.enqueue, "AudioQueuePrime": &a.prime,
		"AudioQueuePause": &a.pause, "AudioQueueStart": &a.start, "AudioQueueStop": &a.stop,
		"AudioQueueGetProperty": &a.property, "AudioQueueDispose": &a.dispose,
	}
	if kind == streamM4A || kind == streamADTS {
		symbols["AudioFileStreamGetPropertyInfo"] = &a.info
		symbols["AudioQueueSetProperty"] = &a.set
	}
	for name, target := range symbols {
		addr, err := purego.Dlsym(h, name)
		if err != nil {
			return nil
		}
		purego.RegisterFunc(target, addr)
	}
	return a
}

func audioCode(s string) uint32 { return binary.BigEndian.Uint32([]byte(s)) }

const (
	audioBlock      = 4096
	queueDepth      = 8
	maxBatchPackets = 512
	maxPacketBytes  = 2 * audioBlock
)

var errAudio = errors.New("native audio playback failed")

// Pause is independent of draining. The watchdog reads paused without
// taking the transition lock, while drainPhase is only used under the lock.
type drainPhase uint8

const (
	drainIdle drainPhase = iota
	drainWaiting
	drainComplete
	drainFailed
)

// One parser and one queue per worker lifetime. The parser calls back
// synchronously. Only the buffer return callback runs on another thread.
type audioStream struct {
	api                            *audioAPI
	parser, queue                  uintptr
	kind                           streamKind
	adts                           adtsBoundary
	expectedPackets, parsedPackets uint64
	slots                          [queueDepth]queueSlot
	free                           chan *queueSlot
	failed                         chan struct{}
	transition                     sync.Mutex
	phase                          drainPhase
	data                           []byte
	packets                        []audioPacket
	invalid                        bool
	paused                         atomic.Bool
}

func (s *audioStream) open(kind streamKind) error {
	s.kind = kind
	s.api = loadAudio(kind)
	if s.api == nil {
		return errAudio
	}
	ignore := purego.NewCallback(func(_ uintptr, _ uintptr, _ uint32, _ uintptr) {})
	if s.api.open(0, ignore, purego.NewCallback(s.collect), kind.hint(), &s.parser) != 0 || s.parser == 0 {
		return errAudio
	}
	return nil
}

func (s *audioStream) collect(_ uintptr, n, count uint32, data *byte, desc *audioPacket) {
	if data == nil || desc == nil || n == 0 || n > maxPacketBytes || count == 0 || count > n || count > maxBatchPackets || len(s.data)+int(n) > maxPacketBytes || len(s.packets)+int(count) > maxBatchPackets {
		s.invalid = true
		return
	}
	var end int64
	for _, p := range unsafe.Slice(desc, int(count)) {
		if p.offset < end || p.offset > int64(n) || p.size == 0 || p.offset+int64(p.size) > int64(n) {
			s.invalid = true
			return
		}
		end = p.offset + int64(p.size)
		p.offset += int64(len(s.data))
		s.packets = append(s.packets, p)
	}
	s.data = append(s.data, unsafe.Slice(data, int(n))...)
}

// AAC packets need the decoder configuration supplied by the file parser.
// Bound the allocation and require the second call to return exactly that size.
func (s *audioStream) configureAAC() error {
	var container uint32
	size := uint32(unsafe.Sizeof(container))
	if s.api.get(s.parser, audioCode("ffmt"), &size, unsafe.Pointer(&container)) != 0 || size != 4 {
		return errAudio
	}
	switch s.kind {
	case streamM4A:
		if container != audioCode("m4af") && container != audioCode("mp4f") {
			return errAudio
		}
	case streamADTS:
		if container != audioCode("adts") {
			return errAudio
		}
	default:
		return errAudio
	}
	size = 0
	if s.api.info(s.parser, audioCode("mgic"), &size, nil) != 0 || size == 0 || size > 64<<10 {
		return errAudio
	}
	cookie := make([]byte, size)
	if s.api.get(s.parser, audioCode("mgic"), &size, unsafe.Pointer(&cookie[0])) != 0 || int(size) != len(cookie) ||
		s.api.set(s.queue, audioCode("aqmc"), &cookie[0], size) != 0 {
		return errAudio
	}
	return nil
}

func (s *audioStream) prepareQueue() error {
	var format audioFormat
	size := uint32(unsafe.Sizeof(format))
	if s.api.get(s.parser, audioCode("dfmt"), &size, unsafe.Pointer(&format)) != 0 || size != uint32(unsafe.Sizeof(format)) || !s.kind.accepts(format) {
		return errAudio
	}
	s.free = make(chan *queueSlot, queueDepth)
	s.failed = make(chan struct{}, 1)
	recycle := purego.NewCallback(s.recycle)
	if s.api.output(&format, recycle, 0, 0, 0, 0, &s.queue) != 0 {
		return errAudio
	}
	if s.kind != streamMP3 {
		if err := s.configureAAC(); err != nil {
			return err
		}
	}
	for i := range s.slots {
		var b *audioBuffer
		if s.api.allocate(s.queue, maxPacketBytes, &b) != 0 || b == nil {
			return errAudio
		}
		s.slots[i].buffer = b
		s.free <- &s.slots[i]
	}
	return nil
}

type queueSlot struct {
	buffer *audioBuffer
	queued atomic.Bool
}

// The audio thread may only return a checked-out buffer once. Do not
// dereference callback pointers or block the thread on a broken invariant.
func (s *audioStream) recycle(_ uintptr, queue uintptr, b *audioBuffer) {
	if queue == s.queue && b != nil {
		for i := range s.slots {
			slot := &s.slots[i]
			if slot.buffer == b && slot.queued.CompareAndSwap(true, false) {
				select {
				case s.free <- slot:
					return
				default:
				}
				break
			}
		}
	}
	select {
	case s.failed <- struct{}{}:
	default:
	}
}

// Copy only the current parser batch into a reusable native buffer.
// Waiting for returned buffers applies backpressure all the way to HTTP.
func (s *audioStream) feed(block []byte) error {
	s.data = s.data[:0]
	s.packets = s.packets[:0]
	if s.kind == streamADTS && !s.adts.consume(block) {
		return errAudio
	}
	if s.api.parse(s.parser, uint32(len(block)), unsafe.SliceData(block), 0) != 0 || s.invalid {
		return errAudio
	}
	if s.kind == streamM4A {
		s.parsedPackets += uint64(len(s.packets))
		if s.expectedPackets != 0 && s.parsedPackets > s.expectedPackets {
			return errAudio
		}
	}
	if len(s.packets) == 0 {
		return nil
	}
	if s.queue == 0 {
		if err := s.prepareQueue(); err != nil {
			return err
		}
	}
	var slot *queueSlot
	select {
	case <-s.failed:
		return errAudio
	case slot = <-s.free:
	}
	if len(s.failed) != 0 {
		return errAudio
	}
	b := slot.buffer
	if b == nil || b.data == nil || int(b.capacity) < len(s.data) {
		return errAudio
	}
	copy(unsafe.Slice(b.data, len(s.data)), s.data)
	b.size = uint32(len(s.data))
	if !slot.queued.CompareAndSwap(false, true) {
		return errAudio
	}
	if s.api.enqueue(s.queue, b, uint32(len(s.packets)), &s.packets[0]) != 0 {
		return errAudio
	}
	return nil
}

func (s *audioStream) running() (bool, error) {
	if len(s.failed) != 0 {
		return false, errAudio
	}
	var running uint32
	size := uint32(4)
	if s.api.property(s.queue, audioCode("aqrn"), &running, &size) != 0 || size != 4 {
		return false, errAudio
	}
	return running != 0, nil
}

func (s *audioStream) play() error {
	if s.api.start(s.queue, 0) != 0 {
		return errAudio
	}
	deadline := time.Now().Add(nativeStartTimeout)
	for time.Now().Before(deadline) {
		running, err := s.running()
		if err != nil {
			return err
		}
		if running {
			return nil
		}
		time.Sleep(3 * time.Millisecond)
	}
	return errAudio
}

func (s *audioStream) drain() error {
	if err := s.feed(nil); err != nil {
		return err
	}
	if s.parsedPackets != s.expectedPackets || s.adts.partial() {
		return io.ErrUnexpectedEOF
	}
	for range 6000 {
		done, err := s.drainStep()
		if err != nil || done {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errAudio
}

// AudioQueueStop(false) drains asynchronously. A pause can interrupt
// that drain, so re-arm it only after the queue is running again.
func (s *audioStream) drainStep() (bool, error) {
	s.transition.Lock()
	defer s.transition.Unlock()
	if s.paused.Load() {
		return false, nil
	}
	switch s.phase {
	case drainComplete:
		return true, nil
	case drainFailed:
		return false, errAudio
	case drainIdle:
		if s.api.stop(s.queue, 0) != 0 {
			s.phase = drainFailed
			return false, errAudio
		}
		s.phase = drainWaiting
	}
	running, err := s.running()
	if err != nil {
		s.phase = drainFailed
		return false, err
	}
	if !running {
		s.phase = drainComplete
	}
	return s.phase == drainComplete, nil
}

func (s *audioStream) close() {
	if s.queue != 0 {
		s.api.dispose(s.queue, 1)
	}
	if s.parser != 0 {
		s.api.close(s.parser)
	}
}

// SIGSTOP alone would let the system audio server play out its buffers.
// Pause the queue before exposing the stopped process to the controller.
func (s *audioStream) controls(state *os.File) func() {
	requests := make(chan os.Signal, 2)
	signal.Notify(requests, syscall.SIGUSR1, syscall.SIGCONT)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for sig := range requests {
			if s.control(state, sig) != nil {
				os.Exit(1)
			}
		}
	}()
	return func() { signal.Stop(requests); close(requests); <-done }
}

func (s *audioStream) control(state *os.File, sig os.Signal) error {
	s.transition.Lock()
	defer s.transition.Unlock()
	if s.phase == drainComplete || s.phase == drainFailed {
		return nil
	}
	switch sig {
	case syscall.SIGUSR1:
		if s.paused.Load() || s.api.pause(s.queue) != 0 {
			return nil
		}
		s.paused.Store(true)
		if err := setStreamLock(state, runningByte, false); err != nil {
			return err
		}
		if err := setStreamLock(state, pausedByte, true); err != nil {
			return err
		}
		return syscall.Kill(os.Getpid(), syscall.SIGSTOP)
	case syscall.SIGCONT:
		if s.paused.Load() {
			if err := setStreamLock(state, pausedByte, false); err != nil {
				return err
			}
			if err := s.play(); err != nil {
				return err
			}
			s.phase = drainIdle
			s.paused.Store(false)
			return setStreamLock(state, runningByte, true)
		}
	}
	return nil
}
