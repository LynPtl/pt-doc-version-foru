// Package app 把存储层、索引层和本地状态拼成一个可用的产品内核。
package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pt-doc-version-foru/internal/index"
	"pt-doc-version-foru/internal/store"
)

// Author 是提交者身份。
type Author = store.Author

// ErrOutside 表示要操作的文件不在工作目录内。
var ErrOutside = errors.New("该文件不在「我的文档」里，无法存档")

const (
	stateDir  = ".docvault"
	stateFile = "state.json"
	indexFile = "index.json"
)

type state struct {
	Repo   string `json:"repo"`
	Author Author `json:"author"`
}

// App 是一个工作目录上的完整会话。
type App struct {
	root string
	repo *store.Repo
	idx  *index.Index
	st   state
}

// Init 在工作目录上建立仓库与本地状态。
func Init(root, repoName string, a Author) (*App, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(abs, stateDir), 0o755); err != nil {
		return nil, err
	}
	r, err := store.Init(abs, repoName, a)
	if err != nil {
		return nil, err
	}
	st := state{Repo: repoName, Author: a}
	if err := saveState(abs, st); err != nil {
		return nil, err
	}
	ix, err := index.Open(filepath.Join(abs, stateDir, indexFile))
	if err != nil {
		return nil, err
	}
	return &App{root: abs, repo: r, idx: ix, st: st}, nil
}

// Open 打开已有工作目录；索引缺失或为空时从历史重建。
func Open(root string) (*App, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	st, err := loadState(abs)
	if err != nil {
		return nil, err
	}
	r, err := store.Open(abs, st.Repo, st.Author)
	if err != nil {
		return nil, err
	}
	ix, err := index.Open(filepath.Join(abs, stateDir, indexFile))
	if err != nil {
		return nil, err
	}
	if ix.Len() == 0 {
		docs, derr := r.AllDocs()
		if derr != nil {
			return nil, derr
		}
		if len(docs) > 0 {
			if err := ix.Merge(docs); err != nil {
				return nil, err
			}
			if err := ix.Save(filepath.Join(abs, stateDir, indexFile)); err != nil {
				return nil, err
			}
		}
	}
	return &App{root: abs, repo: r, idx: ix, st: st}, nil
}

// Root 返回工作目录。
func (a *App) Root() string { return a.root }

// RepoName 返回分片仓名。
func (a *App) RepoName() string { return a.st.Repo }

// Files 返回索引里已登记的文件数。
func (a *App) Files() int { return a.idx.Len() }

// Checkin 存档一批文件，返回新版本。
func (a *App) Checkin(paths []string, note string) (store.Version, error) {
	if len(paths) == 0 {
		return store.Version{}, errors.New("请指定要存档的文件")
	}
	rel := make([]string, 0, len(paths))
	ids := make(map[string]string, len(paths))
	for _, p := range paths {
		rp, err := a.rel(p)
		if err != nil {
			return store.Version{}, err
		}
		rel = append(rel, rp)
		ids[rp] = a.idx.Resolve(rp)
	}

	v, err := a.repo.Checkin(rel, note, ids)
	if err != nil {
		return store.Version{}, err
	}
	if err := a.idx.Save(a.indexPath()); err != nil {
		return store.Version{}, err
	}
	return v, nil
}

// Log 返回某个文件的历史，最新在前。
func (a *App) Log(path string) ([]store.Version, error) {
	rp, err := a.rel(path)
	if err != nil {
		return nil, err
	}
	return a.repo.Versions(rp)
}

// Restore 把文件恢复到指定版本，生成新提交。
func (a *App) Restore(path, version string) (store.Version, error) {
	rp, err := a.rel(path)
	if err != nil {
		return store.Version{}, err
	}
	return a.repo.Restore(rp, version)
}

func (a *App) indexPath() string {
	return filepath.Join(a.root, stateDir, indexFile)
}

// rel 把用户给的路径规范成工作目录内的相对路径（斜杠分隔）。
func (a *App) rel(p string) (string, error) {
	abs := p
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(a.root, p)
	}
	abs, err := filepath.Abs(abs)
	if err != nil {
		return "", err
	}
	rp, err := filepath.Rel(a.root, abs)
	if err != nil {
		return "", err
	}
	if rp == ".." || strings.HasPrefix(rp, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w：%s", ErrOutside, p)
	}
	return filepath.ToSlash(rp), nil
}

func saveState(root string, st state) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, stateDir, stateFile), b, 0o644)
}

func loadState(root string) (state, error) {
	b, err := os.ReadFile(filepath.Join(root, stateDir, stateFile))
	if err != nil {
		return state{}, fmt.Errorf("这不是一个已初始化的工作目录（缺少 %s）: %w", stateFile, err)
	}
	var st state
	if err := json.Unmarshal(b, &st); err != nil {
		return state{}, fmt.Errorf("本地状态损坏: %w", err)
	}
	return st, nil
}
