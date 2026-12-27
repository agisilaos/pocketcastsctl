//go:build !darwin && !linux

package upnextcache

import (
	"net/http"
	"os"
)

func currentRoot() cacheRoot                                                { return "" }
func (cacheRoot) lookupFile(string, func([]byte) []byte) ([]byte, *os.File) { return nil, nil }
func (cacheRoot) invalidateQueue()                                          {}

func currentReservation(*os.File) bool { return false }

type NameCache struct{}

func NewNameCache(*http.Client, *http.Request) NameCache    { return NameCache{} }
func (NameCache) Lookup() map[string]string                 { return make(map[string]string) }
func (NameCache) Merge(map[string]string, http.Header) bool { return false }
