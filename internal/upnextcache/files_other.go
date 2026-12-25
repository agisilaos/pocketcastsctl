//go:build !darwin && !linux

package upnextcache

import "os"

func lookupFile(string, func([]byte) []byte) ([]byte, *os.File) { return nil, nil }
func Invalidate()                                               {}

func currentReservation(*os.File) bool { return false }
