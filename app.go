package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type Preferences struct {
	FontSize   float32 `json:"fontSize"`
	LineHeight float32 `json:"lineHeight"`
	Appearance string  `json:"appearance"`
}

func defaultPreferences() Preferences {
	return Preferences{FontSize: 22, LineHeight: 1.9, Appearance: "跟随系统"}
}

func (p Preferences) normalized() Preferences {
	if p.FontSize < 16 || p.FontSize > 34 {
		p.FontSize = 22
	}
	if p.LineHeight < 1.4 || p.LineHeight > 2.6 {
		p.LineHeight = 1.9
	}
	if !slices.Contains([]string{"跟随系统", "浅色", "深色"}, p.Appearance) {
		p.Appearance = "跟随系统"
	}
	return p
}

type poetryApp struct {
	store    *Store
	window   *mygo.Window
	dispatch func(func())
	ctx      context.Context
	cancel   context.CancelFunc
	workers  sync.WaitGroup

	catalog      *ui.Signal[*Catalog]
	rows         *ui.Signal[[]WorkSummary]
	detail       *ui.Signal[*Work]
	query        *ui.Signal[string]
	dynasty      *ui.Signal[string]
	kind         *ui.Signal[string]
	scope        *ui.Signal[string]
	library      *ui.Signal[string]
	categoryFind *ui.Signal[string]
	authorFind   *ui.Signal[string]
	authorEra    *ui.Signal[string]
	press        *ui.Signal[string]
	stage        *ui.Signal[string]
	selectedCats *ui.Signal[[]Category]
	authorID     *ui.Signal[int64]
	selectedID   *ui.Signal[int64]
	total        *ui.Signal[int]
	page         *ui.Signal[int]
	loading      *ui.Signal[bool]
	detailBusy   *ui.Signal[bool]
	favoriteBusy *ui.Signal[bool]
	message      *ui.Signal[string]
	settingsOpen *ui.Signal[bool]
	preferences  *ui.Signal[Preferences]
	sideWidth    *ui.Signal[float32]
	listWidth    *ui.Signal[float32]
	searchInput  *ui.TextInputElement

	searchCancel context.CancelFunc
	detailCancel context.CancelFunc
	searchSerial int
	detailSerial int
	prefsSerial  int
	prefsMu      sync.Mutex
	prefsSaved   int
}

func newPoetryApp(store *Store) *poetryApp {
	ctx, cancel := context.WithCancel(context.Background())
	return &poetryApp{
		store: store, ctx: ctx, cancel: cancel,
		catalog: ui.NewSignal[*Catalog](nil),
		rows:    ui.NewSignalFunc([]WorkSummary(nil), slices.Equal),
		detail:  ui.NewSignal[*Work](nil),
		query:   ui.NewSignal(""), dynasty: ui.NewSignal("全部朝代"), kind: ui.NewSignal("全部体裁"),
		scope: ui.NewSignal("全部作品"), library: ui.NewSignal("分类"),
		categoryFind: ui.NewSignal(""), authorFind: ui.NewSignal(""), authorEra: ui.NewSignal("全部朝代"),
		press: ui.NewSignal("全部版本"), stage: ui.NewSignal("全部学段"),
		selectedCats: ui.NewSignalFunc([]Category(nil), slices.Equal),
		authorID:     ui.NewSignal(int64(0)), selectedID: ui.NewSignal(int64(0)),
		total: ui.NewSignal(0), page: ui.NewSignal(0), loading: ui.NewSignal(false),
		detailBusy: ui.NewSignal(false), favoriteBusy: ui.NewSignal(false), message: ui.NewSignal(""),
		settingsOpen: ui.NewSignal(false), preferences: ui.NewSignal(defaultPreferences()),
		sideWidth: ui.NewSignal(float32(246)), listWidth: ui.NewSignal(float32(314)),
	}
}

// Workers never read or write UI signals. Capture immutable inputs before
// launching, then apply results only inside the window's update queue.
func (a *poetryApp) post(fn func()) {
	if a.dispatch != nil {
		a.dispatch(func() {
			if a.ctx.Err() == nil {
				fn()
			}
		})
	}
}

func (a *poetryApp) run(fn func()) {
	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		fn()
	}()
}

func (a *poetryApp) loadCatalog() {
	if a.store == nil {
		return
	}
	a.loading.Set(true)
	a.run(func() {
		c, err := a.store.Catalog(a.ctx)
		a.post(func() {
			if err != nil {
				a.loading.Set(false)
				a.message.Set("载入目录失败：" + err.Error())
				return
			}
			a.catalog.Set(&c)
			a.requestSearch(false, false, 0)
		})
	})
}

func (a *poetryApp) filter() Filter {
	f := Filter{
		Query: a.query.Get(), AuthorID: a.authorID.Get(),
		Favorites: a.scope.Get() == "我的收藏", Page: a.page.Get(),
		Groups: make(map[string][]string),
	}
	if d := a.dynasty.Get(); d != "全部朝代" {
		f.Dynasty = d
	}
	f.Type = map[string]string{"诗": "shi", "词": "ci", "曲": "qu", "赋": "fu", "文": "wen"}[a.kind.Get()]
	for _, c := range a.selectedCats.Get() {
		f.Groups[c.Library] = append(f.Groups[c.Library], c.Name)
	}
	return f
}

func (a *poetryApp) changed() { a.requestSearch(true, false, 0) }

// pick=-1 chooses the last row when moving to the preceding page.
func (a *poetryApp) requestSearch(reset, debounce bool, pick int) {
	if a.store == nil || a.catalog.Get() == nil {
		return
	}
	if reset {
		a.page.Set(0)
	}
	if a.searchCancel != nil {
		a.searchCancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.searchCancel = cancel
	a.searchSerial++
	serial, filter := a.searchSerial, a.filter()
	a.loading.Set(true)
	a.run(func() {
		if debounce {
			timer := time.NewTimer(240 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
		result, err := a.store.Search(ctx, filter)
		a.post(func() {
			if serial != a.searchSerial {
				return
			}
			a.loading.Set(false)
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					a.message.Set("查询失败：" + err.Error())
				}
				return
			}
			a.rows.Set(result.Items)
			a.total.Set(result.Total)
			a.page.Set(result.Page)
			if len(result.Items) == 0 {
				a.clearDetail()
				return
			}
			id := a.selectedID.Get()
			index := slices.IndexFunc(result.Items, func(w WorkSummary) bool { return w.ID == id })
			if index < 0 || pick != 0 {
				index = 0
				if pick < 0 {
					index = len(result.Items) - 1
				}
				id = result.Items[index].ID
			}
			a.selectWork(id)
		})
	})
}

func (a *poetryApp) clearDetail() {
	if a.detailCancel != nil {
		a.detailCancel()
	}
	a.detailSerial++
	a.selectedID.Set(0)
	a.detail.Set(nil)
	a.detailBusy.Set(false)
}

func (a *poetryApp) selectWork(id int64) {
	if a.store == nil || id == 0 {
		return
	}
	if current := a.detail.Get(); current != nil && current.ID == id {
		for _, row := range a.rows.Get() {
			if row.ID == id && row.Favorite != current.Favorite {
				updated := *current
				updated.Favorite = row.Favorite
				a.detail.Set(&updated)
				break
			}
		}
		return
	}
	if a.detailCancel != nil {
		a.detailCancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.detailCancel = cancel
	a.detailSerial++
	serial := a.detailSerial
	a.selectedID.Set(id)
	a.detailBusy.Set(true)
	// Discard the previous article immediately so its actions cannot target a
	// different row while the new article is loading.
	a.detail.Set(nil)
	a.run(func() {
		w, err := a.store.Work(ctx, id)
		a.post(func() {
			if serial != a.detailSerial {
				return
			}
			a.detailBusy.Set(false)
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					a.message.Set("读取作品失败：" + err.Error())
				}
				return
			}
			a.detail.Set(w)
		})
	})
}

func (a *poetryApp) setFavorite(id int64, value bool) {
	if a.store == nil || a.favoriteBusy.Get() {
		return
	}
	a.favoriteBusy.Set(true)
	a.run(func() {
		// Closing the window cancels reads, but waits for this submitted write.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := a.store.SetFavorite(ctx, id, value)
		a.post(func() {
			a.favoriteBusy.Set(false)
			if err != nil {
				a.message.Set("收藏保存失败：" + err.Error())
				return
			}
			// Requery after writes to invalidate any list/detail request that
			// started before the write and might carry stale favorite status.
			a.requestSearch(false, false, 0)
		})
	})
}

func (a *poetryApp) toggleCategory(c Category) {
	items := slices.Clone(a.selectedCats.Get())
	index := slices.IndexFunc(items, func(v Category) bool { return v.ID == c.ID })
	if index >= 0 {
		items = slices.Delete(items, index, index+1)
	} else {
		items = append(items, c)
	}
	a.selectedCats.Set(items)
	a.changed()
}

func (a *poetryApp) resetFilters() {
	a.query.Set("")
	a.dynasty.Set("全部朝代")
	a.kind.Set("全部体裁")
	a.selectedCats.Set(nil)
	a.authorID.Set(0)
	a.changed()
}

func (a *poetryApp) pickAuthor(id int64) {
	a.authorID.Set(id)
	a.changed()
}

func (a *poetryApp) moveWork(delta int) {
	if a.loading.Get() || a.detailBusy.Get() {
		return
	}
	items := a.rows.Get()
	i := slices.IndexFunc(items, func(w WorkSummary) bool { return w.ID == a.selectedID.Get() })
	next := i + delta
	if i >= 0 && next >= 0 && next < len(items) {
		a.selectWork(items[next].ID)
		return
	}
	page := a.page.Get() + delta
	if page >= 0 && page*pageSize < a.total.Get() {
		a.page.Set(page)
		a.requestSearch(false, false, delta)
	}
}

func (a *poetryApp) loadPreferences(ctx context.Context) error {
	raw, err := a.store.Setting(ctx, "reading")
	if err != nil || raw == "" {
		return err
	}
	var p Preferences
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return fmt.Errorf("设置文件格式异常，已使用默认设置: %w", err)
	}
	a.preferences.Set(p.normalized())
	return nil
}

func (a *poetryApp) savePreferences() {
	if a.store == nil {
		return
	}
	p := a.preferences.Get()
	data, err := json.Marshal(p)
	if err != nil {
		a.message.Set(err.Error())
		return
	}
	a.prefsSerial++
	serial := a.prefsSerial
	a.run(func() {
		// Serial numbers preserve the newest setting even if goroutines obtain
		// the lock in a different order.
		a.prefsMu.Lock()
		defer a.prefsMu.Unlock()
		if serial < a.prefsSaved {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := a.store.SaveSetting(ctx, "reading", string(data))
		if err == nil {
			a.prefsSaved = serial
		} else {
			a.post(func() { a.message.Set("设置保存失败：" + err.Error()) })
		}
	})
}

func (a *poetryApp) visibleCategories() []Category {
	catalog := a.catalog.Get()
	library, query := a.library.Get(), strings.TrimSpace(a.categoryFind.Get())
	press, stage := a.press.Get(), a.stage.Get()
	if catalog == nil {
		return nil
	}
	var result []Category
	for _, c := range catalog.Categories {
		if c.Library != library || (query != "" && !strings.Contains(c.Name, query)) {
			continue
		}
		if library == "教材" {
			if press != "全部版本" && !(c.Press == press || (press == "未标注版本" && c.Press == "")) {
				continue
			}
			if !matchesSchoolStage(c.Name, stage) {
				continue
			}
		}
		result = append(result, c)
	}
	return result
}

func matchesSchoolStage(name, stage string) bool {
	switch stage {
	case "小学":
		return strings.HasPrefix(name, "小学")
	case "初中":
		return strings.HasPrefix(name, "初")
	case "高中":
		return strings.HasPrefix(name, "高")
	case "其他":
		return !strings.HasPrefix(name, "小学") && !strings.HasPrefix(name, "初") && !strings.HasPrefix(name, "高")
	default:
		return true
	}
}

func (a *poetryApp) visibleAuthors() []Author {
	catalog, query, era := a.catalog.Get(), strings.TrimSpace(a.authorFind.Get()), a.authorEra.Get()
	if catalog == nil {
		return nil
	}
	var result []Author
	for _, author := range catalog.Authors {
		if strings.Contains(author.Name, query) && (era == "全部朝代" || era == author.Dynasty) {
			result = append(result, author)
		}
	}
	return result
}

func (a *poetryApp) authorName() string {
	id, catalog := a.authorID.Get(), a.catalog.Get()
	if catalog != nil {
		for _, author := range catalog.Authors {
			if author.ID == id {
				return author.Name
			}
		}
	}
	return ""
}

func typeName(kind string) string {
	return map[string]string{"shi": "诗", "ci": "词", "qu": "曲", "fu": "赋", "wen": "文"}[kind]
}

func (a *poetryApp) menu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "阅读", Submenu: []*mygo.MenuItem{
			{Label: "搜索诗词", Accelerator: "CmdOrCtrl+F", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.window.Update(func() {
					if a.searchInput != nil {
						a.searchInput.Focus()
					}
				})
			}},
			{Label: "收藏 / 取消收藏", Accelerator: "CmdOrCtrl+D", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.window.Update(func() {
					if w := a.detail.Get(); w != nil && !a.loading.Get() {
						a.setFavorite(w.ID, !w.Favorite)
					}
				})
			}},
			{Label: "阅读设置", Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.window.Update(func() { a.settingsOpen.Set(true) })
			}},
		}},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu},
		{Role: mygo.RoleWindowMenu},
	})
}
