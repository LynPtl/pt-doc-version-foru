package app

// 删除：只从当前工作区移除，历史保留，之后可以在「已移除」里找回。
// 和回滚一样，删除前先把没存档的修改存一版，避免静默丢内容。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"pt-doc-version-foru/internal/store"
)

// RemoveDocument 把一份文档从工作区移除。
func (a *App) RemoveDocument(path string) error {
	if unlock, err := a.lock(); err == nil {
		defer unlock()
	} else {
		return err
	}

	rels, err := a.relAll([]string{path})
	if err != nil {
		return err
	}
	rel := rels[0]
	if err := validateImportPath(rel); err != nil {
		return err
	}
	abs := filepath.Join(a.root, filepath.FromSlash(rel))
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() {
		return fmt.Errorf("找不到要删除的文件：%s", path)
	}

	// 已存档的文件如果还有未存档的修改，先存一版再删；没存过的新文件直接删。
	if src, _ := a.locate(rel); src != nil {
		if _, err := a.checkinResolved([]string{rel}, "删除前自动存档（未存档的修改）"); err != nil && !errors.Is(err, store.ErrNoChange) {
			return fmt.Errorf("删除已取消：当前修改没能先存档（%v）", err)
		}
	}

	if err := os.Remove(abs); err != nil {
		return fmt.Errorf("删除失败（文件可能正被 Word 打开）: %w", err)
	}
	return nil
}
