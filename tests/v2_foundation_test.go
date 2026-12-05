package tests

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/database"
	"nibasuperapps/internal/modules/shared"
)

func TestV2Foundation_SchemaMigrationsInSetupTestApp(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	var tableCount int
	err := app.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations'`).Scan(&tableCount)
	require.NoError(t, err)
	assert.Equal(t, 1, tableCount)

	m, err := database.NewMigrator(app.DB, shared.DialectSQLite, database.Migration{
		Version: "999_test_foundation",
		Name:    "test_foundation_marker",
		SQLite: []string{
			`CREATE TABLE IF NOT EXISTS v2_foundation_probe (id INTEGER PRIMARY KEY AUTOINCREMENT, code VARCHAR(32) NOT NULL)`,
		},
	})
	require.NoError(t, err)

	ctx := context.Background()
	res1, err := m.Apply(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"999_test_foundation"}, res1.Applied)

	res2, err := m.Apply(ctx)
	require.NoError(t, err)
	assert.Empty(t, res2.Applied)
	assert.Equal(t, []string{"999_test_foundation"}, res2.Skipped)
}

func TestV2Foundation_SharedPaginationTxAndResponseIntegration(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	ctx := context.Background()
	err := shared.WithTx(ctx, app.DB, func(ctx context.Context, tx *sql.Tx) error {
		for _, name := range []string{"Alpha", "Beta", "Gamma"} {
			if _, e := tx.ExecContext(ctx, `INSERT INTO majors (name) VALUES (?)`, name); e != nil {
				return e
			}
		}
		return nil
	})
	require.NoError(t, err)

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/v2/majors?limit=2", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	pr := shared.ParsePageRequest(c, shared.DefaultPageLimit, true)
	clause, args, err := shared.CursorCondition("id", pr.Cursor, pr.Desc)
	require.NoError(t, err)

	query := `SELECT id, name FROM majors`
	if clause != "" {
		query += ` WHERE ` + clause
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, pr.FetchLimit())

	rows, err := app.DB.QueryContext(ctx, query, args...)
	require.NoError(t, err)
	defer rows.Close()

	type majorRow struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	var fetched []majorRow
	for rows.Next() {
		var r majorRow
		require.NoError(t, rows.Scan(&r.ID, &r.Name))
		fetched = append(fetched, r)
	}
	require.NoError(t, rows.Err())

	page := shared.BuildKeysetPage(fetched, pr.Limit, func(r majorRow) int64 { return r.ID })
	require.NoError(t, shared.OKPaginated(c, page, "ok"))
	assert.Equal(t, http.StatusOK, rec.Code)

	var envelope struct {
		Success bool       `json:"success"`
		Data    []majorRow `json:"data"`
		Meta    struct {
			HasMore    bool   `json:"has_more"`
			NextCursor *int64 `json:"next_cursor"`
			Limit      int    `json:"limit"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
	assert.True(t, envelope.Success)
	assert.Len(t, envelope.Data, 2)
	assert.True(t, envelope.Meta.HasMore)
	require.NotNil(t, envelope.Meta.NextCursor)
}
