package pastoral

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

// Repository handles SQL persistence for Domain D (Pastoral, Wellbeing, Medical, Ekskul, Registers, Disciplinary, Tahfidz).
type Repository struct {
	db      *sql.DB
	dialect shared.Dialect
}

// NewRepository constructs a pastoral Repository bound to db.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{
		db:      db,
		dialect: shared.DetectDialect(db),
	}
}

func (r *Repository) charCastType() string {
	if r.dialect.IsMySQL() {
		return "CHAR"
	}
	return "TEXT"
}

func (r *Repository) StudentExists(ctx context.Context, exec shared.SQLExecutor, studentID int) (bool, error) {
	var cnt int
	err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM students WHERE id = ?`, studentID).Scan(&cnt)
	return cnt > 0, err
}

func (r *Repository) UserExistsActive(ctx context.Context, exec shared.SQLExecutor, userID int) (bool, error) {
	var cnt int
	err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE id = ? AND is_active = 1`, userID).Scan(&cnt)
	return cnt > 0, err
}

func (r *Repository) StaffExists(ctx context.Context, exec shared.SQLExecutor, staffID int) (bool, error) {
	var cnt int
	err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM staff WHERE id = ?`, staffID).Scan(&cnt)
	return cnt > 0, err
}

func (r *Repository) AcademicYearExists(ctx context.Context, exec shared.SQLExecutor, ayID int) (bool, error) {
	var cnt int
	err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM academic_years WHERE id = ?`, ayID).Scan(&cnt)
	return cnt > 0, err
}

func (r *Repository) GetActiveAcademicYearID(ctx context.Context, exec shared.SQLExecutor) (int, error) {
	var id int
	err := exec.QueryRowContext(ctx, `SELECT id FROM academic_years WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&id)
	if err == sql.ErrNoRows {
		err = exec.QueryRowContext(ctx, `SELECT id FROM academic_years ORDER BY id DESC LIMIT 1`).Scan(&id)
	}
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	return id, err
}

// ListStudentOptions returns active students for pastoral/medical pickers using prefix search when query is provided.
func (r *Repository) ListStudentOptions(ctx context.Context, search string, limit int) ([]StudentOptionDTO, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	where := []string{"1=1"}
	args := make([]any, 0, 3)
	if pat := shared.PrefixLikePattern(search); pat != "" {
		where = append(where, `(s.nis LIKE ? OR s.name LIKE ?)`)
		args = append(args, pat, pat)
	}
	args = append(args, limit)

	query := fmt.Sprintf(`
		SELECT s.id, COALESCE(s.nis, ''), COALESCE(s.name, ''), COALESCE(c.name, '')
		FROM students s
		LEFT JOIN classes c ON c.id = s.class_id
		WHERE %s
		ORDER BY s.name ASC
		LIMIT ?
	`, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]StudentOptionDTO, 0)
	for rows.Next() {
		var item StudentOptionDTO
		if err := rows.Scan(&item.ID, &item.NIS, &item.Name, &item.ClassName); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListWellbeingUserOptions lists active users who hold at least one wellbeing.* permission (eligible for BK / ACL).
func (r *Repository) ListWellbeingUserOptions(ctx context.Context) ([]UserOptionDTO, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT u.id, u.username, u.full_name
		FROM users u
		JOIN user_roles ur ON ur.user_id = u.id
		JOIN role_permissions rp ON rp.role_id = ur.role_id
		JOIN permissions p ON p.id = rp.permission_id
		WHERE u.is_active = 1 AND p.module = 'wellbeing'
		ORDER BY u.full_name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]UserOptionDTO, 0)
	for rows.Next() {
		var u UserOptionDTO
		if err := rows.Scan(&u.ID, &u.Username, &u.FullName); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ListWellbeingCases lists cases filtered strictly by server-side RBAC visibility and keyset pagination.
func (r *Repository) ListWellbeingCases(
	ctx context.Context,
	actorUserID int,
	canTier1, canTier2, canTier3 bool,
	studentID, tierFilter int,
	statusFilter string,
	page shared.PageRequest,
) (shared.PageResponse[WellbeingCaseDTO], error) {
	page = page.Normalize()
	page.Desc = true

	allowedTiers := make([]int, 0, 3)
	if canTier1 {
		allowedTiers = append(allowedTiers, 1)
	}
	if canTier2 {
		allowedTiers = append(allowedTiers, 2)
	}
	if canTier3 {
		allowedTiers = append(allowedTiers, 3)
	}
	if len(allowedTiers) == 0 {
		return shared.BuildKeysetPage([]WellbeingCaseDTO{}, page.Limit, nil), nil
	}

	where := make([]string, 0, 6)
	args := make([]any, 0, 12)

	// Tier visibility + explicit Tier 3 ACL guard
	tierClauseParts := make([]string, 0, 3)
	if canTier1 {
		tierClauseParts = append(tierClauseParts, "wc.sensitivity_tier = 1")
	}
	if canTier2 {
		tierClauseParts = append(tierClauseParts, "wc.sensitivity_tier = 2")
	}
	if canTier3 {
		tierClauseParts = append(tierClauseParts, `(
			wc.sensitivity_tier = 3 AND (
				wc.opened_by_user_id = ?
				OR wc.lead_counselor_user_id = ?
				OR EXISTS (SELECT 1 FROM wellbeing_case_acl acl WHERE acl.case_id = wc.id AND acl.user_id = ?)
			)
		)`)
		args = append(args, actorUserID, actorUserID, actorUserID)
	}
	where = append(where, "("+strings.Join(tierClauseParts, " OR ")+")")

	if studentID > 0 {
		where = append(where, "wc.student_id = ?")
		args = append(args, studentID)
	}
	if tierFilter >= 1 && tierFilter <= 3 {
		where = append(where, "wc.sensitivity_tier = ?")
		args = append(args, tierFilter)
	}
	if st := strings.TrimSpace(statusFilter); st != "" {
		where = append(where, "wc.status = ?")
		args = append(args, st)
	}

	cursorSQL, cursorArgs, err := shared.CursorCondition("wc.id", page.Cursor, page.Desc)
	if err != nil {
		return shared.PageResponse[WellbeingCaseDTO]{}, err
	}
	if cursorSQL != "" {
		where = append(where, cursorSQL)
		args = append(args, cursorArgs...)
	}
	args = append(args, page.FetchLimit())

	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT wc.id, wc.case_code, wc.student_id,
		       COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       wc.category, wc.sensitivity_tier, wc.status,
		       wc.opened_by_user_id, COALESCE(uo.full_name, uo.username, ''),
		       wc.lead_counselor_user_id, COALESCE(ul.full_name, ul.username, ''),
		       COALESCE(wc.summary_neutral, ''),
		       COALESCE(CAST(wc.created_at AS %s), ''), COALESCE(CAST(wc.updated_at AS %s), '')
		FROM wellbeing_cases wc
		JOIN students s ON s.id = wc.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN users uo ON uo.id = wc.opened_by_user_id
		LEFT JOIN users ul ON ul.id = wc.lead_counselor_user_id
		WHERE %s
		ORDER BY wc.id DESC
		LIMIT ?
	`, castType, castType, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[WellbeingCaseDTO]{}, err
	}
	defer rows.Close()

	items := make([]WellbeingCaseDTO, 0)
	caseIDs := make([]any, 0)
	idxByID := make(map[int]int)
	for rows.Next() {
		var item WellbeingCaseDTO
		var leadID sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.CaseCode, &item.StudentID,
			&item.StudentName, &item.StudentNIS, &item.ClassName,
			&item.Category, &item.SensitivityTier, &item.Status,
			&item.OpenedByUserID, &item.OpenedByName,
			&leadID, &item.LeadCounselorName,
			&item.SummaryNeutral,
			&item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return shared.PageResponse[WellbeingCaseDTO]{}, err
		}
		if leadID.Valid && leadID.Int64 > 0 {
			v := int(leadID.Int64)
			item.LeadCounselorUserID = &v
		}
		idxByID[item.ID] = len(items)
		items = append(items, item)
		caseIDs = append(caseIDs, item.ID)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[WellbeingCaseDTO]{}, err
	}
	rows.Close()

	// Batch fetch note counts (anti-N+1)
	if len(caseIDs) > 0 {
		cntQuery := fmt.Sprintf(`
			SELECT case_id, COUNT(*)
			FROM wellbeing_notes
			WHERE case_id IN (%s)
			GROUP BY case_id
		`, shared.Placeholders(len(caseIDs)))
		cRows, err := r.db.QueryContext(ctx, cntQuery, caseIDs...)
		if err != nil {
			return shared.PageResponse[WellbeingCaseDTO]{}, err
		}
		defer cRows.Close()
		for cRows.Next() {
			var cid, cnt int
			if err := cRows.Scan(&cid, &cnt); err != nil {
				return shared.PageResponse[WellbeingCaseDTO]{}, err
			}
			if pos, ok := idxByID[cid]; ok {
				items[pos].NoteCount = cnt
			}
		}
		if err := cRows.Err(); err != nil {
			return shared.PageResponse[WellbeingCaseDTO]{}, err
		}
	}

	return shared.BuildKeysetPage(items, page.Limit, func(c WellbeingCaseDTO) int64 { return int64(c.ID) }), nil
}

func (r *Repository) GetWellbeingCaseByID(ctx context.Context, exec shared.SQLExecutor, caseID int) (WellbeingCaseDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT wc.id, wc.case_code, wc.student_id,
		       COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       wc.category, wc.sensitivity_tier, wc.status,
		       wc.opened_by_user_id, COALESCE(uo.full_name, uo.username, ''),
		       wc.lead_counselor_user_id, COALESCE(ul.full_name, ul.username, ''),
		       COALESCE(wc.summary_neutral, ''),
		       COALESCE(CAST(wc.created_at AS %s), ''), COALESCE(CAST(wc.updated_at AS %s), '')
		FROM wellbeing_cases wc
		JOIN students s ON s.id = wc.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN users uo ON uo.id = wc.opened_by_user_id
		LEFT JOIN users ul ON ul.id = wc.lead_counselor_user_id
		WHERE wc.id = ?
	`, castType, castType)

	var item WellbeingCaseDTO
	var leadID sql.NullInt64
	err := exec.QueryRowContext(ctx, query, caseID).Scan(
		&item.ID, &item.CaseCode, &item.StudentID,
		&item.StudentName, &item.StudentNIS, &item.ClassName,
		&item.Category, &item.SensitivityTier, &item.Status,
		&item.OpenedByUserID, &item.OpenedByName,
		&leadID, &item.LeadCounselorName,
		&item.SummaryNeutral,
		&item.CreatedAt, &item.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return WellbeingCaseDTO{}, ErrNotFound
	}
	if err != nil {
		return WellbeingCaseDTO{}, err
	}
	if leadID.Valid && leadID.Int64 > 0 {
		v := int(leadID.Int64)
		item.LeadCounselorUserID = &v
	}
	return item, nil
}

func (r *Repository) GetWellbeingCaseACLAccess(ctx context.Context, exec shared.SQLExecutor, caseID, userID int) (string, bool, error) {
	var level string
	err := exec.QueryRowContext(ctx, `
		SELECT access_level FROM wellbeing_case_acl WHERE case_id = ? AND user_id = ?
	`, caseID, userID).Scan(&level)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return level, true, nil
}

func (r *Repository) ListWellbeingCaseACL(ctx context.Context, exec shared.SQLExecutor, caseID int) ([]WellbeingCaseACLDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT acl.case_id, acl.user_id, u.username, u.full_name, acl.access_level,
		       acl.granted_by_user_id, COALESCE(ug.full_name, ug.username, ''),
		       COALESCE(CAST(acl.granted_at AS %s), '')
		FROM wellbeing_case_acl acl
		JOIN users u ON u.id = acl.user_id
		LEFT JOIN users ug ON ug.id = acl.granted_by_user_id
		WHERE acl.case_id = ?
		ORDER BY acl.granted_at ASC, acl.user_id ASC
	`, castType)
	rows, err := exec.QueryContext(ctx, query, caseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]WellbeingCaseACLDTO, 0)
	for rows.Next() {
		var item WellbeingCaseACLDTO
		if err := rows.Scan(
			&item.CaseID, &item.UserID, &item.Username, &item.FullName, &item.AccessLevel,
			&item.GrantedByID, &item.GrantedByName, &item.GrantedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) ListWellbeingNotes(ctx context.Context, exec shared.SQLExecutor, caseID int) ([]WellbeingNoteDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT wn.id, wn.case_id, wn.author_user_id, COALESCE(u.full_name, u.username, ''),
		       wn.note_type, wn.note_body, COALESCE(wn.follow_up_action, ''), wn.is_encrypted,
		       COALESCE(CAST(wn.recorded_at AS %s), '')
		FROM wellbeing_notes wn
		LEFT JOIN users u ON u.id = wn.author_user_id
		WHERE wn.case_id = ?
		ORDER BY wn.id ASC
	`, castType)
	rows, err := exec.QueryContext(ctx, query, caseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]WellbeingNoteDTO, 0)
	for rows.Next() {
		var n WellbeingNoteDTO
		var enc int
		if err := rows.Scan(
			&n.ID, &n.CaseID, &n.AuthorUserID, &n.AuthorName,
			&n.NoteType, &n.NoteBody, &n.FollowUpAction, &enc, &n.RecordedAt,
		); err != nil {
			return nil, err
		}
		n.IsEncrypted = enc == 1
		out = append(out, n)
	}
	return out, rows.Err()
}

func (r *Repository) InsertWellbeingCase(ctx context.Context, exec shared.SQLExecutor, caseCode string, studentID int, category string, tier int, openedBy int, leadCounselor *int, summaryNeutral string) (int, error) {
	res, err := exec.ExecContext(ctx, `
		INSERT INTO wellbeing_cases (
			case_code, student_id, category, sensitivity_tier, status,
			opened_by_user_id, lead_counselor_user_id, summary_neutral
		) VALUES (?, ?, ?, ?, 'open', ?, ?, ?)
	`, caseCode, studentID, category, tier, openedBy, leadCounselor, summaryNeutral)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (r *Repository) UpdateWellbeingCase(ctx context.Context, exec shared.SQLExecutor, caseID int, status, category string, leadCounselor *int, summaryNeutral string) error {
	_, err := exec.ExecContext(ctx, `
		UPDATE wellbeing_cases
		SET status = ?, category = ?, lead_counselor_user_id = ?, summary_neutral = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, status, category, leadCounselor, summaryNeutral, caseID)
	return err
}

func (r *Repository) TouchWellbeingCaseUpdated(ctx context.Context, exec shared.SQLExecutor, caseID int) error {
	_, err := exec.ExecContext(ctx, `UPDATE wellbeing_cases SET updated_at = CURRENT_TIMESTAMP WHERE id = ?`, caseID)
	return err
}

func (r *Repository) InsertWellbeingNote(ctx context.Context, exec shared.SQLExecutor, caseID, authorUserID int, noteType, noteBody, followUp string, isEncrypted bool) (int, error) {
	enc := 0
	if isEncrypted {
		enc = 1
	}
	res, err := exec.ExecContext(ctx, `
		INSERT INTO wellbeing_notes (case_id, author_user_id, note_type, note_body, follow_up_action, is_encrypted)
		VALUES (?, ?, ?, ?, ?, ?)
	`, caseID, authorUserID, noteType, noteBody, followUp, enc)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (r *Repository) UpsertWellbeingCaseACL(ctx context.Context, exec shared.SQLExecutor, caseID, targetUserID int, accessLevel string, grantedBy int) error {
	if r.dialect.IsMySQL() {
		_, err := exec.ExecContext(ctx, `
			INSERT INTO wellbeing_case_acl (case_id, user_id, access_level, granted_by_user_id)
			VALUES (?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE access_level = VALUES(access_level), granted_by_user_id = VALUES(granted_by_user_id), granted_at = CURRENT_TIMESTAMP
		`, caseID, targetUserID, accessLevel, grantedBy)
		return err
	}
	_, err := exec.ExecContext(ctx, `
		INSERT INTO wellbeing_case_acl (case_id, user_id, access_level, granted_by_user_id)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(case_id, user_id) DO UPDATE SET
			access_level = excluded.access_level,
			granted_by_user_id = excluded.granted_by_user_id,
			granted_at = CURRENT_TIMESTAMP
	`, caseID, targetUserID, accessLevel, grantedBy)
	return err
}

func (r *Repository) DeleteWellbeingCaseACL(ctx context.Context, exec shared.SQLExecutor, caseID, targetUserID int) error {
	res, err := exec.ExecContext(ctx, `DELETE FROM wellbeing_case_acl WHERE case_id = ? AND user_id = ?`, caseID, targetUserID)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	return nil
}
