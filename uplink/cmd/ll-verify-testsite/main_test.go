package main

import (
	"bytes"
	"path/filepath"
	"testing"
)

func TestCertificateIsKeptAcrossStarts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing", "ts")
	first, err := certificate(dir)
	if err != nil {
		t.Fatal(err)
	}
	second, err := certificate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Certificate[0], second.Certificate[0]) {
		t.Fatal("a restart made a new certificate, which a running ll-verify would not trust")
	}
}
