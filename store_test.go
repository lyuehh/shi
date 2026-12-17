package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func TestCatalogAndDataQuality(t *testing.T) {
	s := testStore(t)
	c, err := s.Catalog(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if c.Works != 10273 || len(c.Authors) != 1621 || len(c.Categories) != 364 {
		t.Fatalf("unexpected catalog: works=%d authors=%d categories=%d", c.Works, len(c.Authors), len(c.Categories))
	}
	groups := map[string]int{}
	for _, cat := range c.Categories {
		groups[cat.Library]++
		if cat.Name == "清明" && cat.Count != 12 {
			t.Errorf("Qingming not deduplicated: %+v", cat)
		}
	}
	for group, count := range map[string]int{"分类": 51, "教材": 32, "诗集": 45, "节日": 8, "节气": 24, "词牌": 187, "未归类集合": 17} {
		if groups[group] != count {
			t.Errorf("%s: got %d want %d", group, groups[group], count)
		}
	}
	i := slices.IndexFunc(c.Authors, func(a Author) bool { return a.Name == "苏轼" })
	if i < 0 || c.Authors[i].Count != 261 {
		t.Fatal("author counts should use actual works")
	}
}

func TestSearchFilters(t *testing.T) {
	s := testStore(t)
	cases := []struct {
		name string
		f    Filter
		want int
	}{
		{"all", Filter{}, 10273},
		{"author", Filter{AuthorID: 10041}, 144},
		{"festival", Filter{Groups: map[string][]string{"节日": {"清明"}}}, 12},
		{"solar term", Filter{Groups: map[string][]string{"节气": {"清明"}}}, 12},
		{"overlapping dimensions", Filter{Groups: map[string][]string{"节日": {"清明"}, "节气": {"清明"}}}, 12},
		{"empty", Filter{Query: "这不是任何诗词标题_xyz"}, 0},
		{"sql injection", Filter{Query: "' OR 1=1 --"}, 0},
		{"percent is literal", Filter{Query: "%"}, 0},
		{"underscore is literal", Filter{Query: "_"}, 2},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			p, err := s.Search(t.Context(), tt.f)
			if err != nil {
				t.Fatal(err)
			}
			if p.Total != tt.want {
				t.Fatalf("total=%d want=%d", p.Total, tt.want)
			}
			seen := map[int64]bool{}
			for _, w := range p.Items {
				if seen[w.ID] {
					t.Fatalf("duplicate work %d", w.ID)
				}
				seen[w.ID] = true
			}
		})
	}
	for _, group := range libraryOrder {
		var category string
		catalog, err := s.Catalog(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range catalog.Categories {
			if c.Library == group {
				category = c.Name
				break
			}
		}
		page, err := s.Search(t.Context(), Filter{Groups: map[string][]string{group: {category}}})
		if err != nil || page.Total == 0 {
			t.Fatalf("dimension %s not usable: %+v %v", group, page, err)
		}
	}
}

func TestFilterUnionIntersectionAndPagination(t *testing.T) {
	s := testStore(t)
	f := Filter{Groups: map[string][]string{"分类": {"月", "思乡"}, "诗集": {"唐诗三百首"}}, Dynasty: "唐", Type: "shi", AuthorID: 10041}
	p, err := s.Search(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	var expected int
	err = s.conn.QueryRowContext(t.Context(), `
		SELECT COUNT(*) FROM corpus.works w WHERE w.author_id=10041 AND w.dynasty='唐' AND w.type='shi'
		AND EXISTS(SELECT 1 FROM corpus.category_works c WHERE c.work_id=w.id AND c.category IN ('月','思乡'))
		AND EXISTS(SELECT 1 FROM corpus.category_works c WHERE c.work_id=w.id AND c.category='唐诗三百首')`).Scan(&expected)
	if err != nil || expected == 0 || p.Total != expected {
		t.Fatalf("intersection: got=%d want=%d err=%v", p.Total, expected, err)
	}
	first, err := s.Search(t.Context(), Filter{AuthorID: 10041})
	if err != nil {
		t.Fatal(err)
	}
	last, err := s.Search(t.Context(), Filter{AuthorID: 10041, Page: 999})
	if err != nil || last.Page != 2 || len(last.Items) != 44 {
		t.Fatalf("last page: %+v %v", last, err)
	}
	for _, a := range first.Items {
		if slices.ContainsFunc(last.Items, func(b WorkSummary) bool { return a.ID == b.ID }) {
			t.Fatal("pages overlap")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Search(ctx, Filter{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled query, got %v", err)
	}
}

func TestWorkDetailsAndReadOnlyCorpus(t *testing.T) {
	s := testStore(t)
	before := sha256.Sum256(catalogSource)
	w, err := s.Work(t.Context(), 10020)
	if err != nil {
		t.Fatal(err)
	}
	if w.Name != "问刘十九" || w.Layout != "center" || w.Annotation == "" || w.Translation == "" || len(w.Categories) == 0 {
		t.Fatalf("missing article fields: %+v", w)
	}
	if _, err := s.Work(t.Context(), -1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown work: %v", err)
	}
	if _, err := s.conn.ExecContext(t.Context(), "UPDATE corpus.works SET name='changed' WHERE id=10020"); err == nil {
		t.Fatal("content attachment is writable")
	}
	original, err := os.ReadFile("db.sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	if before != sha256.Sum256(original) {
		t.Fatal("original database was modified")
	}
}

func TestFavoritesAndPreferencesSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	for _, id := range []int64{10020, 10020, 10024} {
		if err := s.SetFavorite(t.Context(), id, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetFavorite(t.Context(), -999, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("invalid favorite accepted: %v", err)
	}
	p, err := s.Search(t.Context(), Filter{Favorites: true})
	if err != nil || p.Total != 2 || p.Items[0].ID != 10024 || !p.Items[0].Favorite {
		t.Fatalf("favorite order/idempotence failed: %+v %v", p, err)
	}
	p, err = s.Search(t.Context(), Filter{Favorites: true, AuthorID: 10005})
	if err != nil || p.Total != 1 || p.Items[0].ID != 10020 {
		t.Fatalf("favorite + author filter failed: %+v %v", p, err)
	}
	if err := s.SaveSetting(t.Context(), "reading", `{"fontSize":26,"lineHeight":2,"appearance":"深色"}`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.Search(t.Context(), Filter{Favorites: true})
	if err != nil || p.Total != 2 {
		t.Fatalf("favorites lost after restart: %+v %v", p, err)
	}
	a := newPoetryApp(s)
	defer a.cancel()
	if err := a.loadPreferences(t.Context()); err != nil || a.preferences.Get().FontSize != 26 {
		t.Fatalf("reading settings lost: %v", err)
	}
	if err := s.SetFavorite(t.Context(), 10020, false); err != nil {
		t.Fatal(err)
	}
	w, err := s.Work(t.Context(), 10020)
	if err != nil || w.Favorite {
		t.Fatalf("favorite removal failed: %+v %v", w, err)
	}
	matches, err := filepath.Glob(filepath.Join(dir, "catalog-*.sqlite3"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("cache should be reused: %v %v", matches, err)
	}
}
