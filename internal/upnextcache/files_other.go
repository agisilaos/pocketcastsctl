//go:build !darwin && !linux

package upnextcache

import (
	"net/http"
	"os"
	"time"
)

func lookupFile(string, func([]byte) []byte) ([]byte, *os.File) { return nil, nil }
func Invalidate()                                               {}

func currentReservation(*os.File) bool { return false }

type NameCache struct{}

func NewNameCache(*http.Request, time.Time) NameCache  { return NameCache{} }
func (NameCache) Lookup() map[string]string            { return make(map[string]string) }
func (NameCache) Merge(map[string]string, http.Header) {}
