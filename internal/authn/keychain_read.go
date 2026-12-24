package authn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os/exec"

	"pocketcastsctl/internal/authutil"
)

// Use one short-lived security process, retaining the trusted executable and
// the two independent Keychain items. In interactive mode -w buffers stdout
// until exit. -g writes a password line immediately to stderr. Keep that
// stream private, discard stdout (item attributes), and request the refresh
// item only after a valid access item. Never include helper output in errors.
func readKeychainPair(ctx context.Context, key string, cmd *exec.Cmd) (Credentials, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return Credentials{}, err
	}
	defer in.Close()
	out, err := cmd.StderrPipe()
	if err != nil {
		return Credentials{}, err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return Credentials{}, err
	}
	reader := bufio.NewReaderSize(out, 8192)
	access, readErr := readItem(in, reader, keychainAccessService, key)
	if readErr == nil && authutil.NormalizeToken(access) == "" {
		readErr = errors.New("API session in Keychain has no access token")
	}
	var refresh string
	if readErr == nil {
		refresh, readErr = readItem(in, reader, keychainRefreshService, key)
	}
	in.Close()
	// Reject extra output, even if the last interactive command succeeded.
	// Limit the drain so malformed output cannot consume arbitrary memory.
	tail, tailErr := io.ReadAll(io.LimitReader(reader, 8192))
	out.Close()
	waitErr := cmd.Wait()
	if err := ctx.Err(); err != nil {
		return Credentials{}, err
	}
	if tailErr != nil {
		return Credentials{}, errors.New("cannot read Keychain response")
	}
	if errors.Is(readErr, ErrSessionNotFound) {
		// security reports errSecItemNotFound as OSStatus -25300 (exit 44).
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 44 || !bytes.Equal(tail, []byte("find-generic-password: returned -25300\n")) {
			return Credentials{}, errors.New("unexpected Keychain lookup failure")
		}
		if access == "" {
			return Credentials{}, fmt.Errorf("read access token from Keychain: %w", ErrSessionNotFound)
		}
	} else {
		if readErr != nil {
			return Credentials{}, readErr
		}
		if waitErr != nil {
			return Credentials{}, keychainCommandError(ctx, waitErr)
		}
		if len(tail) != 0 {
			return Credentials{}, errors.New("unexpected Keychain output")
		}
	}
	return Credentials{AccessToken: access, RefreshToken: refresh}.normalized(), nil
}

func readItem(in io.Writer, out *bufio.Reader, service, key string) (string, error) {
	if _, err := io.WriteString(in, "find-generic-password -s "+service+" -a "+key+" -g\n"); err != nil {
		return "", errors.New("cannot request Keychain item")
	}
	line, err := out.ReadSlice('\n')
	if err != nil {
		return "", errors.New("incomplete Keychain response")
	}
	if bytes.HasPrefix(line, []byte("security: ")) && keychainItemMissing(line) {
		return "", ErrSessionNotFound
	}
	value, ok := bytes.CutPrefix(line, []byte(`password: "`+keychainValuePrefix))
	if !ok || !bytes.HasSuffix(value, []byte("\"\n")) {
		return "", errors.New("Keychain item has an unsupported format")
	}
	value = value[:len(value)-2]
	decoded, err := base64.StdEncoding.Strict().DecodeString(string(value))
	if err != nil || bytes.ContainsRune(value, '\r') || len(bytes.TrimSpace(decoded)) == 0 || bytes.ContainsAny(decoded, "\x00\r\n") {
		return "", errors.New("Keychain item is corrupted")
	}
	return string(decoded), nil
}
