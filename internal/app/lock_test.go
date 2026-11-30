package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteLockBlocksConcurrentWriter(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "v1")

	lock := filepath.Join(root, ".docvault", "lock")
	if err := os.WriteFile(lock, []byte("999 other"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := a.Checkin([]string{"a.txt"}, "并发写入")
	if err == nil || !strings.Contains(err.Error(), "另一个程序") {
		t.Fatalf("expected lock error, got %v", err)
	}
}

func TestStaleLockIsReclaimed(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "v1")

	lock := filepath.Join(root, ".docvault", "lock")
	if err := os.WriteFile(lock, []byte("999 dead"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-20 * time.Minute)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}

	if _, err := a.Checkin([]string{"a.txt"}, "陈旧锁应被回收"); err != nil {
		t.Fatalf("stale lock not reclaimed: %v", err)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatal("lock must be released after checkin")
	}
}
