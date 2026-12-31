// Copyright (c) 2025-2026 yetone (MIT License, adapted from github.com/yetone/alma)
// Copyright (c) 2026 ArcMD contributors

package acp

import (
	"fmt"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/agent"
)

// SystemPromptChannel identifies how an ACP agent accepts a host system prompt.
type SystemPromptChannel string

const (
	// SystemPromptNone means the agent advertises no dedicated system-prompt
	// extension, so workspace context is prepended to the first prompt turn.
	SystemPromptNone SystemPromptChannel = ""
	// SystemPromptStandard uses ACP sessionCapabilities.systemPrompt ({mode:"append", content:[...]}).
	SystemPromptStandard SystemPromptChannel = "acp"
	// SystemPromptAgy uses _meta.antigravity.systemPrompt.append.
	SystemPromptAgy SystemPromptChannel = "agy"
	// SystemPromptClaude uses _meta.systemPrompt.append (acp-extension-claude / claude-code-acp).
	SystemPromptClaude SystemPromptChannel = "claude"
)

var claudeMetaAgentNames = map[string]bool{
	"acp-extension-claude":                  true,
	"@zed-industries/claude-code-acp":       true,
	"@zed-industries/claude-agent-acp":      true,
	"@agentclientprotocol/claude-agent-acp": true,
	"claude-code-acp":                       true,
	"claude-agent-acp":                      true,
}

// DetectSystemPromptChannel inspects the initialize response to determine the
// native channel for appending ArcMD's space instructions.
func DetectSystemPromptChannel(initResp map[string]any) SystemPromptChannel {
	caps, _ := initResp["agentCapabilities"].(map[string]any)
	if sc, ok := caps["sessionCapabilities"].(map[string]any); ok {
		if _, has := sc["systemPrompt"].(map[string]any); has {
			return SystemPromptStandard
		}
	}
	if meta, ok := caps["_meta"].(map[string]any); ok {
		if ag, ok := meta["antigravity"].(map[string]any); ok {
			if sp, ok := ag["systemPrompt"].(map[string]any); ok {
				if v, _ := sp["append"].(bool); v {
					return SystemPromptAgy
				}
			}
		}
	}
	if info, ok := initResp["agentInfo"].(map[string]any); ok {
		if name, _ := info["name"].(string); claudeMetaAgentNames[name] {
			return SystemPromptClaude
		}
	}
	return SystemPromptNone
}

// ApplySystemPrompt attaches systemText to session/new or session/resume params
// according to channel. It returns true if attached via protocol fields, or
// false if the caller should include it as a leading context block on the first turn.
func ApplySystemPrompt(params map[string]any, channel SystemPromptChannel, systemText string) bool {
	systemText = strings.TrimSpace(systemText)
	if systemText == "" || params == nil {
		return false
	}
	switch channel {
	case SystemPromptStandard:
		params["systemPrompt"] = map[string]any{
			"mode": "append",
			"content": []any{
				map[string]any{"type": "text", "text": systemText},
			},
		}
		return true
	case SystemPromptAgy:
		meta, _ := params["_meta"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}
		ag, _ := meta["antigravity"].(map[string]any)
		if ag == nil {
			ag = map[string]any{}
		}
		ag["systemPrompt"] = map[string]any{"append": systemText}
		meta["antigravity"] = ag
		params["_meta"] = meta
		return true
	case SystemPromptClaude:
		meta, _ := params["_meta"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}
		meta["systemPrompt"] = map[string]any{"append": systemText}
		params["_meta"] = meta
		return true
	default:
		return false
	}
}

// FormatReplayHistory formats prior conversation turns (excluding the trailing
// current user question) within budgetChars so a fresh ACP session started on
// an existing conversation retains prior context without exceeding window limits.
func FormatReplayHistory(prior []agent.Message, budgetChars int) string {
	if len(prior) == 0 {
		return ""
	}
	if budgetChars <= 0 {
		budgetChars = agent.DefaultContextChars / 2
	}

	type turnLine struct {
		role string
		text string
	}
	var items []turnLine
	for _, m := range prior {
		txt := strings.TrimSpace(m.Text)
		if txt == "" {
			continue
		}
		switch m.Role {
		case agent.User:
			items = append(items, turnLine{role: "User", text: txt})
		case agent.Assistant:
			items = append(items, turnLine{role: "Assistant", text: txt})
		}
	}
	if len(items) == 0 {
		return ""
	}

	// Keep the most recent turns that fit within budgetChars.
	used := 0
	start := len(items)
	for i := len(items) - 1; i >= 0; i-- {
		cost := len(items[i].role) + len(items[i].text) + 16
		if used+cost > budgetChars && start < len(items) {
			break
		}
		if cost > budgetChars {
			// Truncate a single oversized message from its head.
			keep := max(256, budgetChars-used-32)
			if keep < len(items[i].text) {
				items[i].text = "…" + items[i].text[len(items[i].text)-keep:]
			}
			start = i
			break
		}
		used += cost
		start = i
	}

	var b strings.Builder
	b.WriteString("<conversation_history>\n")
	for _, it := range items[start:] {
		fmt.Fprintf(&b, "[%s]\n%s\n\n", it.role, it.text)
	}
	b.WriteString("</conversation_history>")
	return b.String()
}
