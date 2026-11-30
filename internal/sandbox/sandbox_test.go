package sandbox

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"

	"pt-doc-version-foru/internal/app"
	"pt-doc-version-foru/internal/doc"
)

func TestCreateProducesWorkingSandbox(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sb")
	res, err := Create(root)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if res.Files != 3 {
		t.Fatalf("files = %d", res.Files)
	}

	// 工作区可解析出真实 docx 段落
	ps, err := doc.Paragraphs(filepath.Join(res.Workspace, "合同", "华东框架协议.docx"))
	if err != nil {
		t.Fatalf("docx not readable: %v", err)
	}
	if len(ps) != 4 || ps[1] != "金额为38万元" {
		t.Fatalf("unexpected paragraphs: %q", ps)
	}

	// 打开沙箱，历史里应该有两版，第二版是自动说明
	a, err := app.Open(res.Workspace)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	vs, err := a.Log("合同/华东框架协议.docx")
	if err != nil {
		t.Fatalf("Log: %v", err)
	}
	if len(vs) != 2 {
		t.Fatalf("want 2 versions, got %d", len(vs))
	}
	if vs[0].Note == "沙箱初始版本" || vs[0].Note == "" {
		t.Fatalf("second version should carry an auto note, got %q", vs[0].Note)
	}

	// 远端真的收到了提交（HEAD 指向已推送的分支）
	if _, err := os.Stat(filepath.Join(res.Remote, "sandbox-001.git", "HEAD")); err != nil {
		t.Fatalf("remote not initialised: %v", err)
	}
	br, err := git.PlainOpen(filepath.Join(res.Remote, "sandbox-001.git"))
	if err != nil {
		t.Fatalf("open bare: %v", err)
	}
	if _, err := br.Head(); err != nil {
		t.Fatalf("push did not land: %v", err)
	}
}

func TestCreateIsDestructiveOnSameRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sb")
	if _, err := Create(root); err != nil {
		t.Fatal(err)
	}
	junk := filepath.Join(root, "junk.txt")
	os.WriteFile(junk, []byte("x"), 0o644)

	if _, err := Create(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(junk); !os.IsNotExist(err) {
		t.Fatal("recreate should wipe previous sandbox")
	}
}
