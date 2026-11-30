package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/format/index"
)

func newRepo(t *testing.T) (*Repo, string) {
	t.Helper()
	dir := t.TempDir()
	gitDir := filepath.Join(t.TempDir(), "docs-001")
	r, err := Init(gitDir, dir, "docs-001", Author{Name: "测试文员", Email: "clerk@example.com"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	return r, dir
}

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return p
}

func TestCheckinThenVersionsLists(t *testing.T) {
	r, dir := newRepo(t)
	writeFile(t, dir, "合同/a.docx", "v1")

	if _, err := r.Checkin([]string{"合同/a.docx"}, "首次存档", map[string]string{"合同/a.docx": "id-a"}); err != nil {
		t.Fatalf("Checkin: %v", err)
	}

	vs, err := r.Versions("合同/a.docx")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if len(vs) != 1 {
		t.Fatalf("want 1 version, got %d", len(vs))
	}
	if vs[0].Note != "首次存档" {
		t.Fatalf("note = %q", vs[0].Note)
	}
	if vs[0].Docs[0].ID != "id-a" {
		t.Fatalf("doc id = %q", vs[0].Docs[0].ID)
	}
}

func TestCheckinRejectsUnchangedContent(t *testing.T) {
	r, dir := newRepo(t)
	writeFile(t, dir, "a.docx", "same")

	if _, err := r.Checkin([]string{"a.docx"}, "v1", nil); err != nil {
		t.Fatalf("first Checkin: %v", err)
	}
	if _, err := r.Checkin([]string{"a.docx"}, "v2", nil); err != ErrNoChange {
		t.Fatalf("want ErrNoChange, got %v", err)
	}
}

func TestRestoreCreatesNewCommitAndKeepsHistory(t *testing.T) {
	r, dir := newRepo(t)
	writeFile(t, dir, "a.docx", "v1")
	h1, err := r.Checkin([]string{"a.docx"}, "第一版", nil)
	if err != nil {
		t.Fatalf("Checkin v1: %v", err)
	}

	writeFile(t, dir, "a.docx", "v2")
	if _, err := r.Checkin([]string{"a.docx"}, "第二版", nil); err != nil {
		t.Fatalf("Checkin v2: %v", err)
	}

	if _, err := r.Restore("a.docx", h1.Hash); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	b, err := os.ReadFile(filepath.Join(dir, "a.docx"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(b) != "v1" {
		t.Fatalf("content after restore = %q, want v1", b)
	}

	vs, err := r.Versions("a.docx")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if len(vs) != 3 {
		t.Fatalf("want 3 versions (history preserved), got %d", len(vs))
	}
	if vs[len(vs)-1].Hash != h1.Hash {
		t.Fatalf("oldest commit changed: got %s want %s", vs[len(vs)-1].Hash, h1.Hash)
	}
	if vs[0].Note == "" {
		t.Fatal("restore commit must carry a note")
	}
}

func TestVersionsFiltersByPath(t *testing.T) {
	r, dir := newRepo(t)
	writeFile(t, dir, "a.docx", "a1")
	writeFile(t, dir, "b.docx", "b1")
	if _, err := r.Checkin([]string{"a.docx", "b.docx"}, "两份一起存", nil); err != nil {
		t.Fatalf("Checkin: %v", err)
	}

	vs, err := r.Versions("b.docx")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if len(vs) != 1 {
		t.Fatalf("want 1 version for b.docx, got %d", len(vs))
	}
	if vs[0].Docs[0].Path != "b.docx" && len(vs[0].Docs) != 2 {
		t.Fatalf("unexpected docs: %+v", vs[0].Docs)
	}
}

// 身份只能写进这个仓库自己的配置，绝不能碰用户的全局 gitconfig。
func TestInitWritesRepoConfigOnly(t *testing.T) {
	global := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", global)

	r, _ := newRepo(t)

	raw, err := os.ReadFile(filepath.Join(r.gitDir, "config"))
	if err != nil {
		t.Fatalf("repo config missing: %v", err)
	}
	if !strings.Contains(string(raw), "测试文员") || !strings.Contains(string(raw), "clerk@example.com") {
		t.Fatalf("identity not written into repo config:\n%s", raw)
	}
	if _, err := os.Stat(global); !os.IsNotExist(err) {
		t.Fatal("global gitconfig must not be touched")
	}
}

// 提交后索引必须与树一致，否则外部 `git status` 会误报"全部删除"。
func TestIndexMatchesCommit(t *testing.T) {
	r, dir := newRepo(t)
	writeFile(t, dir, "合同/a.docx", "v1")
	if _, err := r.Checkin([]string{"合同/a.docx"}, "首次", nil); err != nil {
		t.Fatal(err)
	}

	idx, err := r.storer.Index()
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	if len(idx.Entries) != 1 || idx.Entries[0].Name != "合同/a.docx" {
		t.Fatalf("index not synced: %+v", idx.Entries)
	}

	wt, err := r.git.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	st, err := wt.Status()
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	// 干净时 go-git 不返回任何条目；有条目就说明索引与工作区/树不一致
	if len(st) != 0 {
		t.Fatalf("unexpected status: %+v", st)
	}
}

// 旧工作区索引为空时，打开即自愈。
func TestOpenRebuildsEmptyIndex(t *testing.T) {
	r, dir := newRepo(t)
	writeFile(t, dir, "a.txt", "v1")
	if _, err := r.Checkin([]string{"a.txt"}, "首次", nil); err != nil {
		t.Fatal(err)
	}
	gitDir := r.gitDir
	if err := r.storer.SetIndex(&index.Index{Version: 2}); err != nil {
		t.Fatal(err)
	}

	r2, err := Open(gitDir, dir, "docs-001", Author{Name: "测试文员", Email: "clerk@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	idx, _ := r2.storer.Index()
	if len(idx.Entries) != 1 {
		t.Fatalf("index not rebuilt on open: %d entries", len(idx.Entries))
	}
}

// .docvault 不能出现在 git status 里。
func TestExcludeHidesStateDir(t *testing.T) {
	r, _ := newRepo(t)
	raw, err := os.ReadFile(filepath.Join(r.gitDir, "info", "exclude"))
	if err != nil {
		t.Fatalf("exclude missing: %v", err)
	}
	if !strings.Contains(string(raw), ".docvault/") {
		t.Fatalf("exclude = %q", raw)
	}
}
