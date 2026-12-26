//go:build darwin

package localplayback

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// Values from Darwin's sys/proc.h p_stat field.
	darwinProcessStopped = 4
	darwinProcessZombie  = 5
)

type darwinProcessBackend struct{}

func (darwinProcessBackend) Prepare(ctx context.Context, request StartRequest, runtime runtimeOptions) (preparedPlayback, error) {
	urlString := strings.TrimSpace(request.URL)
	if urlString == "" {
		return preparedPlayback{}, errors.New("missing audio URL")
	}

	if request.RequireStartOffset && request.StartAt <= 0 {
		return preparedPlayback{}, errors.New("continuing requires positive saved progress")
	}
	lookPath := runtime.lookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if executable, err := lookPath("mpv"); err == nil && executable != "" {
		args := []string{"--no-video", "--force-window=no", "--quiet"}
		if request.StartAt > 0 {
			args = append(args, fmt.Sprintf("--start=%d", request.StartAt))
		}
		args = append(args, "--", urlString)
		return preparedPlayback{
			executable:         executable,
			args:               args,
			player:             "mpv",
			startOffsetApplied: request.StartAt > 0,
		}, nil
	}

	if request.RequireStartOffset {
		return preparedPlayback{}, ErrResumeRequiresMPV
	}
	executable, err := lookPath("afplay")
	if err != nil || executable == "" {
		return preparedPlayback{}, errors.New("no supported player found (install mpv or ensure afplay exists)")
	}
	if runtime.worker.Enabled() && executable == "/usr/bin/afplay" {
		return prepareStream(ctx, urlString, runtime, executable)
	}
	cacheFile, err := downloadAudio(ctx, urlString, runtime.cacheDir, runtime.userAgent)
	if err != nil {
		return preparedPlayback{}, err
	}
	return preparedPlayback{
		executable: executable,
		args:       []string{cacheFile},
		player:     "afplay",
		cacheFile:  cacheFile,
	}, nil
}

func (backend darwinProcessBackend) Launch(prepared preparedPlayback) (launchedPlayback, error) {
	if prepared.staged != nil {
		return prepared.staged.begin()
	}
	if strings.TrimSpace(prepared.executable) == "" {
		return launchedPlayback{}, errors.New("missing player executable")
	}
	cmd := exec.Command(prepared.executable, prepared.args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return launchedPlayback{}, err
	}

	identity, err := inspectDarwinPID(cmd.Process.Pid)
	if err != nil {
		captureErr := fmt.Errorf("capture player identity: %w", err)
		if killErr := cmd.Process.Kill(); killErr != nil {
			return launchedPlayback{}, errors.Join(captureErr, fmt.Errorf("rollback unidentified player: %w", killErr))
		}
		_ = cmd.Wait() // Reap the child; a killed process is expected to return an exit error.
		return launchedPlayback{}, captureErr
	}
	go func() {
		_ = cmd.Wait()
	}()
	return launchedPlayback{identity: identity}, nil
}

func (darwinProcessBackend) Inspect(identity processIdentity) (processObservation, error) {
	current, status, err := inspectDarwinProcess(identity.PID)
	if err != nil {
		if errors.Is(err, unix.ESRCH) || darwinProcessAbsent(identity.PID) {
			return processGone, nil
		}
		return processUnknown, err
	}
	if status == darwinProcessZombie {
		return processGone, nil
	}
	if current != identity {
		return processReused, nil
	}
	if status == darwinProcessStopped {
		return processPaused, nil
	}
	return processRunning, nil
}

func darwinProcessAbsent(pid int) bool {
	err := unix.Kill(pid, 0)
	return errors.Is(err, unix.ESRCH)
}

func (darwinProcessBackend) sendSignal(auth signalAuthorization) error {
	var unixSignal syscall.Signal
	switch auth.signal {
	case signalPauseStream:
		unixSignal = syscall.SIGUSR1
	case signalPause:
		unixSignal = syscall.SIGSTOP
	case signalResume:
		unixSignal = syscall.SIGCONT
	case signalTerminate:
		unixSignal = syscall.SIGTERM
	case signalTerminateStream, signalKill:
		// A suspended Go worker cannot handle SIGTERM. Never resume its
		// audio to shut it down.
		unixSignal = syscall.SIGKILL
	default:
		return errors.New("unknown local playback signal")
	}
	return unix.Kill(auth.identity.PID, unixSignal)
}

func inspectDarwinPID(pid int) (processIdentity, error) {
	identity, _, err := inspectDarwinProcess(pid)
	return identity, err
}

func inspectDarwinProcess(pid int) (processIdentity, int8, error) {
	if pid <= 0 {
		return processIdentity{}, 0, unix.ESRCH
	}
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return processIdentity{}, 0, err
	}
	if info == nil || int(info.Proc.P_pid) != pid {
		return processIdentity{}, 0, unix.ESRCH
	}
	birth := int64(info.Proc.P_starttime.Sec)*1_000_000 + int64(info.Proc.P_starttime.Usec)
	if birth <= 0 {
		return processIdentity{}, 0, errors.New("kernel returned an invalid process birth time")
	}
	return processIdentity{PID: pid, BirthUnixMicros: birth}, info.Proc.P_stat, nil
}

func defaultProcessBackend() processBackend {
	return darwinProcessBackend{}
}

func defaultLifecycleLock(path string) lifecycleLock {
	return &darwinFileLock{path: path, pollInterval: 10 * time.Millisecond}
}

func defaultCacheDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "pocketcastsctl"), nil
}

// An exit event only wakes the waiter. The caller still rechecks the
// kernel identity and zombie status before clearing persisted playback.
// Fall back to polling if the target has exited or registration is denied.
func (backend darwinProcessBackend) watchExit(identity processIdentity) (func(time.Duration), func()) {
	fd, err := unix.Kqueue()
	if err != nil {
		return nil, nil
	}
	unix.CloseOnExec(fd)
	change := unix.Kevent_t{Ident: uint64(identity.PID), Filter: unix.EVFILT_PROC, Flags: unix.EV_ADD | unix.EV_ONESHOT, Fflags: unix.NOTE_EXIT}
	if _, err = unix.Kevent(fd, []unix.Kevent_t{change}, nil, nil); err != nil {
		unix.Close(fd)
		return nil, nil
	}
	wait := func(interval time.Duration) {
		var events [1]unix.Kevent_t
		timeout := unix.NsecToTimespec(interval.Nanoseconds())
		_, _ = unix.Kevent(fd, nil, events[:], &timeout)
	}
	return wait, func() { unix.Close(fd) }
}
