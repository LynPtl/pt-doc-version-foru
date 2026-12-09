//go:build !windows

package wincon

// UseUTF8 在非 Windows 平台上什么都不用做：终端本来就是 UTF-8。
func UseUTF8() {}
