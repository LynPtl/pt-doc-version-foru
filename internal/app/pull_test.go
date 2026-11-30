package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"

	"pt-doc-version-foru/internal/remote"
)

// 第二台机器第一次打开：本地还没有提交，应该直接快进到远端。
func TestPullFastForwardsEmptyRepo(t *testing.T) {
	base := t.TempDir()
	a1, root1 := newApp(t, Options{Remote: base})
	bare := filepath.Join(base, "docs-001.git")
	if _, err := git.PlainInit(bare, true); err != nil {
		t.Fatalf("init bare: %v", err)
	}
	put(t, root1, "a.txt", "第一版")
	if _, err := a1.Checkin([]string{"a.txt"}, "首次"); err != nil {
		t.Fatal(err)
	}

	a2, _ := newApp(t, Options{Remote: base})
	pulled, err := a2.Pull()
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if pulled != 1 {
		t.Fatalf("应快进 1 个分片仓，实际 %d", pulled)
	}
	log, err := a2.Log("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 1 || log[0].Note != "首次" {
		t.Fatalf("拉取后历史不对: %+v", log)
	}
}

// 打开工作区时自动拉一次，不需要用户点什么。
func TestOpenPullsNewCommits(t *testing.T) {
	base := t.TempDir()
	bare := filepath.Join(base, "docs-001.git")
	if _, err := git.PlainInit(bare, true); err != nil {
		t.Fatal(err)
	}
	a1, root1 := newApp(t, Options{Remote: base})
	put(t, root1, "a.txt", "v1")
	if _, err := a1.Checkin([]string{"a.txt"}, "第一版"); err != nil {
		t.Fatal(err)
	}

	a2, root2 := newApp(t, Options{Remote: base})
	if _, err := a2.Pull(); err != nil {
		t.Fatal(err)
	}

	put(t, root1, "a.txt", "v2")
	if _, err := a1.Checkin([]string{"a.txt"}, "第二版"); err != nil {
		t.Fatal(err)
	}

	// 模拟用户重新打开：清掉节流标记
	a2.st.LastPull = 0
	if err := a2.saveState(); err != nil {
		t.Fatal(err)
	}
	a3, err := Open(root2)
	if err != nil {
		t.Fatal(err)
	}
	log, err := a3.Log("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 {
		t.Fatalf("打开后应看到 2 个版本，实际 %d", len(log))
	}
}

type localAPI struct {
	base    string
	repos   map[string]bool
	created []string
}

func (f *localAPI) ListRepos(context.Context) (map[string]bool, error) {
	if f.repos == nil {
		f.repos = map[string]bool{}
	}
	return f.repos, nil
}

func (f *localAPI) CreateRepo(_ context.Context, name string, private bool) error {
	f.created = append(f.created, name)
	f.repos[name] = true
	return nil
}

func (f *localAPI) RepoURL(name string) string { return filepath.Join(f.base, name+".git") }

func (f *localAPI) Usage(context.Context) ([]remote.RepoUsage, error) { return nil, nil }

// 账号里已经有 docs-001 时，新机器要接上去，而不是另建 docs-002。
func TestInitJoinsExistingRemote(t *testing.T) {
	base := t.TempDir()
	a1, root1 := newApp(t, Options{Remote: base})
	if _, err := git.PlainInit(filepath.Join(base, "docs-001.git"), true); err != nil {
		t.Fatal(err)
	}
	put(t, root1, "合同.txt", "内容")
	if _, err := a1.Checkin([]string{"合同.txt"}, "首次"); err != nil {
		t.Fatal(err)
	}

	api := &localAPI{base: base, repos: map[string]bool{"docs-001": true}}
	root2 := t.TempDir()
	a2, err := Init(root2, Options{
		Author:   Author{Name: "文员", Email: "c@example.com"},
		API:      api,
		Username: "u",
		Token:    "t",
	})
	if err != nil {
		t.Fatalf("Init join: %v", err)
	}
	if len(api.created) != 0 {
		t.Fatalf("不该新建仓库，实际建了 %v", api.created)
	}
	if a2.Active() != "docs-001" {
		t.Fatalf("active = %s", a2.Active())
	}
	log, err := a2.Log("合同.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 1 {
		t.Fatalf("接上之后应看到历史，实际 %d 条", len(log))
	}
	if _, ok := a2.idx.Lookup("合同.txt"); !ok {
		t.Fatal("索引没有从历史重建")
	}
	if _, err := os.Stat(filepath.Join(root2, ".docvault", "repos", "docs-001")); err != nil {
		t.Fatalf("远端仓库没有落到本地: %v", err)
	}
}
