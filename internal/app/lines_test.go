package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

func mkExternal(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "同事改的稿.txt")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestImportParallelCreatesUnmergedLine(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同.txt", "第一条\n第二条")
	if _, err := a.Checkin([]string{"合同.txt"}, "初稿"); err != nil {
		t.Fatalf("Checkin: %v", err)
	}

	src := mkExternal(t, "第一条\n第二条（同事改过）")
	if _, err := a.ImportParallel("合同.txt", src, ""); err != nil {
		t.Fatalf("ImportParallel: %v", err)
	}

	lines, err := a.ListLines()
	if err != nil {
		t.Fatalf("ListLines: %v", err)
	}
	if len(lines) != 1 {
		t.Fatalf("want 1 line, got %+v", lines)
	}
	if lines[0].Merged {
		t.Fatal("a freshly imported line must not be marked merged")
	}

	// 主线内容不变
	b, _ := os.ReadFile(filepath.Join(root, "合同.txt"))
	if string(b) != "第一条\n第二条" {
		t.Fatalf("main line was overwritten: %q", b)
	}
}

func TestCompareDividesChangesBetweenLines(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同.txt", "第一条\n第二条")
	if _, err := a.Checkin([]string{"合同.txt"}, "初稿"); err != nil {
		t.Fatal(err)
	}

	// 同事基于初稿改第二条
	src := mkExternal(t, "第一条\n第二条（同事改）")
	line, err := a.ImportParallel("合同.txt", src, "")
	if err != nil {
		t.Fatal(err)
	}
	_ = line

	// 我基于初稿改第一条
	put(t, root, "合同.txt", "第一条（我改）\n第二条")
	if _, err := a.Checkin([]string{"合同.txt"}, "我改第一条"); err != nil {
		t.Fatal(err)
	}

	lines, _ := a.ListLines()
	if len(lines) != 1 {
		t.Fatalf("want 1 line, got %+v", lines)
	}

	got, err := a.Compare("合同.txt", MainLine, lines[0].Name)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	kinds := map[string]string{}
	for _, c := range got {
		kinds[c.Kind] = c.Text
	}
	if kinds["only_a"] == "" || kinds["only_b"] == "" {
		t.Fatalf("expected only_a and only_b, got %+v", got)
	}
}

func TestMergeLineCreatesMergeCommitAndMarksMerged(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同.txt", "第一条\n第二条")
	if _, err := a.Checkin([]string{"合同.txt"}, "初稿"); err != nil {
		t.Fatal(err)
	}
	src := mkExternal(t, "第一条\n第二条（同事改）")
	if _, err := a.ImportParallel("合同.txt", src, ""); err != nil {
		t.Fatal(err)
	}
	put(t, root, "合同.txt", "第一条（我改）\n第二条")
	if _, err := a.Checkin([]string{"合同.txt"}, "我改第一条"); err != nil {
		t.Fatal(err)
	}
	lines, _ := a.ListLines()
	line := lines[0].Name

	final := mkExternal(t, "第一条（我改）\n第二条（同事改）")
	v, err := a.MergeLine("合同.txt", line, final, "合并同事修改")
	if err != nil {
		t.Fatalf("MergeLine: %v", err)
	}

	commit, err := a.repos[a.Active()].CommitByHash(v.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.ParentHashes) != 2 {
		t.Fatalf("merge commit must have 2 parents, got %d", len(commit.ParentHashes))
	}

	b, _ := os.ReadFile(filepath.Join(root, "合同.txt"))
	if string(b) != "第一条（我改）\n第二条（同事改）" {
		t.Fatalf("worktree not updated to merged content: %q", b)
	}

	after, _ := a.ListLines()
	if !after[0].Merged {
		t.Fatal("line should be marked merged after MergeLine")
	}
}

func TestMergeLineRejectsUnknownLine(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "x")
	if _, err := a.Checkin([]string{"a.txt"}, "初稿"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.MergeLine("a.txt", "ext/nope", "a.txt", ""); err == nil {
		t.Fatal("expected error for unknown line")
	}
}

// 扩展名不同就是不同文件：不许把 .txt 的内容塞进 .docx 的版本线。
func TestImportRejectsDifferentExtension(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同/a.docx", "x")
	if _, err := a.Checkin([]string{"合同/a.docx"}, "初稿"); err != nil {
		t.Fatal(err)
	}

	_, err := a.ImportParallelBytes("合同/a.docx", []byte("同事的文本"), "同事.txt", "")
	if err == nil || !strings.Contains(err.Error(), "扩展名不一致") {
		t.Fatalf("expected extension mismatch, got %v", err)
	}
}

func TestMergeRejectsDifferentExtension(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "主线")
	if _, err := a.Checkin([]string{"a.txt"}, "初稿"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ImportParallelBytes("a.txt", []byte("同事改"), "同事.txt", ""); err != nil {
		t.Fatalf("import: %v", err)
	}
	lines, _ := a.ListLines()
	if len(lines) != 1 {
		t.Fatalf("lines = %+v", lines)
	}

	_, err := a.MergeLineBytes("a.txt", lines[0].Name, []byte("最终"), "最终.docx", "")
	if err == nil || !strings.Contains(err.Error(), "扩展名不一致") {
		t.Fatalf("expected extension mismatch, got %v", err)
	}
	if b, _ := os.ReadFile(root + "/a.txt"); string(b) != "主线" {
		t.Fatalf("file must stay untouched, got %q", b)
	}
}

// 导入与汇合也必须推送：之前这两条路径只建本地提交，远端永远落后。
func TestImportAndMergePushToRemote(t *testing.T) {
	remoteBase := t.TempDir()
	a, root := newApp(t, Options{Remote: remoteBase})

	bare := filepath.Join(remoteBase, "docs-001.git")
	if _, err := git.PlainInit(bare, true); err != nil {
		t.Fatal(err)
	}
	br, err := git.PlainOpen(bare)
	if err != nil {
		t.Fatal(err)
	}

	put(t, root, "a.txt", "主线")
	if _, err := a.Checkin([]string{"a.txt"}, "初稿"); err != nil {
		t.Fatal(err)
	}

	if _, err := a.ImportParallelBytes("a.txt", []byte("同事改"), "同事稿.txt", ""); err != nil {
		t.Fatalf("ImportParallelBytes: %v", err)
	}
	lines, _ := a.ListLines()
	if len(lines) != 1 {
		t.Fatalf("lines = %+v", lines)
	}
	if _, err := br.Reference(plumbing.NewBranchReferenceName(lines[0].Name), true); err != nil {
		t.Fatalf("import branch not pushed: %v", err)
	}

	if _, err := a.MergeLineBytes("a.txt", lines[0].Name, []byte("最终"), "最终稿.txt", "合并"); err != nil {
		t.Fatalf("MergeLineBytes: %v", err)
	}
	local, _ := a.repos[a.Active()].HeadHash()
	remoteRef, err := br.Reference(plumbing.NewBranchReferenceName("master"), true)
	if err != nil {
		t.Fatalf("remote master missing: %v", err)
	}
	if remoteRef.Hash() != local {
		t.Fatalf("merge not pushed: remote %s local %s", remoteRef.Hash(), local)
	}
}
