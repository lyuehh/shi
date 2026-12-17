package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func readingTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme().WithAccent(s.Hex("#a6bd9d"))
		t.Background, t.Surface = s.Hex("#202321"), s.Hex("#292e2a")
		t.Text, t.TextMuted, t.Border = s.Hex("#ece9df"), s.Hex("#a5ada2"), s.Hex("#3d443e")
		return t
	}
	t := ui.LightTheme().WithAccent(s.Hex("#536c53"))
	t.Background, t.Surface = s.Hex("#faf8f3"), s.Hex("#f0eee6")
	t.Text, t.TextMuted, t.Border = s.Hex("#303b31"), s.Hex("#797e71"), s.Hex("#e2e2d7")
	return t
}

func (a *poetryApp) view() {
	c := ui.Current()
	a.dispatch = c.Post
	light, dark := readingTheme(false), readingTheme(true)
	ui.Themed(func() *ui.Theme {
		switch a.preferences.Get().Appearance {
		case "浅色":
			return light
		case "深色":
			return dark
		default:
			if c.Theme().Dark {
				return dark
			}
			return light
		}
	}).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.toolbar()
		ui.Divider()
		a.activeFilters()
		ui.Split(a.sideWidth, a.sidebar, func() {
			ui.Split(a.listWidth, a.workList, a.reader).
				Limits(ui.SplitLimits{FirstMin: 265, FirstMax: 440, SecondMin: 460}).
				Style(s.Width(s.Fill), s.Height(s.Fill))
		}).Limits(ui.SplitLimits{FirstMin: 220, FirstMax: 330, SecondMin: 726}).
			Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
		ui.Divider()
		a.statusbar()
		a.settingsDialog()
	})
}

func (a *poetryApp) toolbar() {
	ui.Row().Style(s.Height(78), s.NoShrink(true), s.PaddingX(22), s.Gap(18)).Children(func() {
		ui.Box().Style(s.Width(40), s.Height(40), s.Radius(11), s.Background(s.Palette.Accent),
			s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text("拾").Style(s.Font("Songti SC"), s.FontSize(25), s.TextColor(s.Palette.AccentText))
		})
		ui.Column().Style(s.Width(135), s.Gap(3)).Children(func() {
			ui.Text("拾诗").Style(s.FontSize(20), s.FontWeight(650), s.LetterSpacing(3))
			ui.Text("在字里行间，遇见古人").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
		a.searchInput = ui.TextInput(a.query).Placeholder("搜索题目、作者或诗句…").OnChange(func() {
			a.requestSearch(true, true, 0)
		})
		a.searchInput.Label("搜索诗词").Style(s.Grow(1), s.MinWidth(190), s.Height(36))
		ui.Select(a.dynasty, a.dynastyOptions).Label("朝代筛选").OnChange(a.changed).
			Style(s.Width(110), s.MinWidth(110), s.Height(36))
		ui.Select(a.kind, []string{"全部体裁", "诗", "词", "曲", "赋", "文"}).Label("体裁筛选").
			OnChange(a.changed).Style(s.Width(98), s.MinWidth(98), s.Height(36))
		ui.Button("阅读设置").OnClick(func() { a.settingsOpen.Set(true) }).Style(s.Height(36))
	})
}

func (a *poetryApp) dynastyOptions() []string {
	out := []string{"全部朝代"}
	if c := a.catalog.Get(); c != nil {
		order := []string{"上古", "商", "周", "秦", "汉", "三国", "晋", "南北朝", "隋", "唐", "五代十国", "宋", "金", "元", "明", "清", "现代"}
		for _, d := range order {
			if slices.Contains(c.Dynasties, d) {
				out = append(out, d)
			}
		}
		for _, d := range c.Dynasties {
			if !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out
}

func (a *poetryApp) activeFilters() {
	ui.Show(func() bool {
		return len(a.selectedCats.Get()) > 0 || a.authorID.Get() != 0 ||
			a.dynasty.Get() != "全部朝代" || a.kind.Get() != "全部体裁" || a.query.Get() != ""
	}, func() {
		ui.Row().Style(s.Padding(8, 16), s.Gap(12), s.NoShrink(true), s.MaxHeight(104),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text("正在筛选").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.MaxHeight(86)).Children(func() {
				ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
					ui.Dynamic(func() {
						for _, cat := range a.selectedCats.Get() {
							ui.Button(cat.Library + " · " + strings.TrimSpace(cat.Name) + " ×").
								OnClick(func() { a.toggleCategory(cat) }).Style(s.FontSize(11))
						}
						if name := a.authorName(); name != "" {
							ui.Button("作者 · " + name + " ×").OnClick(func() { a.pickAuthor(0) }).Style(s.FontSize(11))
						}
						if d := a.dynasty.Get(); d != "全部朝代" {
							ui.Button(d + " ×").OnClick(func() { a.dynasty.Set("全部朝代"); a.changed() })
						}
						if k := a.kind.Get(); k != "全部体裁" {
							ui.Button(k + " ×").OnClick(func() { a.kind.Set("全部体裁"); a.changed() })
						}
						if q := a.query.Get(); q != "" {
							ui.Button("搜索 · "+q+" ×").OnClick(func() { a.query.Set(""); a.changed() }).
								Style(s.MaxWidth(220), s.SingleLine(true))
						}
					})
				})
			})
			ui.Button("清空条件").OnClick(a.resetFilters).Style(s.NoShrink(true), s.FontSize(11))
		})
	})
}

func (a *poetryApp) sidebar() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface), s.Padding(16, 12), s.Gap(12)).Children(func() {
		for _, scope := range []string{"全部作品", "我的收藏"} {
			ui.Button(scope).OnClick(func() {
				a.scope.Set(scope)
				a.changed()
			}).Style(s.Width(s.Fill), s.Height(35), s.Justify(s.Start), s.PaddingX(12),
				s.Dynamic(func() s.Attr {
					if a.scope.Get() == scope {
						return s.Of(s.Background(s.Palette.Accent.Alpha(0.12)), s.TextColor(s.Palette.Accent), s.FontWeight(650))
					}
					return s.Background(s.Transparent)
				}))
		}
		ui.Divider()
		ui.Text("探索诗文").Style(s.FontSize(11), s.FontWeight(650), s.TextColor(s.Palette.TextMuted), s.PaddingX(4))
		ui.Select(a.library, append(slices.Clone(libraryOrder), "作者")).Label("浏览维度").
			OnChange(func() { a.categoryFind.Set("") }).Style(s.Width(s.Fill))
		ui.Show(func() bool { return a.library.Get() == "作者" }, a.authorBrowser, a.categoryBrowser)
	})
}

func (a *poetryApp) categoryBrowser() {
	ui.TextInput(a.categoryFind).Placeholder("查找分类…").Label("查找分类").Style(s.Width(s.Fill))
	ui.Show(func() bool { return a.library.Get() == "教材" }, func() {
		ui.Select(a.press, []string{"全部版本", "部编版", "人教版", "未标注版本"}).Label("教材版本").Style(s.Width(s.Fill))
		ui.Select(a.stage, []string{"全部学段", "小学", "初中", "高中", "其他"}).Label("教材学段").Style(s.Width(s.Fill))
	})
	ui.Text(func() string {
		if a.library.Get() == "未归类集合" {
			return "原库未标注所属维度的集合"
		}
		return "可多选 · 同类取并集，跨类取交集"
	}).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
	ui.List(a.visibleCategories, func(c Category) int64 { return c.ID }, func(cat Category, row ui.ListRow) {
		row.Element().OnClick(func() { a.toggleCategory(cat) }).Focusable().Label(cat.Label()).
			Style(s.Dynamic(func() s.Attr {
				if slices.ContainsFunc(a.selectedCats.Get(), func(v Category) bool { return v.ID == cat.ID }) {
					return s.Of(s.Background(s.Palette.Accent.Alpha(0.12)), s.TextColor(s.Palette.Accent))
				}
				return s.Background(s.Transparent)
			})).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				ui.Text(func() string {
					if slices.ContainsFunc(a.selectedCats.Get(), func(v Category) bool { return v.ID == cat.ID }) {
						return "✓"
					}
					return " "
				}).Style(s.Width(14), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(strings.TrimSpace(cat.Name)).Style(s.FontSize(12), s.SingleLine(true))
					if cat.Library == "教材" {
						press := cat.Press
						if press == "" {
							press = "未标注版本"
						}
						ui.Text(press).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					}
				})
				ui.Text(fmt.Sprint(cat.Count)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
		}).Tooltip(cat.Slogan)
	}).RowHeight(46).RowStyle(s.Of(s.Padding(6, 8), s.Justify(s.Center), s.Radius(6))).
		Style(s.Grow(1), s.MinHeight(0))
	ui.Show(func() bool { return len(a.visibleCategories()) == 0 }, func() {
		ui.Text("没有匹配的分类").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *poetryApp) authorBrowser() {
	ui.TextInput(a.authorFind).Placeholder("查找作者，如李白").Label("查找作者").Style(s.Width(s.Fill))
	ui.Select(a.authorEra, a.dynastyOptions).Label("作者朝代").Style(s.Width(s.Fill))
	ui.Text(func() string { return fmt.Sprintf("%d 位作者 · 按实际收录数排列", len(a.visibleAuthors())) }).
		Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
	ui.List(a.visibleAuthors, func(v Author) int64 { return v.ID }, func(author Author, row ui.ListRow) {
		row.Element().Children(func() {
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text(author.Name).Style(s.Grow(1), s.FontSize(13), s.SingleLine(true))
				ui.Text(author.Dynasty).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			})
			ui.Text(fmt.Sprintf("本库收录 %d 篇", author.Count)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
	}).Select(a.authorID).RowLabel(func(v Author) string { return v.Name }).
		RowHeight(52).RowStyle(s.Of(s.Padding(8), s.Gap(4))).
		OnChange(a.changed).Style(s.Grow(1), s.MinHeight(0))
}

func (a *poetryApp) workList() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Padding(20, 18, 14), s.Gap(6), s.NoShrink(true)).Children(func() {
			ui.Text(a.scope).Style(s.FontSize(18), s.FontWeight(650))
			ui.Text(func() string {
				if a.loading.Get() {
					return "正在寻找诗文…"
				}
				return fmt.Sprintf("共 %d 篇 · 每页 %d 篇", a.total.Get(), pageSize)
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		ui.Divider()
		ui.Show(func() bool { return len(a.rows.Get()) == 0 }, func() {
			ui.Column().Style(s.Grow(1), s.Padding(24), s.Gap(12), s.Justify(s.Center)).Children(func() {
				ui.Text(func() string {
					if a.loading.Get() {
						return "正在载入诗词库"
					}
					if a.scope.Get() == "我的收藏" {
						return "这里还没有匹配的收藏"
					}
					return "没有找到匹配的作品"
				}).Style(s.FontSize(16))
				ui.Text("试试减少筛选条件，或换一个关键词。收藏可在作品右上角添加。").
					Style(s.FontSize(12), s.LineHeight(1.7), s.TextColor(s.Palette.TextMuted))
				ui.Button("清空筛选").OnClick(a.resetFilters)
			})
		}, func() {
			ui.List(a.rows, func(w WorkSummary) int64 { return w.ID }, func(w WorkSummary, row ui.ListRow) {
				row.Element().Children(func() {
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.Text(w.Name).Style(s.FontSize(14), s.FontWeight(600), s.Grow(1), s.SingleLine(true))
						ui.Text(func() string {
							if w.Favorite {
								return "已藏"
							}
							return ""
						}).Style(s.FontSize(10), s.TextColor(s.Palette.Accent))
					})
					ui.Text(w.Dynasty+" · "+w.Author+" · "+typeName(w.Type)).
						Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					ui.Text(w.Preview).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			}).Select(a.selectedID).RowLabel(func(w WorkSummary) string { return w.Name }).
				RowHeight(98).RowStyle(s.Of(s.Padding(16, 18), s.Gap(7), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))).
				OnChange(func() { a.selectWork(a.selectedID.Get()) }).
				Disabled(a.loading).Style(s.Grow(1), s.MinHeight(0))
		})
		ui.Divider()
		ui.Row().Style(s.Height(54), s.PaddingX(14), s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Button("上一页").Disabled(func() bool { return a.loading.Get() || a.page.Get() == 0 }).
				OnClick(func() { a.page.Set(a.page.Get() - 1); a.requestSearch(false, false, -1) })
			ui.Text(func() string {
				return fmt.Sprintf("%d / %d", a.page.Get()+1, max(1, (a.total.Get()+pageSize-1)/pageSize))
			}).
				Style(s.Grow(1), s.TextAlign(s.Center), s.FontSize(11))
			ui.Button("下一页").Disabled(func() bool { return a.loading.Get() || (a.page.Get()+1)*pageSize >= a.total.Get() }).
				OnClick(func() { a.page.Set(a.page.Get() + 1); a.requestSearch(false, false, 1) })
		})
	})
}

func (a *poetryApp) reader() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Height(53), s.NoShrink(true), s.PaddingX(22), s.Gap(8),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text("慢读一首诗").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Button("上一篇").Disabled(func() bool { return !a.canMove(-1) }).OnClick(func() { a.moveWork(-1) })
			ui.Button("下一篇").Disabled(func() bool { return !a.canMove(1) }).OnClick(func() { a.moveWork(1) })
		})
		ui.DynamicOn(func() int64 {
			if w := a.detail.Get(); w != nil {
				return w.ID
			}
			return 0
		}, func(_ int64) {
			w := a.detail.Peek()
			if w == nil {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(14), s.Padding(40)).Children(func() {
					ui.Text("诗有千年，读来如新").Style(s.Font("Songti SC"), s.FontSize(26), s.TextColor(s.Palette.Accent))
					ui.Text(func() string {
						if a.detailBusy.Get() {
							return "正在翻开这一页…"
						}
						return "从左侧选择一篇作品，开始阅读"
					}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(28, 32, 40)).Children(func() {
				a.article(w)
			})
		})
	})
}

func (a *poetryApp) canMove(delta int) bool {
	if a.loading.Get() || a.detailBusy.Get() || a.detail.Get() == nil {
		return false
	}
	rows, id := a.rows.Get(), a.selectedID.Get()
	i := slices.IndexFunc(rows, func(w WorkSummary) bool { return w.ID == id })
	index := a.page.Get()*pageSize + i + delta
	return i >= 0 && index >= 0 && index < a.total.Get()
}

func (a *poetryApp) article(w *Work) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Wrap(true)).Children(func() {
			ui.Text(w.Dynasty+" · "+typeName(w.Type)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Button("复制原文").OnClick(func() {
				text := w.Name + "\n" + w.Dynasty + " · " + w.Author + "\n\n" + w.Content
				if err := mygo.Clipboard.Write(transfer.TextData(text)); err != nil {
					a.message.Set("复制失败：" + err.Error())
				} else {
					a.message.Set("原文已复制")
				}
			}).Style(s.FontSize(11))
			ui.Button(func() string {
				if current := a.detail.Get(); current != nil && current.Favorite {
					return "取消收藏"
				}
				return "收藏"
			}).Disabled(func() bool { return a.favoriteBusy.Get() || a.loading.Get() }).
				OnClick(func() {
					if current := a.detail.Get(); current != nil && current.ID == w.ID {
						a.setFavorite(current.ID, !current.Favorite)
					}
				}).
				Style(s.FontSize(11), s.TextColor(s.Palette.Accent))
		})
		ui.Text(w.Name).Selectable().Style(s.Font("Songti SC"), s.FontSize(28), s.FontWeight(650), s.LineHeight(1.45))
		ui.Button(fmt.Sprintf("%s · 本库 %d 篇", w.Author, w.AuthorCount)).OnClick(func() {
			a.library.Set("作者")
			a.pickAuthor(w.AuthorID)
		}).Style(s.AlignSelf(s.Start), s.FontSize(12), s.TextColor(s.Palette.Accent))
		if len(w.Categories) > 0 {
			ui.Row().Style(s.Wrap(true), s.Gap(5)).Children(func() {
				for _, cat := range w.Categories {
					ui.Button(cat.Library+" · "+strings.TrimSpace(cat.Name)).OnClick(func() {
						// Unknown categories receive stable synthetic IDs in the catalog.
						if catalog := a.catalog.Get(); catalog != nil {
							for _, known := range catalog.Categories {
								if known.Name == cat.Name && known.Library == cat.Library {
									a.toggleCategory(known)
									return
								}
							}
						}
					}).Style(s.FontSize(10), s.Padding(4, 8))
				}
			})
		}
		if slices.ContainsFunc(w.Categories, func(c Category) bool { return c.Name == "清明" }) {
			ui.Text("数据说明：原库未区分“清明”的节日与节气归属，两个入口展示同一组去重作品。").
				Style(s.FontSize(10), s.LineHeight(1.6), s.TextColor(s.Palette.TextMuted))
		}
		ui.Divider()
		if strings.TrimSpace(w.Foreword) != "" {
			ui.Text(w.Foreword).Selectable().Style(s.FontSize(13), s.LineHeight(1.8), s.TextColor(s.Palette.TextMuted))
		}
		content := strings.ReplaceAll(w.Content, "\r\n", "\n")
		align := s.Start
		if w.Layout == "center" {
			align = s.Center
		} else if w.Layout == "indent" {
			lines := strings.Split(content, "\n")
			for i, line := range lines {
				if strings.TrimSpace(line) != "" {
					lines[i] = "\u3000\u3000" + strings.TrimLeft(line, " \t\u3000")
				}
			}
			content = strings.Join(lines, "\n")
		}
		ui.Text(content).Selectable().Style(s.Width(s.Fill), s.Font("Songti SC"),
			s.FontSize(func() float32 { return a.preferences.Get().FontSize }),
			s.LineHeight(func() float32 { return a.preferences.Get().LineHeight }),
			s.TextAlign(align), s.PaddingY(16))
		ui.Divider()
		ui.Accordion(func() {
			for _, section := range []struct{ title, content string }{
				{"作品简介", w.Intro}, {"注释", w.Annotation}, {"译文", w.Translation},
				{"赏析", w.Appreciation}, {"历代评析", w.Reviews}, {"作者简介", w.AuthorIntro},
			} {
				if strings.TrimSpace(section.content) == "" {
					continue
				}
				open := ui.NewSignal(false)
				ui.AccordionItem(section.title, open, func() {
					ui.Text(section.content).Selectable().Style(s.FontSize(func() float32 {
						return max(13, a.preferences.Get().FontSize-5)
					}), s.LineHeight(1.85), s.Padding(8, 4, 18))
				})
			}
		})
		ui.Text("原文与资料保留数据库版本，未自动改写简繁与异体字。").
			Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.6))
	})
}

func (a *poetryApp) statusbar() {
	ui.Row().Style(s.MinHeight(32), s.MaxHeight(66), s.NoShrink(true), s.Padding(7, 18), s.Gap(12)).Children(func() {
		ui.Text(func() string {
			if a.message.Get() != "" {
				return a.message.Get()
			}
			if a.loading.Get() {
				return "正在查询…"
			}
			if c := a.catalog.Get(); c != nil {
				return fmt.Sprintf("离线诗词库 · %s · %d 篇作品 / %d 位作者", a.scope.Get(), c.Works, len(c.Authors))
			}
			return "正在准备本地诗词库…"
		}).Style(s.Grow(1), s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).
			Tooltip(a.message)
		ui.Show(func() bool { return a.message.Get() != "" }, func() {
			ui.Button("关闭提示").OnClick(func() { a.message.Set("") }).Style(s.FontSize(10))
		})
		ui.Button("重新加载").OnClick(func() {
			a.message.Set("")
			if a.catalog.Get() == nil {
				a.loadCatalog()
			} else {
				a.requestSearch(false, false, 0)
			}
		}).Style(s.FontSize(10))
		ui.Text("⌘F 搜索   ⌘D 收藏").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *poetryApp) settingsDialog() {
	ui.Dialog(a.settingsOpen, func(ui.Element) {
		p := a.preferences.Peek()
		appearance := ui.NewSignal(p.Appearance)
		font := ui.NewSignal(float64(p.FontSize))
		line := ui.NewSignal(float64(p.LineHeight))
		apply := func() {
			a.preferences.Set(Preferences{
				FontSize: float32(font.Get()), LineHeight: float32(line.Get()), Appearance: appearance.Get(),
			}.normalized())
			a.savePreferences()
		}
		ui.Column().Style(s.Width(370), s.Padding(6), s.Gap(20)).Children(func() {
			ui.Text("阅读设置").Style(s.FontSize(20), s.FontWeight(650))
			ui.Text("让阅读舒服一点。设置会自动保存在本机。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Select(appearance, []string{"跟随系统", "浅色", "深色"}).Label("外观").OnChange(apply).Style(s.Width(s.Fill))
			ui.Text(func() string { return fmt.Sprintf("正文字号  %.0f", font.Get()) }).Style(s.FontSize(13))
			ui.StepSlider(font, 16, 34, 1).Label("正文字号").OnChange(apply).Style(s.Width(s.Fill))
			ui.Text(func() string { return fmt.Sprintf("行距  %.1f 倍", line.Get()) }).Style(s.FontSize(13))
			ui.StepSlider(line, 1.4, 2.6, 0.1).Label("正文行距").OnChange(apply).Style(s.Width(s.Fill))
			ui.Text("山光悦鸟性，潭影空人心。").Style(s.Font("Songti SC"), s.FontSize(func() float32 {
				return a.preferences.Get().FontSize
			}), s.LineHeight(func() float32 { return a.preferences.Get().LineHeight }), s.PaddingY(10))
			ui.Row().Style(s.Gap(10)).Children(func() {
				ui.Button("恢复默认").OnClick(func() {
					p := defaultPreferences()
					appearance.Set(p.Appearance)
					font.Set(float64(p.FontSize))
					line.Set(float64(p.LineHeight))
					apply()
				})
				ui.Spacer()
				ui.PrimaryButton("完成").OnClick(func() { a.settingsOpen.Set(false) })
			})
		})
	})
}
