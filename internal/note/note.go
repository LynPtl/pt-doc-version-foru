// Package note 生成版本说明。
//
// 两条路：Rule 是不依赖模型、永远可用的兜底；OpenAI 兼容接口用于让模型把
// 段落差异写成一句业务话术。说明永远只是"预填"，用户确认后才提交。
package note

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"pt-doc-version-foru/internal/diff"
)

const maxRunes = 40

// FileDiff 是一个文件的段落变更。
type FileDiff struct {
	Path    string
	Changes []diff.Change
}

// Generator 为一批文件生成说明，顺序与输入一致。
type Generator interface {
	Generate(ctx context.Context, files []FileDiff) ([]string, error)
}

// Rule 用计数与片段生成说明，不依赖任何模型。
type Rule struct{}

// Generate 实现 Generator。
func (Rule) Generate(_ context.Context, files []FileDiff) ([]string, error) {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = describe(f.Changes)
	}
	return out, nil
}

func describe(changes []diff.Change) string {
	if len(changes) == 0 {
		return "内容无变化"
	}
	add, del, mod := diff.Summary(changes)

	// 计数放最前面，保证不会被截断；后面再给一个可读的样例。
	sample := ""
	if mod > 0 {
		for _, c := range changes {
			if c.Kind == diff.Modified {
				sample = c.New
				break
			}
		}
	}
	if sample == "" && add > 0 {
		for _, c := range changes {
			if c.Kind == diff.Added {
				sample = c.New
				break
			}
		}
	}
	if sample == "" && del > 0 {
		for _, c := range changes {
			if c.Kind == diff.Removed {
				sample = c.Old
				break
			}
		}
	}

	var parts []string
	if mod > 0 {
		parts = append(parts, fmt.Sprintf("改 %d 段", mod))
	}
	if add > 0 {
		parts = append(parts, fmt.Sprintf("增 %d 段", add))
	}
	if del > 0 {
		parts = append(parts, fmt.Sprintf("删 %d 段", del))
	}
	head := strings.Join(parts, "、")
	sample = sampleText(sample)
	if sample == "" {
		return head
	}
	budget := maxRunes - utf8.RuneCountInString(head) - 1 // 分隔符「；」
	if budget < 6 {
		return head
	}
	return head + "；" + clipRunes(sample, budget)
}

// sampleText 只留一行、去掉句末标点，避免出现「……。」这种读起来别扭的结尾。
func sampleText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimSpace(s)
	s = stripOrdinal(s)
	s = strings.TrimRight(s, "。；;，,、!?！？")
	return s
}

// stripOrdinal 去掉「一、」「1. 」这类段首编号，样例更像一句话。
func stripOrdinal(s string) string {
	if i := strings.Index(s, "、"); i > 0 && i <= 3 {
		head, ok := s[:i], true
		for _, r := range head {
			if !strings.ContainsRune("一二三四五六七八九十百", r) {
				ok = false
				break
			}
		}
		if ok {
			return strings.TrimSpace(s[i+len("、"):])
		}
	}
	if i := strings.Index(s, ". "); i > 0 && i <= 3 {
		head, ok := s[:i], true
		for _, r := range head {
			if r < '0' || r > '9' {
				ok = false
				break
			}
		}
		if ok {
			return strings.TrimSpace(s[i+2:])
		}
	}
	return s
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return "…"
	}
	return string(r[:n-1]) + "…"
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return string(r[:maxRunes-1]) + "…"
}

// OpenAI 是 OpenAI 兼容的对话接口客户端。
type OpenAI struct {
	BaseURL string
	Key     string
	Model   string
	HTTP    *http.Client
}

type chatRequest struct {
	Model       string    `json:"model"`
	Temperature float64   `json:"temperature"`
	Messages    []message `json:"messages"`
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

const systemPrompt = `你在为一份办公文档写版本说明。
输入是段落级差异。请为每个文件写一条说明，要求：
1. 一句话，不超过 40 个汉字；
2. 用业务语言，不出现文件名、段落编号、行号、diff 等字样；
3. 只输出 JSON 字符串数组，顺序与输入一致，不要任何解释。`

// Ping 发一条最小请求，确认端点、模型和 key 可用。
func (o *OpenAI) Ping(ctx context.Context) error {
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 20 * time.Second}
	}
	body, err := json.Marshal(chatRequest{
		Model:       o.Model,
		Temperature: 0,
		Messages:    []message{{Role: "user", Content: "回复 OK"}},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(o.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if o.Key != "" {
		req.Header.Set("Authorization", "Bearer "+o.Key)
	}
	resp, err := o.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("连不上：%w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("模型返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var cr chatResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return fmt.Errorf("响应不是 OpenAI 兼容格式: %w", err)
	}
	if len(cr.Choices) == 0 {
		return errors.New("模型没有返回内容")
	}
	return nil
}

// Generate 调用模型生成说明。
func (o *OpenAI) Generate(ctx context.Context, files []FileDiff) ([]string, error) {
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	payload := make([]map[string]any, 0, len(files))
	for _, f := range files {
		cs := make([]map[string]any, 0, len(f.Changes))
		for _, c := range f.Changes {
			cs = append(cs, map[string]any{"kind": string(c.Kind), "old": c.Old, "new": c.New})
		}
		payload = append(payload, map[string]any{"file": f.Path, "changes": cs})
	}
	userJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	body, err := json.Marshal(chatRequest{
		Model:       o.Model,
		Temperature: 0.2,
		Messages: []message{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: string(userJSON)},
		},
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(o.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if o.Key != "" {
		req.Header.Set("Authorization", "Bearer "+o.Key)
	}

	resp, err := o.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用模型失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("模型返回 %d: %s", resp.StatusCode, string(raw))
	}

	var cr chatResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return nil, fmt.Errorf("解析模型响应失败: %w", err)
	}
	if len(cr.Choices) == 0 {
		return nil, errors.New("模型没有返回内容")
	}
	content := stripFence(cr.Choices[0].Message.Content)

	var notes []string
	if err := json.Unmarshal([]byte(content), &notes); err != nil {
		return nil, fmt.Errorf("模型输出不是字符串数组: %w", err)
	}
	if len(notes) != len(files) {
		return nil, fmt.Errorf("模型返回 %d 条说明，应为 %d 条", len(notes), len(files))
	}
	for i := range notes {
		notes[i] = clip(notes[i])
	}
	return notes, nil
}

func stripFence(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	if i := strings.Index(s, "\n"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	return strings.TrimSpace(s)
}
