package store

import (
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"
)

func TestPushToLocalBareRemote(t *testing.T) {
	r, dir := newRepo(t)
	writeFile(t, dir, "合同/a.docx", "v1")
	if _, err := r.Checkin([]string{"合同/a.docx"}, "首次存档", nil); err != nil {
		t.Fatalf("Checkin: %v", err)
	}

	bare := filepath.Join(t.TempDir(), "docs-001.git")
	if _, err := git.PlainInit(bare, true); err != nil {
		t.Fatalf("init bare: %v", err)
	}

	if err := r.Push(bare); err != nil {
		t.Fatalf("Push: %v", err)
	}

	br, err := git.PlainOpen(bare)
	if err != nil {
		t.Fatalf("open bare: %v", err)
	}
	if _, err := br.Head(); err != nil {
		t.Fatalf("bare repo has no head after push: %v", err)
	}
}

func TestPushTwiceIsNotAnError(t *testing.T) {
	r, dir := newRepo(t)
	writeFile(t, dir, "a.docx", "v1")
	if _, err := r.Checkin([]string{"a.docx"}, "首次", nil); err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	bare := filepath.Join(t.TempDir(), "r.git")
	if _, err := git.PlainInit(bare, true); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(bare); err != nil {
		t.Fatalf("first push: %v", err)
	}
	if err := r.Push(bare); err != nil {
		t.Fatalf("second push must be a no-op, got %v", err)
	}
}

func TestPushToMissingRemoteFails(t *testing.T) {
	r, dir := newRepo(t)
	writeFile(t, dir, "a.docx", "v1")
	if _, err := r.Checkin([]string{"a.docx"}, "首次", nil); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(filepath.Join(t.TempDir(), "nope.git")); err == nil {
		t.Fatal("expected push to a missing remote to fail")
	}
}

func TestBytesReportsGrowth(t *testing.T) {
	r, dir := newRepo(t)
	writeFile(t, dir, "a.docx", "v1")
	if _, err := r.Checkin([]string{"a.docx"}, "首次", nil); err != nil {
		t.Fatal(err)
	}
	b1, err := r.Bytes()
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	if b1 <= 0 {
		t.Fatalf("expected positive size, got %d", b1)
	}

	writeFile(t, dir, "a.docx", "a much longer second version of the document")
	if _, err := r.Checkin([]string{"a.docx"}, "第二版", nil); err != nil {
		t.Fatal(err)
	}
	b2, _ := r.Bytes()
	if b2 <= b1 {
		t.Fatalf("size must grow: %d → %d", b1, b2)
	}
}
