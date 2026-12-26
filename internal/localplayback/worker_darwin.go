package localplayback

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"pocketcastsctl/internal/playerentry"
)

// Re-exec the current binary as a single detached player. No shell, public
// command, persistent service, URL in argv or credentials in state. Only the
// parent holds the control pipe. A child waiting to start cannot play on EOF.
const workerName = playerentry.Name

// After the JSON request only a ready worker accepts start. Commit follows
// durable publication, and the parent waits for ownership before detaching.
type workerCommand byte
type workerReply byte

const (
	workerStart  workerCommand = 'G'
	workerCommit workerCommand = 'C'

	workerReady       workerReply = 'R'
	workerFallback    workerReply = 'F'
	workerFallbackM4A workerReply = 'M'
	workerHTTPFailure workerReply = 'E'
	workerRunning     workerReply = 'S'
	workerOwned       workerReply = 'A'
)

type mediaRequest struct{ URL, UserAgent, StatePath string }

// EnableWorker dispatches native player re-execs from main after Go initialization.
func EnableWorker() playerentry.Worker { return playerentry.Enable(runPlayer) }

type stagedStream struct {
	cmd      *exec.Cmd
	input    io.WriteCloser
	output   io.ReadCloser
	identity processIdentity
}

func prepareStream(ctx context.Context, url string, opts runtimeOptions, afplay string) (preparedPlayback, error) {
	if err := ensureCache(opts.cacheDir); err != nil {
		return preparedPlayback{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return preparedPlayback{}, err
	}
	cmd := exec.Command(exe)
	cmd.Args[0] = workerName
	// The player only fetches the media URL. Do not retain Pocket Casts
	// tokens or the parent process's other secrets in its environment.
	cmd.Env = []string{}
	for _, key := range []string{"HOME", "TMPDIR", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	p := &stagedStream{cmd: cmd}
	if p.input, err = cmd.StdinPipe(); err != nil {
		return preparedPlayback{}, err
	}
	if p.output, err = cmd.StdoutPipe(); err != nil {
		p.input.Close()
		return preparedPlayback{}, err
	}
	if err = cmd.Start(); err != nil {
		return preparedPlayback{}, err
	}
	prep, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	interrupt := context.AfterFunc(prep, func() { p.output.Close(); p.input.Close() })
	result, err := p.prepare(url, opts, afplay)
	if result.cacheFile != "" && err == nil {
		p.input.Close()
		// A clean pipe EOF alone does not establish a complete download.
		stop := context.AfterFunc(prep, func() { _ = cmd.Process.Kill() })
		waitErr := cmd.Wait()
		stop()
		interrupt()
		if waitErr != nil || prep.Err() != nil {
			return preparedPlayback{}, errors.Join(errors.New("incomplete audio download"), prep.Err(), removeOwnedCacheFile(opts.cacheDir, result.cacheFile))
		}
		return result, nil
	}
	interrupt()
	if prep.Err() != nil {
		err = prep.Err()
	}
	if err != nil {
		return preparedPlayback{}, errors.Join(err, p.abort())
	}
	return result, nil
}

func (p *stagedStream) prepare(url string, opts runtimeOptions, afplay string) (preparedPlayback, error) {
	id, err := inspectDarwinPID(p.cmd.Process.Pid)
	if err != nil {
		return preparedPlayback{}, err
	}
	p.identity = id
	if err = json.NewEncoder(p.input).Encode(mediaRequest{url, opts.userAgent, opts.statePath}); err != nil {
		return preparedPlayback{}, err
	}
	var status [1]byte
	if _, err = io.ReadFull(p.output, status[:]); err != nil {
		return preparedPlayback{}, errors.New("audio preparation failed")
	}
	reply := workerReply(status[0])
	switch reply {
	case workerReady:
		return preparedPlayback{player: "audioqueue", staged: p}, nil
	case workerFallback, workerFallbackM4A:
		ext := ".mp3"
		if reply == workerFallbackM4A {
			ext = ".m4a"
		}
		path, err := cacheAudio(opts.cacheDir, ext, p.output)
		if err != nil {
			return preparedPlayback{}, err
		}
		return preparedPlayback{executable: afplay, player: "afplay", args: []string{path}, cacheFile: path}, nil
	case workerHTTPFailure:
		var code int
		if _, err := fmt.Fscan(io.LimitReader(p.output, 3), &code); err == nil {
			return preparedPlayback{}, fmt.Errorf("download failed: http %d", code)
		}
	}
	return preparedPlayback{}, errors.New("audio preparation failed")
}

func (p *stagedStream) validate() error {
	obs, err := (darwinProcessBackend{}).Inspect(p.identity)
	if err != nil {
		return err
	}
	if obs != processRunning {
		return ErrPostcondition
	}
	return nil
}

func (p *stagedStream) exchange(command workerCommand, reply workerReply) error {
	timer := time.AfterFunc(nativeAckTimeout, func() { p.output.Close() })
	defer timer.Stop()
	if _, err := p.input.Write([]byte{byte(command)}); err != nil {
		return err
	}
	var status [1]byte
	if _, err := io.ReadFull(p.output, status[:]); err != nil || workerReply(status[0]) != reply {
		return ErrPostcondition
	}
	return nil
}

func (p *stagedStream) begin() (launchedPlayback, error) {
	if err := p.exchange(workerStart, workerRunning); err != nil {
		return launchedPlayback{}, fmt.Errorf("start native audio: %w", err)
	}
	return launchedPlayback{identity: p.identity}, nil
}

func (p *stagedStream) commit() error {
	if err := p.exchange(workerCommit, workerOwned); err != nil {
		return err
	}
	p.input.Close()
	p.output.Close()
	go func() { _ = p.cmd.Wait() }()
	return nil
}

func (p *stagedStream) abort() error {
	p.input.Close()
	p.output.Close()
	// This is our own unreaped child. Its PID cannot yet be reused.
	err := p.cmd.Process.Kill()
	if err != nil && !errors.Is(err, os.ErrProcessDone) {
		go func() { _ = p.cmd.Wait() }()
		return fmt.Errorf("abort staged player: %w", err)
	}
	_ = p.cmd.Wait()
	return nil
}

func runPlayer() error {
	control := bufio.NewReader(os.Stdin)
	line, err := control.ReadBytes('\n')
	if err != nil {
		return err
	}
	var req mediaRequest
	if err = json.Unmarshal(line, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watchdog := time.AfterFunc(time.Minute, cancel)
	defer watchdog.Stop()
	response, err := openAudio(ctx, req.URL, req.UserAgent)
	if err != nil {
		var status httpFailure
		if errors.As(err, &status) {
			fmt.Fprintf(os.Stdout, "%c%d", workerHTTPFailure, status)
		}
		return err
	}
	defer func() { response.Body.Close() }()
	q, err := primeRangedAudio(ctx, response)
	if err != nil {
		return err
	}
	if q == nil {
		q = new(audioStream)
		prefix, ready, err := q.prime(response)
		if err != nil || !ready {
			q.close()
			if err != nil {
				return err
			}
			return sendFallback(response, prefix)
		}
	}
	defer q.close()
	if !watchdog.Stop() {
		return errAudio
	}
	if err := handshake(control, workerReady, workerStart); err != nil {
		return err
	}
	if err := q.play(); err != nil {
		return err
	}

	if err := handshake(control, workerRunning, workerCommit); err != nil {
		return err
	}
	state, err := openStreamState(req.StatePath)
	if err != nil {
		return err
	}
	defer state.Close()
	running, err := q.running()
	if err != nil || !running {
		return errAudio
	}
	if err := setStreamLock(state, runningByte, true); err != nil {
		return err
	}
	stopControls := q.controls(state)
	defer stopControls()
	if _, err := os.Stdout.Write([]byte{byte(workerOwned)}); err != nil {
		return err
	}
	return q.stream(response.Body)
}

func handshake(input *bufio.Reader, reply workerReply, expected workerCommand) error {
	if _, err := os.Stdout.Write([]byte{byte(reply)}); err != nil {
		return err
	}
	if b, err := input.ReadByte(); err != nil || workerCommand(b) != expected {
		return errAudio
	}
	return nil
}

// A tag or Layer III header is only a reason to try AudioToolbox.
// A tag can also precede non-MP3 audio. The decoder must still verify
// the format and prime the queue before the worker can report readiness.
func possibleMP3(b []byte) bool {
	if len(b) >= 10 && string(b[:3]) == "ID3" {
		return b[3] >= 2 && b[3] <= 4 && b[4] != 0xff &&
			(b[6]|b[7]|b[8]|b[9]) < 0x80 // synchsafe tag size
	}
	// Frame sync, non-reserved MPEG version, Layer III, bitrate and sample rate.
	return len(b) >= 4 && b[0] == 0xff && b[1]&0xe0 == 0xe0 &&
		b[1]&0x18 != 0x08 && b[1]&0x06 == 0x02 &&
		b[2]>>4 != 0x0f && b[2]&0x0c != 0x0c
}

// io.ReadFull conflates a clean final fragment with transport truncation
// and drops errors returned alongside a full block. Keep those errors
// fatal even when a later read would return EOF.
func readAudioBlock(body io.Reader, block []byte) (int, error) {
	n := 0
	for n < len(block) {
		count, err := body.Read(block[n:])
		n += count
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// Keep a bounded prefix until the native decoder proves it can prepare
// frames. Unsupported formats replay that prefix into the same download.
func (s *audioStream) prime(response *http.Response) ([]byte, bool, error) {
	kind := mediaKind(response.Header.Get("Content-Type"))
	if kind == streamUnknown || (kind == streamMP3 && s.open(kind) != nil) {
		return nil, false, nil
	}
	const maxPrefix = 2 << 20
	var prefix []byte
	block := make([]byte, audioBlock)
	for len(prefix) < maxPrefix {
		n, err := readAudioBlock(response.Body, block)
		if err != nil && err != io.EOF {
			return nil, false, err
		}
		prefix = append(prefix, block[:n]...)
		if err == io.EOF && response.ContentLength > int64(len(prefix)) {
			return nil, false, io.ErrUnexpectedEOF
		}
		if n < len(block) {
			break
		}
		if response.StatusCode == http.StatusPartialContent && len(prefix) == n && !mp3FramePair(block) {
			break
		}
		if s.parser == 0 {
			candidate := kind.probe(block)
			if candidate == streamUnknown || s.open(candidate) != nil {
				break
			}
		}
		if s.feed(block) != nil {
			break
		}
		if s.kind == streamM4A && s.queue != 0 && s.expectedPackets == 0 {
			if err := s.checkM4A(prefix, response.ContentLength); err != nil {
				if err == io.ErrUnexpectedEOF {
					return nil, false, err
				}
				break
			}
		}
		if s.kind == streamADTS {
			left := response.ContentLength - int64(len(prefix))
			if (err == io.EOF && s.adts.partial()) || (response.ContentLength >= 0 && !s.adts.canFinish(left)) {
				return nil, false, io.ErrUnexpectedEOF
			}
		}
		if s.queue == 0 || len(s.free) > queueDepth-2 {
			continue
		}
		var frames uint32
		if s.api.prime(s.queue, 0, &frames) != 0 || frames == 0 {
			break
		}
		return nil, true, nil
	}
	return prefix, false, nil
}

func sendFallback(response *http.Response, prefix []byte) error {
	code := workerFallback
	if audioExtension(response) == ".m4a" {
		code = workerFallbackM4A
	}
	if _, err := os.Stdout.Write([]byte{byte(code)}); err != nil {
		return err
	}
	_, err := io.Copy(os.Stdout, io.MultiReader(bytes.NewReader(prefix), response.Body))
	return err
}

// SIGSTOP freezes the worker, including its network reader. Count delivered
// ticks without progress, not wall time since the last packet. A pause can
// span hours and must not expire a pending read or queue buffer wait.
func (s *audioStream) watchProgress(ticks <-chan time.Time, progress, quit <-chan struct{}) bool {
	idle := 0
	for {
		select {
		case <-quit:
			return true
		case <-progress:
			idle = 0
		case <-ticks:
			if !s.paused.Load() {
				idle++
			}
			if idle >= 60 {
				return false
			}
		}
	}
}

func (s *audioStream) stream(body io.Reader) error {
	progress := make(chan struct{}, 1)
	quit := make(chan struct{})
	defer close(quit)
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		if !s.watchProgress(ticker.C, progress, quit) {
			os.Exit(1)
		}
	}()
	block := make([]byte, audioBlock)
	for {
		n, err := readAudioBlock(body, block)
		if err != nil && err != io.EOF {
			return err
		}
		if n > 0 {
			if e := s.feed(block[:n]); e != nil {
				return e
			}
			select {
			case progress <- struct{}{}:
			default:
			}
		}
		if err == io.EOF {
			return s.drain()
		}
	}
}

// A read lock on the published inode is a process-owned acknowledgement.
// F_GETLK reports the holder's PID. The kernel drops it on worker exit.
// This is separate from the controller's lifecycle lock.
func openStreamState(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
}

type streamLockOffset int64

// Byte zero is the original running acknowledgement. Byte one is
// reserved for workers that explicitly paused their audio queue.
const (
	runningByte streamLockOffset = 0
	pausedByte  streamLockOffset = 1
)

func setStreamLock(state *os.File, offset streamLockOffset, held bool) error {
	lock := unix.Flock_t{Type: unix.F_RDLCK, Start: int64(offset), Len: 1}
	if !held {
		lock.Type = unix.F_UNLCK
	}
	return unix.FcntlFlock(state.Fd(), unix.F_SETLK, &lock)
}

func (darwinProcessBackend) streamRunning(path string, id processIdentity) (bool, error) {
	return streamLockHeld(path, id, runningByte)
}

func (darwinProcessBackend) streamPaused(path string, id processIdentity) (bool, error) {
	return streamLockHeld(path, id, pausedByte)
}

func streamLockHeld(path string, id processIdentity, offset streamLockOffset) (bool, error) {
	state, err := openStreamState(path)
	if err != nil {
		return false, err
	}
	defer state.Close()
	lock := unix.Flock_t{Type: unix.F_WRLCK, Start: int64(offset), Len: 1}
	if err := unix.FcntlFlock(state.Fd(), unix.F_GETLK, &lock); err != nil {
		return false, err
	}
	return lock.Type == unix.F_RDLCK && int(lock.Pid) == id.PID && lock.Start == int64(offset) && lock.Len == 1, nil
}
