package shared

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
)

const (
	DefaultPageLimit = 50
	MaxPageLimit     = 200
)

var safeColumnPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*)?$`)

// PageRequest carries keyset (cursor) pagination parameters for long transaction lists.
type PageRequest struct {
	Cursor int64
	Limit  int
	Desc   bool
}

// ParsePageRequest extracts cursor, limit, and optional order from Echo query params.
func ParsePageRequest(c echo.Context, defaultLimit int, defaultDesc bool) PageRequest {
	req := PageRequest{
		Limit: defaultLimit,
		Desc:  defaultDesc,
	}
	if c == nil {
		return req.Normalize()
	}

	if rawCursor := strings.TrimSpace(c.QueryParam("cursor")); rawCursor != "" {
		if parsed, err := strconv.ParseInt(rawCursor, 10, 64); err == nil && parsed > 0 {
			req.Cursor = parsed
		}
	}
	if rawLimit := strings.TrimSpace(c.QueryParam("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			req.Limit = parsed
		}
	}
	switch strings.ToLower(strings.TrimSpace(c.QueryParam("order"))) {
	case "asc":
		req.Desc = false
	case "desc":
		req.Desc = true
	}

	return req.Normalize()
}

// Normalize clamps Limit into [1, MaxPageLimit] and Cursor >= 0.
func (r PageRequest) Normalize() PageRequest {
	if r.Cursor < 0 {
		r.Cursor = 0
	}
	if r.Limit <= 0 {
		r.Limit = DefaultPageLimit
	}
	if r.Limit > MaxPageLimit {
		r.Limit = MaxPageLimit
	}
	return r
}

// FetchLimit returns Limit + 1 so callers can detect HasMore without a separate COUNT(*).
func (r PageRequest) FetchLimit() int {
	return r.Normalize().Limit + 1
}

// CursorCondition builds a SARGable keyset filter predicate (`col < ?` or `col > ?`).
// When Cursor == 0, it returns an empty clause and nil args.
func CursorCondition(column string, cursor int64, desc bool) (string, []any, error) {
	col := strings.TrimSpace(column)
	if !safeColumnPattern.MatchString(col) {
		return "", nil, fmt.Errorf("invalid cursor column %q", column)
	}
	if cursor <= 0 {
		return "", nil, nil
	}
	op := ">"
	if desc {
		op = "<"
	}
	return fmt.Sprintf("%s %s ?", col, op), []any{cursor}, nil
}

// PageResponse represents a standardized cursor-paginated slice of records.
type PageResponse[T any] struct {
	Items      []T    `json:"items"`
	NextCursor *int64 `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
	Limit      int    `json:"limit"`
}

// BuildKeysetPage trims an over-fetched slice (up to limit+1 items) into a PageResponse.
func BuildKeysetPage[T any](items []T, limit int, cursorFn func(T) int64) PageResponse[T] {
	normLimit := PageRequest{Limit: limit}.Normalize().Limit
	if items == nil {
		items = []T{}
	}

	hasMore := false
	if len(items) > normLimit {
		hasMore = true
		items = items[:normLimit]
	}

	var nextCursor *int64
	if hasMore && len(items) > 0 && cursorFn != nil {
		c := cursorFn(items[len(items)-1])
		nextCursor = &c
	}

	return PageResponse[T]{
		Items:      items,
		NextCursor: nextCursor,
		HasMore:    hasMore,
		Limit:      normLimit,
	}
}
