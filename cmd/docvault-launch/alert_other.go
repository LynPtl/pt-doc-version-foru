//go:build !windows

package main

import (
	"fmt"
	"os"
)

// alert 在非 Windows 平台退化成标准错误输出。
func alert(msg string) {
	fmt.Fprintln(os.Stderr, msg)
}

// showAddress 在非 Windows 平台直接打印地址。
func showAddress(url string) {
	fmt.Println(url)
}
