package authutil

import "testing"

func TestTokenExpiryRejectsConflictingLegacyHeaders(t *testing.T) {
	headers := map[string]string{
		"Authorization":   "Bearer x.eyJleHAiOjE3MzU2ODk2MDB9.y",
		" authorization ": "Bearer x.eyJleHAiOjEyfQ.y",
	}
	if _, known := TokenExpiryUnix(headers); known {
		t.Fatal("returned an expiry from ambiguous legacy credentials")
	}
}
