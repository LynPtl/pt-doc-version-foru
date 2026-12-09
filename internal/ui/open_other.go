//go:build !windows

package ui

import (
	"os/exec"
	"runtime"
)

func openFolderImpl(path string) error { return openWithSystem(path) }

func openWithSystem(path string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", path)
	} else {
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}
