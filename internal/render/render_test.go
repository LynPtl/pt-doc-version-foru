package render

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func buildDocx(t *testing.T, docXML string, rels string, media map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	w.Write([]byte(docXML))
	if rels != "" {
		w, _ = zw.Create("word/_rels/document.xml.rels")
		w.Write([]byte(rels))
	}
	for name, data := range media {
		w, _ = zw.Create("word/" + name)
		w.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDocxPreservesFormatting(t *testing.T) {
	doc := `<w:document xmlns:w="w" xmlns:r="r" xmlns:a="a"><w:body>
		<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>项目合同</w:t></w:r></w:p>
		<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>金额</w:t></w:r><w:r><w:t>：38 万元</w:t></w:r></w:p>
		<w:p><w:pPr><w:jc w:val="center"/></w:pPr><w:r><w:rPr><w:i/><w:color w:val="FF0000"/><w:sz w:val="32"/></w:rPr><w:t>重点</w:t></w:r></w:p>
		<w:tbl><w:tr><w:tc><w:p><w:r><w:t>甲</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>乙</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
		<w:p><w:hyperlink r:id="rId9"><w:r><w:t>看这里</w:t></w:r></w:hyperlink></w:p>
		<w:p><w:r><w:t>图：</w:t></w:r><w:r><w:drawing><a:blip r:embed="rId5"/></w:drawing></w:r></w:p>
		<w:p><w:r><w:br w:type="page"/></w:r></w:p>
	</w:body></w:document>`
	rels := `<Relationships>
		<Relationship Id="rId9" Target="https://example.com/x" TargetMode="External"/>
		<Relationship Id="rId5" Target="media/image1.png"/>
	</Relationships>`
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	b := buildDocx(t, doc, rels, map[string][]byte{"media/image1.png": png})

	html, err := DOCX(b)
	if err != nil {
		t.Fatalf("DOCX: %v", err)
	}
	for _, want := range []string{
		"<h1>项目合同</h1>",
		"font-weight:600",
		"text-align:center",
		"font-style:italic",
		"color:#FF0000",
		"font-size:16.0pt",
		`<table class="doc-table">`,
		"<th><p>甲</p></th>",
		`<a href="https://example.com/x"`,
		"data:image/png;base64,",
		"doc-pagebreak",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q in:\n%s", want, html)
		}
	}
}

func TestDocxEscapesText(t *testing.T) {
	doc := `<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>&lt;script&gt;alert(1)&lt;/script&gt;</w:t></w:r></w:p></w:body></w:document>`
	html, err := DOCX(buildDocx(t, doc, "", nil))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "<script>") {
		t.Fatalf("unescaped script tag: %s", html)
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Fatalf("expected escaped text: %s", html)
	}
}

func TestDocxIgnoresDeletedRevisions(t *testing.T) {
	doc := `<w:document xmlns:w="w"><w:body>
		<w:p><w:r><w:t>保留</w:t></w:r><w:del><w:r><w:t>删掉的</w:t></w:r></w:del></w:p>
	</w:body></w:document>`
	html, _ := DOCX(buildDocx(t, doc, "", nil))
	if strings.Contains(html, "删掉的") {
		t.Fatalf("deleted revision leaked into preview: %s", html)
	}
	if !strings.Contains(html, "保留") {
		t.Fatalf("visible text missing: %s", html)
	}
}

func TestXLSXRenderTable(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("xl/sharedStrings.xml")
	w.Write([]byte(`<sst><si><t>甲</t></si><si><t>乙</t></si></sst>`))
	w, _ = zw.Create("xl/worksheets/sheet1.xml")
	w.Write([]byte(`<worksheet><sheetData>
		<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>
	</sheetData></worksheet>`))
	zw.Close()

	html, err := XLSX(buf.Bytes())
	if err != nil {
		t.Fatalf("XLSX: %v", err)
	}
	if !strings.Contains(html, "<td>甲</td>") || !strings.Contains(html, "<td>乙</td>") {
		t.Fatalf("cells missing: %s", html)
	}
}

func TestPPTXRendersSlides(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("ppt/slides/slide2.xml")
	w.Write([]byte(`<p:sld xmlns:a="a"><a:p><a:r><a:t>第二页</a:t></a:r></a:p></p:sld>`))
	w, _ = zw.Create("ppt/slides/slide1.xml")
	w.Write([]byte(`<p:sld xmlns:a="a"><a:p><a:r><a:t>封面</a:t></a:r></a:p></p:sld>`))
	zw.Close()

	html, err := PPTX(buf.Bytes())
	if err != nil {
		t.Fatalf("PPTX: %v", err)
	}
	if strings.Index(html, "封面") > strings.Index(html, "第二页") {
		t.Fatalf("slides out of order: %s", html)
	}
	if !strings.Contains(html, "第 1 页") || !strings.Contains(html, "第 2 页") {
		t.Fatalf("page labels missing: %s", html)
	}
}
