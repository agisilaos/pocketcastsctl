package main

import "golang.org/x/sys/unix"

func flushPickerInput(fd int) error {
	// Darwin TIOCFLUSH takes a pointer to the FREAD mask (sys/fcntl.h).
	const fRead = 1
	return unix.IoctlSetPointerInt(fd, unix.TIOCFLUSH, fRead)
}
