//go:build !windows

package ui

import (
	"os/exec"
	"runtime"
)

func openFolderImpl(path string) error { return openWithSystem(path) }

// openURLImpl 用系统默认浏览器打开地址。
func openURLImpl(u string) error { return openWithSystem(u) }

func openWithSystem(path string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", path)
	} else {
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}
