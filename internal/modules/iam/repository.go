package iam

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

// ErrNotFound indicates a requested IAM record does not exist.
var ErrNotFound = errors.New("data tidak ditemukan")

// Repository encapsulates SQL operations for IAM, RBAC, audit logs, and school profile.
type Repository struct {
	db      *sql.DB
	dialect shared.Dialect
}

// NewRepository creates an IAM Repository bound to db.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{
		db:      db,
		dialect: shared.DetectDialect(db),
	}
}

func (r *Repository) ListUsers(ctx context.Context) ([]UserDTO, error) {
	castType := "TEXT"
	if r.dialect.IsMySQL() {
		castType = "CHAR"
	}
	query := fmt.Sprintf(`
		SELECT u.id, u.staff_id, COALESCE(s.name, ''), u.username, COALESCE(u.email, ''),
		       u.full_name, u.is_active, u.must_change_password,
		       COALESCE(CAST(u.last_login_at AS %s), ''), COALESCE(CAST(u.created_at AS %s), '')
		FROM users u
		LEFT JOIN staff s ON s.id = u.staff_id
		ORDER BY u.id ASC
	`, castType, castType)
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}

	users := make([]UserDTO, 0)
	userIDs := make([]any, 0)
	idxByID := make(map[int]int)
	for rows.Next() {
		var u UserDTO
		var staffID sql.NullInt64
		var isActive, mustChange int
		if err := rows.Scan(&u.ID, &staffID, &u.StaffName, &u.Username, &u.Email, &u.FullName, &isActive, &mustChange, &u.LastLoginAt, &u.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		if staffID.Valid && staffID.Int64 > 0 {
			sid := int(staffID.Int64)
			u.StaffID = &sid
		}
		u.IsActive = isActive == 1
		u.MustChangePassword = mustChange == 1
		u.Roles = []RoleSummary{}
		idxByID[u.ID] = len(users)
		users = append(users, u)
		userIDs = append(userIDs, u.ID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	if len(userIDs) == 0 {
		return users, nil
	}

	// Batch fetch roles for all listed users (prevents N+1 queries).
	roleQuery := fmt.Sprintf(`
		SELECT ur.user_id, r.id, r.code, r.name, r.is_system
		FROM user_roles ur
		JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id IN (%s)
		ORDER BY r.id ASC
	`, shared.Placeholders(len(userIDs)))

	rRows, err := r.db.QueryContext(ctx, roleQuery, userIDs...)
	if err != nil {
		return nil, err
	}
	defer rRows.Close()

	for rRows.Next() {
		var uid int
		var rs RoleSummary
		var isSys int
		if err := rRows.Scan(&uid, &rs.ID, &rs.Code, &rs.Name, &isSys); err != nil {
			return nil, err
		}
		rs.IsSystem = isSys == 1
		if pos, ok := idxByID[uid]; ok {
			users[pos].Roles = append(users[pos].Roles, rs)
		}
	}
	return users, rRows.Err()
}

func (r *Repository) GetUserByID(ctx context.Context, exec shared.SQLExecutor, userID int) (UserDTO, error) {
	castType := "TEXT"
	if r.dialect.IsMySQL() {
		castType = "CHAR"
	}
	query := fmt.Sprintf(`
		SELECT u.id, u.staff_id, COALESCE(s.name, ''), u.username, COALESCE(u.email, ''),
		       u.full_name, u.is_active, u.must_change_password,
		       COALESCE(CAST(u.last_login_at AS %s), ''), COALESCE(CAST(u.created_at AS %s), '')
		FROM users u
		LEFT JOIN staff s ON s.id = u.staff_id
		WHERE u.id = ?
	`, castType, castType)

	var u UserDTO
	var staffID sql.NullInt64
	var isActive, mustChange int
	err := exec.QueryRowContext(ctx, query, userID).Scan(
		&u.ID, &staffID, &u.StaffName, &u.Username, &u.Email,
		&u.FullName, &isActive, &mustChange, &u.LastLoginAt, &u.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return UserDTO{}, ErrNotFound
	}
	if err != nil {
		return UserDTO{}, err
	}
	if staffID.Valid && staffID.Int64 > 0 {
		sid := int(staffID.Int64)
		u.StaffID = &sid
	}
	u.IsActive = isActive == 1
	u.MustChangePassword = mustChange == 1
	u.Roles = []RoleSummary{}

	rows, err := exec.QueryContext(ctx, `
		SELECT r.id, r.code, r.name, r.is_system
		FROM user_roles ur
		JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id = ?
		ORDER BY r.id ASC
	`, userID)
	if err != nil {
		return UserDTO{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var rs RoleSummary
		var isSys int
		if err := rows.Scan(&rs.ID, &rs.Code, &rs.Name, &isSys); err != nil {
			return UserDTO{}, err
		}
		rs.IsSystem = isSys == 1
		u.Roles = append(u.Roles, rs)
	}
	return u, rows.Err()
}

func (r *Repository) ResolveRoleIDsByCodes(ctx context.Context, exec shared.SQLExecutor, codes []string) ([]int, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(codes))
	for _, code := range codes {
		args = append(args, strings.ToLower(strings.TrimSpace(code)))
	}
	query := fmt.Sprintf(`SELECT id, code FROM roles WHERE code IN (%s)`, shared.Placeholders(len(args)))
	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	idByCode := make(map[string]int)
	for rows.Next() {
		var id int
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			return nil, err
		}
		idByCode[code] = id
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]int, 0, len(codes))
	seen := make(map[int]bool)
	for _, c := range codes {
		norm := strings.ToLower(strings.TrimSpace(c))
		id, ok := idByCode[norm]
		if !ok {
			return nil, fmt.Errorf("role %q tidak ditemukan", c)
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func (r *Repository) CountActiveSuperadminsExcluding(ctx context.Context, exec shared.SQLExecutor, excludeUserID int) (int, error) {
	var count int
	err := exec.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT u.id)
		FROM users u
		JOIN user_roles ur ON ur.user_id = u.id
		JOIN roles r ON r.id = ur.role_id
		WHERE u.is_active = 1 AND r.code = 'superadmin' AND u.id != ?
	`, excludeUserID).Scan(&count)
	return count, err
}

func (r *Repository) ListStaffOptions(ctx context.Context) ([]StaffOptionDTO, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, COALESCE(nip, ''), COALESCE(name, ''), COALESCE(role, '')
		FROM staff
		ORDER BY name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StaffOptionDTO, 0)
	for rows.Next() {
		var s StaffOptionDTO
		if err := rows.Scan(&s.ID, &s.NIP, &s.Name, &s.Role); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *Repository) ListRolesAndPermissions(ctx context.Context) (RolesAndPermissionsBundle, error) {
	var bundle RolesAndPermissionsBundle

	rRows, err := r.db.QueryContext(ctx, `
		SELECT r.id, r.code, r.name, COALESCE(r.description, ''), r.is_system,
		       (SELECT COUNT(*) FROM user_roles ur WHERE ur.role_id = r.id) AS user_count
		FROM roles r
		ORDER BY r.id ASC
	`)
	if err != nil {
		return bundle, err
	}
	roleIdx := make(map[int]int)
	roleIDs := make([]any, 0)
	for rRows.Next() {
		var item RoleWithPermissionsDTO
		var isSys int
		if err := rRows.Scan(&item.ID, &item.Code, &item.Name, &item.Description, &isSys, &item.UserCount); err != nil {
			rRows.Close()
			return bundle, err
		}
		item.IsSystem = isSys == 1
		item.Permissions = []string{}
		roleIdx[item.ID] = len(bundle.Roles)
		bundle.Roles = append(bundle.Roles, item)
		roleIDs = append(roleIDs, item.ID)
	}
	if err := rRows.Err(); err != nil {
		rRows.Close()
		return bundle, err
	}
	rRows.Close()

	// Batch fetch role permissions (no N+1).
	if len(roleIDs) > 0 {
		rpQuery := fmt.Sprintf(`
			SELECT rp.role_id, p.code
			FROM role_permissions rp
			JOIN permissions p ON p.id = rp.permission_id
			WHERE rp.role_id IN (%s)
			ORDER BY p.module ASC, p.code ASC
		`, shared.Placeholders(len(roleIDs)))
		rpRows, err := r.db.QueryContext(ctx, rpQuery, roleIDs...)
		if err != nil {
			return bundle, err
		}
		for rpRows.Next() {
			var rid int
			var pCode string
			if err := rpRows.Scan(&rid, &pCode); err != nil {
				rpRows.Close()
				return bundle, err
			}
			if pos, ok := roleIdx[rid]; ok {
				bundle.Roles[pos].Permissions = append(bundle.Roles[pos].Permissions, pCode)
			}
		}
		if err := rpRows.Err(); err != nil {
			rpRows.Close()
			return bundle, err
		}
		rpRows.Close()
	}

	pRows, err := r.db.QueryContext(ctx, `
		SELECT id, code, module, COALESCE(description, '')
		FROM permissions
		ORDER BY module ASC, code ASC
	`)
	if err != nil {
		return bundle, err
	}
	defer pRows.Close()
	for pRows.Next() {
		var p PermissionDTO
		if err := pRows.Scan(&p.ID, &p.Code, &p.Module, &p.Description); err != nil {
			return bundle, err
		}
		bundle.Permissions = append(bundle.Permissions, p)
	}
	return bundle, pRows.Err()
}

func (r *Repository) GetRoleByID(ctx context.Context, exec shared.SQLExecutor, roleID int) (RoleWithPermissionsDTO, error) {
	var item RoleWithPermissionsDTO
	var isSys int
	err := exec.QueryRowContext(ctx, `
		SELECT id, code, name, COALESCE(description, ''), is_system
		FROM roles
		WHERE id = ?
	`, roleID).Scan(&item.ID, &item.Code, &item.Name, &item.Description, &isSys)
	if err == sql.ErrNoRows {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	item.IsSystem = isSys == 1
	item.Permissions = []string{}

	rows, err := exec.QueryContext(ctx, `
		SELECT p.code
		FROM role_permissions rp
		JOIN permissions p ON p.id = rp.permission_id
		WHERE rp.role_id = ?
		ORDER BY p.code ASC
	`, roleID)
	if err != nil {
		return item, err
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return item, err
		}
		item.Permissions = append(item.Permissions, code)
	}
	return item, rows.Err()
}

func (r *Repository) ResolvePermissionIDsByCodes(ctx context.Context, exec shared.SQLExecutor, codes []string) ([]int, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(codes))
	for _, code := range codes {
		args = append(args, strings.TrimSpace(code))
	}
	query := fmt.Sprintf(`SELECT id, code FROM permissions WHERE code IN (%s)`, shared.Placeholders(len(args)))
	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	idByCode := make(map[string]int)
	for rows.Next() {
		var id int
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			return nil, err
		}
		idByCode[code] = id
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]int, 0, len(codes))
	seen := make(map[int]bool)
	for _, code := range codes {
		norm := strings.TrimSpace(code)
		id, ok := idByCode[norm]
		if !ok {
			return nil, fmt.Errorf("permission %q tidak valid", code)
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func (r *Repository) GetUserPermissions(ctx context.Context, userID int) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT p.code
		FROM user_roles ur
		JOIN users u ON u.id = ur.user_id
		JOIN role_permissions rp ON rp.role_id = ur.role_id
		JOIN permissions p ON p.id = rp.permission_id
		WHERE ur.user_id = ? AND u.is_active = 1
		ORDER BY p.code ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	perms := make([]string, 0)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		perms = append(perms, code)
	}
	return perms, rows.Err()
}

func (r *Repository) RecordAuditLog(ctx context.Context, exec shared.SQLExecutor, in AuditLogInput) error {
	if exec == nil {
		exec = r.db
	}
	var oldJSON, newJSON string
	if in.OldValues != nil {
		if b, err := json.Marshal(in.OldValues); err == nil {
			oldJSON = string(b)
		}
	}
	if in.NewValues != nil {
		if b, err := json.Marshal(in.NewValues); err == nil {
			newJSON = string(b)
		}
	}
	actorType := in.ActorType
	if actorType == "" {
		actorType = "user"
	}
	actorName := in.ActorName
	if actorName == "" {
		actorName = "System"
	}

	_, err := exec.ExecContext(ctx, `
		INSERT INTO unified_audit_logs (
			actor_type, actor_id, actor_name, action, module, entity_type, entity_id,
			student_id, old_values_json, new_values_json, reason, ip_address, user_agent
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, actorType, in.ActorID, actorName, in.Action, in.Module, in.EntityType, in.EntityID,
		in.StudentID, oldJSON, newJSON, in.Reason, in.IPAddress, in.UserAgent)
	return err
}

func (r *Repository) ListAuditLogs(ctx context.Context, page shared.PageRequest, moduleFilter, actionFilter string) (shared.PageResponse[AuditLogDTO], error) {
	castType := "TEXT"
	if r.dialect.IsMySQL() {
		castType = "CHAR"
	}

	clauses := make([]string, 0, 3)
	args := make([]any, 0, 4)

	if curClause, curArgs, err := shared.CursorCondition("id", page.Cursor, page.Desc); err != nil {
		return shared.PageResponse[AuditLogDTO]{}, err
	} else if curClause != "" {
		clauses = append(clauses, curClause)
		args = append(args, curArgs...)
	}

	if m := strings.TrimSpace(moduleFilter); m != "" {
		clauses = append(clauses, "module = ?")
		args = append(args, m)
	}
	if a := strings.TrimSpace(actionFilter); a != "" {
		clauses = append(clauses, "action = ?")
		args = append(args, a)
	}

	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = " WHERE " + strings.Join(clauses, " AND ")
	}
	dir := "DESC"
	if !page.Desc {
		dir = "ASC"
	}

	query := fmt.Sprintf(`
		SELECT id, actor_type, actor_id, actor_name, action, module, entity_type, entity_id,
		       student_id, COALESCE(old_values_json, ''), COALESCE(new_values_json, ''),
		       COALESCE(reason, ''), COALESCE(ip_address, ''), COALESCE(CAST(created_at AS %s), '')
		FROM unified_audit_logs%s
		ORDER BY id %s
		LIMIT ?
	`, castType, whereSQL, dir)
	args = append(args, page.FetchLimit())

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[AuditLogDTO]{}, err
	}
	defer rows.Close()

	items := make([]AuditLogDTO, 0)
	for rows.Next() {
		var item AuditLogDTO
		var stuID sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.ActorType, &item.ActorID, &item.ActorName,
			&item.Action, &item.Module, &item.EntityType, &item.EntityID,
			&stuID, &item.OldValuesJSON, &item.NewValuesJSON,
			&item.Reason, &item.IPAddress, &item.CreatedAt,
		); err != nil {
			return shared.PageResponse[AuditLogDTO]{}, err
		}
		if stuID.Valid && stuID.Int64 > 0 {
			sv := int(stuID.Int64)
			item.StudentID = &sv
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[AuditLogDTO]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(x AuditLogDTO) int64 { return x.ID }), nil
}

func (r *Repository) GetSchoolProfile(ctx context.Context) (SchoolProfileDTO, error) {
	castType := "TEXT"
	if r.dialect.IsMySQL() {
		castType = "CHAR"
	}
	query := fmt.Sprintf(`
		SELECT sp.id, sp.npsn, COALESCE(sp.nss, ''), sp.school_name, sp.school_status,
		       COALESCE(sp.foundation_name, ''), COALESCE(sp.accreditation_grade, ''),
		       COALESCE(sp.accreditation_sk, ''), COALESCE(sp.npwp, ''),
		       COALESCE(sp.address_street, ''), COALESCE(sp.kelurahan, ''),
		       COALESCE(sp.kecamatan, ''), COALESCE(sp.city, ''),
		       COALESCE(sp.province, ''), COALESCE(sp.postal_code, ''),
		       COALESCE(sp.phone, ''), COALESCE(sp.email, ''), COALESCE(sp.website, ''),
		       COALESCE(sp.logo_url, ''), COALESCE(sp.letterhead_url, ''),
		       sp.headmaster_staff_id, COALESCE(sh.name, ''),
		       sp.waka_kurikulum_staff_id, COALESCE(sw.name, ''),
		       sp.treasurer_staff_id, COALESCE(st.name, ''),
		       COALESCE(CAST(sp.updated_at AS %s), '')
		FROM school_profile sp
		LEFT JOIN staff sh ON sh.id = sp.headmaster_staff_id
		LEFT JOIN staff sw ON sw.id = sp.waka_kurikulum_staff_id
		LEFT JOIN staff st ON st.id = sp.treasurer_staff_id
		WHERE sp.id = 1
	`, castType)

	var dto SchoolProfileDTO
	var hmID, wkID, trID sql.NullInt64
	err := r.db.QueryRowContext(ctx, query).Scan(
		&dto.ID, &dto.NPSN, &dto.NSS, &dto.SchoolName, &dto.SchoolStatus,
		&dto.FoundationName, &dto.AccreditationGrade, &dto.AccreditationSK, &dto.NPWP,
		&dto.AddressStreet, &dto.Kelurahan, &dto.Kecamatan, &dto.City, &dto.Province, &dto.PostalCode,
		&dto.Phone, &dto.Email, &dto.Website, &dto.LogoURL, &dto.LetterheadURL,
		&hmID, &dto.HeadmasterName, &wkID, &dto.WakaKurikulumName, &trID, &dto.TreasurerName, &dto.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		dto = SchoolProfileDTO{
			ID:                 1,
			SchoolName:         "SMK NIBA Business School",
			SchoolStatus:       "Swasta",
			AccreditationGrade: "A",
		}
	} else if err != nil {
		return dto, err
	}
	if hmID.Valid && hmID.Int64 > 0 {
		v := int(hmID.Int64)
		dto.HeadmasterStaffID = &v
	}
	if wkID.Valid && wkID.Int64 > 0 {
		v := int(wkID.Int64)
		dto.WakaKurikulumStaffID = &v
	}
	if trID.Valid && trID.Int64 > 0 {
		v := int(trID.Int64)
		dto.TreasurerStaffID = &v
	}

	wd, err := r.ListSchoolWorkDays(ctx)
	if err == nil {
		dto.WorkDays = wd
	}
	return dto, nil
}

var dayNamesID = map[int]string{
	1: "Senin",
	2: "Selasa",
	3: "Rabu",
	4: "Kamis",
	5: "Jumat",
	6: "Sabtu",
	7: "Minggu",
}

func (r *Repository) ListSchoolWorkDays(ctx context.Context) ([]SchoolWorkDayDTO, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT day_of_week, is_work_day, arrival_start, arrival_end, departure_start, departure_end
		FROM school_work_days
		ORDER BY day_of_week ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SchoolWorkDayDTO, 0, 7)
	for rows.Next() {
		var d SchoolWorkDayDTO
		var isWork int
		if err := rows.Scan(&d.DayOfWeek, &isWork, &d.ArrivalStart, &d.ArrivalEnd, &d.DepartureStart, &d.DepartureEnd); err != nil {
			return nil, err
		}
		d.IsWorkDay = isWork == 1
		d.DayName = dayNamesID[d.DayOfWeek]
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *Repository) UpsertSchoolProfileAndWorkDays(ctx context.Context, exec shared.SQLExecutor, req UpdateSchoolProfileRequest) error {
	var count int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM school_profile WHERE id = 1`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err := exec.ExecContext(ctx, `
			INSERT INTO school_profile (
				id, npsn, nss, school_name, school_status, foundation_name,
				accreditation_grade, accreditation_sk, npwp, address_street,
				kelurahan, kecamatan, city, province, postal_code,
				phone, email, website, logo_url, letterhead_url,
				headmaster_staff_id, waka_kurikulum_staff_id, treasurer_staff_id
			) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`,
			req.NPSN, req.NSS, req.SchoolName, req.SchoolStatus, req.FoundationName,
			req.AccreditationGrade, req.AccreditationSK, req.NPWP, req.AddressStreet,
			req.Kelurahan, req.Kecamatan, req.City, req.Province, req.PostalCode,
			req.Phone, req.Email, req.Website, req.LogoURL, req.LetterheadURL,
			req.HeadmasterStaffID, req.WakaKurikulumStaffID, req.TreasurerStaffID,
		); err != nil {
			return err
		}
	} else {
		if _, err := exec.ExecContext(ctx, `
			UPDATE school_profile SET
				npsn = ?, nss = ?, school_name = ?, school_status = ?, foundation_name = ?,
				accreditation_grade = ?, accreditation_sk = ?, npwp = ?, address_street = ?,
				kelurahan = ?, kecamatan = ?, city = ?, province = ?, postal_code = ?,
				phone = ?, email = ?, website = ?, logo_url = ?, letterhead_url = ?,
				headmaster_staff_id = ?, waka_kurikulum_staff_id = ?, treasurer_staff_id = ?,
				updated_at = CURRENT_TIMESTAMP
			WHERE id = 1
		`,
			req.NPSN, req.NSS, req.SchoolName, req.SchoolStatus, req.FoundationName,
			req.AccreditationGrade, req.AccreditationSK, req.NPWP, req.AddressStreet,
			req.Kelurahan, req.Kecamatan, req.City, req.Province, req.PostalCode,
			req.Phone, req.Email, req.Website, req.LogoURL, req.LetterheadURL,
			req.HeadmasterStaffID, req.WakaKurikulumStaffID, req.TreasurerStaffID,
		); err != nil {
			return err
		}
	}

	if len(req.WorkDays) > 0 {
		activeTokens := make([]string, 0, 7)
		for _, wd := range req.WorkDays {
			if wd.DayOfWeek < 1 || wd.DayOfWeek > 7 {
				continue
			}
			isWork := 0
			if wd.IsWorkDay {
				isWork = 1
				activeTokens = append(activeTokens, strconv.Itoa(wd.DayOfWeek))
			}
			var wdCnt int
			if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM school_work_days WHERE day_of_week = ?`, wd.DayOfWeek).Scan(&wdCnt); err != nil {
				return err
			}
			if wdCnt == 0 {
				if _, err := exec.ExecContext(ctx, `
					INSERT INTO school_work_days (day_of_week, is_work_day, arrival_start, arrival_end, departure_start, departure_end)
					VALUES (?, ?, ?, ?, ?, ?)
				`, wd.DayOfWeek, isWork, wd.ArrivalStart, wd.ArrivalEnd, wd.DepartureStart, wd.DepartureEnd); err != nil {
					return err
				}
			} else {
				if _, err := exec.ExecContext(ctx, `
					UPDATE school_work_days
					SET is_work_day = ?, arrival_start = ?, arrival_end = ?, departure_start = ?, departure_end = ?
					WHERE day_of_week = ?
				`, isWork, wd.ArrivalStart, wd.ArrivalEnd, wd.DepartureStart, wd.DepartureEnd, wd.DayOfWeek); err != nil {
					return err
				}
			}
		}

		// Keep legacy school_settings.work_days synchronized for v1 IsWorkingDay compatibility.
		if err := syncLegacyWorkDays(ctx, exec, r.dialect, strings.Join(activeTokens, ",")); err != nil {
			return err
		}
	}
	return nil
}

func syncLegacyWorkDays(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect, csvDays string) error {
	var exists int
	if dialect.IsMySQL() {
		if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'school_settings'`).Scan(&exists); err != nil || exists == 0 {
			return err
		}
	} else {
		if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='school_settings'`).Scan(&exists); err != nil || exists == 0 {
			return err
		}
	}

	var rowCount int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM school_settings WHERE setting_key = 'work_days'`).Scan(&rowCount); err != nil {
		return err
	}
	if rowCount == 0 {
		_, err := exec.ExecContext(ctx, `INSERT INTO school_settings (setting_key, setting_value) VALUES ('work_days', ?)`, csvDays)
		return err
	}
	_, err := exec.ExecContext(ctx, `UPDATE school_settings SET setting_value = ? WHERE setting_key = 'work_days'`, csvDays)
	return err
}
