//go:build windows

package cred

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	if err := s.Save("secret-token-123"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got != "secret-token-123" {
		t.Fatalf("got %q", got)
	}
}

func TestFileIsNotPlaintext(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	if err := s.Save("secret-token-123"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "cred"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if strings.Contains(string(raw), "secret-token") {
		t.Fatal("token stored in plaintext")
	}
}

func TestLoadWithoutFileIsEmpty(t *testing.T) {
	got, err := Open(t.TempDir()).Load()
	if err != nil || got != "" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestClearRemovesToken(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	if err := s.Save("t"); err != nil {
		t.Fatal(err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Load(); got != "" {
		t.Fatalf("still there: %q", got)
	}
}
