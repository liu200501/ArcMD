// Copyright (c) 2025-2026 yetone (MIT License, adapted from github.com/yetone/alma)
// Copyright (c) 2026 ArcMD contributors

package acp

// AuthMethodOption describes a selectable authentication method for an ACP preset.
type AuthMethodOption struct {
	ID          string
	Name        string
	Description string
}

// Preset describes a built-in ACP coding agent preset aligned with Alma.
type Preset struct {
	ID          string
	Name        string
	Description string
	Command     string
	DefaultArgs []string
	PackageName string
	BinName     string
	NpxVersion  string
	InstallHint string
	// KeyEnvVar names an optional environment variable when the user supplies
	// an API key directly on the ACP preset instead of relying on CLI login.
	KeyEnvVar   string
	LoginHint   string
	AuthMethods []AuthMethodOption
}

// Preset IDs.
const (
	PresetClaudeCode      = "claude-code-acp"
	PresetCodex           = "codex-acp"
	PresetGemini          = "gemini-acp"
	PresetAntigravity     = "antigravity-acp"
	PresetCursor          = "cursor-acp"
	PresetDeepSeekHarness = "deepseek-harness-acp"
	PresetCommandCode     = "command-code-acp"
	PresetPi              = "pi-acp"
	PresetCustom          = "custom"
)

// CodexAcpPackage is the maintained Codex ACP adapter package.
const (
	CodexAcpPackage       = "@agentclientprotocol/codex-acp"
	LegacyCodexAcpPackage = "@zed-industries/codex-acp"
)

// Presets lists all 8 built-in ACP presets followed by Custom, matching Alma's
// ACP agent matrix.
var Presets = []Preset{
	{
		ID:          PresetClaudeCode,
		Name:        "Claude Code",
		Description: "复用本机 Claude Code 登录态或环境变量，支持子任务与权限审批",
		Command:     "claude-code-acp",
		DefaultArgs: nil,
		PackageName: "acp-extension-claude",
		NpxVersion:  "0.54.3",
		BinName:     "acp-extension-claude",
		InstallHint: "npm install -g acp-extension-claude",
		KeyEnvVar:   "ANTHROPIC_API_KEY",
		LoginHint:   "默认复用本机 `claude login` 订阅登录态；也可填写 API Key 覆盖",
	},
	{
		ID:          PresetCodex,
		Name:        "Codex CLI",
		Description: "复用本机 ChatGPT Plus/Pro 登录态或 OpenAI API Key",
		Command:     "codex-acp",
		DefaultArgs: nil,
		PackageName: CodexAcpPackage,
		NpxVersion:  "2.18.0",
		BinName:     "codex-acp",
		InstallHint: "npm install -g @agentclientprotocol/codex-acp",
		KeyEnvVar:   "OPENAI_API_KEY",
		LoginHint:   "默认复用本机 `codex login` (ChatGPT 订阅) 登录态",
		AuthMethods: []AuthMethodOption{
			{ID: "chatgpt", Name: "ChatGPT 账号登录", Description: "使用本机 Codex 已登录的 ChatGPT 订阅额度"},
			{ID: "codex-api-key", Name: "Codex API Key", Description: "使用本机 Codex 配置中的 API Key"},
			{ID: "openai-api-key", Name: "OpenAI API Key", Description: "使用下方填写或环境变量中的 OPENAI_API_KEY"},
		},
	},
	{
		ID:          PresetGemini,
		Name:        "Gemini CLI",
		Description: "复用本机 Google 账号免费/订阅额度或 Gemini API Key",
		Command:     "gemini",
		DefaultArgs: []string{"--experimental-acp"},
		PackageName: "@google/gemini-cli",
		NpxVersion:  "0.74.1",
		BinName:     "gemini",
		InstallHint: "npm install -g @google/gemini-cli",
		KeyEnvVar:   "GEMINI_API_KEY",
		LoginHint:   "首次在终端运行 `gemini` 完成 Google 账号登录即可直接使用",
		AuthMethods: []AuthMethodOption{
			{ID: "google-account", Name: "Google 账号登录", Description: "复用 Gemini CLI 已登录的 Google 账号"},
			{ID: "gemini-api-key", Name: "Gemini API Key", Description: "使用下方填写或环境变量中的 GEMINI_API_KEY"},
		},
	},
	{
		ID:          PresetAntigravity,
		Name:        "Antigravity CLI",
		Description: "通过本机 agy CLI 原生 ACP 模式运行",
		Command:     "agy",
		DefaultArgs: []string{"acp"},
		BinName:     "agy",
		InstallHint: "curl -fsSL https://antigravity.google/cli/install.sh | bash",
		LoginHint:   "安装后在终端运行一次 `agy` 完成登录即可使用",
	},
	{
		ID:          PresetCursor,
		Name:        "Cursor CLI",
		Description: "复用本机 Cursor Agent CLI 登录态或 API Key",
		Command:     "cursor-agent",
		DefaultArgs: []string{"acp"},
		BinName:     "cursor-agent",
		InstallHint: "curl https://cursor.com/install -fsS | bash",
		KeyEnvVar:   "CURSOR_API_KEY",
		LoginHint:   "在终端运行 `cursor-agent login` 登录，或填写 CURSOR_API_KEY",
	},
	{
		ID:          PresetDeepSeekHarness,
		Name:        "DeepSeek Harness",
		Description: "DeepSeek 官方 CLI Harness (`dsh --profile acp`)",
		Command:     "dsh",
		DefaultArgs: []string{"--profile", "acp"},
		PackageName: "@deepseek-ai/dsh",
		NpxVersion:  "0.4.0-rc.1",
		BinName:     "dsh",
		InstallHint: "npm install -g @deepseek-ai/dsh",
		KeyEnvVar:   "DEEPSEEK_API_KEY",
		LoginHint:   "在终端运行 `dsh` 登录或填写 DEEPSEEK_API_KEY",
	},
	{
		ID:          PresetCommandCode,
		Name:        "Command Code",
		Description: "通过 `commandcode acp` 接入本地 Command Code Agent",
		Command:     "commandcode",
		DefaultArgs: []string{"acp"},
		BinName:     "commandcode",
		InstallHint: "npm install -g commandcode",
		KeyEnvVar:   "COMMAND_CODE_API_KEY",
		LoginHint:   "在终端运行 `commandcode login` 登录或填写 COMMAND_CODE_API_KEY",
	},
	{
		ID:          PresetPi,
		Name:        "Pi",
		Description: "通过 `pi-acp` 适配器接入 Pi Agent",
		Command:     "pi-acp",
		DefaultArgs: nil,
		PackageName: "pi-acp",
		NpxVersion:  "0.0.36",
		BinName:     "pi-acp",
		InstallHint: "npm install -g pi-acp",
		LoginHint:   "确保本机已配置好 Pi CLI 环境",
	},
	{
		ID:          PresetCustom,
		Name:        "自定义 ACP",
		Description: "连接任意实现 Agent Client Protocol (stdio JSON-RPC 2.0) 的可执行命令",
	},
}

// PresetOf returns the Preset matching id, falling back to PresetCustom when
// id is "custom" or unknown, and PresetClaudeCode when id is empty.
func PresetOf(id string) Preset {
	if id == "" {
		return Presets[0]
	}
	for _, p := range Presets {
		if p.ID == id {
			return p
		}
	}
	return Presets[len(Presets)-1]
}

// PresetByCommand looks up a built-in preset by its default command token.
func PresetByCommand(cmd string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID != PresetCustom && p.Command == cmd {
			return p, true
		}
	}
	return Preset{}, false
}
