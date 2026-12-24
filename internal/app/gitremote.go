package app

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const gitRemoteTimeout = 30 * time.Second

type gitRemoteModalState struct {
	open        bool
	spaceID     string
	remoteName  string
	url         string
	authType    spacegit.AuthType
	username    string
	token       string
	sshKeyPath  string
	sshPass     string
	authorName  string
	authorEmail string
	testing     bool
	testMsg     string
	testOK      bool
	cancelTest  context.CancelFunc
}

func (rm *gitRemoteModalState) stopTest() {
	if rm.cancelTest != nil {
		rm.cancelTest()
		rm.cancelTest = nil
	}
	rm.testing = false
}

func (a *App) gitSecrets() prefs.Secrets {
	return prefs.Secrets{Dir: filepath.Join(a.cfg.ConfigDir, "credentials")}
}

func gitSecretKey(spaceID, kind string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, spaceID)
	return "git-" + clean + "-" + kind
}

func (a *App) loadGitRemoteConfig(sp *space.Space) spacegit.RemoteConfig {
	cfg := spacegit.RemoteConfig{Name: "origin"}
	if sp == nil || sp.Root == "" {
		return cfg
	}
	if name, url, err := spacegit.GetRemote(sp.Root); err == nil {
		if name != "" {
			cfg.Name = name
		}
		cfg.URL = url
	}
	sec := a.gitSecrets()
	if raw, err := sec.Get(gitSecretKey(sp.ID, "remote-url")); err == nil && cfg.URL == "" {
		cfg.URL = strings.TrimSpace(string(raw))
	}
	if raw, err := sec.Get(gitSecretKey(sp.ID, "auth")); err == nil {
		switch strings.TrimSpace(string(raw)) {
		case "https":
			cfg.AuthType = spacegit.AuthHTTPSToken
		case "ssh":
			cfg.AuthType = spacegit.AuthSSHKey
		}
	}
	if raw, err := sec.Get(gitSecretKey(sp.ID, "user")); err == nil {
		cfg.Username = strings.TrimSpace(string(raw))
	}
	if raw, err := sec.Get(gitSecretKey(sp.ID, "token")); err == nil {
		cfg.Token = string(raw)
	}
	if raw, err := sec.Get(gitSecretKey(sp.ID, "ssh-path")); err == nil {
		cfg.SSHKeyPath = strings.TrimSpace(string(raw))
	}
	if raw, err := sec.Get(gitSecretKey(sp.ID, "ssh-pass")); err == nil {
		cfg.SSHPassphrase = string(raw)
	}
	return cfg
}

func (a *App) saveGitRemoteConfig(sp *space.Space, rm *gitRemoteModalState) error {
	if sp == nil || sp.Root == "" {
		return nil
	}
	remName := strings.TrimSpace(rm.remoteName)
	if remName == "" {
		remName = "origin"
	}
	if spacegit.IsRepo(sp.Root) {
		if err := spacegit.SetRemote(sp.Root, remName, rm.url); err != nil {
			return err
		}
		if err := spacegit.SetAuthor(sp.Root, rm.authorName, rm.authorEmail); err != nil {
			return err
		}
	}
	sec := a.gitSecrets()
	if u := strings.TrimSpace(rm.url); u != "" {
		_ = sec.Set(gitSecretKey(sp.ID, "remote-url"), []byte(u))
	} else {
		_ = sec.Delete(gitSecretKey(sp.ID, "remote-url"))
	}
	authStr := "none"
	switch rm.authType {
	case spacegit.AuthHTTPSToken:
		authStr = "https"
	case spacegit.AuthSSHKey:
		authStr = "ssh"
	}
	_ = sec.Set(gitSecretKey(sp.ID, "auth"), []byte(authStr))
	_ = sec.Set(gitSecretKey(sp.ID, "user"), []byte(strings.TrimSpace(rm.username)))
	if rm.token != "" {
		_ = sec.Set(gitSecretKey(sp.ID, "token"), []byte(rm.token))
	} else {
		_ = sec.Delete(gitSecretKey(sp.ID, "token"))
	}
	if strings.TrimSpace(rm.sshKeyPath) != "" {
		_ = sec.Set(gitSecretKey(sp.ID, "ssh-path"), []byte(strings.TrimSpace(rm.sshKeyPath)))
	} else {
		_ = sec.Delete(gitSecretKey(sp.ID, "ssh-path"))
	}
	if rm.sshPass != "" {
		_ = sec.Set(gitSecretKey(sp.ID, "ssh-pass"), []byte(rm.sshPass))
	} else {
		_ = sec.Delete(gitSecretKey(sp.ID, "ssh-pass"))
	}
	return nil
}

func (a *App) openGitRemoteModal() {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() {
		return
	}
	a.gitPanel.remote.stopTest()
	cfg := a.loadGitRemoteConfig(sp)
	name, email := spacegit.Author(sp.Root)
	a.gitPanel.remote = gitRemoteModalState{
		open:        true,
		spaceID:     sp.ID,
		remoteName:  cfg.Name,
		url:         cfg.URL,
		authType:    cfg.AuthType,
		username:    cfg.Username,
		token:       cfg.Token,
		sshKeyPath:  cfg.SSHKeyPath,
		sshPass:     cfg.SSHPassphrase,
		authorName:  name,
		authorEmail: email,
	}
	a.modelChanged()
}

func (a *App) closeGitRemoteModal() {
	a.gitPanel.remote.stopTest()
	a.gitPanel.remote.open = false
	a.modelChanged()
}

func (a *App) gitRemoteModalView() {
	rm := &a.gitPanel.remote
	if !rm.open {
		return
	}
	a.spaceModalWithDismiss("git-remote-modal", &rm.open, a.closeGitRemoteModal, func(t *ui.Theme) {
		pal := gitPanelColors(t.Dark, a.look)

		ui.Column().Style(s.Width(440), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Icon(iconGitBranch).Style(s.FontSize(17), s.TextColor(t.Accent))
				ui.Text(i18n.T("远端与作者设置")).Style(s.FontSize(16), s.FontWeight(600))
				ui.Spacer()
				iconButton("git-remote-close", iconX, i18n.T("关闭"), "", false).OnClick(a.closeGitRemoteModal)
			})

			fieldBox := func(label string, build func()) {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
					build()
				})
			}
			inputStyle := func(el *ui.TextInputElement) *ui.TextInputElement {
				el.Style(
					s.Height(32), s.Padding(0, 10), s.Radius(8),
					s.FontSize(12.5), s.Background(field(t)),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.5)),
				)
				return el
			}

			fieldBox(i18n.T("远端地址 (URL)"), func() {
				inputStyle(a.textInput(&rm.url).Placeholder("https://github.com/user/repo.git")).Key("git-rem-url")
			})

			fieldBox(i18n.T("认证方式"), func() {
				ui.DynamicOn(func() spacegit.AuthType {
					a.watchModel()
					return rm.authType
				}, func(curAuth spacegit.AuthType) {
					ui.Row().Style(s.Gap(4)).Children(func() {
						mk := func(key, label string, at spacegit.AuthType) {
							variant := sbtnSecondary
							if curAuth == at {
								variant = sbtnPrimary
							}
							a.button("git-auth-"+key, label, variant, false).Style(s.Height(28)).OnClick(func() {
								rm.authType = at
								a.modelChanged()
							})
						}
						mk("none", i18n.T("无需认证"), spacegit.AuthNone)
						mk("https", i18n.T("HTTPS Token"), spacegit.AuthHTTPSToken)
						mk("ssh", i18n.T("SSH 私钥"), spacegit.AuthSSHKey)
					})
				})
			})

			ui.Show(func() bool {
				a.watchModel()
				return rm.authType == spacegit.AuthHTTPSToken
			}, func() {
				ui.Column().Style(s.Gap(10)).Children(func() {
					fieldBox(i18n.T("用户名"), func() {
						inputStyle(a.textInput(&rm.username).Placeholder("git")).Key("git-rem-user")
					})
					fieldBox(i18n.T("访问令牌 (Token)"), func() {
						inputStyle(a.textInput(&rm.token).Password(true).Placeholder("ghp_...")).Key("git-rem-tok")
					})
				})
			})

			ui.Show(func() bool {
				a.watchModel()
				return rm.authType == spacegit.AuthSSHKey
			}, func() {
				ui.Column().Style(s.Gap(10)).Children(func() {
					fieldBox(i18n.T("SSH 私钥路径"), func() {
						inputStyle(a.textInput(&rm.sshKeyPath).Placeholder("~/.ssh/id_ed25519")).Key("git-rem-ssh")
					})
					fieldBox(i18n.T("SSH 私钥密码（可选）"), func() {
						inputStyle(a.textInput(&rm.sshPass).Password(true)).Key("git-rem-pass")
					})
				})
			})

			ui.Row().Style(s.Gap(10)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
					ui.Text(i18n.T("作者名称")).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
					inputStyle(a.textInput(&rm.authorName).Placeholder("ArcMD")).Key("git-author-name")
				})
				ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
					ui.Text(i18n.T("作者邮箱")).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
					inputStyle(a.textInput(&rm.authorEmail).Placeholder("you@example.com")).Key("git-author-email")
				})
			})

			ui.DynamicOn(func() string {
				a.watchModel()
				if rm.testing {
					return "testing"
				}
				return rm.testMsg
			}, func(string) {
				if rm.testing {
					ui.Text(i18n.T("正在测试连接…")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					return
				}
				if rm.testMsg != "" {
					col := pal.delInk
					if rm.testOK {
						col = pal.ready
					}
					ui.Text(rm.testMsg).Style(s.FontSize(11.5), s.TextColor(col))
				}
			})

			ui.DynamicOn(func() [2]bool {
				a.watchModel()
				return [2]bool{rm.testing, strings.TrimSpace(rm.url) == ""}
			}, func(st [2]bool) {
				isTesting, emptyURL := st[0], st[1]
				ui.Row().Style(s.Gap(8), s.MarginTop(4)).Children(func() {
					a.button("git-rem-test", i18n.T("测试连接"), sbtnSecondary, isTesting || emptyURL).OnClick(func() {
						sp := a.state.ActiveSpace()
						if sp == nil {
							return
						}
						if !spacegit.IsRepo(sp.Root) {
							rm.testOK = false
							rm.testMsg = i18n.T("请先初始化 Git 仓库后再测试远端连接")
							a.modelChanged()
							return
						}
						if err := a.saveGitRemoteConfig(sp, rm); err != nil {
							rm.testOK = false
							rm.testMsg = err.Error()
							a.modelChanged()
							return
						}
						rm.stopTest()
						ctx, cancel := context.WithTimeout(context.Background(), gitRemoteTimeout)
						rm.testing = true
						rm.cancelTest = cancel
						rm.testMsg = ""
						a.modelChanged()
						cfg := a.loadGitRemoteConfig(sp)
						root := sp.Root
						spaceID := sp.ID
						finish := func(err error) {
							cancel()
							if rm.spaceID != spaceID || !rm.open {
								return
							}
							rm.testing = false
							rm.cancelTest = nil
							if err != nil {
								rm.testOK = false
								rm.testMsg = err.Error()
							} else {
								rm.testOK = true
								rm.testMsg = i18n.T("连接成功")
							}
							a.modelChanged()
						}
						if post := a.gitAsyncPost(); post != nil {
							go func() {
								err := spacegit.Fetch(ctx, root, cfg)
								post(func() { finish(err) })
							}()
							return
						}
						finish(spacegit.Fetch(ctx, root, cfg))
					})
					if isTesting {
						a.button("git-rem-stop", i18n.T("取消"), sbtnGhost, false).OnClick(func() {
							rm.stopTest()
							rm.testOK = false
							rm.testMsg = i18n.T("已取消操作")
							a.modelChanged()
						})
					}
					ui.Spacer()
					a.button("git-rem-cancel", i18n.T("取消"), sbtnGhost, false).OnClick(a.closeGitRemoteModal)
					a.button("git-rem-save", i18n.T("保存设置"), sbtnPrimary, false).OnClick(func() {
						sp := a.state.ActiveSpace()
						if sp != nil {
							if err := a.saveGitRemoteConfig(sp, rm); err != nil {
								rm.testOK = false
								rm.testMsg = err.Error()
								a.modelChanged()
								return
							}
						}
						a.closeGitRemoteModal()
						a.refreshGitPanel()
					})
				})
			})
		})
	})
}
