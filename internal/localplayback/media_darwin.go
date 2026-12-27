package localplayback

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func ensureCache(cacheDir string) error {
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return err
	}
	cacheInfo, err := os.Lstat(cacheDir)
	if err != nil {
		return err
	}
	if !cacheInfo.IsDir() || cacheInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("local playback cache directory is not a real directory")
	}
	return nil
}

func downloadAudio(ctx context.Context, urlString, cacheDir, userAgent string) (string, error) {
	if err := ensureCache(cacheDir); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	response, err := openAudio(ctx, urlString, userAgent)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	return cacheAudio(cacheDir, audioExtension(response), response.Body)
}

type httpFailure int

func (status httpFailure) Error() string { return fmt.Sprintf("download failed: http %d", int(status)) }

func openAudio(ctx context.Context, urlString, userAgent string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlString, nil)
	if err != nil {
		return nil, errors.New("invalid audio URL")
	}
	if userAgent = strings.TrimSpace(userAgent); userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	client := &http.Client{}
	response, err := client.Do(req)
	if err != nil {
		// net/http errors can include the full signed media URL.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("audio download failed")
	}
	if response.StatusCode != http.StatusOK || len(response.Header.Values("Content-Range")) != 0 {
		response.Body.Close()
		return nil, httpFailure(response.StatusCode)
	}
	if response.ContentLength == 0 {
		response.Body.Close()
		return nil, errors.New("empty audio response")
	}
	return response, nil
}

func audioExtension(response *http.Response) string {
	extension := ".mp3"
	kind := strings.ToLower(response.Header.Get("Content-Type"))
	if strings.Contains(kind, "m4a") || strings.HasPrefix(kind, "audio/mp4") {
		extension = ".m4a"
	}
	return extension
}

func cacheAudio(cacheDir, extension string, body io.Reader) (string, error) {
	// afplay uses the filename to select a decoder even if the server
	// mislabeled an MP4 container as MPEG audio. Peek preserves every byte.
	reader := bufio.NewReader(body)
	header, err := reader.Peek(12)
	// A short Peek consumes a pending transport error. Do not lose it
	// when the subsequent copy sees only EOF.
	if err != nil && err != io.EOF {
		return "", err
	}
	if len(header) >= 7 {
		switch {
		case len(header) >= 8 && string(header[4:8]) == "ftyp":
			extension = ".m4a"
		case adtsFrameSize(header) != 0:
			extension = ".aac"
		}
	}
	// Pin the directory across the transfer and cleanup. The path may
	// have been replaced while waiting for response headers or bytes.
	dir, err := os.OpenFile(cacheDir, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	name := "pocketcastsctl-" + rand.Text() + extension
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return "", err
	}
	path := filepath.Join(cacheDir, name)
	file := os.NewFile(uintptr(fd), path)
	keep := false
	defer func() {
		if !keep {
			_ = file.Close()
			_ = unix.Unlinkat(int(dir.Fd()), name, 0)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		return "", err
	}
	size, err := io.Copy(file, reader)
	if err != nil {
		return "", err
	}
	if size == 0 {
		return "", errors.New("empty audio response")
	}
	expected, err := file.Stat()
	if err != nil {
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	actual, err := os.Lstat(path)
	if err != nil {
		return "", err
	}

	root, err := dir.Stat()
	if err != nil {
		return "", err
	}
	current, err := os.Lstat(cacheDir)
	if err != nil || !os.SameFile(root, current) || !os.SameFile(expected, actual) {
		return "", errors.New("audio cache changed during download")
	}
	keep = true
	return path, nil
}
