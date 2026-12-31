package localplayback

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

//go:embed bookmark.lua
var bookmarkScript []byte

// Bookmark is the exact observation used to decide where to start. A zero
// value disables both saving and lookup for an unbound session.
type Bookmark struct {
	dir              string
	millis, duration int64
}

func (b Bookmark) Seconds() int  { return int(b.millis / 1000) }
func (b Bookmark) Enabled() bool { return b.dir != "" }

// BookmarkFor never creates files. The directory name discloses neither
// listener identity nor episode IDs. StatePath separates local profiles.
func BookmarkFor(statePath, session, podcast, episode string) Bookmark {
	if statePath == "" || session == "" || podcast == "" || episode == "" {
		return Bookmark{}
	}
	key := sha256.Sum256([]byte(statePath + "\x00" + session + "\x00" + podcast + "\x00" + episode))
	return Bookmark{dir: filepath.Join(filepath.Dir(statePath), fmt.Sprintf("progress-%x", key))}
}

func (b Bookmark) Read() (Bookmark, error) {
	if !b.Enabled() {
		return b, nil
	}
	b.millis, b.duration = 0, 0
	if err := b.checkDir(); err != nil {
		if os.IsNotExist(err) {
			return b, nil
		}
		return Bookmark{}, err
	}
	path := filepath.Join(b.dir, "position")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return b, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64 {
		return Bookmark{}, errors.New("unsafe playback bookmark")
	}
	f, err := os.Open(path)
	if err != nil {
		return Bookmark{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 65))
	if err != nil {
		return Bookmark{}, err
	}
	n, e := fmt.Sscanf(string(data), "%d %d", &b.millis, &b.duration)
	if n != 2 || e != nil || b.millis < 1000 || b.millis >= b.duration || b.duration > 2147483647000 || fmt.Sprintf("%d %d\n", b.millis, b.duration) != string(data) {
		return Bookmark{}, errors.New("invalid playback bookmark")
	}
	return b, nil
}

func (b Bookmark) checkDir() error {
	info, err := os.Lstat(b.dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("unsafe playback bookmark directory")
	}
	return nil
}

// mpv loads the embedded script explicitly and unlinks it at startup.
// A fresh name keeps temporary writes separate across player lifetimes.
func (b Bookmark) script() (string, error) {
	if err := os.MkdirAll(b.dir, 0700); err != nil {
		return "", err
	}
	if err := b.checkDir(); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(b.dir, "checkpoint-*.lua")
	if err != nil {
		return "", err
	}
	_, writeErr := f.Write(bookmarkScript)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
