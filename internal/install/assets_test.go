package install

import (
	"os"
	"path/filepath"
	"testing"
)

// 回归：安装入口必须是纯 ASCII + CRLF。cmd.exe 用 OEM 代码页解析 .bat，
// 中文和制表符会让整行错位，连 "%~dp0" 都会被吞掉（真实踩过）。
func TestBatchLauncherIsAsciiAndCRLF(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "安装.bat"))
	if err != nil {
		t.Fatalf("read bat: %v", err)
	}
	for i, c := range b {
		if c > 127 {
			t.Fatalf("non-ASCII byte at %d (0x%02x): batch must stay ASCII", i, c)
		}
	}
	if len(b) < 2 || b[len(b)-2] != '\r' {
		t.Fatal("batch must use CRLF line endings")
	}
}

// PowerShell 脚本则相反：必须带 UTF-8 BOM，否则 Windows PowerShell 5.1
// 会按 ANSI 读，中文变成乱码。
func TestPowerShellScriptHasUTF8BOM(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "install.ps1"))
	if err != nil {
		t.Fatalf("read ps1: %v", err)
	}
	if len(b) < 3 || b[0] != 0xEF || b[1] != 0xBB || b[2] != 0xBF {
		t.Fatal("install.ps1 must start with a UTF-8 BOM")
	}
}
