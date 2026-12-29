# 待办

> 规则：完成一项就把 `- [ ]` 改成 `- [x]`，并在后面补一句完成说明。

## 折叠三角常驻（所有可折叠块）

- [x] 所有可折叠块的左侧折叠三角常驻，样式为 22×22 圆角淡色底 + 居中 16×16 实心三角；展开 ▼、折叠 ▶；悬停时底块加深、三角变亮；打印时不画。覆盖 H1–H6 标题、带子项的列表项、折叠块（toggle 的槽位也统一为 22×22）。
- [x] 标题左侧折叠三角常驻，取代原先「悬停才出现」的 H1–H6 徽标；不可折叠的标题仍显示 H 徽标。
- [x] 折叠态标题末尾的「…」保持不变，与左侧常驻三角并存。
- [x] 代码块不加左侧三角：折叠仍在卡片头部（`codeFoldButton` / 双击头部），保持现状。
- [x] 改写 `internal/editor/heading_badge_test.go` 为「常驻三角」语义（`TestHeadingFoldTriangleAlwaysVisible`），并新增 `deepseek_ui_test.go` 等测试。
- [x] 提交并推送当前分支与 `main`，手动触发测试 workflow 验证（runner 上全量测试通过）。

## 链接悬停预览修复

- [x] 网络链接：`updatePointer` 不再因 `hoveredLink` 跳过 `linkAtPoint`，`linkURL` 与工具条并存，预览窗格叠加显示。
- [x] 本地路径：`loadLinkPreviewData` 用 `editor.LocalFilePathLink` 识别 `file:///C:/...` 链接，`localPreviewPath` 把 `/C:/...` 规范成 `C:/...`。
- [x] 找到真正让两种链接都不出卡片的根因：`linkPreviewView` 在卡片未显示时提前 return，`modelView` 从未注册；改为始终注册、由 `previewKey` 驱动重绘。新增 `internal/app/linkpreview_ui_test.go` 验证卡片真的画出来、移开即消失。
- [x] 本地只 `gofmt`，不跑编译/测试；提交并推送当前分支与 `main`，手动触发测试 workflow 在 runner 上验证。

## 7. DeepSeek 代码块改为图标入口

- [x] `/` 菜单第一档快捷区新增同风格 DeepSeek 图标（`deepseek-code`），点击插入 DeepSeek 代码块；快捷区改为 2×7（13 个图标），按钮宽 32。
- [x] `d``` ` 继续作为文件层标记保留，旧文档兼容、往返不丢 DeepSeek 属性。
- [x] 「独有改动」新增「新建代码块的默认风格」：原生代码块 / DeepSeek 代码块；`prefs.DefaultCodeDeepSeek` → `editor.Options.DefaultCodeDeepSeek` → `Engine.DefaultCodeDeepSeek`，只影响新建（含输入 ``` 回车、`/` 菜单的「代码块」）。
- [x] 自动检测语言（`internal/editor/langdetect.go` 的 `guessCodeLanguage` / `autoDetectCodeLanguage`）：语言为空时按内容识别 Go/Python/JS/TS/Rust/C/C++/Java/C#/SQL/YAML/HTML/CSS/Shell/PowerShell 等；插入后 + 粘贴后触发，不覆盖用户已设语言。
- [x] 代码块头部布局：`<语言> | <代码块名称>`，语言 pill 与名称盒之间加一条竖线（`codeNameSeparatorRect` / `codeNameStartX`）。
- [x] 代码块名称 pill 点击改名（复用 `openCodeNameEditor` / `CodeName`），拖拽调宽复用 `codeNameResizeHandleRect`；原生块与 DeepSeek 块一致。
- [x] 双击代码块头部折叠/展开（已有 `handleCodeCardPointer` 的 `clicks >= 2`），新增 DeepSeek 卡片用例覆盖。
- [x] DeepSeek 代码块支持拖拽调整框高度（复用 `codeResizeEdgeRect` / `CodeHeight`），新增用例覆盖。
- [x] 本地只 `gofmt`，提交并推送当前分支与 `main`，手动触发测试 workflow。

## 已确认决策（DeepSeek 代码块）

1. `d``` ` 继续作为文件层标记保留（旧文档兼容、往返不丢 DeepSeek 属性），只是用户不再手打。
2. 「独有改动」里的设置是**新建块的默认风格**（原生 / DeepSeek），不改已有块。
3. 自动检测语言的时机：插入后 + 粘贴后。

## 附带修复

- [x] `update.ReleaseNotesRange`：再发布版本（如 `2.2.1-re1`）在 CHANGELOG 中排在最终版 `2.2.1` 之前，按语义化版本却低于它；现在范围会包含同核心版本的最终版，并保持 CHANGELOG 的顺序（新增 `TestReleaseNotesRangeReRelease`）。这是此前 `TestUpdatedCardMultiVersionRangeAndSwitcher` 失败的原因。

## 参考位置

- 快捷区与插入项：`internal/editor/menus.go`（`insertions` / `slashQuickRefs`）。
- DeepSeek 块模型与往返：`internal/document/model.go`（`Block.DeepSeek`）、`internal/editor/markdown.go`、`internal/editor/markdown_roundtrip.go`。
- 卡片绘制与高度拖拽：`internal/editor/codecard.go`、`internal/editor/coderesize.go`、`internal/editor/compact.go`。
- 链接预览数据/绘制：`internal/app/linkpreview.go`。
- 编辑器悬停上报：`internal/editor/view.go` 的 `updatePointer` 与 `internal/editor/weblink_ui.go` 的 `webAt`。
- 本地路径判定：`internal/editor/locallink.go`。
- 折叠三角绘制：`internal/editor/view.go` 的 `paint` 内 foldButtons 循环。
