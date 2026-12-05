package shared

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestDialectHelpers(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()

	assert.Equal(t, DialectSQLite, DetectDialect(db))
	assert.True(t, DialectSQLite.IsSQLite())
	assert.False(t, DialectSQLite.IsMySQL())
	assert.Equal(t, "INTEGER PRIMARY KEY AUTOINCREMENT", DialectSQLite.AutoIncrementPK())
	assert.Equal(t, "INSERT OR IGNORE", DialectSQLite.InsertIgnoreVerb())
	assert.Equal(t, "", DialectSQLite.TableOptions())

	assert.True(t, DialectMySQL.IsMySQL())
	assert.Equal(t, "INT PRIMARY KEY AUTO_INCREMENT", DialectMySQL.AutoIncrementPK())
	assert.Equal(t, "BIGINT PRIMARY KEY AUTO_INCREMENT", DialectMySQL.BigIntAutoIncrementPK())
	assert.Equal(t, "INSERT IGNORE", DialectMySQL.InsertIgnoreVerb())
	assert.Equal(t, "TINYINT(1)", DialectMySQL.BooleanType())
	assert.Contains(t, DialectMySQL.TableOptions(), "InnoDB")

	assert.Equal(t, "", Placeholders(0))
	assert.Equal(t, "?", Placeholders(1))
	assert.Equal(t, "?, ?, ?", Placeholders(3))

	allow := map[string]string{
		"name":       "s.name",
		"created_at": "s.created_at",
	}
	assert.Equal(t, "s.name", SafeSortColumn("NAME", allow, "s.id"))
	assert.Equal(t, "s.id", SafeSortColumn("name; DROP TABLE students", allow, "s.id"))
	assert.Equal(t, "ASC", SortDirection("asc", true))
	assert.Equal(t, "DESC", SortDirection("invalid", true))
	assert.Equal(t, `2026\_01\%\\test%`, PrefixLikePattern(`  2026_01%\test  `))

	start, end, err := DateRangeStrings("2026-12-01", "2026-12-31")
	require.NoError(t, err)
	assert.Equal(t, "2026-12-01 00:00:00", start)
	assert.Equal(t, "2027-01-01 00:00:00", end)

	_, _, err = DateRangeStrings("2026-12-10", "2026-12-01")
	assert.Error(t, err)

	mStart, mEnd := HalfOpenMonthRange(2026, time.February)
	assert.Equal(t, "2026-02-01 00:00:00", mStart)
	assert.Equal(t, "2026-03-01 00:00:00", mEnd)
}

func TestWithTxCommitAndRollback(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()

	_, err = db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY AUTOINCREMENT, val TEXT NOT NULL)`)
	require.NoError(t, err)

	ctx := context.Background()
	err = WithTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
		_, e := tx.ExecContext(ctx, `INSERT INTO items (val) VALUES ('ok')`)
		return e
	})
	require.NoError(t, err)

	errBoom := errors.New("boom")
	err = WithTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
		_, e := tx.ExecContext(ctx, `INSERT INTO items (val) VALUES ('rolled-back')`)
		if e != nil {
			return e
		}
		return errBoom
	})
	assert.ErrorIs(t, err, errBoom)

	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&count))
	assert.Equal(t, 1, count)

	assert.Panics(t, func() {
		_ = WithTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
			_, _ = tx.ExecContext(ctx, `INSERT INTO items (val) VALUES ('panicked')`)
			panic("unexpected failure")
		})
	})
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&count))
	assert.Equal(t, 1, count)
}

func TestPaginationHelpers(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/?cursor=42&limit=500&order=asc", nil)
	c := e.NewContext(req, httptest.NewRecorder())

	pr := ParsePageRequest(c, DefaultPageLimit, true)
	assert.Equal(t, int64(42), pr.Cursor)
	assert.Equal(t, MaxPageLimit, pr.Limit)
	assert.Equal(t, MaxPageLimit+1, pr.FetchLimit())
	assert.False(t, pr.Desc)

	clause, args, err := CursorCondition("l.id", 42, true)
	require.NoError(t, err)
	assert.Equal(t, "l.id < ?", clause)
	assert.Equal(t, []any{int64(42)}, args)

	clause, args, err = CursorCondition("l.id", 0, true)
	require.NoError(t, err)
	assert.Equal(t, "", clause)
	assert.Nil(t, args)

	_, _, err = CursorCondition("l.id; DROP TABLE x", 10, true)
	assert.Error(t, err)

	type row struct{ ID int64 }
	page := BuildKeysetPage([]row{{ID: 10}, {ID: 9}, {ID: 8}}, 2, func(r row) int64 { return r.ID })
	assert.Len(t, page.Items, 2)
	assert.True(t, page.HasMore)
	require.NotNil(t, page.NextCursor)
	assert.Equal(t, int64(9), *page.NextCursor)

	lastPage := BuildKeysetPage([]row{{ID: 8}}, 2, func(r row) int64 { return r.ID })
	assert.Len(t, lastPage.Items, 1)
	assert.False(t, lastPage.HasMore)
	assert.Nil(t, lastPage.NextCursor)
}

func TestResponseHelpers(t *testing.T) {
	e := echo.New()

	rec := httptest.NewRecorder()
	c := e.NewContext(httptest.NewRequest(http.MethodGet, "/", nil), rec)
	page := BuildKeysetPage([]string{"a", "b", "c"}, 2, nil)
	require.NoError(t, OKPaginated(c, page, "loaded"))
	assert.Equal(t, http.StatusOK, rec.Code)

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, true, body["success"])
	assert.Equal(t, "loaded", body["message"])
	meta, ok := body["meta"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, true, meta["has_more"])

	recErr := httptest.NewRecorder()
	cErr := e.NewContext(httptest.NewRequest(http.MethodGet, "/", nil), recErr)
	require.NoError(t, Forbidden(cErr, ""))
	assert.Equal(t, http.StatusForbidden, recErr.Code)
}
