package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 回归：安装/卸载入口必须是纯 ASCII + CRLF。cmd.exe 用 OEM 代码页解析 .bat，
// 中文和制表符会让整行错位，连 "%~dp0" 都会被吞掉（真实踩过）。
func TestBatchLaunchersAreAsciiAndCRLF(t *testing.T) {
	for _, name := range []string{"安装.bat", "卸载.bat", "安装预览引擎.bat", "deploy.bat"} {
		b, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for i, c := range b {
			if c > 127 {
				t.Fatalf("%s: non-ASCII byte at %d (0x%02x)", name, i, c)
			}
		}
		if len(b) < 2 || b[len(b)-2] != '\r' {
			t.Fatalf("%s: must use CRLF line endings", name)
		}
	}
}

// PowerShell 脚本则相反：必须带 UTF-8 BOM，否则 Windows PowerShell 5.1
// 会按 ANSI 读，中文变成乱码。
func TestPowerShellScriptsHaveUTF8BOM(t *testing.T) {
	for _, name := range []string{"install.ps1", "uninstall.ps1"} {
		b, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
			t.Fatalf("%s: must start with a UTF-8 BOM", name)
		}
	}
}

// 卸载.bat 必须真的调 uninstall.ps1，别复制粘贴成 install。
func TestUninstallBatchTargetsUninstallScript(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "卸载.bat"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"%~dp0uninstall.ps1"`) {
		t.Fatalf("卸载.bat must call %%~dp0uninstall.ps1:\n%s", s)
	}
}
