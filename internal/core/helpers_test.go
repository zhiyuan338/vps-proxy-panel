package core

import (
	"strconv"
	"testing"

	"vpsp/internal/cert"
)

func itoa(n int) string { return strconv.Itoa(n) }

func selfSigned(t *testing.T) (certPEM, keyPEM []byte) {
	t.Helper()
	c, k, _, err := cert.SelfSignedPEM("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	return c, k
}
