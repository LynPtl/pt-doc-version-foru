package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pt-doc-version-foru/internal/remote"
)

type fakeAPI struct {
	existing map[string]bool
	created  []string
	usage    []remote.RepoUsage
}

func (f *fakeAPI) ListRepos(context.Context) (map[string]bool, error) {
	if f.existing == nil {
		f.existing = map[string]bool{}
	}
	return f.existing, nil
}

func (f *fakeAPI) CreateRepo(_ context.Context, name string, private bool) error {
	f.created = append(f.created, name)
	f.existing[name] = true
	return nil
}

func (f *fakeAPI) RepoURL(name string) string {
	return "https://gitee.com/acme/" + name + ".git"
}

func (f *fakeAPI) Usage(context.Context) ([]remote.RepoUsage, error) {
	return f.usage, nil
}

// 令牌是最高级别的秘密：它只允许存在于内存和环境变量，绝不进本地状态。
func TestTokenNeverWrittenToState(t *testing.T) {
	root := t.TempDir()
	api := &fakeAPI{}
	if _, err := Init(root, Options{
		Author:   Author{Name: "文员", Email: "c@example.com"},
		API:      api,
		Username: "acme",
		Token:    "SECRET-TOKEN-XYZ",
		Prefix:   "docs",
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}

	b, err := os.ReadFile(filepath.Join(root, ".docvault", "state.json"))
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	if strings.Contains(string(b), "SECRET-TOKEN-XYZ") {
		t.Fatalf("token leaked into state.json:\n%s", b)
	}
	if !strings.Contains(string(b), "acme") {
		t.Fatalf("username should be recorded for display: %s", b)
	}
}

// 远端已有 docs-001 时不能再建一个同名/新名的仓库：要么接上它，要么明确报错。
// 这里用一个连不上的地址，验证"接不上时报清楚、且什么都没建"。
type offlineAPI struct{ fakeAPI }

func (o *offlineAPI) RepoURL(name string) string {
	return filepath.Join(os.TempDir(), "docvault-definitely-missing", name+".git")
}

func TestInitDoesNotCreateWhenRemoteShardExists(t *testing.T) {
	api := &offlineAPI{fakeAPI{existing: map[string]bool{"docs-001": true}}}
	_, err := Init(t.TempDir(), Options{
		Author:   Author{Name: "文员", Email: "c@example.com"},
		API:      api,
		Username: "acme",
		Token:    "t",
	})
	if err == nil {
		t.Fatal("接不上已有仓库时必须报错，不能悄悄另建一条链")
	}
	if !strings.Contains(err.Error(), "docs-001") {
		t.Fatalf("error must name the shard: %v", err)
	}
	if len(api.created) != 0 {
		t.Fatalf("must not create anything, created=%v", api.created)
	}
}

func TestRollCreatesRemoteShard(t *testing.T) {
	api := &fakeAPI{}
	root := t.TempDir()
	a, err := Init(root, Options{
		Author:     Author{Name: "文员", Email: "c@example.com"},
		API:        api,
		Username:   "acme",
		Token:      "t",
		LimitBytes: 2048,
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if len(api.created) != 1 || api.created[0] != "docs-001" {
		t.Fatalf("first shard not created remotely: %v", api.created)
	}

	put(t, root, "big.docx", blob(8000))
	if _, err := a.Checkin([]string{"big.docx"}, "大文件"); err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	if a.Active() != "docs-002" {
		t.Fatalf("active = %s", a.Active())
	}
	found := false
	for _, n := range api.created {
		if n == "docs-002" {
			found = true
		}
	}
	if !found {
		t.Fatalf("roll must create docs-002 remotely, created=%v", api.created)
	}
}

// 令牌必须能跨进程使用：agent 每次 /mcp reload 都是新进程。
func TestTokenSurvivesReopen(t *testing.T) {
	t.Setenv("DOCVAULT_TOKEN", "")
	root := t.TempDir()
	api := &fakeAPI{}
	if _, err := Init(root, Options{
		Author:   Author{Name: "文员", Email: "c@example.com"},
		API:      api,
		Username: "acme",
		Token:    "SAVED-TOKEN",
		Prefix:   "docs",
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// 模拟新进程：没有环境变量，只有磁盘上的密文
	a, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !a.HasToken() {
		t.Fatal("token lost across processes — push would fail")
	}
	if a.TokenSource() != "saved" {
		t.Fatalf("token source = %q", a.TokenSource())
	}
}
