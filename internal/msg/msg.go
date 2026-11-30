// Package msg 负责版本提交信息的编码与解析。
//
// 提交信息是唯一跨会话、跨机器、跨仓库都存在的元数据载体（没有服务端，
// 也就没有元数据库），因此格式必须稳定、可解析、且人可读。
package msg

import (
	"errors"
	"strings"
)

// ErrNotDocvault 表示这条提交不是本工具生成的，应当跳过。
var ErrNotDocvault = errors.New("not a docvault commit message")

const sep = "---"

// Doc 描述一次提交里被存档的一个文件。
type Doc struct {
	Path string
	ID   string // 稳定标识，跨分片仓不变
	Hash string // 内容 hash 前 8 位，用于人工对比
}

// Commit 是一条完整的版本记录。
type Commit struct {
	Note        string // 版本说明，首行即主体，业务语言
	Source      string // auto / manual / restore / import / merge / migrate
	Repo        string // 分片仓名，例如 docs-011
	CarriedFrom string // 承接提交的来源，形如 docs-010@abc1234
	Docs        []Doc
}

// Format 把提交结构编码成提交信息。
func Format(c Commit) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(c.Note, "\n"))
	b.WriteString("\n\n")
	b.WriteString(sep)
	b.WriteString("\n")
	for _, d := range c.Docs {
		b.WriteString("doc: " + oneLine(d.Path) + "\n")
		b.WriteString("doc_id: " + oneLine(d.ID) + "\n")
		b.WriteString("hash: " + oneLine(d.Hash) + "\n")
	}
	b.WriteString("source: " + oneLine(c.Source) + "\n")
	b.WriteString("repo: " + oneLine(c.Repo) + "\n")
	if c.CarriedFrom != "" {
		b.WriteString("carried_from: " + oneLine(c.CarriedFrom) + "\n")
	}
	return b.String()
}

// Parse 解析提交信息；非本工具生成的信息返回 ErrNotDocvault。
func Parse(s string) (Commit, error) {
	head, body, ok := split(s)
	if !ok {
		return Commit{}, ErrNotDocvault
	}

	c := Commit{Note: head}
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ": ")
		if !ok {
			continue
		}
		switch k {
		case "doc":
			c.Docs = append(c.Docs, Doc{Path: v})
		case "doc_id":
			c.lastDoc().ID = v
		case "hash":
			c.lastDoc().Hash = v
		case "source":
			c.Source = v
		case "repo":
			c.Repo = v
		case "carried_from":
			c.CarriedFrom = v
		}
	}
	if len(c.Docs) == 0 {
		return Commit{}, ErrNotDocvault
	}
	return c, nil
}

func (c *Commit) lastDoc() *Doc {
	if len(c.Docs) == 0 {
		c.Docs = append(c.Docs, Doc{})
	}
	return &c.Docs[len(c.Docs)-1]
}

// split 把信息切成「说明」与「元数据体」两段。
func split(s string) (head, body string, ok bool) {
	if rest, found := strings.CutPrefix(s, sep+"\n"); found {
		return "", rest, true
	}
	i := strings.Index(s, "\n"+sep+"\n")
	if i < 0 {
		return "", "", false
	}
	return strings.TrimSuffix(strings.TrimSuffix(s[:i], "\n"), "\r"), s[i+len(sep)+2:], true
}

// oneLine 去掉换行，避免一个字段破坏整条信息的结构。
func oneLine(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}
