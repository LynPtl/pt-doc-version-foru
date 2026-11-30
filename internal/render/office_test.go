package render

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestFindSofficeHonoursEnv(t *testing.T) {
	fake := filepath.Join(t.TempDir(), "soffice.exe")
	if err := os.WriteFile(fake, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOCVAULT_SOFFICE", fake)
	got, ok := FindSoffice()
	if !ok || got != fake {
		t.Fatalf("got %q ok=%v", got, ok)
	}
}

func TestFindSofficeIgnoresMissingPath(t *testing.T) {
	t.Setenv("DOCVAULT_SOFFICE", `C:\definitely\not\here\soffice.exe`)
	// 找不到时应回落到 PATH/常见目录；这里只断言它不会返回那个不存在的路径
	got, ok := FindSoffice()
	if ok && got == `C:\definitely\not\here\soffice.exe` {
		t.Fatal("must not return a non-existent path from env")
	}
}

func TestConvertToPDFRequiresRealBinary(t *testing.T) {
	soffice, ok := FindSoffice()
	if !ok {
		t.Skip("未安装 LibreOffice")
	}
	// LibreOffice 对垃圾输入很宽容（会当成纯文本转），所以这里只断言契约：
	// 要么报错，要么返回一个真正的 PDF，绝不能悄悄返回非 PDF 内容。
	pdf, err := ConvertToPDF(soffice, "bad.docx", []byte("not a zip"))
	if err == nil && !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("returned non-PDF content without error")
	}
}
