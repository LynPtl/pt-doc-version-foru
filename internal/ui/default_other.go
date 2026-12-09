//go:build !windows

package ui

import (
	"os"
	"path/filepath"
)

// defaultParent 返回 ~/Documents，作为引导页的默认上级目录。
func defaultParent() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "Documents")
}
