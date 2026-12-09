package app

// 导入：把别处的文件写进工作目录，解决“必须先把文件改名、挪进固定目录”的麻烦。
// 只写工作区，不提交；用户确认后照常走「存档」。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MaxImportBytes 是单个导入文件的上限；和分片阈值的 50 MB 预留保持一致。
const MaxImportBytes int64 = 50 << 20

// ImportResult 是一次导入的结果。
type ImportResult struct {
	Path     string `json:"path"`
	Mode     string `json:"mode"`
	Replaced bool   `json:"replaced"`
	Backup   string `json:"backup,omitempty"`
	Size     int64  `json:"size"`
}

// ImportFile 把上传的文件写到目标路径。
// mode=replace 替换已有文件并先备份；mode=new 新建，目标已存在则拒绝。
func (a *App) ImportFile(target string, data []byte, sourceName, mode string) (ImportResult, error) {
	if unlock, err := a.lock(); err == nil {
		defer unlock()
	} else {
		return ImportResult{}, err
	}

	if len(data) == 0 {
		return ImportResult{}, errors.New("文件是空的")
	}
	if int64(len(data)) > MaxImportBytes {
		return ImportResult{}, fmt.Errorf("文件太大：单个文件上限 %d MB", MaxImportBytes>>20)
	}

	rels, err := a.relAll([]string{target})
	if err != nil {
		return ImportResult{}, err
	}
	rel := rels[0]
	if err := validateImportPath(rel); err != nil {
		return ImportResult{}, err
	}

	abs := filepath.Join(a.root, filepath.FromSlash(rel))
	info, statErr := os.Stat(abs)
	exists := statErr == nil
	if exists && info.IsDir() {
		return ImportResult{}, errors.New("目标是一个文件夹，请填写文件名")
	}
	if mode == "" {
		if exists {
			mode = "replace"
		} else {
			mode = "new"
		}
	}
	if mode != "replace" && mode != "new" {
		return ImportResult{}, errors.New("导入方式只能是 replace 或 new")
	}

	srcExt := strings.ToLower(filepath.Ext(filepath.Base(sourceName)))
	if srcExt == "" {
		return ImportResult{}, errors.New("上传的文件没有扩展名")
	}
	dstExt := strings.ToLower(filepath.Ext(rel))
	if mode == "replace" {
		if !exists {
			return ImportResult{}, errors.New("要替换的文件不存在")
		}
		if srcExt != dstExt {
			return ImportResult{}, fmt.Errorf("扩展名不一致：目标 %s，上传的是 %s", dstExt, srcExt)
		}
	} else {
		if exists {
			return ImportResult{}, errors.New("目标已存在；请选择「替换当前文档」，或换一个名字")
		}
		if dstExt == "" {
			rel += filepath.Ext(filepath.Base(sourceName))
			abs += filepath.Ext(filepath.Base(sourceName))
		} else if dstExt != srcExt {
			return ImportResult{}, fmt.Errorf("扩展名不一致：目标 %s，上传的是 %s", dstExt, srcExt)
		}
	}

	backup := ""
	if exists {
		old, err := os.ReadFile(abs)
		if err != nil {
			return ImportResult{}, fmt.Errorf("读取原文件失败: %w", err)
		}
		backup, err = a.importBackup(rel, old)
		if err != nil {
			return ImportResult{}, err
		}
	}
	if err := writeFileAtomic(abs, data); err != nil {
		return ImportResult{}, err
	}
	return ImportResult{
		Path:     rel,
		Mode:     mode,
		Replaced: exists,
		Backup:   backup,
		Size:     int64(len(data)),
	}, nil
}

// importBackup 在覆盖前把原文件复制到 .docvault/backup/import-<时间>/ 下。
func (a *App) importBackup(rel string, data []byte) (string, error) {
	stamp := time.Now().Format("20060102-150405")
	for i := 1; ; i++ {
		dir := filepath.Join(stateDir, "backup", "import-"+stamp)
		if i > 1 {
			dir = filepath.Join(stateDir, "backup", fmt.Sprintf("import-%s-%d", stamp, i))
		}
		full := filepath.Join(a.root, dir, filepath.FromSlash(rel))
		if _, err := os.Stat(full); err != nil {
			if !os.IsNotExist(err) {
				return "", fmt.Errorf("检查备份位置失败: %w", err)
			}
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				return "", fmt.Errorf("创建备份目录失败: %w", err)
			}
			if err := os.WriteFile(full, data, 0o644); err != nil {
				return "", fmt.Errorf("备份原文件失败: %w", err)
			}
			return filepath.ToSlash(filepath.Join(dir, filepath.FromSlash(rel))), nil
		}
	}
}

// writeFileAtomic 先写同目录临时文件再改名，避免写一半留下坏文件。
func writeFileAtomic(dst string, data []byte) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录失败: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".docvault-import-*")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("写入失败: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("设置权限失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Rename(name, dst); err != nil {
		return fmt.Errorf("写入失败（文件可能正被 Word 打开，请关闭后重试）: %w", err)
	}
	ok = true
	return nil
}

// validateImportPath 只允许工作区内的普通路径；不能碰系统目录，也不能隐藏。
func validateImportPath(rel string) error {
	if rel == "" || rel == "." || strings.HasSuffix(rel, "/") {
		return errors.New("请填写目标文件名")
	}
	if rel == stateDir || strings.HasPrefix(rel, stateDir+"/") ||
		rel == ".git" || strings.HasPrefix(rel, ".git/") {
		return errors.New("不能导入到系统的隐藏目录")
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return errors.New("路径不合法")
		}
		if strings.HasPrefix(part, ".") {
			return errors.New("不能导入到隐藏文件或隐藏目录")
		}
		if err := validateImportName(part); err != nil {
			return err
		}
	}
	return nil
}

func validateImportName(name string) error {
	if name == "" {
		return errors.New("文件名不能为空")
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return errors.New("文件名不能以空格或点结尾")
	}
	for _, r := range name {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return fmt.Errorf("文件名里不能有 %q", r)
		}
	}
	switch strings.ToUpper(strings.TrimSuffix(name, filepath.Ext(name))) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return fmt.Errorf("%s 是 Windows 保留名，换个名字", name)
	}
	return nil
}
