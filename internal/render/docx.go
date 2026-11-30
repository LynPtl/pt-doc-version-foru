package render

// docx 渲染器：直接读 word/document.xml 的 token 流，产出带样式的 HTML。
//
// 不追求像素级还原（那需要 Office 的排版引擎），但保留文员一眼能认出来的东西：
// 标题层级、加粗/斜体/下划线/删除线、字号、颜色、对齐、列表、表格、图片、
// 超链接、分页符。修订痕迹按"接受所有修订"处理。

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type rel struct {
	target   string
	external bool
}

type docxCtx struct {
	zr   *zip.Reader
	rels map[string]rel
	buf  bytes.Buffer

	// 段落状态
	inPara      bool
	paraBuf     strings.Builder
	paraStyle   string
	paraAlign   string
	paraIsList  bool
	paraListLvl int

	// 文本运行状态
	inRun     bool
	runBuf    strings.Builder
	bold      bool
	italic    bool
	underline bool
	strike    bool
	color     string
	size      string

	// 结构状态
	inTable   bool
	inRow     bool
	inCell    bool
	inDel     bool
	inIns     bool
	cellBuf   strings.Builder
	rowCells  []string
	tableRows []string

	imgBytes   int
	skippedImg int
}

// DOCX 渲染 docx 为 HTML 片段。
func DOCX(b []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", fmt.Errorf("不是有效的 docx: %w", err)
	}
	ctx := &docxCtx{zr: zr, rels: map[string]rel{}}
	if err := ctx.loadRels(); err != nil {
		return "", err
	}

	doc, err := findZip(zr, "word/document.xml")
	if err != nil {
		return "", err
	}
	rc, err := doc.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		ctx.token(dec, tok)
	}
	ctx.flushPara()
	return ctx.buf.String(), nil
}

func (c *docxCtx) loadRels() error {
	f, err := findZip(c.zr, "word/_rels/document.xml.rels")
	if err != nil {
		return nil // 没有关系文件也可以渲染文本
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	raw, err := io.ReadAll(rc)
	if err != nil {
		return err
	}

	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Relationship" {
			continue
		}
		var id, target, mode string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "Id":
				id = a.Value
			case "Target":
				target = a.Value
			case "TargetMode":
				mode = a.Value
			}
		}
		c.rels[id] = rel{target: target, external: strings.EqualFold(mode, "External")}
	}
	return nil
}

func findZip(zr *zip.Reader, name string) (*zip.File, error) {
	for _, f := range zr.File {
		if f.Name == name {
			return f, nil
		}
	}
	return nil, fmt.Errorf("文档缺少 %s", name)
}

func (c *docxCtx) token(dec *xml.Decoder, tok xml.Token) {
	switch t := tok.(type) {
	case xml.StartElement:
		c.start(dec, t)
	case xml.EndElement:
		c.end(t)
	case xml.CharData:
		c.chardata(string(t))
	}
}

func (c *docxCtx) start(dec *xml.Decoder, se xml.StartElement) {
	switch se.Name.Local {
	case "p":
		c.flushPara()
		c.inPara = true
		c.paraStyle = ""
		c.paraAlign = ""
		c.paraIsList = false
		c.paraListLvl = 0
		c.paraBuf.Reset()
	case "pPr":
		// 子元素在下面处理
	case "pStyle":
		c.paraStyle = attr(se, "val")
	case "jc":
		c.paraAlign = attr(se, "val")
	case "numPr":
		c.paraIsList = true
	case "ilvl":
		if n, err := strconv.Atoi(attr(se, "val")); err == nil {
			c.paraListLvl = n
		}
	case "r":
		c.inRun = true
		c.runBuf.Reset()
		c.resetRun()
	case "b":
		c.bold = !isOff(se)
	case "i":
		c.italic = !isOff(se)
	case "u":
		c.underline = attr(se, "val") != "none"
	case "strike":
		c.strike = !isOff(se)
	case "color":
		c.color = attr(se, "val")
	case "sz":
		c.size = attr(se, "val")
	case "t":
		var s string
		if err := dec.DecodeElement(&s, &se); err != nil {
			return
		}
		if c.inDel {
			return
		}
		c.chardata(s)
	case "br":
		if attr(se, "type") == "page" {
			c.flushPara()
			c.buf.WriteString(`<hr class="doc-pagebreak">`)
			return
		}
		c.charOut(`<br>`)
	case "tab":
		c.charOut(`<span class="doc-tab"></span>`)
	case "del":
		c.inDel = true
	case "ins":
		c.inIns = true
	case "blip":
		c.emitImage(attr(se, "embed"))
	case "tbl":
		c.flushPara()
		c.inTable = true
		c.tableRows = nil
	case "tr":
		c.inRow = true
		c.rowCells = nil
	case "tc":
		c.inCell = true
		c.cellBuf.Reset()
	case "hyperlink":
		id := attr(se, "id")
		if r, ok := c.rels[id]; ok && r.external {
			c.charOut(`<a href="` + Escape(r.target) + `" target="_blank" rel="noopener">`)
		}
	}
}

func (c *docxCtx) end(ee xml.EndElement) {
	switch ee.Name.Local {
	case "p":
		c.flushPara()
	case "r":
		c.flushRun()
	case "del":
		c.inDel = false
	case "ins":
		c.inIns = false
	case "hyperlink":
		c.charOut(`</a>`)
	case "tc":
		c.inCell = false
		c.rowCells = append(c.rowCells, c.cellBuf.String())
	case "tr":
		c.inRow = false
		c.tableRows = append(c.tableRows, strings.Join(c.rowCells, "\x00"))
	case "tbl":
		c.inTable = false
		c.flushTable()
	}
}

func (c *docxCtx) chardata(s string) {
	if c.inDel {
		return
	}
	c.charOut(Escape(s))
}

func (c *docxCtx) charOut(s string) {
	if c.inRun {
		c.runBuf.WriteString(s)
		return
	}
	if c.inPara {
		c.paraBuf.WriteString(s)
		return
	}
	if c.inCell {
		c.cellBuf.WriteString(s)
		return
	}
	c.buf.WriteString(s)
}

func (c *docxCtx) flushRun() {
	if !c.inRun {
		return
	}
	c.inRun = false
	text := c.runBuf.String()
	if text == "" {
		return
	}

	var styles []string
	if c.bold {
		styles = append(styles, "font-weight:600")
	}
	if c.italic {
		styles = append(styles, "font-style:italic")
	}
	if c.underline {
		styles = append(styles, "text-decoration:underline")
	}
	if c.strike {
		styles = append(styles, "text-decoration:line-through")
	}
	if c.color != "" && c.color != "auto" && c.color != "000000" {
		styles = append(styles, "color:#"+c.color)
	}
	if c.size != "" {
		if n, err := strconv.Atoi(c.size); err == nil {
			styles = append(styles, fmt.Sprintf("font-size:%.1fpt", float64(n)/2))
		}
	}

	if len(styles) == 0 {
		c.charOut(text)
		return
	}
	c.charOut(`<span style="` + strings.Join(styles, ";") + `">` + text + `</span>`)
}

func (c *docxCtx) flushPara() {
	if !c.inPara {
		return
	}
	c.inPara = false
	content := c.paraBuf.String()
	c.paraBuf.Reset()
	if strings.TrimSpace(stripTags(content)) == "" && !strings.Contains(content, "<img") {
		return
	}

	tag := "p"
	switch headingLevel(c.paraStyle) {
	case 1:
		tag = "h1"
	case 2:
		tag = "h2"
	case 3:
		tag = "h3"
	case 4:
		tag = "h4"
	}

	style := ""
	if c.paraAlign != "" {
		align := map[string]string{"center": "center", "right": "right", "both": "justify", "left": "left"}[c.paraAlign]
		if align != "" {
			style = ` style="text-align:` + align + `"`
		}
	}

	if c.paraIsList {
		c.emit(`<div class="doc-li" style="margin-left:` + strconv.Itoa(16+c.paraListLvl*18) + `px">` + content + `</div>`)
		return
	}
	c.emit("<" + tag + style + ">" + content + "</" + tag + ">")
}

func (c *docxCtx) flushTable() {
	if len(c.tableRows) == 0 {
		return
	}
	var b strings.Builder
	b.WriteString(`<table class="doc-table">`)
	for i, row := range c.tableRows {
		tag := "td"
		if i == 0 {
			tag = "th"
		}
		b.WriteString("<tr>")
		for _, cell := range strings.Split(row, "\x00") {
			b.WriteString("<" + tag + ">" + cell + "</" + tag + ">")
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</table>")
	c.emit(b.String())
}

func (c *docxCtx) emit(s string) {
	if c.inCell {
		c.cellBuf.WriteString(s)
		return
	}
	c.buf.WriteString(s)
}

func (c *docxCtx) resetRun() {
	c.bold, c.italic, c.underline, c.strike = false, false, false, false
	c.color, c.size = "", ""
}

// emitImage 把 word/media 里的图片内联成 data URI。
func (c *docxCtx) emitImage(rid string) {
	r, ok := c.rels[rid]
	if !ok {
		return
	}
	name := "word/" + r.target
	f, err := findZip(c.zr, name)
	if err != nil {
		return
	}
	if f.UncompressedSize64 > 4<<20 || c.imgBytes > 8<<20 {
		c.skippedImg++
		c.charOut(`<span class="doc-img-note">（图片过大，已省略；可下载原文件查看）</span>`)
		return
	}
	rc, err := f.Open()
	if err != nil {
		return
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return
	}
	c.imgBytes += len(data)
	mime := mimeByExt(r.target)
	c.charOut(`<img class="doc-img" src="data:` + mime + `;base64,` + base64.StdEncoding.EncodeToString(data) + `" alt="图片">`)
}

func mimeByExt(name string) string {
	switch strings.ToLower(filepathExt(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".svg":
		return "image/svg+xml"
	case ".emf", ".wmf":
		return "image/emf"
	default:
		return "application/octet-stream"
	}
}

func filepathExt(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i:]
	}
	return ""
}

func attr(se xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func isOff(se xml.StartElement) bool {
	v := attr(se, "val")
	return v == "0" || v == "false"
}

func headingLevel(style string) int {
	s := strings.ToLower(style)
	if n := strings.IndexAny(s, "0123456789"); n >= 0 && (strings.Contains(s, "heading") || strings.Contains(s, "标题")) {
		if v, err := strconv.Atoi(string(s[n])); err == nil {
			return v
		}
	}
	return 0
}

// stripTags 用于判断空段落（只需粗略）。
func stripTags(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}
