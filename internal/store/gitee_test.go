package store

import (
	"os"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/transport/http"
)

// 真实 Gitee 联调：只在设置了环境变量时运行，令牌绝不写进仓库。
//
//	DOCVAULT_GITEE_USER=alice DOCVAULT_GITEE_TOKEN=xxx \
//	DOCVAULT_GITEE_REPO=https://gitee.com/alice/probe.git go test ./internal/store -run Gitee -v
func TestPushToGiteeWithToken(t *testing.T) {
	user := os.Getenv("DOCVAULT_GITEE_USER")
	token := os.Getenv("DOCVAULT_GITEE_TOKEN")
	repoURL := os.Getenv("DOCVAULT_GITEE_REPO")
	if user == "" || token == "" || repoURL == "" {
		t.Skip("需要 DOCVAULT_GITEE_USER / DOCVAULT_GITEE_TOKEN / DOCVAULT_GITEE_REPO")
	}

	r, dir := newRepo(t)
	writeFile(t, dir, "合同/a.docx", "v1")
	if _, err := r.Checkin([]string{"合同/a.docx"}, "Gitee 联调", nil); err != nil {
		t.Fatalf("Checkin: %v", err)
	}

	if err := r.PushWith(repoURL, &http.BasicAuth{Username: user, Password: token}); err != nil {
		t.Fatalf("PushWith: %v", err)
	}
	// 再推一次必须是幂等的
	if err := r.PushWith(repoURL, &http.BasicAuth{Username: user, Password: token}); err != nil {
		t.Fatalf("second push must be a no-op: %v", err)
	}
}

func TestPushToGiteeWithBadTokenFails(t *testing.T) {
	repoURL := os.Getenv("DOCVAULT_GITEE_REPO")
	if repoURL == "" {
		t.Skip("需要 DOCVAULT_GITEE_REPO")
	}
	r, dir := newRepo(t)
	writeFile(t, dir, "a.docx", "v1")
	if _, err := r.Checkin([]string{"a.docx"}, "x", nil); err != nil {
		t.Fatal(err)
	}
	err := r.PushWith(repoURL, &http.BasicAuth{Username: "nobody", Password: "wrong"})
	if err == nil {
		t.Fatal("expected auth failure with a bogus token")
	}
}
