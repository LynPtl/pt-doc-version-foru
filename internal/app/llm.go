package app

// 可选模型：默认纯脚本；用户填了 OpenAI 兼容端点才走模型。
//
// Base/Model 放 .docvault/settings.json（非机密），Key 用 DPAPI 单独存。
// 环境变量 DOCVAULT_LLM_BASE/MODEL/KEY 优先，供 IT 预配。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pt-doc-version-foru/internal/cred"
	"pt-doc-version-foru/internal/note"
)

type llmSettings struct {
	Base     string `json:"base"`
	Model    string `json:"model"`
	Disabled bool   `json:"disabled,omitempty"`
}

type appSettings struct {
	LLM llmSettings `json:"llm"`
}

func settingsPath(root string) string {
	return filepath.Join(root, stateDir, "settings.json")
}

func loadSettings(root string) appSettings {
	var s appSettings
	b, err := os.ReadFile(settingsPath(root))
	if err != nil {
		return s
	}
	_ = json.Unmarshal(b, &s)
	return s
}

func (a *App) saveSettings() error {
	b, err := json.MarshalIndent(a.settings, "", "  ")
	if err != nil {
		return err
	}
	p := settingsPath(a.root)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (a *App) keyStore() *cred.Store {
	return cred.OpenNamed(filepath.Join(a.root, stateDir), "llmcred")
}

// llmValues 返回最终生效的配置；环境变量逐项覆盖已保存的值。
func (a *App) llmValues() (base, model, key, source string) {
	base, model = a.settings.LLM.Base, a.settings.LLM.Model
	source = "none"
	if base != "" || model != "" {
		source = "saved"
	}
	if v := os.Getenv("DOCVAULT_LLM_BASE"); v != "" {
		base, source = v, "env"
	}
	if v := os.Getenv("DOCVAULT_LLM_MODEL"); v != "" {
		model, source = v, "env"
	}
	key, _ = a.keyStore().Load()
	if v := os.Getenv("DOCVAULT_LLM_KEY"); v != "" {
		key, source = v, "env"
	}
	return
}

// LLMStatus 是给页面看的、不含密钥的状态。
func (a *App) LLMStatus() map[string]any {
	base, model, key, source := a.llmValues()
	enabled := !a.settings.LLM.Disabled
	return map[string]any{
		"base":       base,
		"model":      model,
		"hasKey":     key != "",
		"source":     source,
		"enabled":    enabled,
		"hasConfig":  base != "" && model != "",
		"configured": base != "" && model != "" && enabled,
	}
}

// SetLLM 保存端点与模型；key 为空表示沿用已保存的 key。
func (a *App) SetLLM(base, model, key string) error {
	base, model, key = strings.TrimSpace(base), strings.TrimSpace(model), strings.TrimSpace(key)
	if (base == "") != (model == "") {
		return errors.New("端点地址和模型名要一起填，或者一起留空")
	}
	if base != "" && !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return errors.New("端点地址要以 http:// 或 https:// 开头")
	}
	disabled := a.settings.LLM.Disabled
	if base == "" {
		disabled = false
	}
	a.settings.LLM = llmSettings{Base: base, Model: model, Disabled: disabled}
	if err := a.saveSettings(); err != nil {
		return err
	}
	if base == "" {
		if err := a.keyStore().Clear(); err != nil {
			return err
		}
	} else if key != "" {
		if err := a.keyStore().Save(key); err != nil && !errors.Is(err, cred.ErrUnsupported) {
			return fmt.Errorf("无法安全保存 API Key: %w", err)
		}
	}
	a.notes = generatorFromSettings(a)
	return nil
}

// SetLLMDisabled 暂停/恢复模型接入；暂停时保留端点与 key，随时可恢复。
func (a *App) SetLLMDisabled(disabled bool) error {
	if !disabled {
		base, model, _, _ := a.llmValues()
		if base == "" || model == "" {
			return errors.New("先在设置里填端点和模型，再启用")
		}
	}
	a.settings.LLM.Disabled = disabled
	if err := a.saveSettings(); err != nil {
		return err
	}
	a.notes = generatorFromSettings(a)
	return nil
}

// TestLLM 用当前生效的配置发一条最小请求。
func (a *App) TestLLM(ctx context.Context) error {
	base, model, key, _ := a.llmValues()
	return a.TestLLMConfig(ctx, base, model, key)
}

// TestLLMConfig 用给定值测试；空值沿用当前配置，key 为空时用已保存的 key。
func (a *App) TestLLMConfig(ctx context.Context, base, model, key string) error {
	curBase, curModel, curKey, _ := a.llmValues()
	base, model, key = strings.TrimSpace(base), strings.TrimSpace(model), strings.TrimSpace(key)
	if base == "" {
		base = curBase
	}
	if model == "" {
		model = curModel
	}
	if key == "" {
		key = curKey
	}
	if base == "" || model == "" {
		return errors.New("还没配置端点和模型")
	}
	o := &note.OpenAI{BaseURL: base, Model: model, Key: key}
	return o.Ping(ctx)
}

func generatorFromSettings(a *App) note.Generator {
	if a.settings.LLM.Disabled {
		return note.Rule{}
	}
	base, model, key, _ := a.llmValues()
	if base == "" || model == "" {
		return note.Rule{}
	}
	return &note.OpenAI{BaseURL: base, Model: model, Key: key}
}
