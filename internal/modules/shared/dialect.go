package shared

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"nibasuperapps/internal/config"
)

// Dialect represents a supported relational database engine in nibasuperapps v2.
type Dialect string

const (
	DialectSQLite Dialect = "sqlite"
	DialectMySQL  Dialect = "mysql"
)

// DetectDialect inspects the underlying driver of db to determine whether it is
// SQLite or MySQL, falling back to config.IsMySQL() if the driver is wrapped.
func DetectDialect(db *sql.DB) Dialect {
	if db != nil {
		driverName := strings.ToLower(fmt.Sprintf("%T", db.Driver()))
		switch {
		case strings.Contains(driverName, "mysql"):
			return DialectMySQL
		case strings.Contains(driverName, "sqlite"):
			return DialectSQLite
		}
	}
	if config.IsMySQL() {
		return DialectMySQL
	}
	return DialectSQLite
}

// String returns the canonical lowercase dialect name.
func (d Dialect) String() string {
	if d == DialectMySQL {
		return string(DialectMySQL)
	}
	return string(DialectSQLite)
}

// IsMySQL reports whether the dialect is MySQL 8+.
func (d Dialect) IsMySQL() bool {
	return d == DialectMySQL
}

// IsSQLite reports whether the dialect is SQLite.
func (d Dialect) IsSQLite() bool {
	return !d.IsMySQL()
}

// AutoIncrementPK returns the standard 32/64-bit auto-increment primary key DDL fragment.
func (d Dialect) AutoIncrementPK() string {
	if d.IsMySQL() {
		return "INT PRIMARY KEY AUTO_INCREMENT"
	}
	return "INTEGER PRIMARY KEY AUTOINCREMENT"
}

// BigIntAutoIncrementPK returns the 64-bit auto-increment primary key DDL fragment.
func (d Dialect) BigIntAutoIncrementPK() string {
	if d.IsMySQL() {
		return "BIGINT PRIMARY KEY AUTO_INCREMENT"
	}
	return "INTEGER PRIMARY KEY AUTOINCREMENT"
}

// InsertIgnoreVerb returns the engine-specific duplicate-safe INSERT verb.
func (d Dialect) InsertIgnoreVerb() string {
	if d.IsMySQL() {
		return "INSERT IGNORE"
	}
	return "INSERT OR IGNORE"
}

// BooleanType returns the engine-specific column type for 0/1 boolean flags.
func (d Dialect) BooleanType() string {
	if d.IsMySQL() {
		return "TINYINT(1)"
	}
	return "INTEGER"
}

// TableOptions returns trailing table storage options for MySQL (InnoDB + utf8mb4)
// and an empty string for SQLite.
func (d Dialect) TableOptions() string {
	if d.IsMySQL() {
		return " ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci"
	}
	return ""
}

// Placeholders generates count comma-separated "?" SQL placeholders for batch IN clauses.
func Placeholders(count int) string {
	if count <= 0 {
		return ""
	}
	if count == 1 {
		return "?"
	}
	return strings.Repeat("?, ", count-1) + "?"
}

// SafeSortColumn maps a client-supplied sort key through an explicit allowlist to
// prevent SQL injection in dynamic ORDER BY clauses.
func SafeSortColumn(requested string, allowlist map[string]string, fallback string) string {
	key := strings.ToLower(strings.TrimSpace(requested))
	if col, ok := allowlist[key]; ok && col != "" {
		return col
	}
	return fallback
}

// SortDirection normalizes a sort direction into strictly "ASC" or "DESC".
func SortDirection(requested string, defaultDesc bool) string {
	switch strings.ToLower(strings.TrimSpace(requested)) {
	case "asc":
		return "ASC"
	case "desc":
		return "DESC"
	default:
		if defaultDesc {
			return "DESC"
		}
		return "ASC"
	}
}

// PrefixLikePattern escapes SQL LIKE metacharacters and appends a trailing "%"
// for index-friendly prefix searches (avoiding leading "%kata%" full scans).
func PrefixLikePattern(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(trimmed) + "%"
}

// HalfOpenDateRange converts inclusive calendar start/end dates into a SARGable
// half-open datetime interval [start 00:00:00, (end+1d) 00:00:00) so callers can
// filter indexed DATETIME columns with `col >= ? AND col < ?` instead of DATE(col).
func HalfOpenDateRange(startDate, endDate time.Time) (startStr, endExclusiveStr string) {
	s := time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, startDate.Location())
	e := time.Date(endDate.Year(), endDate.Month(), endDate.Day(), 0, 0, 0, 0, endDate.Location()).AddDate(0, 0, 1)
	return s.Format("2006-01-02 15:04:05"), e.Format("2006-01-02 15:04:05")
}

// DateRangeStrings parses "YYYY-MM-DD" strings and returns a SARGable half-open datetime range.
func DateRangeStrings(startDate, endDate string) (startStr, endExclusiveStr string, err error) {
	s, err := time.Parse("2006-01-02", strings.TrimSpace(startDate))
	if err != nil {
		return "", "", fmt.Errorf("tanggal awal tidak valid: %w", err)
	}
	e, err := time.Parse("2006-01-02", strings.TrimSpace(endDate))
	if err != nil {
		return "", "", fmt.Errorf("tanggal akhir tidak valid: %w", err)
	}
	if e.Before(s) {
		return "", "", fmt.Errorf("tanggal akhir tidak boleh sebelum tanggal awal")
	}
	startOut, endOut := HalfOpenDateRange(s, e)
	return startOut, endOut, nil
}

// HalfOpenMonthRange returns the SARGable half-open datetime range for a calendar month.
func HalfOpenMonthRange(year int, month time.Month) (startStr, endExclusiveStr string) {
	s := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	e := s.AddDate(0, 1, 0)
	return s.Format("2006-01-02 15:04:05"), e.Format("2006-01-02 15:04:05")
}

// TableExists checks whether a table exists in SQLite or MySQL 8+ so cross-module
// hooks can degrade gracefully when optional domain tables are not yet migrated.
func TableExists(ctx context.Context, exec SQLExecutor, dialect Dialect, tableName string) (bool, error) {
	tableName = strings.TrimSpace(tableName)
	if tableName == "" {
		return false, nil
	}
	var count int
	if dialect.IsMySQL() {
		err := exec.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`,
			tableName,
		).Scan(&count)
		return count > 0, err
	}
	err := exec.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
		tableName,
	).Scan(&count)
	return count > 0, err
}
