package main

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func loadedView(t *testing.T) (*poetryApp, *ui.Tester) {
	t.Helper()
	store := testStore(t)
	a := newPoetryApp(store)
	tester := ui.NewTester(a.view, 1240, 780)
	t.Cleanup(func() {
		a.cancel()
		a.workers.Wait()
		tester.Close()
	})
	a.loadCatalog()
	drainUI(a, tester)
	return a, tester
}

// A completed callback can start the next stage (catalog -> page -> article).
func drainUI(a *poetryApp, tester *ui.Tester) {
	for range 4 {
		a.workers.Wait()
		tester.Frame()
	}
}

func saveScreenshot(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("SHI_TEST_SCREENSHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, tester.Image()); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestNativeViewAndResponsiveLayout(t *testing.T) {
	a, tester := loadedView(t)
	for _, text := range []string{"拾诗", "全部作品", "我的收藏", "临江仙", "苏轼", "原文与资料"} {
		if !tester.HasText(text) {
			t.Errorf("missing %q in %q", text, tester.Texts())
		}
	}
	if a.total.Get() != 10273 || a.detail.Get() == nil {
		t.Fatal("catalog did not load through background tasks")
	}
	saveScreenshot(t, tester, "shi-light")
	for _, size := range [][2]float32{{1040, 660}, {1500, 940}} {
		tester.Resize(size[0], size[1])
		for _, label := range []string{"搜索诗词", "阅读设置", "下一页", "下一篇", "浏览维度"} {
			box, ok := tester.Find(label)
			if !ok || box.W <= 0 || box.H <= 0 || box.X < 0 || box.Y < 0 ||
				box.X+box.W > size[0]+1 || box.Y+box.H > size[1]+1 {
				t.Errorf("%s outside %v: %+v exists=%v", label, size, box, ok)
			}
		}
	}
	tester.Resize(1240, 780)
	tester.SetDark(true)
	saveScreenshot(t, tester, "shi-dark")
	if !tester.HasText("临江仙") {
		t.Fatal("dark mode lost article")
	}
	if len(tester.Untracked()) > 0 || len(tester.OwnedWrites()) > 0 {
		t.Errorf("reactive violations: untracked=%v writes=%v", tester.Untracked(), tester.OwnedWrites())
	}
}

func TestNativeFilterAuthorAndFavorites(t *testing.T) {
	a, tester := loadedView(t)
	// A click in the category browser must modify the filter, not only its look.
	if err := tester.Click("爱"); err != nil {
		t.Fatal(err)
	}
	drainUI(a, tester)
	if len(a.selectedCats.Get()) != 1 || a.total.Get() != 33 {
		t.Fatalf("category click not applied: cats=%v count=%d", a.selectedCats.Get(), a.total.Get())
	}
	if err := tester.Click("清空条件"); err != nil {
		t.Fatal(err)
	}
	drainUI(a, tester)
	a.library.Set("作者")
	a.authorFind.Set("李白")
	tester.Frame()
	if err := tester.Click("李白"); err != nil {
		t.Fatal(err)
	}
	drainUI(a, tester)
	if a.authorID.Get() != 10041 || a.total.Get() != 144 {
		t.Fatalf("author not applied: id=%d count=%d", a.authorID.Get(), a.total.Get())
	}
	w := a.detail.Get()
	if w == nil {
		t.Fatal("article missing")
	}
	if err := tester.Click("收藏"); err != nil {
		t.Fatal(err)
	}
	drainUI(a, tester)
	if !a.detail.Get().Favorite || !tester.HasText("取消收藏") {
		t.Fatal("favorite state not synchronized")
	}
	if err := tester.Click("我的收藏"); err != nil {
		t.Fatal(err)
	}
	drainUI(a, tester)
	if a.total.Get() != 1 || a.detail.Get().ID != w.ID {
		t.Fatal("favorite missing from collection")
	}
	if err := tester.Click("取消收藏"); err != nil {
		t.Fatal(err)
	}
	drainUI(a, tester)
	if a.total.Get() != 0 || a.detail.Get() != nil {
		t.Fatal("removed favorite still selected")
	}
}

func TestRapidSearchAndSettings(t *testing.T) {
	a, tester := loadedView(t)
	a.query.Set("李白")
	a.requestSearch(true, true, 0)
	a.query.Set("问刘十九")
	a.requestSearch(true, true, 0)
	drainUI(a, tester)
	if a.total.Get() != 1 || a.detail.Get() == nil || a.detail.Get().Name != "问刘十九" {
		t.Fatalf("stale search won: total=%d detail=%+v", a.total.Get(), a.detail.Get())
	}
	saveScreenshot(t, tester, "shi-poem")
	if err := tester.Click("阅读设置"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("恢复默认") || !tester.HasText("正文字号") {
		t.Fatalf("settings not shown: %q", tester.Texts())
	}
	if err := tester.Click("外观"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("深色"); err != nil {
		t.Fatal(err)
	}
	drainUI(a, tester)
	if a.preferences.Get().Appearance != "深色" {
		t.Fatal("appearance not applied")
	}
	saveScreenshot(t, tester, "shi-settings")
	if err := tester.Click("完成"); err != nil {
		t.Fatal(err)
	}
	raw, err := a.store.Setting(t.Context(), "reading")
	if err != nil || raw == "" {
		t.Fatalf("settings not saved: %q %v", raw, err)
	}
	// A real click through the reading section opens supplementary text.
	if err := tester.Click("译文"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("酿好了淡绿的米酒") {
		t.Fatal("translation not expanded")
	}
	a.setFavorite(a.detail.Get().ID, true)
	drainUI(a, tester)
	if !tester.HasText("酿好了淡绿的米酒") {
		t.Fatal("adding a favorite reset the reading section")
	}
}

func TestCategoryBrowserAndPreferences(t *testing.T) {
	a, tester := loadedView(t)
	a.library.Set("教材")
	a.press.Set("部编版")
	a.stage.Set("小学")
	tester.Frame()
	if got := a.visibleCategories(); len(got) != 6 {
		t.Fatalf("textbook version/stage: %v", got)
	}
	a.library.Set("词牌")
	a.categoryFind.Set("临江仙")
	tester.Frame()
	cats := a.visibleCategories()
	if len(cats) != 1 || cats[0].Name != "临江仙" {
		t.Fatalf("tune search: %+v", cats)
	}
	p := (Preferences{FontSize: 500, LineHeight: -1, Appearance: "bad"}).normalized()
	if p != defaultPreferences() {
		t.Fatalf("invalid preferences not normalized: %+v", p)
	}
	if !slices.Contains(a.dynastyOptions(), "唐") {
		t.Fatal("dynasty missing")
	}
}

func TestReadingAcrossPagesAndLongArticle(t *testing.T) {
	a, tester := loadedView(t)
	last := a.rows.Get()[pageSize-1].ID
	a.selectWork(last)
	drainUI(a, tester)
	a.moveWork(1)
	drainUI(a, tester)
	if a.page.Get() != 1 || a.selectedID.Get() != a.rows.Get()[0].ID {
		t.Fatal("next article did not cross page boundary")
	}
	a.moveWork(-1)
	drainUI(a, tester)
	if a.page.Get() != 0 || a.selectedID.Get() != last {
		t.Fatal("previous article did not return to previous page's last row")
	}
	var id int64
	if err := a.store.conn.QueryRowContext(t.Context(), "SELECT id FROM corpus.works ORDER BY length(content) DESC LIMIT 1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	a.selectWork(id)
	drainUI(a, tester)
	if a.detail.Get() == nil || len([]rune(a.detail.Get().Content)) < 20000 {
		t.Fatal("long article not loaded")
	}
	tester.Scroll(ui.Point{X: 1000, Y: 550}, 0, 1500)
	tester.Frame()
	saveScreenshot(t, tester, "shi-long-article")
}

func TestSubmittedFavoriteFinishesOnClose(t *testing.T) {
	a, tester := loadedView(t)
	id := a.detail.Get().ID
	a.setFavorite(id, true)
	a.cancel()
	a.workers.Wait()
	w, err := a.store.Work(t.Context(), id)
	if err != nil || !w.Favorite {
		t.Fatalf("closing canceled a submitted favorite: %+v %v", w, err)
	}
	tester.Frame()
}
