package handler

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/shared"
)

type WhatsAppLogEntry struct {
	ID        int    `json:"id"`
	Target    string `json:"target"`
	Message   string `json:"message"`
	Status    string `json:"status"`
	Response  string `json:"response"`
	Timestamp string `json:"timestamp"`
}

func GetWhatsAppLogs(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		page := shared.ParsePageRequest(c, shared.DefaultPageLimit, true)
		statusFilter := strings.TrimSpace(c.QueryParam("status"))

		clauses := make([]string, 0, 2)
		args := make([]interface{}, 0, 3)

		if curClause, curArgs, err := shared.CursorCondition("id", page.Cursor, page.Desc); err == nil && curClause != "" {
			clauses = append(clauses, curClause)
			args = append(args, curArgs...)
		}
		if statusFilter != "" {
			clauses = append(clauses, "status = ?")
			args = append(args, statusFilter)
		}

		whereSQL := ""
		if len(clauses) > 0 {
			whereSQL = " WHERE " + strings.Join(clauses, " AND ")
		}
		dir := "DESC"
		if !page.Desc {
			dir = "ASC"
		}
		query := fmt.Sprintf("SELECT id, COALESCE(target, ''), COALESCE(message, ''), COALESCE(status, ''), COALESCE(response, ''), COALESCE(timestamp, '') FROM whatsapp_logs%s ORDER BY id %s LIMIT ?", whereSQL, dir)
		args = append(args, page.FetchLimit())

		rows, err := db.Query(query, args...)
		if err != nil {
			return shared.InternalError(c, err.Error())
		}
		defer rows.Close()

		logs := make([]WhatsAppLogEntry, 0)
		for rows.Next() {
			var l WhatsAppLogEntry
			if err := rows.Scan(&l.ID, &l.Target, &l.Message, &l.Status, &l.Response, &l.Timestamp); err == nil {
				logs = append(logs, l)
			}
		}

		pageRes := shared.BuildKeysetPage(logs, page.Limit, func(l WhatsAppLogEntry) int64 { return int64(l.ID) })
		return shared.OKPaginated(c, pageRes)
	}
}
