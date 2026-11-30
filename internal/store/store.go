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
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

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
	dir    string
	name   string // 分片仓名，例如 docs-001
	author Author
	git    *git.Repository
}

// Version 是历史里的一条记录。
type Version struct {
	Hash string
	Time time.Time
	Note string
	Repo string
	Docs []msg.Doc
}

// Init 在 dir 建立工作区与仓库。
func Init(dir, name string, a Author) (*Repo, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	r, err := git.PlainInit(dir, false)
	if err != nil {
		return nil, fmt.Errorf("初始化仓库: %w", err)
	}
	return &Repo{dir: dir, name: name, author: a, git: r}, nil
}

// Open 打开已有工作区。
func Open(dir, name string, a Author) (*Repo, error) {
	r, err := git.PlainOpen(dir)
	if err != nil {
		return nil, fmt.Errorf("打开仓库: %w", err)
	}
	return &Repo{dir: dir, name: name, author: a, git: r}, nil
}

// Dir 返回工作区路径。
func (r *Repo) Dir() string { return r.dir }

// Name 返回分片仓名。
func (r *Repo) Name() string { return r.name }

// Checkin 把 paths 的当前内容提交为一个版本。
// ids 是 path → doc_id，缺失时该文件的 doc_id 记为空（由上层补齐）。
func (r *Repo) Checkin(paths []string, note string, ids map[string]string) (Version, error) {
	wt, err := r.git.Worktree()
	if err != nil {
		return Version{}, err
	}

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
		if _, err := wt.Add(p); err != nil {
			return Version{}, fmt.Errorf("加入版本 %s: %w", p, err)
		}
		docs = append(docs, msg.Doc{Path: p, ID: ids[p], Hash: hash})
	}
	if len(docs) == 0 {
		return Version{}, ErrNoChange
	}

	h, err := r.commit(msg.Commit{
		Note:   note,
		Source: "auto",
		Repo:   r.name,
		Docs:   docs,
	})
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
			if d.Path == path {
				out = append(out, Version{
					Hash: c.Hash.String(),
					Time: c.Committer.When,
					Note: m.Note,
					Repo: m.Repo,
					Docs: m.Docs,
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
	wt, err := r.git.Worktree()
	if err != nil {
		return Version{}, err
	}
	if _, err := wt.Add(path); err != nil {
		return Version{}, err
	}

	var id string
	if m, perr := msg.Parse(c.Message); perr == nil {
		for _, d := range m.Docs {
			if d.Path == path {
				id = d.ID
			}
		}
	}

	h, err := r.commit(msg.Commit{
		Note:   "恢复到 " + c.Committer.When.Format("2006-01-02 15:04") + " 的版本",
		Source: "restore",
		Repo:   r.name,
		Docs:   []msg.Doc{{Path: path, ID: id, Hash: contentHash([]byte(content))}},
	})
	if err != nil {
		return Version{}, err
	}
	return r.versionOf(h)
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
	return Version{Hash: c.Hash.String(), Time: c.Committer.When, Note: m.Note, Repo: m.Repo, Docs: m.Docs}, nil
}

func (r *Repo) commit(m msg.Commit) (string, error) {
	wt, err := r.git.Worktree()
	if err != nil {
		return "", err
	}
	h, err := wt.Commit(msg.Format(m), &git.CommitOptions{
		Author: &object.Signature{Name: r.author.Name, Email: r.author.Email, When: time.Now()},
	})
	if err != nil {
		return "", fmt.Errorf("提交: %w", err)
	}
	return h.String(), nil
}

// lastHash 返回该文件最新一版的 hash，用于判定「内容没有变化」。
func (r *Repo) lastHash(path string) (string, error) {
	vs, err := r.Versions(path)
	if err != nil || len(vs) == 0 {
		return "", err
	}
	for _, d := range vs[0].Docs {
		if d.Path == path {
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
