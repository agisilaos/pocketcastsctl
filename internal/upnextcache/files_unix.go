//go:build darwin || linux

package upnextcache

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func directory(create bool) *os.File {
	root, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(root) {
		return nil
	}
	path := filepath.Join(root, "pocketcastsctl-upnext-v1")
	if create && os.MkdirAll(path, 0700) != nil {
		return nil
	}
	dir, err := os.OpenFile(path, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil
	}
	var st unix.Stat_t
	if unix.Fstat(int(dir.Fd()), &st) != nil || st.Uid != uint32(os.Geteuid()) || st.Mode&07777 != 0700 {
		dir.Close()
		return nil
	}
	return dir
}

func sameDirectory(dir *os.File) bool {
	pinned, err := dir.Stat()
	if err != nil {
		return false
	}
	named, err := os.Lstat(dir.Name())
	return err == nil && os.SameFile(pinned, named) && named.Mode().Perm() == 0700
}

func lookupFile(name string, decode func([]byte) []byte) ([]byte, *os.File) {
	dir := directory(true)
	if dir == nil {
		return nil, nil
	}
	defer dir.Close()
	fd := int(dir.Fd())
	// Serialize slot replacement by cooperating readers, never network I/O.
	// Contention simply falls back to a live request.
	if unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) != nil {
		return nil, nil
	}
	flags := unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	var st unix.Stat_t
	err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	if err == nil {
		if !privateFile(st) {
			return nil, nil
		}
		n, err := unix.Openat(fd, name, flags|unix.O_RDONLY, 0)
		if err != nil {
			return nil, nil
		}
		file := os.NewFile(uintptr(n), name)
		defer file.Close()
		if unix.Fstat(n, &st) != nil || !privateFile(st) {
			return nil, nil
		}
		data := decode(readBounded(file))
		// An invalidation may have unlinked the open file during the read.
		var current unix.Stat_t
		if !sameDirectory(dir) || unix.Fstatat(fd, name, &current, unix.AT_SYMLINK_NOFOLLOW) != nil || !privateFile(current) || current.Dev != st.Dev || current.Ino != st.Ino {
			return nil, nil
		}
		if data != nil {
			return data, nil
		}
		if unix.Unlinkat(fd, name, 0) != nil {
			return nil, nil
		}
	} else if !errors.Is(err, unix.ENOENT) {
		return nil, nil
	}
	n, err := unix.Openat(fd, name, flags|unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0600)
	if err != nil {
		return nil, nil
	}
	return nil, os.NewFile(uintptr(n), filepath.Join(dir.Name(), name))
}

// Do not write to a detached reservation or to one made unsafe while
// the network request was in flight. Writes still use the original fd.
func currentReservation(file *os.File) bool {
	var pinned, named unix.Stat_t
	return unix.Fstat(int(file.Fd()), &pinned) == nil && privateFile(pinned) &&
		unix.Lstat(file.Name(), &named) == nil && privateFile(named) &&
		pinned.Dev == named.Dev && pinned.Ino == named.Ino
}

func privateFile(st unix.Stat_t) bool {
	return st.Mode&unix.S_IFMT == unix.S_IFREG && st.Mode&07777 == 0600 && st.Nlink == 1 && st.Uid == uint32(os.Geteuid())
}

// Invalidate also fences off pending fills. A command with caching disabled
// can still mutate the queue or revoke a session used by another process.
func Invalidate() {
	dir := directory(false)
	if dir == nil {
		return
	}
	defer dir.Close()
	for _, name := range []string{listing, dashboard} {
		var st unix.Stat_t
		fd := int(dir.Fd())
		if unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil && privateFile(st) {
			_ = unix.Unlinkat(fd, name, 0)
		}
	}
}
