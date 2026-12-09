//go:build !windows

package ui

func listDrives() []string { return []string{"/"} }
