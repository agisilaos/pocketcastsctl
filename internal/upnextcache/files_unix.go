//go:build darwin || linux

package upnextcache

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func currentRoot() cacheRoot {
	root, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(root) {
		return ""
	}
	return cacheRoot(filepath.Join(root, "pocketcastsctl-upnext-v1"))
}

func (root cacheRoot) directory(create bool) *os.File {
	path := string(root)
	if !filepath.IsAbs(path) {
		return nil
	}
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

func (root cacheRoot) lookupFile(name string, decode func([]byte) []byte) ([]byte, *os.File) {
	dir := root.directory(true)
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
	data, err := readSlot(dir, name, decode)
	if err == nil {
		if data != nil {
			return data, nil
		}
		if unix.Unlinkat(fd, name, 0) != nil {
			return nil, nil
		}
	} else if !errors.Is(err, unix.ENOENT) {
		return nil, nil
	}
	n, err := unix.Openat(fd, name, unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0600)
	if err != nil {
		return nil, nil
	}
	return nil, os.NewFile(uintptr(n), filepath.Join(dir.Name(), name))
}

// readSlot returns decoded bytes only after revalidating the opened file and
// directory. Only an absent slot may be treated as a new file by writers.
func readSlot(dir *os.File, name string, decode func([]byte) []byte) ([]byte, error) {
	fd := int(dir.Fd())
	var st unix.Stat_t
	if err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return nil, err
	}
	if !privateFile(st) {
		return nil, os.ErrInvalid
	}
	n, err := unix.Openat(fd, name, unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_RDONLY, 0)
	if err != nil {
		return nil, os.ErrInvalid
	}
	file := os.NewFile(uintptr(n), name)
	defer file.Close()
	if unix.Fstat(n, &st) != nil || !privateFile(st) {
		return nil, os.ErrInvalid
	}
	data := decode(readBounded(file))
	var current unix.Stat_t
	if !sameDirectory(dir) || unix.Fstatat(fd, name, &current, unix.AT_SYMLINK_NOFOLLOW) != nil || !privateFile(current) || current.Dev != st.Dev || current.Ino != st.Ino {
		return nil, os.ErrInvalid
	}
	return data, nil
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

func (root cacheRoot) invalidateQueue() {
	dir := root.directory(false)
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
