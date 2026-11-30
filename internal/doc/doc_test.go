package doc

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildZip 在临时目录里造一个最小可解析的 Office 文件。
func buildZip(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for n, body := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDocxParagraphs(t *testing.T) {
	p := buildZip(t, "a.docx", map[string]string{
		"word/document.xml": `<w:document xmlns:w="x"><w:body>
			<w:p><w:r><w:t>第一段</w:t></w:r></w:p>
			<w:p><w:r><w:t>金额由</w:t></w:r><w:r><w:t>35万</w:t></w:r></w:p>
			<w:p></w:p>
			<w:p><w:r><w:t>第三段</w:t></w:r></w:p>
		</w:body></w:document>`,
	})
	got, err := Paragraphs(p)
	if err != nil {
		t.Fatalf("Paragraphs: %v", err)
	}
	want := []string{"第一段", "金额由35万", "第三段"}
	if len(got) != len(want) {
		t.Fatalf("got %d paragraphs %q", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("paragraph %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestXlsxParagraphsUsesSharedStrings(t *testing.T) {
	p := buildZip(t, "b.xlsx", map[string]string{
		"xl/sharedStrings.xml": `<sst xmlns="x"><si><t>甲</t></si><si><t>乙</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<worksheet xmlns="x"><sheetData>
			<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>
			<row r="2"><c r="A2" t="inlineStr"><is><t>丙</t></is></c></row>
		</sheetData></worksheet>`,
	})
	got, err := Paragraphs(p)
	if err != nil {
		t.Fatalf("Paragraphs: %v", err)
	}
	joined := strings.Join(got, "|")
	for _, want := range []string{"甲", "乙", "丙"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
}

func TestPptxParagraphs(t *testing.T) {
	p := buildZip(t, "c.pptx", map[string]string{
		"ppt/slides/slide1.xml": `<p:sld xmlns:a="a"><a:p><a:r><a:t>封面标题</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide2.xml": `<p:sld xmlns:a="a"><a:p><a:r><a:t>第二页</a:t></a:r></a:p></p:sld>`,
	})
	got, err := Paragraphs(p)
	if err != nil {
		t.Fatalf("Paragraphs: %v", err)
	}
	joined := strings.Join(got, "|")
	if !strings.Contains(joined, "封面标题") || !strings.Contains(joined, "第二页") {
		t.Fatalf("got %q", joined)
	}
}

func TestPlainText(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.txt")
	if err := os.WriteFile(p, []byte("第一行\n\n第二行\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Paragraphs(p)
	if err != nil {
		t.Fatalf("Paragraphs: %v", err)
	}
	if len(got) != 2 || got[0] != "第一行" || got[1] != "第二行" {
		t.Fatalf("got %q", got)
	}
}

func TestUnsupportedExtension(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.pdf")
	os.WriteFile(p, []byte("%PDF"), 0o644)
	if _, err := Paragraphs(p); err != ErrUnsupported {
		t.Fatalf("want ErrUnsupported, got %v", err)
	}
}
