package portal

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/pkg/utils"
)

type Repository struct {
	db      *sql.DB
	dialect shared.Dialect
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{
		db:      db,
		dialect: shared.DetectDialect(db),
	}
}

func (r *Repository) castType() string {
	if r.dialect.IsMySQL() {
		return "CHAR"
	}
	return "TEXT"
}

func (r *Repository) tableExists(ctx context.Context, exec shared.SQLExecutor, table string) bool {
	var cnt int
	if r.dialect.IsMySQL() {
		if err := exec.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`,
			table,
		).Scan(&cnt); err != nil {
			return false
		}
		return cnt > 0
	}
	if err := exec.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`,
		table,
	).Scan(&cnt); err != nil {
		return false
	}
	return cnt > 0
}

func phoneVariants(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	clean := utils.FormatPhone(raw)
	add(raw)
	add(clean)
	if strings.HasPrefix(clean, "62") {
		add("0" + strings.TrimPrefix(clean, "62"))
		add("+" + clean)
	}
	return out
}

func (r *Repository) ListChildrenForGuardian(ctx context.Context, exec shared.SQLExecutor, guardianID int, phone string) ([]ChildSummary, error) {
	variants := phoneVariants(phone)
	var whereParts []string
	var args []any

	if guardianID > 0 {
		whereParts = append(whereParts, `s.id IN (SELECT student_id FROM student_guardians WHERE guardian_id = ?)`)
		args = append(args, guardianID)
	}
	if len(variants) > 0 {
		ph := shared.Placeholders(len(variants))
		whereParts = append(whereParts, fmt.Sprintf(`s.parent_phone IN (%s)`, ph))
		for _, v := range variants {
			args = append(args, v)
		}
		whereParts = append(whereParts, fmt.Sprintf(`s.id IN (SELECT sg.student_id FROM student_guardians sg JOIN guardians g ON g.id = sg.guardian_id WHERE g.phone IN (%s))`, ph))
		for _, v := range variants {
			args = append(args, v)
		}
	}
	if len(whereParts) == 0 {
		return nil, nil
	}

	query := fmt.Sprintf(`
		SELECT s.id, COALESCE(s.nis, ''), COALESCE(s.name, ''), COALESCE(s.class_id, 0),
		       COALESCE(c.name, '-'), COALESCE(c.grade_level, ''), COALESCE(m.name, ''), COALESCE(s.photo, '')
		FROM students s
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN majors m ON m.id = s.major_id
		WHERE (%s)
		  AND COALESCE(s.status, 'active') != 'inactive'
		ORDER BY s.id ASC
	`, strings.Join(whereParts, " OR "))

	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ChildSummary, 0)
	for rows.Next() {
		var ch ChildSummary
		if err := rows.Scan(&ch.ID, &ch.NIS, &ch.Name, &ch.ClassID, &ch.ClassName, &ch.GradeLevel, &ch.MajorName, &ch.Photo); err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

func (r *Repository) ResolveOrCreateGuardianByPhoneTx(ctx context.Context, exec shared.SQLExecutor, phone, name string) (int, string, error) {
	variants := phoneVariants(phone)
	if len(variants) == 0 {
		return 0, name, nil
	}
	var gid int
	var gName string
	err := exec.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT id, COALESCE(full_name, '')
		FROM guardians
		WHERE phone IN (%s)
		ORDER BY is_portal_active DESC, id ASC
		LIMIT 1
	`, shared.Placeholders(len(variants))), stringSliceToAny(variants)...).Scan(&gid, &gName)
	if err == nil && gid > 0 {
		return gid, gName, nil
	}
	return 0, name, nil
}

func stringSliceToAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func (r *Repository) ListBookingEvents(ctx context.Context, exec shared.SQLExecutor, publishedOnly bool) ([]BookingEvent, error) {
	castType := r.castType()
	where := "1=1"
	if publishedOnly {
		where = "e.is_published = 1"
	}
	query := fmt.Sprintf(`
		SELECT e.id, e.academic_year_id, COALESCE(ay.name, ''), e.title,
		       COALESCE(CAST(e.event_date AS %s), ''), e.slot_duration_minutes, e.is_published,
		       COUNT(s.id) AS total_slots,
		       COALESCE(SUM(CASE WHEN s.status = 'available' THEN 1 ELSE 0 END), 0) AS avail_slots,
		       COALESCE(SUM(CASE WHEN s.status = 'booked' THEN 1 ELSE 0 END), 0) AS booked_slots
		FROM parent_booking_events e
		LEFT JOIN academic_years ay ON ay.id = e.academic_year_id
		LEFT JOIN parent_booking_slots s ON s.event_id = e.id
		WHERE %s
		GROUP BY e.id, e.academic_year_id, ay.name, e.title, e.event_date, e.slot_duration_minutes, e.is_published
		ORDER BY e.event_date DESC, e.id DESC
	`, castType, where)

	rows, err := exec.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]BookingEvent, 0)
	for rows.Next() {
		var ev BookingEvent
		var pub int
		if err := rows.Scan(
			&ev.ID, &ev.AcademicYearID, &ev.AcademicYearName, &ev.Title,
			&ev.EventDate, &ev.SlotDurationMinutes, &pub,
			&ev.TotalSlots, &ev.AvailableSlots, &ev.BookedSlots,
		); err != nil {
			return nil, err
		}
		ev.IsPublished = pub == 1
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (r *Repository) ListBookingSlots(ctx context.Context, exec shared.SQLExecutor, eventID, guardianID int, childClassIDs []int, forParent bool) ([]BookingSlot, error) {
	castType := r.castType()
	where := []string{"1=1"}
	var args []any

	if eventID > 0 {
		where = append(where, "s.event_id = ?")
		args = append(args, eventID)
	}
	if forParent {
		where = append(where, "e.is_published = 1")
		where = append(where, "(s.status = 'available' OR (s.status = 'booked' AND s.guardian_id = ?))")
		args = append(args, guardianID)

		if len(childClassIDs) > 0 {
			where = append(where, fmt.Sprintf("(s.class_id IS NULL OR s.class_id IN (%s) OR s.guardian_id = ?)", shared.Placeholders(len(childClassIDs))))
			for _, cid := range childClassIDs {
				args = append(args, cid)
			}
			args = append(args, guardianID)
		} else {
			where = append(where, "(s.class_id IS NULL OR s.guardian_id = ?)")
			args = append(args, guardianID)
		}
	}

	query := fmt.Sprintf(`
		SELECT s.id, s.event_id, e.title, COALESCE(CAST(e.event_date AS %s), ''),
		       s.staff_id, COALESCE(st.name, ''), s.class_id, COALESCE(c.name, ''),
		       s.start_time, s.end_time, s.guardian_id, COALESCE(g.full_name, ''),
		       s.student_id, COALESCE(stu.name, ''), s.status, COALESCE(s.notes, ''),
		       COALESCE(CAST(s.booked_at AS %s), '')
		FROM parent_booking_slots s
		JOIN parent_booking_events e ON e.id = s.event_id
		LEFT JOIN staff st ON st.id = s.staff_id
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN guardians g ON g.id = s.guardian_id
		LEFT JOIN students stu ON stu.id = s.student_id
		WHERE %s
		ORDER BY e.event_date ASC, s.start_time ASC, s.id ASC
	`, castType, castType, strings.Join(where, " AND "))

	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]BookingSlot, 0)
	for rows.Next() {
		var sl BookingSlot
		var clsID, gid, sid sql.NullInt64
		if err := rows.Scan(
			&sl.ID, &sl.EventID, &sl.EventTitle, &sl.EventDate,
			&sl.StaffID, &sl.StaffName, &clsID, &sl.ClassName,
			&sl.StartTime, &sl.EndTime, &gid, &sl.GuardianName,
			&sid, &sl.StudentName, &sl.Status, &sl.Notes, &sl.BookedAt,
		); err != nil {
			return nil, err
		}
		if clsID.Valid && clsID.Int64 > 0 {
			v := int(clsID.Int64)
			sl.ClassID = &v
		}
		if gid.Valid && gid.Int64 > 0 {
			v := int(gid.Int64)
			sl.GuardianID = &v
			if guardianID > 0 && v == guardianID {
				sl.IsMine = true
			}
		}
		if sid.Valid && sid.Int64 > 0 {
			v := int(sid.Int64)
			sl.StudentID = &v
		}
		out = append(out, sl)
	}
	return out, rows.Err()
}

func (r *Repository) ListBroadcastCampaigns(ctx context.Context, exec shared.SQLExecutor, pageReq shared.PageRequest) (shared.PageResponse[BroadcastCampaign], error) {
	req := pageReq.Normalize()
	castType := r.castType()
	where := "1=1"
	var args []any
	if req.Cursor > 0 {
		where = "c.id < ?"
		args = append(args, req.Cursor)
	}
	args = append(args, req.FetchLimit())

	query := fmt.Sprintf(`
		SELECT c.id, c.title, c.channel, c.audience_filter_json, c.message_template,
		       c.total_targets, c.sent_count, c.status, c.created_by_user_id,
		       COALESCE(u.full_name, ''), COALESCE(CAST(c.created_at AS %s), '')
		FROM broadcast_campaigns c
		LEFT JOIN users u ON u.id = c.created_by_user_id
		WHERE %s
		ORDER BY c.id DESC
		LIMIT ?
	`, castType, where)

	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[BroadcastCampaign]{}, err
	}
	defer rows.Close()

	list := make([]BroadcastCampaign, 0)
	for rows.Next() {
		var item BroadcastCampaign
		if err := rows.Scan(
			&item.ID, &item.Title, &item.Channel, &item.AudienceFilter, &item.MessageTemplate,
			&item.TotalTargets, &item.SentCount, &item.Status, &item.CreatedByUserID,
			&item.CreatedByName, &item.CreatedAt,
		); err != nil {
			return shared.PageResponse[BroadcastCampaign]{}, err
		}
		list = append(list, item)
	}
	return shared.BuildKeysetPage(list, req.Limit, func(c BroadcastCampaign) int64 { return int64(c.ID) }), rows.Err()
}
