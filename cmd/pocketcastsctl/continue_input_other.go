//go:build !darwin && !linux

package main

import "errors"

func flushPickerInput(fd int) error {
	return errors.New("cannot discard pending terminal input on this platform")
}
