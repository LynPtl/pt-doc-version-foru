// Package remote 封装代码托管平台的建仓能力。
//
// 只做两件事：列出现有仓库、创建私有仓库。本包自身不持久化令牌：
// 它只出现在请求头里，落盘由内部 cred 包（DPAPI 加密）负责。
package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrExists 表示同名仓库已存在。
var ErrExists = errors.New("同名仓库已存在")

// Gitee 是 Gitee OpenAPI 的最小客户端。
type Gitee struct {
	BaseURL string // 默认 https://gitee.com/api/v5
	User    string
	Token   string
	HTTP    *http.Client
}

// NewGitee 构造客户端。
func NewGitee(user, token string) *Gitee {
	return &Gitee{
		BaseURL: "https://gitee.com/api/v5",
		User:    user,
		Token:   token,
		HTTP:    &http.Client{Timeout: 20 * time.Second},
	}
}

type repo struct {
	FullName string `json:"full_name"`
	Name     string `json:"name"`
	Private  bool   `json:"private"`
}

// ListRepos 返回账号下全部仓库名（不含命名空间）。
func (g *Gitee) ListRepos(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	for page := 1; page <= 20; page++ {
		u := fmt.Sprintf("%s/user/repos?per_page=100&page=%d", g.BaseURL, page)
		var batch []repo
		if err := g.do(ctx, http.MethodGet, u, nil, &batch); err != nil {
			return nil, err
		}
		for _, r := range batch {
			out[r.Name] = true
		}
		if len(batch) < 100 {
			break
		}
	}
	return out, nil
}

// CreateRepo 创建私有仓库；同名已存在时返回 ErrExists。
func (g *Gitee) CreateRepo(ctx context.Context, name string, private bool) error {
	body := map[string]any{"name": name, "private": private, "auto_init": false}
	u := g.BaseURL + "/user/repos"
	err := g.do(ctx, http.MethodPost, u, body, nil)
	if err == nil {
		return nil
	}
	var he *httpError
	if errors.As(err, &he) && (he.Status == 400 || he.Status == 422) &&
		(strings.Contains(he.Message, "already exists") || strings.Contains(he.Message, "已存在")) {
		return ErrExists
	}
	return err
}

// RepoURL 返回 HTTPS 克隆地址。
func (g *Gitee) RepoURL(name string) string {
	return fmt.Sprintf("https://gitee.com/%s/%s.git", g.User, name)
}

// Host 返回建仓所在主机，用于状态展示。
func (g *Gitee) Host() string {
	u, err := url.Parse(g.BaseURL)
	if err != nil {
		return "gitee.com"
	}
	return u.Host
}

type httpError struct {
	Status  int
	Message string
}

func (e *httpError) Error() string {
	return fmt.Sprintf("Gitee API %d: %s", e.Status, e.Message)
}

func (g *Gitee) do(ctx context.Context, method, u string, body any, out any) error {
	var rdr *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}

	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+g.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := g.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("请求 Gitee 失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Message string `json:"message"`
			Error   string `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&e)
		msg := e.Message
		if msg == "" {
			msg = e.Error
		}
		return &httpError{Status: resp.StatusCode, Message: msg}
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

// User 是账号身份信息。
type User struct {
	Login string `json:"login"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// CurrentUser 用令牌读出当前账号的身份，用于自动填提交者信息。
func (g *Gitee) CurrentUser(ctx context.Context) (User, error) {
	var u User
	if err := g.do(ctx, http.MethodGet, g.BaseURL+"/user", nil, &u); err != nil {
		return User{}, err
	}
	if u.Login == "" {
		return User{}, errors.New("账号信息里没有用户名")
	}
	return u, nil
}

// RepoInfo 是账号下某个仓库的概要。
type RepoInfo struct {
	Name          string `json:"name"`
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
}

// ListRepoInfos 返回账号下全部仓库（含默认分支）。
func (g *Gitee) ListRepoInfos(ctx context.Context) ([]RepoInfo, error) {
	var out []RepoInfo
	for page := 1; page <= 20; page++ {
		u := fmt.Sprintf("%s/user/repos?per_page=100&page=%d", g.BaseURL, page)
		var batch []RepoInfo
		if err := g.do(ctx, http.MethodGet, u, nil, &batch); err != nil {
			return nil, err
		}
		out = append(out, batch...)
		if len(batch) < 100 {
			break
		}
	}
	return out, nil
}

// RepoUsage 是一个仓库的占用（按当前分支所有文件的内容字节合计）。
type RepoUsage struct {
	Name      string
	Bytes     int64
	Truncated bool
}

// Usage 遍历账号下所有仓库，用 git tree API 统计内容字节数。
// Gitee 没有容量字段，这是唯一能自动拿到的方法；它是"当前文件内容"的合计，
// 不含历史版本占用的对象空间，因此对用过很久的仓库会略偏小。
func (g *Gitee) Usage(ctx context.Context) ([]RepoUsage, error) {
	infos, err := g.ListRepoInfos(ctx)
	if err != nil {
		return nil, err
	}
	var out []RepoUsage
	for _, info := range infos {
		branch := info.DefaultBranch
		if branch == "" {
			branch = "master"
		}
		u := fmt.Sprintf("%s/repos/%s/%s/git/trees/%s?recursive=1",
			g.BaseURL, g.User, info.Name, urlPathEscape(branch))
		var tree struct {
			Tree []struct {
				Type string `json:"type"`
				Size int64  `json:"size"`
			} `json:"tree"`
			Truncated bool `json:"truncated"`
		}
		if err := g.do(ctx, http.MethodGet, u, nil, &tree); err != nil {
			// 单个仓库失败不影响其它仓库的统计
			out = append(out, RepoUsage{Name: info.Name, Truncated: true})
			continue
		}
		var total int64
		for _, t := range tree.Tree {
			if t.Type == "blob" {
				total += t.Size
			}
		}
		out = append(out, RepoUsage{Name: info.Name, Bytes: total, Truncated: tree.Truncated})
	}
	return out, nil
}

func urlPathEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "/", "%2F"), " ", "%20")
}
