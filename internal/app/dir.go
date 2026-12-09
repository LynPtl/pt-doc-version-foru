package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// DirToOpen 返回「打开目录」应该打开的文件夹：
// 传文件路径就打开它所在目录，传目录就打开目录本身，传空就打开工作区根目录。
func (a *App) DirToOpen(p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return a.root, nil
	}
	rels, err := a.relAll([]string{p})
	if err != nil {
		return "", err
	}
	rel := rels[0]
	if rel == stateDir || strings.HasPrefix(rel, stateDir+"/") ||
		rel == ".git" || strings.HasPrefix(rel, ".git/") {
		return "", errors.New("不能打开系统的隐藏目录")
	}

	abs := filepath.Join(a.root, filepath.FromSlash(rel))
	candidate := abs
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		candidate = filepath.Dir(abs)
	}
	for {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate, nil
		}
		next := filepath.Dir(candidate)
		if next == candidate || (next != a.root && !strings.HasPrefix(next, a.root+string(filepath.Separator))) {
			return a.root, nil
		}
		candidate = next
	}
}
