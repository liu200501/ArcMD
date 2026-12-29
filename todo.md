# 待办

> 规则：完成一项就把 `- [ ]` 改成 `- [x]`，并在后面补一句完成说明。

## 折叠三角常驻（所有可折叠块）

参照：列表项现在在「已折叠」或「悬停」时会显示三角，用户要求把这条逻辑推广成所有可折叠块都常驻。

- [ ] 所有可折叠块的左侧折叠三角常驻（不依赖悬停，也不依赖已折叠），**样式按截图里列表项那种**：22×22 圆角方块底（淡色，`t.Text.Alpha(.07)` / 圆角 `marginBtnRadius`）+ 居中 16×16 实心三角；展开 ▼、折叠 ▶，点击切换；悬停时底块加深、三角变亮（`t.Text`）；打印时不画。覆盖：H1–H6 标题、带子项的列表项、折叠块（toggle 目前是满格 22 三角、无底块，需统一成这种带底块的样式）。
- [ ] 标题左侧的折叠三角常驻后，取代原先「悬停才出现」的 H1–H6 徽标位置；不可折叠的标题仍显示 H 徽标。
- [ ] 折叠态标题末尾的「…」保持不变，与左侧常驻三角并存。
- [ ] 代码块是否也要左侧常驻三角待定：它的折叠目前由卡片头部负责（`codeFoldedBadgeRect` / 头部按钮），不在 margin 折叠按钮范围内；若要统一需额外设计。
- [ ] 改写 `internal/editor/heading_badge_test.go` 的相关断言为「常驻三角」语义，本地只跑 `gofmt`。
- [ ] 提交并推送当前分支与 `main`，手动触发测试 workflow 验证。

## 链接悬停预览修复

现象：网络链接悬停时只有旧「链接工具条」（地址/复制/编辑/链接视图），没有预览窗格；本地路径（蓝色链接，粘贴自动转的那种 `C:\...\xxx.png`）也完全没有卡片。

- [ ] 网络链接：`internal/editor/view.go` 的 `updatePointer` 里 `hoveredLink := web.id != ""` 后跳过了 `linkAtPoint`，导致 `linkURL` 永远为空、`OnLinkHover` 不触发。修法：把 `linkURL` 的计算从 `!hoveredLink` 判断里移出来，`hoveredLink` 只留给光标形状和工具条。**要求：工具条保留，预览窗格在工具条之上/旁边再叠加显示，两者并存。**
- [ ] 本地路径归一化：`localPreviewPath` 把 `file:///C:/...` 的 `u.Path` 取成 `/C:/...`，Windows 上 `filepath.IsAbs` 判 false，被拼到文档目录后面 →「找不到这个文件」。修法：把 `/C:/...` 规范成 `C:\...`（复用 `editor.LocalFilePathLink` 规则）。
- [ ] 本地路径完全不出现卡片：在 runner 上补真实 UI 级测试定位断点（`updatePointer` → `linkAtPoint` 是否命中 `file:///C:/...` → `onLinkHover` 是否被调用 → 卡片是否绘制），测出断在哪再修。现有 `linkpreview_test.go` 只测了数据层。
- [ ] 本地只 `gofmt`，不跑编译/测试；提交并推送当前分支与 `main`，手动触发测试 workflow（`gh workflow run test.yml --ref main -R liu200501/ArcMD`）在 runner 上验证。

## 7. DeepSeek 代码块改为图标入口

- [ ] 第一档快捷区（`slashQuickRefs` 现有 12 个图标：H1–H5、有序、无序、任务、代码、引用、高亮、分隔线）新增一个同风格 DeepSeek 图标；点它插入 DeepSeek 网页端代码块，不再要求用户手打 `d``` `。
- [ ] `d``` ` 继续作为**文件层标记**保留（已确认）：旧文档兼容、Markdown 往返不丢 DeepSeek 属性；只是用户不再手打，由工具栏/设置生成。
- [ ] 「独有改动」新增设置：输入 ``` **新建块时默认风格**是「原生代码块」还是「DeepSeek 代码块」（已确认：只影响新建，不改已有块；prefs 新字段 + 设置页开关 + 各插入路径生效）。
- [ ] DeepSeek 代码块自动检测语言：语言为空时按内容启发式识别（Go/Py/JS/TS/C/C++/C#/Java/Rust/JSON/HTML/CSS/Shell/SQL/YAML/PowerShell 等），用户手动设置过的语言不覆盖；触发时机：**插入后 + 粘贴后**（已确认）。
- [ ] 代码块头部布局统一为：`<语言> | <代码块名称> … 复制按钮`，语言与名称之间加一条竖线分隔符（语言标签仍点击选语言；名称 pill 是那个可拖拽调整宽度的）。
- [ ] 代码块名称 pill 点击即可改名（对应 feedback.json 标注 1 的 `bash | 名称` 段，不是语言标签）；改名复用现有 `openCodeNameEditor` / `CodeName`，拖拽宽度复用 `codeNameResizeHandleRect`，原生块与 DeepSeek 块、展开与折叠态都要一致。
- [ ] 双击代码块头部折叠/展开代码块（对应 feedback.json 标注 2）。
- [ ] DeepSeek 代码块支持拖拽调整框高度（复用现有 `codeResizeEdgeRect` / `CodeHeight`；确认 DeepSeek 卡片是否缺底部把手）。
- [ ] 本地只 `gofmt`，提交并推送当前分支与 `main`，手动触发测试 workflow。

## 已确认决策（DeepSeek 代码块）

1. `d``` ` 继续作为文件层标记保留（旧文档兼容、往返不丢 DeepSeek 属性），只是用户不再手打。
2. 「独有改动」里的设置是**新建块的默认风格**（原生 / DeepSeek），不改已有块。
3. 自动检测语言的时机：插入后 + 粘贴后。

## 参考位置

- 快捷区与插入项：`internal/editor/menus.go`（`insertions` / `slashQuickRefs`，约 57–121 行）。
- DeepSeek 块模型与往返：`internal/document/model.go`（`Block.DeepSeek`）、`internal/editor/markdown.go`、`internal/editor/markdown_roundtrip.go`（`guardDeepSeekFences`）。
- 卡片绘制与高度拖拽：`internal/editor/codecard.go`、`internal/editor/coderesize.go`、`internal/editor/compact.go`。

- 链接预览数据/绘制：`internal/app/linkpreview.go`（`onLinkHover` / `updateLinkPreview` / `paintLinkPreviewCard` / `localPreviewPath`）。
- 编辑器悬停上报：`internal/editor/view.go` 的 `updatePointer`（约 1784–1810 行）与 `webAt`（`internal/editor/weblink_ui.go`）。
- 本地路径判定：`internal/editor/locallink.go`（`LocalFilePathLink`）。
- 绘制标题徽标与三角：`internal/editor/view.go`（`paintHoverControls`，约 4195–4258 行）。
- 生成折叠按钮：`internal/editor/view.go`（`foldButtons` 生成处，约 3037–3070 行）。
- 列表可折叠判定：`internal/document/fold.go`（`CanFold` / `FoldableBlocks`）。