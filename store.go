package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed db.sqlite3
var catalogSource []byte

const pageSize = 50

var libraryOrder = []string{"分类", "教材", "诗集", "节日", "节气", "词牌", "未归类集合"}

type Category struct {
	ID                   int64
	Name, Library, Press string
	Slogan, Intro        string
	Count                int
}

func (c Category) Label() string {
	if c.Library == "教材" {
		press := c.Press
		if press == "" {
			press = "未标注版本"
		}
		return strings.TrimSpace(c.Name) + " · " + press
	}
	return strings.TrimSpace(c.Name)
}

type Author struct {
	ID                   int64
	Name, Dynasty, Intro string
	Count                int
}

type WorkSummary struct {
	ID, AuthorID                int64
	Name, Author, Dynasty, Type string
	Preview                     string
	Favorite                    bool
}

type Work struct {
	WorkSummary
	Foreword, Content, Intro, Annotation string
	Translation, Appreciation, Reviews   string
	Layout, AuthorIntro                  string
	AuthorCount                          int
	Categories                           []Category
}

type Filter struct {
	Query, Dynasty, Type string
	AuthorID             int64
	Groups               map[string][]string
	Favorites            bool
	Page                 int
}

type WorkPage struct {
	Items []WorkSummary
	Total int
	Page  int
}

type Catalog struct {
	Categories []Category
	Authors    []Author
	Dynasties  []string
	Works      int
}

// A pinned connection keeps the read-only corpus attachment available for every
// query. Only main (user.sqlite3) is writable; the bundled source is never opened
// for writing.
type Store struct {
	db   *sql.DB
	conn *sql.Conn
}

func databaseURI(path, mode string) string {
	u := url.URL{Scheme: "file", Path: path}
	q := url.Values{}
	q.Set("mode", mode)
	u.RawQuery = q.Encode()
	return u.String()
}

func prepareCatalog(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	hash := sha256.Sum256(catalogSource)
	path := filepath.Join(dir, fmt.Sprintf("catalog-v1-%x.sqlite3", hash[:8]))
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		return path, nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	f, err := os.CreateTemp(dir, "catalog-*.tmp")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(catalogSource); err != nil {
		f.Close()
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	db, err := sql.Open("sqlite", databaseURI(tmp, "rw"))
	if err != nil {
		return "", err
	}
	_, err = db.Exec(`
		CREATE INDEX IF NOT EXISTS app_works_author ON works(author_id, id);
		CREATE INDEX IF NOT EXISTS app_works_dynasty_type ON works(dynasty, type, id);
		CREATE INDEX IF NOT EXISTS app_works_type ON works(type, id);
		CREATE INDEX IF NOT EXISTS app_category_work ON category_works(category, work_id, ordernumber);
		CREATE INDEX IF NOT EXISTS app_work_category ON category_works(work_id, category);
		ANALYZE;
	`)
	closeErr := db.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

func OpenStore(dir string) (*Store, error) {
	catalog, err := prepareCatalog(dir)
	if err != nil {
		return nil, fmt.Errorf("准备诗词库: %w", err)
	}
	db, err := sql.Open("sqlite", databaseURI(filepath.Join(dir, "user.sqlite3"), "rwc"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(context.Background())
	if err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, conn: conn}
	fail := func(err error) (*Store, error) {
		s.Close()
		return nil, err
	}
	if _, err = conn.ExecContext(context.Background(), `
		PRAGMA busy_timeout=5000;
		CREATE TABLE IF NOT EXISTS favorites (
			work_id INTEGER PRIMARY KEY,
			created_at INTEGER NOT NULL
		);
		CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);
	`); err != nil {
		return fail(err)
	}
	if _, err = conn.ExecContext(context.Background(), "ATTACH DATABASE ? AS corpus", databaseURI(catalog, "ro")); err != nil {
		return fail(err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return errors.Join(s.conn.Close(), s.db.Close())
}

func (s *Store) Catalog(ctx context.Context) (Catalog, error) {
	var c Catalog
	rows, err := s.conn.QueryContext(ctx, `
		WITH counts AS (
			SELECT category, COUNT(DISTINCT work_id) n FROM corpus.category_works GROUP BY category
		)
		SELECT c.id, c.name, COALESCE(c.library,''), COALESCE(c.press,''),
		       COALESCE(c.slogan,''), COALESCE(c.intro,''), COALESCE(n,0)
		FROM corpus.categories c LEFT JOIN counts ON counts.category=c.name
		ORDER BY c.ordernumber, c.id`)
	if err != nil {
		return c, err
	}
	for rows.Next() {
		var item Category
		if err := rows.Scan(&item.ID, &item.Name, &item.Library, &item.Press, &item.Slogan, &item.Intro, &item.Count); err != nil {
			rows.Close()
			return c, err
		}
		c.Categories = append(c.Categories, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return c, err
	}
	rows, err = s.conn.QueryContext(ctx, `
		SELECT cw.category, COUNT(DISTINCT cw.work_id) FROM corpus.category_works cw
		WHERE NOT EXISTS (SELECT 1 FROM corpus.categories c WHERE c.name=cw.category)
		GROUP BY cw.category ORDER BY cw.category`)
	if err != nil {
		return c, err
	}
	for rows.Next() {
		item := Category{ID: -int64(len(c.Categories) + 1), Library: "未归类集合"}
		if err := rows.Scan(&item.Name, &item.Count); err != nil {
			rows.Close()
			return c, err
		}
		c.Categories = append(c.Categories, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return c, err
	}
	rows, err = s.conn.QueryContext(ctx, `
		SELECT a.id, a.name, COALESCE(a.dynasty,''), COALESCE(a.intro,''), COUNT(w.id)
		FROM corpus.authors a LEFT JOIN corpus.works w ON w.author_id=a.id
		GROUP BY a.id ORDER BY COUNT(w.id) DESC, a.id`)
	if err != nil {
		return c, err
	}
	for rows.Next() {
		var a Author
		if err := rows.Scan(&a.ID, &a.Name, &a.Dynasty, &a.Intro, &a.Count); err != nil {
			rows.Close()
			return c, err
		}
		c.Authors = append(c.Authors, a)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return c, err
	}
	rows, err = s.conn.QueryContext(ctx, "SELECT DISTINCT dynasty FROM corpus.works WHERE dynasty IS NOT NULL ORDER BY dynasty")
	if err != nil {
		return c, err
	}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return c, err
		}
		c.Dynasties = append(c.Dynasties, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return c, err
	}
	err = s.conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM corpus.works").Scan(&c.Works)
	return c, err
}

func filterSQL(f Filter) (string, []any) {
	parts := []string{"1=1"}
	var args []any
	if q := strings.TrimSpace(f.Query); q != "" {
		// Treat %, _ and backslash as literal search characters.
		q = "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
		parts = append(parts, `(w.name LIKE ? ESCAPE '\' OR w.author_name LIKE ? ESCAPE '\' OR w.content LIKE ? ESCAPE '\')`)
		args = append(args, q, q, q)
	}
	for _, v := range []struct{ column, value string }{{"dynasty", f.Dynasty}, {"type", f.Type}} {
		if v.value != "" {
			parts = append(parts, "w."+v.column+"=?")
			args = append(args, v.value)
		}
	}
	if f.AuthorID != 0 {
		parts = append(parts, "w.author_id=?")
		args = append(args, f.AuthorID)
	}
	keys := make([]string, 0, len(f.Groups))
	for group := range f.Groups {
		keys = append(keys, group)
	}
	sort.Strings(keys)
	for _, group := range keys {
		names := f.Groups[group]
		if len(names) == 0 {
			continue
		}
		// IN avoids correlated full scans; each dimension intersects a set of
		// work IDs, so duplicate links and overlapping groups cannot add rows.
		marks := strings.TrimSuffix(strings.Repeat("?,", len(names)), ",")
		parts = append(parts, "w.id IN (SELECT cw.work_id FROM corpus.category_works cw WHERE cw.category IN ("+marks+"))")
		for _, name := range names {
			args = append(args, name)
		}
	}
	if f.Favorites {
		parts = append(parts, "f.work_id IS NOT NULL")
	}
	return strings.Join(parts, " AND "), args
}

func (s *Store) Search(ctx context.Context, f Filter) (WorkPage, error) {
	var p WorkPage
	where, args := filterSQL(f)
	from := " FROM corpus.works w LEFT JOIN favorites f ON f.work_id=w.id WHERE " + where
	if err := s.conn.QueryRowContext(ctx, "SELECT COUNT(*)"+from, args...).Scan(&p.Total); err != nil {
		return p, err
	}
	p.Page = max(0, min(f.Page, max(0, (p.Total-1)/pageSize)))
	order := "w.id"
	if f.Favorites {
		order = "f.created_at DESC, w.id"
	} else {
		var names []string
		for _, group := range f.Groups {
			names = append(names, group...)
		}
		if len(names) == 1 {
			order = "(SELECT MIN(cw.ordernumber) FROM corpus.category_works cw WHERE cw.work_id=w.id AND cw.category=?), w.id"
			args = append(args, names[0])
		}
	}
	args = append(args, pageSize, p.Page*pageSize)
	rows, err := s.conn.QueryContext(ctx, `
		SELECT w.id, COALESCE(w.author_id,0), COALESCE(w.name,''), COALESCE(w.author_name,''),
		       COALESCE(w.dynasty,''), COALESCE(w.type,''), substr(COALESCE(w.content,''),1,90),
		       f.work_id IS NOT NULL`+from+" ORDER BY "+order+" LIMIT ? OFFSET ?", args...)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var w WorkSummary
		if err := rows.Scan(&w.ID, &w.AuthorID, &w.Name, &w.Author, &w.Dynasty, &w.Type, &w.Preview, &w.Favorite); err != nil {
			return p, err
		}
		w.Preview = strings.Join(strings.Fields(w.Preview), " ")
		p.Items = append(p.Items, w)
	}
	return p, rows.Err()
}

func (s *Store) Work(ctx context.Context, id int64) (*Work, error) {
	w := new(Work)
	err := s.conn.QueryRowContext(ctx, `
		SELECT w.id, COALESCE(w.author_id,0), COALESCE(w.name,''), COALESCE(w.author_name,''),
		       COALESCE(w.dynasty,''), COALESCE(w.type,''), f.work_id IS NOT NULL,
		       COALESCE(w.foreword,''), COALESCE(w.content,''), COALESCE(w.intro,''),
		       COALESCE(w.annotation,''), COALESCE(w.translation,''), COALESCE(w.appreciation,''),
		       COALESCE(w.famous_reviews,''), COALESCE(w.layout,''), COALESCE(a.intro,''),
		       (SELECT COUNT(*) FROM corpus.works aw WHERE aw.author_id=w.author_id)
		FROM corpus.works w LEFT JOIN corpus.authors a ON a.id=w.author_id
		LEFT JOIN favorites f ON f.work_id=w.id WHERE w.id=?`, id).Scan(
		&w.ID, &w.AuthorID, &w.Name, &w.Author, &w.Dynasty, &w.Type, &w.Favorite,
		&w.Foreword, &w.Content, &w.Intro, &w.Annotation, &w.Translation, &w.Appreciation,
		&w.Reviews, &w.Layout, &w.AuthorIntro, &w.AuthorCount)
	if err != nil {
		return nil, err
	}
	rows, err := s.conn.QueryContext(ctx, `
		SELECT DISTINCT COALESCE(c.id,0), cw.category, COALESCE(c.library,'未归类集合'), COALESCE(c.press,'')
		FROM corpus.category_works cw LEFT JOIN corpus.categories c ON c.name=cw.category
		WHERE cw.work_id=? ORDER BY c.library, c.ordernumber, cw.category`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Library, &c.Press); err != nil {
			return nil, err
		}
		w.Categories = append(w.Categories, c)
	}
	return w, rows.Err()
}

func (s *Store) SetFavorite(ctx context.Context, id int64, favorite bool) error {
	if !favorite {
		_, err := s.conn.ExecContext(ctx, "DELETE FROM favorites WHERE work_id=?", id)
		return err
	}
	var exists bool
	if err := s.conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM corpus.works WHERE id=?)", id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return sql.ErrNoRows
	}
	_, err := s.conn.ExecContext(ctx, "INSERT INTO favorites(work_id,created_at) VALUES(?,?) ON CONFLICT(work_id) DO NOTHING", id, time.Now().UnixNano())
	return err
}

func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var value string
	err := s.conn.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

func (s *Store) SaveSetting(ctx context.Context, key, value string) error {
	_, err := s.conn.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}
