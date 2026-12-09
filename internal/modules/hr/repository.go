package hr

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"nibasuperapps/internal/modules/shared"
)

var (
	ErrNotFound = errors.New("data tidak ditemukan")
	ErrConflict = errors.New("terdapat bentrok jadwal atau status")
)

// Repository handles Dual-Engine SQLite & MySQL persistence for HR, Rooms, Departments, and Cover Manager.
type Repository struct {
	db      *sql.DB
	dialect shared.Dialect
}

// NewRepository creates an HR repository.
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

func nullableDate(s string) sql.NullString {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		s = s[:10]
	}
	if s == "" {
		return sql.NullString{Valid: false}
	}
	return sql.NullString{String: s, Valid: true}
}

func normalizeDateOut(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func nullableIntPtr(p *int) sql.NullInt64 {
	if p == nil || *p <= 0 {
		return sql.NullInt64{Valid: false}
	}
	return sql.NullInt64{Int64: int64(*p), Valid: true}
}

func intPtrFromNull(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

func DayNameIndo(day int) string {
	switch day {
	case 1:
		return "Senin"
	case 2:
		return "Selasa"
	case 3:
		return "Rabu"
	case 4:
		return "Kamis"
	case 5:
		return "Jumat"
	case 6:
		return "Sabtu"
	case 7:
		return "Minggu"
	default:
		return "-"
	}
}

func IsoWeekday(t time.Time) int {
	wd := int(t.Weekday())
	if wd == 0 {
		return 7
	}
	return wd
}

// ListStaffHRDirectory returns all staff joined with HR profile, weekly JP, and doc counts using batch queries (no N+1).
func (r *Repository) ListStaffHRDirectory(ctx context.Context) ([]StaffSummary, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.id, COALESCE(s.nip, ''), COALESCE(s.name, ''), COALESCE(s.phone, ''),
		       COALESCE(s.role, ''), COALESCE(s.gender, 'L'), COALESCE(s.rfid_uid, ''),
		       COALESCE(hr.ptk_type, 'Guru Mapel'), COALESCE(hr.employment_status, 'GTY'),
		       COALESCE(hr.job_title, ''), COALESCE(hr.department, ''),
		       COALESCE(hr.niy_nigk, ''), COALESCE(hr.nuptk, ''), COALESCE(hr.nrg, ''),
		       COALESCE(hr.is_certified_educator, 0), COALESCE(hr.base_teaching_hours, 24)
		FROM staff s
		LEFT JOIN staff_hr_profiles hr ON hr.staff_id = s.id
		ORDER BY s.name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]StaffSummary, 0)
	staffIDs := make([]int, 0)
	for rows.Next() {
		var item StaffSummary
		var cert int
		if err := rows.Scan(
			&item.ID, &item.NIP, &item.Name, &item.Phone,
			&item.Role, &item.Gender, &item.RFIDUID,
			&item.PTKType, &item.EmploymentStatus,
			&item.JobTitle, &item.Department,
			&item.NIYNIGK, &item.NUPTK, &item.NRG,
			&cert, &item.BaseTeachingHours,
		); err != nil {
			return nil, err
		}
		item.IsCertified = cert == 1
		list = append(list, item)
		staffIDs = append(staffIDs, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(staffIDs) == 0 {
		return list, nil
	}

	args := make([]any, 0, len(staffIDs))
	for _, id := range staffIDs {
		args = append(args, id)
	}
	ph := shared.Placeholders(len(staffIDs))

	// Batch fetch weekly JP per staff
	jpMap := make(map[int]int, len(staffIDs))
	jpRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT ta.staff_id, COALESCE(SUM(ta.weekly_jp), 0)
		FROM teacher_assignments ta
		WHERE ta.staff_id IN (%s)
		GROUP BY ta.staff_id
	`, ph), args...)
	if err == nil {
		for jpRows.Next() {
			var sid, jp int
			if jpRows.Scan(&sid, &jp) == nil {
				jpMap[sid] = jp
			}
		}
		jpRows.Close()
	}

	// Batch fetch document counts per staff
	docMap := make(map[int]int, len(staffIDs))
	docRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT staff_id, COUNT(*)
		FROM staff_documents
		WHERE staff_id IN (%s)
		GROUP BY staff_id
	`, ph), args...)
	if err == nil {
		for docRows.Next() {
			var sid, cnt int
			if docRows.Scan(&sid, &cnt) == nil {
				docMap[sid] = cnt
			}
		}
		docRows.Close()
	}

	for i := range list {
		list[i].AssignedWeeklyJP = jpMap[list[i].ID]
		list[i].DocumentCount = docMap[list[i].ID]
	}

	return list, nil
}

// GetStaffSummary loads one staff core + HR summary row.
func (r *Repository) GetStaffSummary(ctx context.Context, exec shared.SQLExecutor, staffID int) (StaffSummary, error) {
	var item StaffSummary
	var cert int
	err := exec.QueryRowContext(ctx, `
		SELECT s.id, COALESCE(s.nip, ''), COALESCE(s.name, ''), COALESCE(s.phone, ''),
		       COALESCE(s.role, ''), COALESCE(s.gender, 'L'), COALESCE(s.rfid_uid, ''),
		       COALESCE(hr.ptk_type, 'Guru Mapel'), COALESCE(hr.employment_status, 'GTY'),
		       COALESCE(hr.job_title, ''), COALESCE(hr.department, ''),
		       COALESCE(hr.niy_nigk, ''), COALESCE(hr.nuptk, ''), COALESCE(hr.nrg, ''),
		       COALESCE(hr.is_certified_educator, 0), COALESCE(hr.base_teaching_hours, 24)
		FROM staff s
		LEFT JOIN staff_hr_profiles hr ON hr.staff_id = s.id
		WHERE s.id = ?
	`, staffID).Scan(
		&item.ID, &item.NIP, &item.Name, &item.Phone,
		&item.Role, &item.Gender, &item.RFIDUID,
		&item.PTKType, &item.EmploymentStatus,
		&item.JobTitle, &item.Department,
		&item.NIYNIGK, &item.NUPTK, &item.NRG,
		&cert, &item.BaseTeachingHours,
	)
	if err == sql.ErrNoRows {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	item.IsCertified = cert == 1
	_ = exec.QueryRowContext(ctx, `SELECT COALESCE(SUM(weekly_jp), 0) FROM teacher_assignments WHERE staff_id = ?`, staffID).Scan(&item.AssignedWeeklyJP)
	_ = exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM staff_documents WHERE staff_id = ?`, staffID).Scan(&item.DocumentCount)
	return item, nil
}

// GetStaffHRProfile loads extended HR fields or returns sensible defaults for existing staff.
func (r *Repository) GetStaffHRProfile(ctx context.Context, exec shared.SQLExecutor, staffID int) (StaffHRProfile, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT staff_id, COALESCE(nik, ''), COALESCE(nuptk, ''), COALESCE(niy_nigk, ''),
		       COALESCE(nrg, ''), COALESCE(npwp, ''), COALESCE(email, ''),
		       COALESCE(birth_place, ''), COALESCE(CAST(birth_date AS %s), ''), COALESCE(address, ''),
		       COALESCE(ptk_type, 'Guru Mapel'), COALESCE(employment_status, 'GTY'),
		       COALESCE(job_title, ''), COALESCE(department, ''),
		       COALESCE(CAST(tmt_pengangkatan AS %s), ''), COALESCE(CAST(join_date AS %s), ''),
		       COALESCE(CAST(contract_end_date AS %s), ''), base_teaching_hours,
		       COALESCE(last_education, ''), COALESCE(major_education, ''), is_certified_educator,
		       COALESCE(bank_name, ''), COALESCE(bank_account_no, ''),
		       COALESCE(emergency_contact_name, ''), COALESCE(emergency_contact_phone, ''),
		       COALESCE(CAST(updated_at AS %s), '')
		FROM staff_hr_profiles
		WHERE staff_id = ?
	`, castType, castType, castType, castType, castType)

	var p StaffHRProfile
	var cert int
	err := exec.QueryRowContext(ctx, query, staffID).Scan(
		&p.StaffID, &p.NIK, &p.NUPTK, &p.NIYNIGK,
		&p.NRG, &p.NPWP, &p.Email,
		&p.BirthPlace, &p.BirthDate, &p.Address,
		&p.PTKType, &p.EmploymentStatus,
		&p.JobTitle, &p.Department,
		&p.TMTPengangkatan, &p.JoinDate,
		&p.ContractEndDate, &p.BaseTeachingHours,
		&p.LastEducation, &p.MajorEducation, &cert,
		&p.BankName, &p.BankAccountNo,
		&p.EmergencyContactName, &p.EmergencyContactPhone,
		&p.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return StaffHRProfile{
			StaffID:           staffID,
			PTKType:           "Guru Mapel",
			EmploymentStatus:  "GTY",
			BaseTeachingHours: 24,
		}, nil
	}
	if err != nil {
		return p, err
	}
	p.IsCertifiedEducator = cert == 1
	p.BirthDate = normalizeDateOut(p.BirthDate)
	p.TMTPengangkatan = normalizeDateOut(p.TMTPengangkatan)
	p.JoinDate = normalizeDateOut(p.JoinDate)
	p.ContractEndDate = normalizeDateOut(p.ContractEndDate)
	return p, nil
}

// UpsertStaffHRProfile saves staff_hr_profiles in a Dual-Engine safe manner inside tx.
func (r *Repository) UpsertStaffHRProfile(ctx context.Context, exec shared.SQLExecutor, p StaffHRProfile) error {
	cert := 0
	if p.IsCertifiedEducator {
		cert = 1
	}
	var exists int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM staff_hr_profiles WHERE staff_id = ?`, p.StaffID).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		_, err := exec.ExecContext(ctx, `
			UPDATE staff_hr_profiles
			SET nik = ?, nuptk = ?, niy_nigk = ?, nrg = ?, npwp = ?, email = ?,
			    birth_place = ?, birth_date = ?, address = ?, ptk_type = ?,
			    employment_status = ?, job_title = ?, department = ?,
			    tmt_pengangkatan = ?, join_date = ?, contract_end_date = ?,
			    base_teaching_hours = ?, last_education = ?, major_education = ?,
			    is_certified_educator = ?, bank_name = ?, bank_account_no = ?,
			    emergency_contact_name = ?, emergency_contact_phone = ?,
			    updated_at = CURRENT_TIMESTAMP
			WHERE staff_id = ?
		`,
			p.NIK, p.NUPTK, p.NIYNIGK, p.NRG, p.NPWP, p.Email,
			p.BirthPlace, nullableDate(p.BirthDate), p.Address, p.PTKType,
			p.EmploymentStatus, p.JobTitle, p.Department,
			nullableDate(p.TMTPengangkatan), nullableDate(p.JoinDate), nullableDate(p.ContractEndDate),
			p.BaseTeachingHours, p.LastEducation, p.MajorEducation,
			cert, p.BankName, p.BankAccountNo,
			p.EmergencyContactName, p.EmergencyContactPhone,
			p.StaffID,
		)
		return err
	}

	_, err := exec.ExecContext(ctx, `
		INSERT INTO staff_hr_profiles (
			staff_id, nik, nuptk, niy_nigk, nrg, npwp, email,
			birth_place, birth_date, address, ptk_type,
			employment_status, job_title, department,
			tmt_pengangkatan, join_date, contract_end_date,
			base_teaching_hours, last_education, major_education,
			is_certified_educator, bank_name, bank_account_no,
			emergency_contact_name, emergency_contact_phone
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		p.StaffID, p.NIK, p.NUPTK, p.NIYNIGK, p.NRG, p.NPWP, p.Email,
		p.BirthPlace, nullableDate(p.BirthDate), p.Address, p.PTKType,
		p.EmploymentStatus, p.JobTitle, p.Department,
		nullableDate(p.TMTPengangkatan), nullableDate(p.JoinDate), nullableDate(p.ContractEndDate),
		p.BaseTeachingHours, p.LastEducation, p.MajorEducation,
		cert, p.BankName, p.BankAccountNo,
		p.EmergencyContactName, p.EmergencyContactPhone,
	)
	return err
}

// ListStaffDocuments returns documents belonging to one staff member.
func (r *Repository) ListStaffDocuments(ctx context.Context, exec shared.SQLExecutor, staffID int) ([]StaffDocument, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT id, staff_id, doc_type, title, COALESCE(doc_number, ''),
		       COALESCE(CAST(issue_date AS %s), ''), COALESCE(CAST(expiry_date AS %s), ''),
		       COALESCE(file_url, ''), COALESCE(file_key, ''), COALESCE(CAST(created_at AS %s), '')
		FROM staff_documents
		WHERE staff_id = ?
		ORDER BY id DESC
	`, castType, castType, castType)

	rows, err := exec.QueryContext(ctx, query, staffID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]StaffDocument, 0)
	for rows.Next() {
		var d StaffDocument
		if err := rows.Scan(
			&d.ID, &d.StaffID, &d.DocType, &d.Title, &d.DocNumber,
			&d.IssueDate, &d.ExpiryDate, &d.FileURL, &d.FileKey, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		d.IssueDate = normalizeDateOut(d.IssueDate)
		d.ExpiryDate = normalizeDateOut(d.ExpiryDate)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *Repository) InsertStaffDocument(ctx context.Context, exec shared.SQLExecutor, staffID int, req CreateStaffDocumentRequest) (int, error) {
	res, err := exec.ExecContext(ctx, `
		INSERT INTO staff_documents (staff_id, doc_type, title, doc_number, issue_date, expiry_date, file_url, file_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, staffID, req.DocType, req.Title, req.DocNumber, nullableDate(req.IssueDate), nullableDate(req.ExpiryDate), req.FileURL, req.FileKey)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return int(id), nil
}

func (r *Repository) UpdateStaffDocument(ctx context.Context, exec shared.SQLExecutor, staffID, docID int, req CreateStaffDocumentRequest) (int64, error) {
	res, err := exec.ExecContext(ctx, `
		UPDATE staff_documents
		SET doc_type = ?, title = ?, doc_number = ?, issue_date = ?, expiry_date = ?, file_url = ?, file_key = ?
		WHERE id = ? AND staff_id = ?
	`, req.DocType, req.Title, req.DocNumber, nullableDate(req.IssueDate), nullableDate(req.ExpiryDate), req.FileURL, req.FileKey, docID, staffID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repository) DeleteStaffDocument(ctx context.Context, exec shared.SQLExecutor, staffID, docID int) (int64, error) {
	res, err := exec.ExecContext(ctx, `DELETE FROM staff_documents WHERE id = ? AND staff_id = ?`, docID, staffID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListLeaveRequests returns cursor-paginated leave requests with batch-computed cover slot counts.
func (r *Repository) ListLeaveRequests(ctx context.Context, status string, staffID int, page shared.PageRequest) (shared.PageResponse[LeaveRequestDTO], error) {
	page = page.Normalize()
	castType := r.charCastType()

	conds := []string{"1=1"}
	args := make([]any, 0, 4)

	if s := strings.TrimSpace(status); s != "" {
		conds = append(conds, "slr.status = ?")
		args = append(args, s)
	}
	if staffID > 0 {
		conds = append(conds, "slr.staff_id = ?")
		args = append(args, staffID)
	}
	if curClause, curArgs, err := shared.CursorCondition("slr.id", page.Cursor, page.Desc); err != nil {
		return shared.PageResponse[LeaveRequestDTO]{}, err
	} else if curClause != "" {
		conds = append(conds, curClause)
		args = append(args, curArgs...)
	}

	dir := "ASC"
	if page.Desc {
		dir = "DESC"
	}

	args = append(args, page.FetchLimit())
	query := fmt.Sprintf(`
		SELECT slr.id, slr.staff_id, COALESCE(st.name, ''), COALESCE(st.nip, ''), COALESCE(st.role, ''),
		       slr.leave_type, COALESCE(CAST(slr.start_date AS %s), ''), COALESCE(CAST(slr.end_date AS %s), ''),
		       slr.reason, COALESCE(slr.attachment_url, ''), slr.status,
		       slr.approved_by_user_id, COALESCE(u.full_name, ''),
		       COALESCE(CAST(slr.approved_at AS %s), ''), COALESCE(CAST(slr.created_at AS %s), '')
		FROM staff_leave_requests slr
		JOIN staff st ON st.id = slr.staff_id
		LEFT JOIN users u ON u.id = slr.approved_by_user_id
		WHERE %s
		ORDER BY slr.id %s
		LIMIT ?
	`, castType, castType, castType, castType, strings.Join(conds, " AND "), dir)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[LeaveRequestDTO]{}, err
	}
	defer rows.Close()

	items := make([]LeaveRequestDTO, 0)
	leaveIDs := make([]int64, 0)
	for rows.Next() {
		var item LeaveRequestDTO
		var appBy sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.StaffID, &item.StaffName, &item.StaffNIP, &item.StaffRole,
			&item.LeaveType, &item.StartDate, &item.EndDate,
			&item.Reason, &item.AttachmentURL, &item.Status,
			&appBy, &item.ApprovedByName,
			&item.ApprovedAt, &item.CreatedAt,
		); err != nil {
			return shared.PageResponse[LeaveRequestDTO]{}, err
		}
		item.StartDate = normalizeDateOut(item.StartDate)
		item.EndDate = normalizeDateOut(item.EndDate)
		if appBy.Valid {
			v := int(appBy.Int64)
			item.ApprovedByUserID = &v
		}
		items = append(items, item)
		leaveIDs = append(leaveIDs, item.ID)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[LeaveRequestDTO]{}, err
	}

	// Batch fetch affected/covered slot counts per leave request (no N+1)
	if len(leaveIDs) > 0 {
		cArgs := make([]any, 0, len(leaveIDs))
		for _, id := range leaveIDs {
			cArgs = append(cArgs, id)
		}
		cRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
			SELECT staff_leave_id,
			       COUNT(*),
			       COALESCE(SUM(CASE WHEN status IN ('assigned', 'completed') THEN 1 ELSE 0 END), 0)
			FROM teacher_cover_assignments
			WHERE staff_leave_id IN (%s)
			GROUP BY staff_leave_id
		`, shared.Placeholders(len(leaveIDs))), cArgs...)
		if err == nil {
			type cntPair struct{ total, covered int }
			cntMap := make(map[int64]cntPair, len(leaveIDs))
			for cRows.Next() {
				var lid int64
				var tot, cov int
				if cRows.Scan(&lid, &tot, &cov) == nil {
					cntMap[lid] = cntPair{tot, cov}
				}
			}
			cRows.Close()
			for i := range items {
				if p, ok := cntMap[items[i].ID]; ok {
					items[i].AffectedSlots = p.total
					items[i].CoveredSlots = p.covered
				}
			}
		}
	}

	return shared.BuildKeysetPage(items, page.Limit, func(it LeaveRequestDTO) int64 { return it.ID }), nil
}

func (r *Repository) GetLeaveRequestByID(ctx context.Context, exec shared.SQLExecutor, leaveID int64) (LeaveRequestDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT slr.id, slr.staff_id, COALESCE(st.name, ''), COALESCE(st.nip, ''), COALESCE(st.role, ''),
		       slr.leave_type, COALESCE(CAST(slr.start_date AS %s), ''), COALESCE(CAST(slr.end_date AS %s), ''),
		       slr.reason, COALESCE(slr.attachment_url, ''), slr.status,
		       slr.approved_by_user_id, COALESCE(u.full_name, ''),
		       COALESCE(CAST(slr.approved_at AS %s), ''), COALESCE(CAST(slr.created_at AS %s), '')
		FROM staff_leave_requests slr
		JOIN staff st ON st.id = slr.staff_id
		LEFT JOIN users u ON u.id = slr.approved_by_user_id
		WHERE slr.id = ?
	`, castType, castType, castType, castType)

	var item LeaveRequestDTO
	var appBy sql.NullInt64
	err := exec.QueryRowContext(ctx, query, leaveID).Scan(
		&item.ID, &item.StaffID, &item.StaffName, &item.StaffNIP, &item.StaffRole,
		&item.LeaveType, &item.StartDate, &item.EndDate,
		&item.Reason, &item.AttachmentURL, &item.Status,
		&appBy, &item.ApprovedByName,
		&item.ApprovedAt, &item.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	item.StartDate = normalizeDateOut(item.StartDate)
	item.EndDate = normalizeDateOut(item.EndDate)
	if appBy.Valid {
		v := int(appBy.Int64)
		item.ApprovedByUserID = &v
	}
	return item, nil
}

func (r *Repository) InsertLeaveRequest(ctx context.Context, exec shared.SQLExecutor, req CreateLeaveRequest) (int64, error) {
	res, err := exec.ExecContext(ctx, `
		INSERT INTO staff_leave_requests (staff_id, leave_type, start_date, end_date, reason, attachment_url, status)
		VALUES (?, ?, ?, ?, ?, ?, 'pending')
	`, req.StaffID, req.LeaveType, req.StartDate, req.EndDate, req.Reason, req.AttachmentURL)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListDepartments returns all subject departments with linked subject count.
func (r *Repository) ListDepartments(ctx context.Context) ([]SubjectDepartment, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT d.id, d.code, d.name, d.head_staff_id, COALESCE(st.name, ''),
		       COUNT(sub.id)
		FROM subject_departments d
		LEFT JOIN staff st ON st.id = d.head_staff_id
		LEFT JOIN subjects sub ON sub.department_id = d.id
		GROUP BY d.id, d.code, d.name, d.head_staff_id, st.name
		ORDER BY d.name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SubjectDepartment, 0)
	for rows.Next() {
		var d SubjectDepartment
		var headID sql.NullInt64
		if err := rows.Scan(&d.ID, &d.Code, &d.Name, &headID, &d.HeadStaffName, &d.SubjectCount); err != nil {
			return nil, err
		}
		d.HeadStaffID = intPtrFromNull(headID)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *Repository) CreateDepartment(ctx context.Context, exec shared.SQLExecutor, req UpsertDepartmentRequest) (int, error) {
	res, err := exec.ExecContext(ctx, `
		INSERT INTO subject_departments (code, name, head_staff_id) VALUES (?, ?, ?)
	`, req.Code, req.Name, nullableIntPtr(req.HeadStaffID))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return int(id), nil
}

func (r *Repository) UpdateDepartment(ctx context.Context, exec shared.SQLExecutor, id int, req UpsertDepartmentRequest) (int64, error) {
	res, err := exec.ExecContext(ctx, `
		UPDATE subject_departments SET code = ?, name = ?, head_staff_id = ? WHERE id = ?
	`, req.Code, req.Name, nullableIntPtr(req.HeadStaffID), id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListRooms returns all rooms synchronized with asset_locations.
func (r *Repository) ListRooms(ctx context.Context) ([]RoomDTO, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, code, name, room_type, capacity, asset_location_id, is_schedulable, is_active
		FROM rooms
		ORDER BY name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]RoomDTO, 0)
	for rows.Next() {
		var rm RoomDTO
		var assetID sql.NullInt64
		var sched, act int
		if err := rows.Scan(&rm.ID, &rm.Code, &rm.Name, &rm.RoomType, &rm.Capacity, &assetID, &sched, &act); err != nil {
			return nil, err
		}
		rm.AssetLocationID = intPtrFromNull(assetID)
		rm.IsSchedulable = sched == 1
		rm.IsActive = act == 1
		out = append(out, rm)
	}
	return out, rows.Err()
}

func (r *Repository) CreateRoom(ctx context.Context, exec shared.SQLExecutor, req UpsertRoomRequest) (int, error) {
	sched, act := 0, 0
	if req.IsSchedulable {
		sched = 1
	}
	if req.IsActive {
		act = 1
	}
	res, err := exec.ExecContext(ctx, `
		INSERT INTO rooms (code, name, room_type, capacity, asset_location_id, is_schedulable, is_active)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, req.Code, req.Name, req.RoomType, req.Capacity, nullableIntPtr(req.AssetLocationID), sched, act)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return int(id), nil
}

func (r *Repository) UpdateRoom(ctx context.Context, exec shared.SQLExecutor, id int, req UpsertRoomRequest) (int64, error) {
	sched, act := 0, 0
	if req.IsSchedulable {
		sched = 1
	}
	if req.IsActive {
		act = 1
	}
	res, err := exec.ExecContext(ctx, `
		UPDATE rooms
		SET code = ?, name = ?, room_type = ?, capacity = ?, asset_location_id = ?, is_schedulable = ?, is_active = ?
		WHERE id = ?
	`, req.Code, req.Name, req.RoomType, req.Capacity, nullableIntPtr(req.AssetLocationID), sched, act, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListTimetableSlotsByStaffAndDays fetches weekly timetable slots for a staff member across a set of ISO weekdays.
func (r *Repository) ListTimetableSlotsByStaffAndDays(ctx context.Context, exec shared.SQLExecutor, staffID int, days []int) ([]AffectedSlotDTO, error) {
	if len(days) == 0 {
		return nil, nil
	}
	args := make([]any, 0, 1+len(days))
	args = append(args, staffID)
	for _, d := range days {
		args = append(args, d)
	}

	query := fmt.Sprintf(`
		SELECT ct.id, ct.assignment_id, ct.day_of_week, ct.start_time, ct.end_time,
		       COALESCE(ct.week_cycle, 'ALL'), COALESCE(rm.name, COALESCE(ct.room, '')),
		       ta.class_id, COALESCE(c.name, ''),
		       ta.subject_id, COALESCE(sub.code, ''), COALESCE(sub.name, ''),
		       sub.department_id, COALESCE(sd.name, ''),
		       ta.staff_id, COALESCE(st.name, '')
		FROM class_timetables ct
		JOIN teacher_assignments ta ON ta.id = ct.assignment_id
		JOIN classes c ON c.id = ta.class_id
		JOIN subjects sub ON sub.id = ta.subject_id
		LEFT JOIN subject_departments sd ON sd.id = sub.department_id
		LEFT JOIN rooms rm ON rm.id = ct.room_id
		JOIN staff st ON st.id = ta.staff_id
		WHERE ta.staff_id = ? AND ct.day_of_week IN (%s)
		ORDER BY ct.day_of_week ASC, ct.start_time ASC
	`, shared.Placeholders(len(days)))

	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AffectedSlotDTO, 0)
	for rows.Next() {
		var s AffectedSlotDTO
		var deptID sql.NullInt64
		if err := rows.Scan(
			&s.TimetableID, &s.AssignmentID, &s.DayOfWeek, &s.StartTime, &s.EndTime,
			&s.WeekCycle, &s.RoomName,
			&s.ClassID, &s.ClassName,
			&s.SubjectID, &s.SubjectCode, &s.SubjectName,
			&deptID, &s.DepartmentName,
			&s.AbsentStaffID, &s.AbsentStaffName,
		); err != nil {
			return nil, err
		}
		s.DayName = DayNameIndo(s.DayOfWeek)
		s.DepartmentID = intPtrFromNull(deptID)
		s.Status = "needed"
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListCoverAssignments lists cover slots within an optional SARGable date range [startDate, endDate].
func (r *Repository) ListCoverAssignments(ctx context.Context, startDate, endDate, status string, staffID int) ([]AffectedSlotDTO, error) {
	return r.listCoverAssignmentsFiltered(ctx, startDate, endDate, status, staffID, false)
}

// ListSubstituteCoverAssignments lists cover slots assigned specifically to substituteStaffID.
func (r *Repository) ListSubstituteCoverAssignments(ctx context.Context, substituteStaffID int) ([]AffectedSlotDTO, error) {
	return r.listCoverAssignmentsFiltered(ctx, "", "", "", substituteStaffID, true)
}

func (r *Repository) listCoverAssignmentsFiltered(ctx context.Context, startDate, endDate, status string, staffID int, substituteOnly bool) ([]AffectedSlotDTO, error) {
	castType := r.charCastType()
	conds := []string{"1=1"}
	args := make([]any, 0, 5)

	if startDate != "" {
		conds = append(conds, "tca.cover_date >= ?")
		args = append(args, startDate)
	}
	if endDate != "" {
		conds = append(conds, "tca.cover_date <= ?")
		args = append(args, endDate)
	}
	if status != "" {
		conds = append(conds, "tca.status = ?")
		args = append(args, status)
	}
	if staffID > 0 {
		if substituteOnly {
			conds = append(conds, "tca.substitute_staff_id = ?")
			args = append(args, staffID)
		} else {
			conds = append(conds, "(tca.absent_staff_id = ? OR tca.substitute_staff_id = ?)")
			args = append(args, staffID, staffID)
		}
	}

	query := fmt.Sprintf(`
		SELECT tca.id, COALESCE(CAST(tca.cover_date AS %s), ''), ct.day_of_week,
		       tca.timetable_id, ta.id, ct.start_time, ct.end_time,
		       COALESCE(ct.week_cycle, 'ALL'), COALESCE(rm.name, COALESCE(ct.room, '')),
		       ta.class_id, COALESCE(c.name, ''),
		       ta.subject_id, COALESCE(sub.code, ''), COALESCE(sub.name, ''),
		       sub.department_id, COALESCE(sd.name, ''),
		       tca.absent_staff_id, COALESCE(abs_st.name, ''),
		       tca.substitute_staff_id, COALESCE(sub_st.name, ''),
		       tca.staff_leave_id, tca.status, COALESCE(tca.instruction_note, ''),
		       COALESCE(CAST(tca.notified_at AS %s), ''),
		       COALESCE(NULLIF(ta.banner_url, ''), COALESCE(sub.banner_url, ''))
		FROM teacher_cover_assignments tca
		JOIN class_timetables ct ON ct.id = tca.timetable_id
		JOIN teacher_assignments ta ON ta.id = ct.assignment_id
		JOIN classes c ON c.id = ta.class_id
		JOIN subjects sub ON sub.id = ta.subject_id
		LEFT JOIN subject_departments sd ON sd.id = sub.department_id
		LEFT JOIN rooms rm ON rm.id = ct.room_id
		JOIN staff abs_st ON abs_st.id = tca.absent_staff_id
		LEFT JOIN staff sub_st ON sub_st.id = tca.substitute_staff_id
		WHERE %s
		ORDER BY tca.cover_date ASC, ct.start_time ASC, tca.id ASC
	`, castType, castType, strings.Join(conds, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AffectedSlotDTO, 0)
	for rows.Next() {
		var item AffectedSlotDTO
		var deptID, subID, leaveID sql.NullInt64
		if err := rows.Scan(
			&item.CoverID, &item.CoverDate, &item.DayOfWeek,
			&item.TimetableID, &item.AssignmentID, &item.StartTime, &item.EndTime,
			&item.WeekCycle, &item.RoomName,
			&item.ClassID, &item.ClassName,
			&item.SubjectID, &item.SubjectCode, &item.SubjectName,
			&deptID, &item.DepartmentName,
			&item.AbsentStaffID, &item.AbsentStaffName,
			&subID, &item.SubstituteStaffName,
			&leaveID, &item.Status, &item.InstructionNote,
			&item.NotifiedAt, &item.BannerURL,
		); err != nil {
			return nil, err
		}
		item.CoverDate = normalizeDateOut(item.CoverDate)
		item.DayName = DayNameIndo(item.DayOfWeek)
		item.DepartmentID = intPtrFromNull(deptID)
		item.SubstituteStaffID = intPtrFromNull(subID)
		item.StaffLeaveID = intPtrFromNull(leaveID)
		out = append(out, item)
	}
	return out, rows.Err()
}

type slotTargetMeta struct {
	TimetableID   int
	AssignmentID  int
	AbsentStaffID int
	DayOfWeek     int
	StartTime     string
	EndTime       string
	DepartmentID  *int
	ClassName     string
	SubjectName   string
}

func (r *Repository) GetTimetableTargetMeta(ctx context.Context, exec shared.SQLExecutor, timetableID int) (slotTargetMeta, error) {
	var m slotTargetMeta
	var deptID sql.NullInt64
	err := exec.QueryRowContext(ctx, `
		SELECT ct.id, ct.assignment_id, ta.staff_id, ct.day_of_week, ct.start_time, ct.end_time,
		       sub.department_id, COALESCE(c.name, ''), COALESCE(sub.name, '')
		FROM class_timetables ct
		JOIN teacher_assignments ta ON ta.id = ct.assignment_id
		JOIN classes c ON c.id = ta.class_id
		JOIN subjects sub ON sub.id = ta.subject_id
		WHERE ct.id = ?
	`, timetableID).Scan(
		&m.TimetableID, &m.AssignmentID, &m.AbsentStaffID, &m.DayOfWeek,
		&m.StartTime, &m.EndTime, &deptID, &m.ClassName, &m.SubjectName,
	)
	if err == sql.ErrNoRows {
		return m, ErrNotFound
	}
	if err != nil {
		return m, err
	}
	m.DepartmentID = intPtrFromNull(deptID)
	return m, nil
}

// FindAvailableCoverCandidates finds teaching staff sorted by same-department priority, availability, and workload.
func (r *Repository) FindAvailableCoverCandidates(ctx context.Context, coverDate string, timetableID int) ([]CoverCandidateDTO, error) {
	meta, err := r.GetTimetableTargetMeta(ctx, r.db, timetableID)
	if err != nil {
		return nil, err
	}

	parsedDate, err := time.Parse("2006-01-02", coverDate)
	if err != nil {
		return nil, errors.New("format cover_date harus YYYY-MM-DD")
	}
	dayOfWeek := IsoWeekday(parsedDate)

	// Week window [monday .. sunday] for weekly cover workload
	offsetToMon := (dayOfWeek - 1)
	weekStart := parsedDate.AddDate(0, 0, -offsetToMon).Format("2006-01-02")
	weekEnd := parsedDate.AddDate(0, 0, 6-offsetToMon).Format("2006-01-02")

	// 1. Load all staff excluding absent_staff_id
	staffRows, err := r.db.QueryContext(ctx, `
		SELECT s.id, COALESCE(s.name, ''), COALESCE(s.nip, ''),
		       COALESCE(hr.ptk_type, COALESCE(s.role, 'Guru Mapel'))
		FROM staff s
		LEFT JOIN staff_hr_profiles hr ON hr.staff_id = s.id
		WHERE s.id != ?
		ORDER BY s.name ASC
	`, meta.AbsentStaffID)
	if err != nil {
		return nil, err
	}
	defer staffRows.Close()

	candidates := make([]CoverCandidateDTO, 0)
	for staffRows.Next() {
		var c CoverCandidateDTO
		if err := staffRows.Scan(&c.StaffID, &c.Name, &c.NIP, &c.PTKType); err != nil {
			return nil, err
		}
		c.IsAvailable = true
		candidates = append(candidates, c)
	}
	if err := staffRows.Err(); err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return candidates, nil
	}

	// 2. Batch load timetable busy staff on same dayOfWeek & overlapping time
	busyTimetable := make(map[int]string)
	btRows, err := r.db.QueryContext(ctx, `
		SELECT ta.staff_id, COALESCE(c.name, '')
		FROM class_timetables ct
		JOIN teacher_assignments ta ON ta.id = ct.assignment_id
		JOIN classes c ON c.id = ta.class_id
		WHERE ct.day_of_week = ? AND ct.start_time < ? AND ct.end_time > ?
	`, dayOfWeek, meta.EndTime, meta.StartTime)
	if err == nil {
		for btRows.Next() {
			var sid int
			var clsName string
			if btRows.Scan(&sid, &clsName) == nil {
				busyTimetable[sid] = "Mengajar kelas " + clsName
			}
		}
		btRows.Close()
	}

	// 3. Batch load cover busy staff on same coverDate & overlapping time
	busyCover := make(map[int]string)
	bcRows, err := r.db.QueryContext(ctx, `
		SELECT tca.substitute_staff_id, COALESCE(c.name, '')
		FROM teacher_cover_assignments tca
		JOIN class_timetables ct ON ct.id = tca.timetable_id
		JOIN teacher_assignments ta ON ta.id = ct.assignment_id
		JOIN classes c ON c.id = ta.class_id
		WHERE tca.cover_date = ? AND tca.timetable_id != ?
		  AND tca.status IN ('assigned', 'completed')
		  AND tca.substitute_staff_id IS NOT NULL
		  AND ct.start_time < ? AND ct.end_time > ?
	`, coverDate, timetableID, meta.EndTime, meta.StartTime)
	if err == nil {
		for bcRows.Next() {
			var sid int
			var clsName string
			if bcRows.Scan(&sid, &clsName) == nil {
				busyCover[sid] = "Sudah bertugas inval di " + clsName
			}
		}
		bcRows.Close()
	}

	// 4. Batch load approved leave staff on coverDate
	onLeave := make(map[int]string)
	lvRows, err := r.db.QueryContext(ctx, `
		SELECT staff_id, leave_type
		FROM staff_leave_requests
		WHERE status = 'approved' AND start_date <= ? AND end_date >= ?
	`, coverDate, coverDate)
	if err == nil {
		for lvRows.Next() {
			var sid int
			var lt string
			if lvRows.Scan(&sid, &lt) == nil {
				onLeave[sid] = "Sedang " + lt
			}
		}
		lvRows.Close()
	}

	// 5. Batch load staff departments & weekly JP from teacher_assignments
	deptNamesMap := make(map[int][]string)
	sameDeptMap := make(map[int]bool)
	jpMap := make(map[int]int)

	deptRows, err := r.db.QueryContext(ctx, `
		SELECT ta.staff_id, COALESCE(SUM(ta.weekly_jp), 0)
		FROM teacher_assignments ta
		GROUP BY ta.staff_id
	`)
	if err == nil {
		for deptRows.Next() {
			var sid, jp int
			if deptRows.Scan(&sid, &jp) == nil {
				jpMap[sid] = jp
			}
		}
		deptRows.Close()
	}

	sdRows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT ta.staff_id, sub.department_id, COALESCE(sd.name, '')
		FROM teacher_assignments ta
		JOIN subjects sub ON sub.id = ta.subject_id
		LEFT JOIN subject_departments sd ON sd.id = sub.department_id
		WHERE sub.department_id IS NOT NULL
	`)
	if err == nil {
		for sdRows.Next() {
			var sid, did int
			var dname string
			if sdRows.Scan(&sid, &did, &dname) == nil {
				if dname != "" {
					deptNamesMap[sid] = append(deptNamesMap[sid], dname)
				}
				if meta.DepartmentID != nil && *meta.DepartmentID == did {
					sameDeptMap[sid] = true
				}
			}
		}
		sdRows.Close()
	}

	// 6. Batch load weekly cover counts
	coverCountMap := make(map[int]int)
	ccRows, err := r.db.QueryContext(ctx, `
		SELECT substitute_staff_id, COUNT(*)
		FROM teacher_cover_assignments
		WHERE cover_date >= ? AND cover_date <= ?
		  AND status IN ('assigned', 'completed')
		  AND substitute_staff_id IS NOT NULL
		GROUP BY substitute_staff_id
	`, weekStart, weekEnd)
	if err == nil {
		for ccRows.Next() {
			var sid, cnt int
			if ccRows.Scan(&sid, &cnt) == nil {
				coverCountMap[sid] = cnt
			}
		}
		ccRows.Close()
	}

	for i := range candidates {
		sid := candidates[i].StaffID
		candidates[i].IsSameDepartment = sameDeptMap[sid]
		candidates[i].DepartmentNames = strings.Join(deptNamesMap[sid], ", ")
		candidates[i].WeeklyTeachingJP = jpMap[sid]
		candidates[i].WeeklyCoverCount = coverCountMap[sid]

		if reason, ok := onLeave[sid]; ok {
			candidates[i].IsAvailable = false
			candidates[i].ConflictReason = reason
		} else if reason, ok := busyTimetable[sid]; ok {
			candidates[i].IsAvailable = false
			candidates[i].ConflictReason = reason
		} else if reason, ok := busyCover[sid]; ok {
			candidates[i].IsAvailable = false
			candidates[i].ConflictReason = reason
		}
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.IsAvailable != b.IsAvailable {
			return a.IsAvailable
		}
		if a.IsSameDepartment != b.IsSameDepartment {
			return a.IsSameDepartment
		}
		if a.WeeklyCoverCount != b.WeeklyCoverCount {
			return a.WeeklyCoverCount < b.WeeklyCoverCount
		}
		if a.WeeklyTeachingJP != b.WeeklyTeachingJP {
			return a.WeeklyTeachingJP < b.WeeklyTeachingJP
		}
		return a.Name < b.Name
	})

	return candidates, nil
}

// CheckSubstituteAvailability verifies inside a transaction that candidateStaffID is free on coverDate for slot meta.
func (r *Repository) CheckSubstituteAvailability(ctx context.Context, exec shared.SQLExecutor, substituteStaffID int, coverDate string, meta slotTargetMeta) error {
	if substituteStaffID == meta.AbsentStaffID {
		return errors.New("guru pengganti tidak boleh sama dengan guru yang berhalangan")
	}

	var staffExists int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM staff WHERE id = ?`, substituteStaffID).Scan(&staffExists); err != nil {
		return err
	}
	if staffExists == 0 {
		return errors.New("guru pengganti tidak ditemukan")
	}

	var leaveType string
	err := exec.QueryRowContext(ctx, `
		SELECT leave_type
		FROM staff_leave_requests
		WHERE staff_id = ? AND status = 'approved' AND start_date <= ? AND end_date >= ?
		LIMIT 1
	`, substituteStaffID, coverDate, coverDate).Scan(&leaveType)
	if err == nil {
		return fmt.Errorf("guru pengganti sedang cuti/izin (%s) pada tanggal %s", leaveType, coverDate)
	} else if err != sql.ErrNoRows {
		return err
	}

	var clashClass string
	err = exec.QueryRowContext(ctx, `
		SELECT COALESCE(c.name, '')
		FROM class_timetables ct
		JOIN teacher_assignments ta ON ta.id = ct.assignment_id
		JOIN classes c ON c.id = ta.class_id
		WHERE ta.staff_id = ? AND ct.day_of_week = ? AND ct.start_time < ? AND ct.end_time > ?
		LIMIT 1
	`, substituteStaffID, meta.DayOfWeek, meta.EndTime, meta.StartTime).Scan(&clashClass)
	if err == nil {
		return fmt.Errorf("guru pengganti bentrok jadwal mengajar di kelas %s pada %s-%s", clashClass, meta.StartTime, meta.EndTime)
	} else if err != sql.ErrNoRows {
		return err
	}

	err = exec.QueryRowContext(ctx, `
		SELECT COALESCE(c.name, '')
		FROM teacher_cover_assignments tca
		JOIN class_timetables ct ON ct.id = tca.timetable_id
		JOIN teacher_assignments ta ON ta.id = ct.assignment_id
		JOIN classes c ON c.id = ta.class_id
		WHERE tca.substitute_staff_id = ? AND tca.cover_date = ? AND tca.timetable_id != ?
		  AND tca.status IN ('assigned', 'completed')
		  AND ct.start_time < ? AND ct.end_time > ?
		LIMIT 1
	`, substituteStaffID, coverDate, meta.TimetableID, meta.EndTime, meta.StartTime).Scan(&clashClass)
	if err == nil {
		return fmt.Errorf("guru pengganti sudah ditugaskan inval di kelas %s pada jam yang sama", clashClass)
	} else if err != sql.ErrNoRows {
		return err
	}

	return nil
}

// ResolveTeacherAssignmentAccess checks whether staffID is the owner of assignmentID OR holds active cover access.
func ResolveTeacherAssignmentAccess(ctx context.Context, db *sql.DB, staffID, assignmentID int) (AssignmentAccess, error) {
	if db == nil || staffID <= 0 || assignmentID <= 0 {
		return AssignmentAccess{}, nil
	}

	var ownCount int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM teacher_assignments WHERE id = ? AND staff_id = ?
	`, assignmentID, staffID).Scan(&ownCount); err != nil {
		return AssignmentAccess{}, err
	}
	if ownCount > 0 {
		return AssignmentAccess{Allowed: true, IsOwner: true}, nil
	}

	castType := "TEXT"
	if shared.DetectDialect(db).IsMySQL() {
		castType = "CHAR"
	}

	var (
		coverID    int
		coverDate  string
		absentID   int
		absentName string
		note       string
	)
	query := fmt.Sprintf(`
		SELECT tca.id, COALESCE(CAST(tca.cover_date AS %s), ''), tca.absent_staff_id,
		       COALESCE(st.name, ''), COALESCE(tca.instruction_note, '')
		FROM teacher_cover_assignments tca
		JOIN class_timetables ct ON ct.id = tca.timetable_id
		JOIN staff st ON st.id = tca.absent_staff_id
		WHERE ct.assignment_id = ? AND tca.substitute_staff_id = ?
		  AND tca.status IN ('assigned', 'completed')
		ORDER BY tca.cover_date DESC, tca.id DESC
		LIMIT 1
	`, castType)

	err := db.QueryRowContext(ctx, query, assignmentID, staffID).Scan(
		&coverID, &coverDate, &absentID, &absentName, &note,
	)
	if err == sql.ErrNoRows {
		return AssignmentAccess{}, nil
	}
	if err != nil {
		return AssignmentAccess{}, err
	}
	return AssignmentAccess{
		Allowed:         true,
		IsCover:         true,
		CoverID:         coverID,
		CoverDate:       normalizeDateOut(coverDate),
		AbsentStaffID:   absentID,
		AbsentStaffName: absentName,
		InstructionNote: note,
	}, nil
}

// ResolveMeetingAccess checks whether staffID owns the meeting's assignment OR holds active cover access.
func ResolveMeetingAccess(ctx context.Context, db *sql.DB, staffID, meetingID int) (int, int, string, AssignmentAccess, error) {
	if db == nil || staffID <= 0 || meetingID <= 0 {
		return 0, 0, "", AssignmentAccess{}, nil
	}
	var assignmentID, classID int
	var title string
	err := db.QueryRowContext(ctx, `
		SELECT m.assignment_id, ta.class_id, m.title
		FROM lms_meetings m
		JOIN teacher_assignments ta ON ta.id = m.assignment_id
		WHERE m.id = ?
	`, meetingID).Scan(&assignmentID, &classID, &title)
	if err != nil {
		return 0, 0, "", AssignmentAccess{}, err
	}
	acc, err := ResolveTeacherAssignmentAccess(ctx, db, staffID, assignmentID)
	return assignmentID, classID, title, acc, err
}

// ListTeacherCoverAssignments lists cover slots assigned to a specific substitute teacher.
func ListTeacherCoverAssignments(ctx context.Context, db *sql.DB, staffID int) ([]AffectedSlotDTO, error) {
	repo := NewRepository(db)
	return repo.ListSubstituteCoverAssignments(ctx, staffID)
}
