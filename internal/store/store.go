// Package store 是版本库的读写层。
//
// 只负责「把文件内容变成一条不可变的提交」以及「读回来」，不关心分片、
// 说明生成、UI。所有跨仓拼接依赖 msg 里的 doc_id。
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"pt-doc-version-foru/internal/msg"
)

var (
	// ErrNoChange 表示内容与上一版一致，不产生新版本。
	ErrNoChange = errors.New("内容没有变化")
	// ErrNotFound 表示找不到指定的版本或文件。
	ErrNotFound = errors.New("找不到该版本")
)

// Author 是提交者身份，来自文员自己，决定审计里的「谁」。
type Author struct {
	Name  string
	Email string
}

// Repo 是一个分片仓库的工作区。
type Repo struct {
	dir    string // 工作区
	gitDir string // 仓库存储，位于 .docvault/repos/<name> 下
	name   string // 分片仓名，例如 docs-001
	author Author
	git    *git.Repository
	storer storage.Storer
}

// Version 是历史里的一条记录。
type Version struct {
	Hash        string
	Time        time.Time
	Note        string
	Repo        string
	Source      string
	CarriedFrom string
	Docs        []msg.Doc
}

// Init 在 gitDir 建立仓库存储，worktree 作为工作区。
// 两者分离是为了让多个分片仓共用同一个工作区，且工作目录里不出现 .git 目录。
func Init(gitDir, worktree, name string, a Author) (*Repo, error) {
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		return nil, err
	}
	st := filesystem.NewStorage(osfs.New(gitDir), cache.NewObjectLRUDefault())
	r, err := git.Init(st, osfs.New(worktree))
	if err != nil {
		return nil, fmt.Errorf("初始化仓库: %w", err)
	}
	// 把身份写进仓库配置：用户在别处用 git 查看时也能看到一致的名字。
	if cfg, cerr := r.Config(); cerr == nil {
		cfg.User.Name = a.Name
		cfg.User.Email = a.Email
		_ = r.SetConfig(cfg)
	}
	rp := &Repo{dir: worktree, gitDir: gitDir, name: name, author: a, git: r, storer: st}
	rp.ensureExclude()
	rp.syncIndexIfEmpty()
	return rp, nil
}

// Open 打开已有分片仓。
func Open(gitDir, worktree, name string, a Author) (*Repo, error) {
	st := filesystem.NewStorage(osfs.New(gitDir), cache.NewObjectLRUDefault())
	r, err := git.Open(st, osfs.New(worktree))
	if err != nil {
		return nil, fmt.Errorf("打开仓库 %s: %w", name, err)
	}
	rp := &Repo{dir: worktree, gitDir: gitDir, name: name, author: a, git: r, storer: st}
	rp.ensureExclude()
	rp.syncIndexIfEmpty()
	return rp, nil
}

// syncIndexIfEmpty 兼容旧工作区：索引是空的就按 HEAD 重建一次。
func (r *Repo) syncIndexIfEmpty() {
	idx, err := r.storer.Index()
	if err != nil || len(idx.Entries) > 0 {
		return
	}
	h, ok := r.HeadHash()
	if !ok {
		return
	}
	c, err := r.CommitByHash(h.String())
	if err != nil {
		return
	}
	_ = r.syncIndex(c.TreeHash)
}

// Dir 返回工作区路径。
func (r *Repo) Dir() string { return r.dir }

// Name 返回分片仓名。
func (r *Repo) Name() string { return r.name }

// Checkin 把 paths 的当前内容提交为一个版本。
// ids 是 path → doc_id，缺失时该文件的 doc_id 记为空（由上层补齐）。
func (r *Repo) Checkin(paths []string, note string, ids map[string]string) (Version, error) {
	return r.CheckinWith(paths, note, ids, "auto", "")
}

// CheckinWith 允许指定来源与承接信息（分片切换时用于记录 carried_from）。
func (r *Repo) CheckinWith(paths []string, note string, ids map[string]string, source, carriedFrom string) (Version, error) {
	files := make([]FileInput, 0, len(paths))
	docs := make([]msg.Doc, 0, len(paths))
	for _, p := range paths {
		p = filepath.ToSlash(p)
		content, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(p)))
		if err != nil {
			return Version{}, fmt.Errorf("读取 %s: %w", p, err)
		}
		hash := contentHash(content)
		if prev, _ := r.lastHash(p); prev == hash {
			continue
		}
		files = append(files, FileInput{Path: p, Content: content})
		docs = append(docs, msg.Doc{Path: p, ID: ids[p], Hash: hash})
	}
	if len(docs) == 0 {
		return Version{}, ErrNoChange
	}

	h, err := r.CommitFiles(files, msg.Commit{
		Note:        note,
		Source:      source,
		Repo:        r.name,
		CarriedFrom: carriedFrom,
		Docs:        docs,
	}, r.parents(), r.CurrentBranch())
	if err != nil {
		return Version{}, err
	}
	return r.versionOf(h)
}

// Versions 返回某个文件的历史，最新在前。
func (r *Repo) Versions(path string) ([]Version, error) {
	path = filepath.ToSlash(path)
	head, err := r.git.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	it, err := r.git.Log(&git.LogOptions{From: head.Hash()})
	if err != nil {
		return nil, err
	}

	var out []Version
	err = it.ForEach(func(c *object.Commit) error {
		m, perr := msg.Parse(c.Message)
		if perr != nil {
			return nil // 用户或其他工具留下的提交，跳过
		}
		for _, d := range m.Docs {
			if samePath(d.Path, path) {
				out = append(out, Version{
					Hash:        c.Hash.String(),
					Time:        c.Committer.When,
					Note:        m.Note,
					Repo:        m.Repo,
					Source:      m.Source,
					CarriedFrom: m.CarriedFrom,
					Docs:        m.Docs,
				})
				break
			}
		}
		return nil
	})
	return out, err
}

// Restore 把指定版本的内容写回工作区，并生成一条新提交（不改写历史）。
func (r *Repo) Restore(path, version string) (Version, error) {
	path = filepath.ToSlash(path)
	c, err := r.git.CommitObject(plumbing.NewHash(version))
	if err != nil {
		return Version{}, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	tree, err := c.Tree()
	if err != nil {
		return Version{}, err
	}
	f, err := tree.File(path)
	if err != nil {
		return Version{}, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	content, err := f.Contents()
	if err != nil {
		return Version{}, err
	}

	full := filepath.Join(r.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return Version{}, err
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		return Version{}, err
	}

	var id string
	if m, perr := msg.Parse(c.Message); perr == nil {
		for _, d := range m.Docs {
			if samePath(d.Path, path) {
				id = d.ID
			}
		}
	}

	h, err := r.CommitFiles([]FileInput{{Path: path, Content: []byte(content)}}, msg.Commit{
		Note:   "恢复到 " + c.Committer.When.Format("2006-01-02 15:04") + " 的版本",
		Source: "restore",
		Repo:   r.name,
		Docs:   []msg.Doc{{Path: path, ID: id, Hash: contentHash([]byte(content))}},
	}, r.parents(), r.CurrentBranch())
	if err != nil {
		return Version{}, err
	}
	return r.versionOf(h)
}

// FileAt 返回某个版本里某个文件的内容。
func (r *Repo) FileAt(version, path string) ([]byte, error) {
	c, err := r.git.CommitObject(plumbing.NewHash(version))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	tree, err := c.Tree()
	if err != nil {
		return nil, err
	}
	f, err := tree.File(filepath.ToSlash(path))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	content, err := f.Contents()
	if err != nil {
		return nil, err
	}
	return []byte(content), nil
}

// versionOf 把提交 hash 读成一条历史记录。
func (r *Repo) versionOf(hash string) (Version, error) {
	c, err := r.git.CommitObject(plumbing.NewHash(hash))
	if err != nil {
		return Version{}, err
	}
	m, err := msg.Parse(c.Message)
	if err != nil {
		return Version{}, err
	}
	return Version{
		Hash:        c.Hash.String(),
		Time:        c.Committer.When,
		Note:        m.Note,
		Repo:        m.Repo,
		Source:      m.Source,
		CarriedFrom: m.CarriedFrom,
		Docs:        m.Docs,
	}, nil
}

func (r *Repo) parents() []plumbing.Hash {
	if h, ok := r.HeadHash(); ok {
		return []plumbing.Hash{h}
	}
	return nil
}

// nowFn 可在测试中替换，保证提交时间可控。
var nowFn = time.Now

// lastHash 返回该文件最新一版的 hash，用于判定「内容没有变化」。
func (r *Repo) lastHash(path string) (string, error) {
	vs, err := r.Versions(path)
	if err != nil || len(vs) == 0 {
		return "", err
	}
	for _, d := range vs[0].Docs {
		if samePath(d.Path, path) {
			return d.Hash, nil
		}
	}
	return "", nil
}

func contentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:8]
}

// AllDocs 返回历史里全部文件记录，时间正序。
// 索引丢失时用它重建 path → doc_id，因此必须能读回最早的 doc_id。
func (r *Repo) AllDocs() ([]msg.Doc, error) {
	head, err := r.git.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	it, err := r.git.Log(&git.LogOptions{From: head.Hash()})
	if err != nil {
		return nil, err
	}

	var out []msg.Doc
	err = it.ForEach(func(c *object.Commit) error {
		if m, perr := msg.Parse(c.Message); perr == nil {
			out = append(out, m.Docs...)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// Push 把本地分支推送到远端；已是最新不算失败。
// url 可以是 https 地址、本地裸仓库路径或 file:// 路径。
func (r *Repo) Push(url string) error {
	return r.PushWith(url, nil)
}

// PushWith 带认证推送，HTTPS 环境下 Gitee/GitHub 用用户名 + 私人令牌。
func (r *Repo) PushWith(url string, auth transport.AuthMethod) error {
	if _, err := r.git.Remote("origin"); err == nil {
		if err := r.git.DeleteRemote("origin"); err != nil {
			return fmt.Errorf("重置远端: %w", err)
		}
	}
	rem, err := r.git.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{url}})
	if err != nil {
		return fmt.Errorf("配置远端: %w", err)
	}
	opts := &git.PushOptions{RefSpecs: []config.RefSpec{"refs/heads/*:refs/heads/*"}}
	if auth != nil {
		opts.Auth = auth
	}
	err = rem.Push(opts)
	if errors.Is(err, git.NoErrAlreadyUpToDate) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("推送失败: %w", err)
	}
	return nil
}

// HeadAuthor 返回最后一次提交的作者，用于状态丢失后恢复身份。
func (r *Repo) HeadAuthor() (Author, error) {
	head, err := r.git.Head()
	if err != nil {
		return Author{}, err
	}
	c, err := r.git.CommitObject(head.Hash())
	if err != nil {
		return Author{}, err
	}
	return Author{Name: c.Author.Name, Email: c.Author.Email}, nil
}

// Bytes 返回该分片仓的实际占用（仓库目录下全部文件之和）。
func (r *Repo) Bytes() (int64, error) {
	var total int64
	err := filepath.Walk(r.gitDir, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

// samePath 在大小写不敏感的文件系统上按折叠比较，其余系统保持精确。
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return false
}
