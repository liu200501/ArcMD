package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// speaks shows the window in another language until the test ends.
func (d *gitWays) speaks(language string) {
	i18n.SetLanguage(language)
	d.t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	d.a.modelChanged()
	d.settle()
}

// low has the panel below the document of a window as small as many are.
func (d *gitWays) low() {
	d.tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
	d.tt.Resize(900, 795)
	d.a.prefs.PanelPlace = prefs.PanelBottom
}

// whole fails unless a text shows from its first letter to its last.
func (d *gitWays) whole(text string, size float32, weight style.Weight) ui.Rect {
	d.t.Helper()
	var at ui.Rect // a button may have the same name
	for _, x := range d.tt.AccessAll() {
		if x.Name == text && x.Bounds.W > at.W {
			at = x.Bounds
		}
	}
	if need := textWidth(text, size, weight); at.W < need-1 {
		d.t.Fatalf("%q has %v of %v", text, at.W, need)
	}
	return at
}

func TestGitTitleShowsWhatFits(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		for _, name := range []string{"off", "each", "shared", "old"} {
			t.Run(language+"/"+name, func(t *testing.T) {
				way := gitEach
				if name == "shared" || name == "old" {
					way = gitShared
				}
				d := newGitWays(t, way)
				d.tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138}) // as on Windows
				d.tt.Resize(1400, 800)
				if name == "off" {
					d.unused()
				}
				d.show()
				if name == "old" {
					d.a.gitRewindNow(spacegit.CommitNode{Hash: d.at("更新灰度范围"), When: d.now}, ui.Element{})
					d.settle()
				}
				d.speaks(language)
				for width := float32(320); width <= 640; width += 20 {
					d.a.prefs.GitPanelWidth = width
					d.a.modelChanged()
					d.settle()
					var row []ui.AccessInfo
					for _, x := range d.tt.AccessAll() {
						if x.Role == ui.RoleButton && x.Bounds.Y < 46 && x.Bounds.X > 1400-width-10 {
							row = append(row, x)
						}
					}
					slices.SortFunc(row, func(x, y ui.AccessInfo) int { return int(x.Bounds.X - y.Bounds.X) })
					for i, x := range row {
						if i > 0 && x.Bounds.X < row[i-1].Bounds.X+row[i-1].Bounds.W {
							t.Fatalf("%v wide: %q lies on %q", width, x.Name, row[i-1].Name)
						}
						if x.Bounds.X+x.Bounds.W > 1400-138 || x.Bounds.W < 20 {
							t.Fatalf("%v wide: %q is at %v", width, x.Name, x.Bounds)
						}
					}
					owner := float32(0)
					for _, x := range d.tt.AccessAll() {
						if x.Role == ui.RoleImage && strings.Contains(x.Name, " · ") && x.Bounds.Y < 46 {
							owner = x.Bounds.W
						}
					}
					shows := func(names ...string) {
						t.Helper()
						for _, name := range names {
							if owner >= gitOwnerWidth(name)-1 {
								return
							}
						}
						t.Fatalf("%v wide: %q has %v", width, names, owner)
					}
					title := i18n.T("版本控制")
					switch {
					case name == "off":
						d.whole(title, 14, 600)
					case width >= 420 && name == "each":
						shows("Personal")
					case width >= 420 && name == "shared":
						shows(i18n.T("所有空间"))
					case width >= 420:
						shows(i18n.T("所有空间"), i18n.T("全部"))
						if branch, _ := d.tt.Find("checkpoint-3"); branch.W < textWidth("checkpoint-3", 12.5, 400)-1 {
							t.Fatalf("%v wide: the branch is at %v", width, branch)
						}
					}
					if width == 640 {
						d.whole(title, 14, 600)
					}
				}
			})
		}
	}
}

func TestGitTextsFitBelowTheDocument(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		t.Run(language, func(t *testing.T) {
			hint := func(d *gitWays) string {
				field, ok := d.tt.AccessByRole(ui.RoleTextField, i18n.T("提交说明"))
				if !ok {
					t.Fatal("there is no message to write")
				}
				if need := 17 + textWidth(field.Placeholder, 13, 400); field.Bounds.W < need {
					t.Fatalf("%q has %v of %v", field.Placeholder, field.Bounds.W, need)
				}
				return field.Placeholder
			}
			d := newGitWays(t, gitEach)
			d.low()
			d.changes(3)
			d.show()
			d.speaks(language)
			if got := hint(d); got != i18n.T("这次改了什么？") {
				t.Fatalf("it asks %q", got)
			}
			d.whole(d.a.gitCountText(language == "en").text, 13, 400)
			d.whole(gitPlural("%d 个提交还没推送", 2), 12.5, 400)
			d.tt.Resize(1360, 820)
			d.settle()
			if got := hint(d); got != i18n.T("这次改了什么？可以不填") {
				t.Fatalf("with more room it asks %q", got)
			}

			d = newGitWays(t, gitEach)
			d.low()
			d.speaks(language)
			d.conflict()
			says := d.whole(i18n.T("正在合并远端的提交"), 12.5, 400)
			button, _ := d.tt.Find(i18n.T("放弃合并"))
			if says.X+says.W > button.X {
				t.Fatalf("the text at %v runs into the button at %v", says, button)
			}
		})
	}
}

// Who is asked for the first time sees the button that goes on.
func TestGitCanBeTurnedOnWithoutScrolling(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		d := newGitWays(t, gitEach)
		d.low()
		d.unused()
		d.show()
		d.speaks(language)
		for _, name := range []string{"开启 Git", "先设置远端…", gitWayNames[gitShared]} {
			at, ok := d.tt.Find(i18n.T(name))
			if !ok || at.Y+at.H > 795-8 {
				t.Fatalf("%s: %q is at %v", language, name, at)
			}
		}
	}
}

// The panel of a dialog is measured as it is painted, sheen and grain included.
func TestGitDialogsAreReadable(t *testing.T) {
	var look spaceLook
	var theme *ui.Theme
	step := ui.NewSignal(0)
	tt := ui.NewTester(func() {
		ui.DynamicOn(step.Get, func(i int) {
			ui.Box().Key(fmt.Sprint(i)).Style(style.Width(360), style.Height(360)).Draw(func(p *ui.Painter, r ui.Rect) {
				if i > 0 {
					p.Fill(r, pick(theme, style.Hex("#B4B4B4"), style.Hex("#303030")), 0) // a dimmed window
					paintSpaceModal(p, r, 0, theme, look)
				}
			})
		})
	}, 360, 360)
	defer tt.Close()
	measured := 0
	for _, page := range space.PresetPages {
		for _, colors := range page.Swatches {
			for _, dark := range []bool{false, true} {
				for _, noise := range []float64{0, 1} {
					a := space.Theme{Colors: colors, Intensity: 1, Noise: noise, Appearance: space.AppearanceLight}
					if dark {
						a.Appearance = space.AppearanceDark
					}
					look = lookOf(a, dark)
					theme = spaceModalTheme(documentTheme(look.Dark), look)
					step.Set(step.Peek() + 1)
					tt.Frame()
					pal := gitDialogColors(theme, look)
					img := tt.Image()
					const n = 24 // the grain evens out over that many
					for y := 0; y+n <= img.Rect.Dy(); y += 3 * n {
						for x := 0; x+n <= img.Rect.Dx(); x += 3 * n {
							var sum [3]int
							for i := range n * n {
								at := img.PixOffset(x+i%n, y+i/n)
								for c := range sum {
									sum[c] += int(img.Pix[at+c])
								}
							}
							panel := style.RGB(uint8(sum[0]/n/n), uint8(sum[1]/n/n), uint8(sum[2]/n/n))
							for what, c := range map[string]style.Color{"note": pal.dim, "link": pal.link, "error": pal.err, "success": pal.ok} {
								for _, on := range []style.Color{panel, pal.track.Over(panel)} {
									if got := contrastRatio(c, on); got < 4.5 {
										t.Fatalf("%v dark=%v noise=%v: %s has %.2f at %d,%d on %v", colors, look.Dark, noise, what, got, x, y, on)
									}
								}
							}
							measured++
						}
					}
				}
			}
		}
	}
	if measured < 1000 {
		t.Fatalf("only %d places are measured", measured)
	}
}

func TestAddressFollowsTheNameOfTheSpace(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.show()
	d.has("Personal / Journal /")
	d.home.Name = "随笔"
	d.a.modelChanged()
	d.settle()
	d.has("随笔 / Journal /")
	d.lacks("Personal / Journal /")
}

// A space outside the main folder may have no repository yet.
func TestGitMovesASpaceInBeforeItIsOn(t *testing.T) {
	for _, how := range []string{"panel", "command"} {
		t.Run(how, func(t *testing.T) {
			d := newGitWays(t, gitShared)
			d.show()
			d.noRepository(d.books)
			d.ask(gitEach)
			d.has("不受影响", "不在主目录里，还没有开启 Git")
			d.lacks("不在主目录里，仍然用自己的仓库")
			d.press("取消")
			d.visit(d.books)
			d.settle()
			d.has("「读书笔记」还没有开启 Git", "移进主目录…")
			if how == "panel" {
				d.press("移进主目录…")
			} else {
				d.a.openPalette()
				d.tt.Frame()
				d.tt.Type("git 移动")
				d.settle()
				d.press("Git：把「读书笔记」移进主目录…")
			}
			d.settle()
			d.has("把「读书笔记」移进主目录？")
			d.press("移动")
			d.settle()
			if want := filepath.Join(d.a.gitMain(), "Books"); d.books.Root != want || d.owned() != "所有空间" {
				t.Fatalf("it is in %s, of %q", d.books.Root, d.owned())
			}
			if _, err := os.Stat(filepath.Join(d.books.Root, "读书笔记清单.md")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// What a message offers is no longer true while the window asks about it.
func TestGitQuestionTakesTheMessageAway(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.show()
	d.ask(gitShared)
	d.press("切换")
	d.settle()
	d.has("换回去")
	d.ask(gitEach)
	d.has(fmt.Sprintf("%s？", gitWayNames[gitEach]))
	d.lacks("换回去")
}

// Who opened a question with the mouse sees where the keys are from the first
// one on.
func TestGitQuestionShowsWhereTheKeysAre(t *testing.T) {
	d := newGitWays(t, gitShared)
	d.visit(d.books)
	d.show()
	d.click("移进主目录…")
	d.settle()
	no := func() []byte {
		at, ok := d.tt.AccessByRole(ui.RoleButton, "取消")
		if !ok {
			t.Fatal("there is no question")
		}
		b := at.Bounds
		img := d.tt.Image()
		var pix []byte
		for y := int(b.Y) - 4; y < int(b.Y+b.H)+4; y++ {
			pix = append(pix, img.Pix[img.PixOffset(int(b.X)-4, y):img.PixOffset(int(b.X+b.W)+4, y)]...)
		}
		return pix
	}
	was := no()
	d.tt.Key(0, ui.KeyTab)
	d.settle()
	if !d.tt.Focused("取消") || bytes.Equal(was, no()) {
		t.Fatal("nothing shows that Enter would cancel now")
	}
}

// Nobody has changed anything by changing over and back.
func TestGitChangesOverWithoutLeavingAChange(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.unused()
	list := filepath.Join(d.home.Root, ".gitignore")
	d.must(os.Remove(list))
	d.show()
	d.click("所有空间共用一个仓库")
	d.press("开启 Git")
	d.settle()
	d.has("没有要提交的改动")
	d.ask(gitEach)
	d.press("切换")
	d.settle()
	d.press("开启 Git")
	d.settle()
	if _, err := os.Stat(list); err != nil {
		t.Fatal(err)
	}
	d.ask(gitShared)
	d.press("切换")
	d.settle()
	if n := d.a.gitPanel.snap.Changes; len(n) != 0 || d.owned() != "所有空间" {
		t.Fatalf("%q shows %v", d.owned(), n)
	}
}

// Who picks the shared repository in a space outside of the main folder is told
// that it will not have this space, and can move it in first.
func TestGitChoiceInASpaceOutside(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.unused()
	d.visit(d.books)
	d.show()
	const note = "「读书笔记」不在主目录里，开启后用自己的仓库"
	d.has("以后可以在「⋯」菜单和设置里更改")
	d.lacks(note, "移进主目录…")
	card, _ := d.tt.AccessByRole(ui.RoleRadio, gitWayNames[gitShared])
	d.click(gitWayNames[gitShared])
	d.has(note, "移进主目录…")
	if now, _ := d.tt.AccessByRole(ui.RoleRadio, gitWayNames[gitShared]); now.Bounds != card.Bounds {
		t.Fatalf("the card went from %v to %v", card.Bounds, now.Bounds)
	}
	for _, way := range []gitOwner{gitEach, gitShared} {
		d.tt.Key(0, []ui.Key{gitEach: ui.KeyUp, gitShared: ui.KeyDown}[way])
		d.settle()
		if !d.tt.Focused(gitWayNames[way]) || d.a.gitPanel.way != way {
			t.Fatalf("the keys do not go to %q", gitWayNames[way])
		}
	}
	d.press("移进主目录…")
	d.settle()
	d.press("移动")
	d.settle()
	d.has("以后可以在「⋯」菜单和设置里更改")
	d.lacks(note)
	d.press("开启 Git")
	d.settle()
	if d.owned() != "所有空间" || !d.inShared("Books/读书笔记清单.md") {
		t.Fatalf("it is of %q", d.owned())
	}
}

// Beside the name of a branch a narrow panel has the title, not the count.
func TestGitVersionsKeepTheirTitles(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		d := newGitWays(t, gitShared)
		d.tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138}) // as on Windows
		d.tt.Resize(1400, 800)
		d.show()
		d.a.gitRewindNow(spacegit.CommitNode{Hash: d.at("更新灰度范围"), When: d.now}, ui.Element{})
		d.settle()
		d.speaks(language)
		for width := float32(320); width <= 640; width += 20 {
			d.a.prefs.GitPanelWidth = width
			d.a.modelChanged()
			d.settle()
			if at, ok := d.tt.Find("新建三个空间"); !ok || at.W < 50 {
				t.Fatalf("%s, %v wide: the title beside the name of its branch is at %v", language, width, at)
			}
			if width == 320 { // no room to say whose the repository is
				d.tt.MoveTo(d.spot("当前分支：checkpoint-3"))
				d.tt.Advance(2 * time.Second)
				d.has("checkpoint-3 · " + i18n.T("所有空间"))
				d.tt.MoveTo(ui.Point{})
			}
		}
	}
}
