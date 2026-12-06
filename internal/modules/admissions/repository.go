package admissions

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

// Repository handles Dual-Engine SQLite & MySQL persistence for PPDB Admissions.
type Repository struct {
	db      *sql.DB
	dialect shared.Dialect
}

// NewRepository constructs an Admissions repository bound to db.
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

func normalizeDateString(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return s
}

func nullableInt(ptr *int) any {
	if ptr == nil || *ptr <= 0 {
		return nil
	}
	return *ptr
}

func intPtrFromNull(v sql.NullInt64) *int {
	if !v.Valid || v.Int64 <= 0 {
		return nil
	}
	out := int(v.Int64)
	return &out
}

func (r *Repository) GetActivePeriod(ctx context.Context, exec shared.SQLExecutor) (*PeriodDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT id, academic_year, title, is_active, COALESCE(CAST(start_date AS %s), ''), COALESCE(CAST(end_date AS %s), '')
		FROM ppdb_periods
		WHERE is_active = 1
		ORDER BY id DESC
		LIMIT 1
	`, castType, castType)
	var p PeriodDTO
	var act int
	err := exec.QueryRowContext(ctx, query).Scan(&p.ID, &p.AcademicYear, &p.Title, &act, &p.StartDate, &p.EndDate)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.IsActive = act == 1
	p.StartDate = normalizeDateString(p.StartDate)
	p.EndDate = normalizeDateString(p.EndDate)
	return &p, nil
}

func (r *Repository) GetPeriodByID(ctx context.Context, exec shared.SQLExecutor, id int) (*PeriodDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT id, academic_year, title, is_active, COALESCE(CAST(start_date AS %s), ''), COALESCE(CAST(end_date AS %s), '')
		FROM ppdb_periods
		WHERE id = ?
	`, castType, castType)
	var p PeriodDTO
	var act int
	err := exec.QueryRowContext(ctx, query, id).Scan(&p.ID, &p.AcademicYear, &p.Title, &act, &p.StartDate, &p.EndDate)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.IsActive = act == 1
	p.StartDate = normalizeDateString(p.StartDate)
	p.EndDate = normalizeDateString(p.EndDate)
	return &p, nil
}

func (r *Repository) ListQuotas(ctx context.Context, exec shared.SQLExecutor, periodID int) ([]QuotaDTO, error) {
	where := "1=1"
	args := make([]any, 0, 1)
	if periodID > 0 {
		where = "q.period_id = ?"
		args = append(args, periodID)
	}

	query := fmt.Sprintf(`
		SELECT q.period_id, COALESCE(p.title, ''), COALESCE(p.academic_year, ''),
		       q.major_id, COALESCE(m.name, ''), COALESCE(m.code, ''),
		       q.wave_number, q.quota,
		       q.registration_fee_type_id, COALESCE(ftReg.name, ''), COALESCE(ftReg.default_amount, 0),
		       q.reregistration_fee_type_id, COALESCE(ftRereg.name, ''), COALESCE(ftRereg.default_amount, 0),
		       COALESCE(agg.total_cnt, 0),
		       COALESCE(agg.accepted_cnt, 0),
		       COALESCE(agg.enrolled_cnt, 0)
		FROM ppdb_major_quotas q
		JOIN ppdb_periods p ON p.id = q.period_id
		JOIN majors m ON m.id = q.major_id
		LEFT JOIN fee_types ftReg ON ftReg.id = q.registration_fee_type_id
		LEFT JOIN fee_types ftRereg ON ftRereg.id = q.reregistration_fee_type_id
		LEFT JOIN (
			SELECT period_id, major_id, wave_number,
			       COUNT(*) AS total_cnt,
			       SUM(CASE WHEN stage IN ('accepted', 'paid_rereg', 'enrolled') THEN 1 ELSE 0 END) AS accepted_cnt,
			       SUM(CASE WHEN stage = 'enrolled' THEN 1 ELSE 0 END) AS enrolled_cnt
			FROM ppdb_applicants
			GROUP BY period_id, major_id, wave_number
		) agg ON agg.period_id = q.period_id AND agg.major_id = q.major_id AND agg.wave_number = q.wave_number
		WHERE %s
		ORDER BY q.period_id DESC, q.wave_number ASC, m.name ASC
	`, where)

	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]QuotaDTO, 0)
	for rows.Next() {
		var item QuotaDTO
		var regFT, reregFT sql.NullInt64
		if err := rows.Scan(
			&item.PeriodID, &item.PeriodTitle, &item.AcademicYear,
			&item.MajorID, &item.MajorName, &item.MajorCode,
			&item.WaveNumber, &item.Quota,
			&regFT, &item.RegistrationFeeName, &item.RegistrationFeeAmount,
			&reregFT, &item.ReregistrationFeeName, &item.ReregistrationFeeAmount,
			&item.TotalApplicants, &item.AcceptedCount, &item.EnrolledCount,
		); err != nil {
			return nil, err
		}
		item.RegistrationFeeTypeID = intPtrFromNull(regFT)
		item.ReregistrationFeeTypeID = intPtrFromNull(reregFT)
		rem := item.Quota - item.AcceptedCount
		if rem < 0 {
			rem = 0
		}
		item.RemainingQuota = rem
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) UpsertQuota(ctx context.Context, exec shared.SQLExecutor, req UpsertQuotaRequest) error {
	if r.dialect.IsMySQL() {
		_, err := exec.ExecContext(ctx, `
			INSERT INTO ppdb_major_quotas (
				period_id, major_id, wave_number, quota, registration_fee_type_id, reregistration_fee_type_id
			) VALUES (?, ?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE
				quota = VALUES(quota),
				registration_fee_type_id = VALUES(registration_fee_type_id),
				reregistration_fee_type_id = VALUES(reregistration_fee_type_id)
		`, req.PeriodID, req.MajorID, req.WaveNumber, req.Quota, nullableInt(req.RegistrationFeeTypeID), nullableInt(req.ReregistrationFeeTypeID))
		return err
	}
	_, err := exec.ExecContext(ctx, `
		INSERT INTO ppdb_major_quotas (
			period_id, major_id, wave_number, quota, registration_fee_type_id, reregistration_fee_type_id
		) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(period_id, major_id, wave_number) DO UPDATE SET
			quota = excluded.quota,
			registration_fee_type_id = excluded.registration_fee_type_id,
			reregistration_fee_type_id = excluded.reregistration_fee_type_id
	`, req.PeriodID, req.MajorID, req.WaveNumber, req.Quota, nullableInt(req.RegistrationFeeTypeID), nullableInt(req.ReregistrationFeeTypeID))
	return err
}

type quotaPolicy struct {
	Found                 bool
	Quota                 int
	RegistrationFeeTypeID *int
	ReregistrationFeeType *int
}

func (r *Repository) LockQuotaPolicyTx(ctx context.Context, tx *sql.Tx, periodID, majorID, waveNumber int) (quotaPolicy, error) {
	if !r.dialect.IsMySQL() {
		_, _ = tx.ExecContext(ctx, `
			UPDATE ppdb_major_quotas
			SET quota = quota
			WHERE period_id = ? AND major_id = ? AND wave_number = ?
		`, periodID, majorID, waveNumber)
	}

	suffix := ""
	if r.dialect.IsMySQL() {
		suffix = " FOR UPDATE"
	}

	var quota int
	var regFT, reregFT sql.NullInt64
	err := tx.QueryRowContext(ctx, `
		SELECT quota, registration_fee_type_id, reregistration_fee_type_id
		FROM ppdb_major_quotas
		WHERE period_id = ? AND major_id = ? AND wave_number = ?`+suffix,
		periodID, majorID, waveNumber,
	).Scan(&quota, &regFT, &reregFT)
	if err == sql.ErrNoRows {
		return quotaPolicy{Found: false}, nil
	}
	if err != nil {
		return quotaPolicy{}, err
	}
	return quotaPolicy{
		Found:                 true,
		Quota:                 quota,
		RegistrationFeeTypeID: intPtrFromNull(regFT),
		ReregistrationFeeType: intPtrFromNull(reregFT),
	}, nil
}

func (r *Repository) CountAcceptedInQuota(ctx context.Context, exec shared.SQLExecutor, periodID, majorID, waveNumber, excludeApplicantID int) (int, error) {
	var cnt int
	err := exec.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM ppdb_applicants
		WHERE period_id = ? AND major_id = ? AND wave_number = ?
		  AND stage IN ('accepted', 'paid_rereg', 'enrolled')
		  AND id != ?
	`, periodID, majorID, waveNumber, excludeApplicantID).Scan(&cnt)
	return cnt, err
}

func (r *Repository) InsertApplicantTx(ctx context.Context, tx *sql.Tx, periodID int, regNumber string, req PublicRegisterRequest) (int, error) {
	res, err := tx.ExecContext(ctx, `
		INSERT INTO ppdb_applicants (
			period_id, reg_number, name, nisn, phone, origin_school, feeder_school_id,
			major_id, attachment_url, status, stage, wave_number,
			guardian_name, guardian_phone, medical_allergies, has_sibling_student_id, referrer_label
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', 'registered', ?, ?, ?, ?, ?, ?)
	`,
		periodID, regNumber, req.Name, req.NISN, req.Phone, req.OriginSchool, nullableInt(req.FeederSchoolID),
		req.MajorID, req.AttachmentURL, req.WaveNumber,
		req.GuardianName, req.GuardianPhone, req.MedicalAllergies, nullableInt(req.HasSiblingStudentID), req.ReferrerLabel,
	)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (r *Repository) GetApplicantByID(ctx context.Context, exec shared.SQLExecutor, id int) (ApplicantDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT a.id, a.period_id, COALESCE(p.academic_year, ''), COALESCE(p.title, ''),
		       a.reg_number, a.name, COALESCE(a.nisn, ''), COALESCE(a.phone, ''),
		       COALESCE(a.origin_school, ''), a.feeder_school_id, a.major_id, COALESCE(m.name, ''),
		       COALESCE(a.attachment_url, ''), a.status, COALESCE(a.stage, 'registered'),
		       COALESCE(a.wave_number, 1), COALESCE(a.guardian_name, ''), COALESCE(a.guardian_phone, ''),
		       COALESCE(a.medical_allergies, ''), a.has_sibling_student_id, COALESCE(sib.name, ''),
		       COALESCE(a.referrer_label, ''), COALESCE(CAST(a.test_schedule AS %s), ''),
		       COALESCE(a.test_score, 0), COALESCE(a.offer_letter_no, ''),
		       a.converted_student_id, COALESCE(CAST(a.created_at AS %s), '')
		FROM ppdb_applicants a
		LEFT JOIN ppdb_periods p ON p.id = a.period_id
		LEFT JOIN majors m ON m.id = a.major_id
		LEFT JOIN students sib ON sib.id = a.has_sibling_student_id
		WHERE a.id = ?
	`, castType, castType)
	var a ApplicantDTO
	var feederID, sibID, convID sql.NullInt64
	err := exec.QueryRowContext(ctx, query, id).Scan(
		&a.ID, &a.PeriodID, &a.AcademicYear, &a.PeriodTitle,
		&a.RegNumber, &a.Name, &a.NISN, &a.Phone,
		&a.OriginSchool, &feederID, &a.MajorID, &a.MajorName,
		&a.AttachmentURL, &a.Status, &a.Stage,
		&a.WaveNumber, &a.GuardianName, &a.GuardianPhone,
		&a.MedicalAllergies, &sibID, &a.SiblingStudentName,
		&a.ReferrerLabel, &a.TestSchedule, &a.TestScore, &a.OfferLetterNo,
		&convID, &a.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return ApplicantDTO{}, ErrNotFound
	}
	if err != nil {
		return ApplicantDTO{}, err
	}
	a.FeederSchoolID = intPtrFromNull(feederID)
	a.HasSiblingStudentID = intPtrFromNull(sibID)
	a.ConvertedStudentID = intPtrFromNull(convID)
	if a.Stage == "" {
		a.Stage = stageForLegacyStatus(a.Status, a.ConvertedStudentID)
	}
	return a, nil
}

func (r *Repository) GetApplicantByRegNumber(ctx context.Context, exec shared.SQLExecutor, regNumber string) (ApplicantDTO, error) {
	var id int
	err := exec.QueryRowContext(ctx, `SELECT id FROM ppdb_applicants WHERE reg_number = ? LIMIT 1`, regNumber).Scan(&id)
	if err == sql.ErrNoRows {
		return ApplicantDTO{}, ErrNotFound
	}
	if err != nil {
		return ApplicantDTO{}, err
	}
	return r.GetApplicantByID(ctx, exec, id)
}

func (r *Repository) ListApplicants(ctx context.Context, periodID, majorID, waveNumber int, stage, q string, page shared.PageRequest) (shared.PageResponse[ApplicantDTO], error) {
	page = page.Normalize()
	page.Desc = true

	where := []string{"1=1"}
	args := make([]any, 0, 8)
	if periodID > 0 {
		where = append(where, "a.period_id = ?")
		args = append(args, periodID)
	}
	if majorID > 0 {
		where = append(where, "a.major_id = ?")
		args = append(args, majorID)
	}
	if waveNumber > 0 {
		where = append(where, "a.wave_number = ?")
		args = append(args, waveNumber)
	}
	if stage != "" {
		where = append(where, "a.stage = ?")
		args = append(args, stage)
	}
	if pat := shared.PrefixLikePattern(q); pat != "" {
		where = append(where, "(a.reg_number LIKE ? OR a.nisn LIKE ? OR a.name LIKE ?)")
		args = append(args, pat, pat, pat)
	}

	curClause, curArgs, err := shared.CursorCondition("a.id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[ApplicantDTO]{}, err
	}
	if curClause != "" {
		where = append(where, curClause)
		args = append(args, curArgs...)
	}
	args = append(args, page.FetchLimit())

	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT a.id, a.period_id, COALESCE(p.academic_year, ''), COALESCE(p.title, ''),
		       a.reg_number, a.name, COALESCE(a.nisn, ''), COALESCE(a.phone, ''),
		       COALESCE(a.origin_school, ''), a.feeder_school_id, a.major_id, COALESCE(m.name, ''),
		       COALESCE(a.attachment_url, ''), a.status, COALESCE(a.stage, 'registered'),
		       COALESCE(a.wave_number, 1), COALESCE(a.guardian_name, ''), COALESCE(a.guardian_phone, ''),
		       COALESCE(a.medical_allergies, ''), a.has_sibling_student_id, COALESCE(sib.name, ''),
		       COALESCE(a.referrer_label, ''), COALESCE(CAST(a.test_schedule AS %s), ''),
		       COALESCE(a.test_score, 0), COALESCE(a.offer_letter_no, ''),
		       a.converted_student_id, COALESCE(CAST(a.created_at AS %s), '')
		FROM ppdb_applicants a
		LEFT JOIN ppdb_periods p ON p.id = a.period_id
		LEFT JOIN majors m ON m.id = a.major_id
		LEFT JOIN students sib ON sib.id = a.has_sibling_student_id
		WHERE %s
		ORDER BY a.id DESC
		LIMIT ?
	`, castType, castType, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[ApplicantDTO]{}, err
	}
	defer rows.Close()

	items := make([]ApplicantDTO, 0)
	ids := make([]int, 0)
	for rows.Next() {
		var a ApplicantDTO
		var feederID, sibID, convID sql.NullInt64
		if err := rows.Scan(
			&a.ID, &a.PeriodID, &a.AcademicYear, &a.PeriodTitle,
			&a.RegNumber, &a.Name, &a.NISN, &a.Phone,
			&a.OriginSchool, &feederID, &a.MajorID, &a.MajorName,
			&a.AttachmentURL, &a.Status, &a.Stage,
			&a.WaveNumber, &a.GuardianName, &a.GuardianPhone,
			&a.MedicalAllergies, &sibID, &a.SiblingStudentName,
			&a.ReferrerLabel, &a.TestSchedule, &a.TestScore, &a.OfferLetterNo,
			&convID, &a.CreatedAt,
		); err != nil {
			return shared.PageResponse[ApplicantDTO]{}, err
		}
		a.FeederSchoolID = intPtrFromNull(feederID)
		a.HasSiblingStudentID = intPtrFromNull(sibID)
		a.ConvertedStudentID = intPtrFromNull(convID)
		if a.Stage == "" {
			a.Stage = stageForLegacyStatus(a.Status, a.ConvertedStudentID)
		}
		items = append(items, a)
		ids = append(ids, a.ID)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[ApplicantDTO]{}, err
	}

	if len(ids) > 0 {
		idArgs := make([]any, len(ids))
		for i, id := range ids {
			idArgs[i] = id
		}
		ph := shared.Placeholders(len(ids))

		// Batch fetch document counts (zero N+1)
		docCountMap := make(map[int][2]int, len(ids))
		if dRows, derr := r.db.QueryContext(ctx, `
			SELECT applicant_id, COUNT(*), SUM(CASE WHEN verification_status = 'valid' THEN 1 ELSE 0 END)
			FROM ppdb_documents
			WHERE applicant_id IN (`+ph+`)
			GROUP BY applicant_id`, idArgs...); derr == nil {
			for dRows.Next() {
				var aid, total, valid int
				if dRows.Scan(&aid, &total, &valid) == nil {
					docCountMap[aid] = [2]int{total, valid}
				}
			}
			dRows.Close()
		}

		// Batch fetch invoice totals (zero N+1)
		invSumMap := make(map[int][2]int64, len(ids))
		if iRows, ierr := r.db.QueryContext(ctx, `
			SELECT ppdb_applicant_id, COALESCE(SUM(amount), 0), COALESCE(SUM(paid_amount), 0)
			FROM student_invoices
			WHERE ppdb_applicant_id IN (`+ph+`)
			GROUP BY ppdb_applicant_id`, idArgs...); ierr == nil {
			for iRows.Next() {
				var aid int
				var billed, paid int64
				if iRows.Scan(&aid, &billed, &paid) == nil {
					invSumMap[aid] = [2]int64{billed, paid}
				}
			}
			iRows.Close()
		}

		for i := range items {
			if dc, ok := docCountMap[items[i].ID]; ok {
				items[i].DocumentCount = dc[0]
				items[i].ValidDocumentCount = dc[1]
			}
			if is, ok := invSumMap[items[i].ID]; ok {
				items[i].TotalBilled = is[0]
				items[i].TotalPaid = is[1]
			}
		}
	}

	return shared.BuildKeysetPage(items, page.Limit, func(a ApplicantDTO) int64 { return int64(a.ID) }), nil
}

func (r *Repository) ListDocumentsByApplicant(ctx context.Context, exec shared.SQLExecutor, applicantID int) ([]DocumentDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT id, applicant_id, doc_type, file_url, COALESCE(file_key, ''),
		       verification_status, COALESCE(rejection_note, ''), verified_by_user_id,
		       COALESCE(CAST(verified_at AS %s), ''), COALESCE(CAST(created_at AS %s), '')
		FROM ppdb_documents
		WHERE applicant_id = ?
		ORDER BY id DESC
	`, castType, castType)
	rows, err := exec.QueryContext(ctx, query, applicantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]DocumentDTO, 0)
	for rows.Next() {
		var d DocumentDTO
		var vuid sql.NullInt64
		if err := rows.Scan(
			&d.ID, &d.ApplicantID, &d.DocType, &d.FileURL, &d.FileKey,
			&d.VerificationStatus, &d.RejectionNote, &vuid, &d.VerifiedAt, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		d.VerifiedByUserID = intPtrFromNull(vuid)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *Repository) InsertDocument(ctx context.Context, exec shared.SQLExecutor, applicantID int, docType, fileURL, fileKey string) (DocumentDTO, error) {
	res, err := exec.ExecContext(ctx, `
		INSERT INTO ppdb_documents (applicant_id, doc_type, file_url, file_key, verification_status)
		VALUES (?, ?, ?, ?, 'pending')
	`, applicantID, docType, fileURL, fileKey)
	if err != nil {
		return DocumentDTO{}, err
	}
	id, _ := res.LastInsertId()
	return r.GetDocumentByID(ctx, exec, int(id))
}

func (r *Repository) GetDocumentByID(ctx context.Context, exec shared.SQLExecutor, docID int) (DocumentDTO, error) {
	castType := r.charCastType()
	var d DocumentDTO
	var vuid sql.NullInt64
	err := exec.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT id, applicant_id, doc_type, file_url, COALESCE(file_key, ''),
		       verification_status, COALESCE(rejection_note, ''), verified_by_user_id,
		       COALESCE(CAST(verified_at AS %s), ''), COALESCE(CAST(created_at AS %s), '')
		FROM ppdb_documents
		WHERE id = ?
	`, castType, castType), docID).Scan(
		&d.ID, &d.ApplicantID, &d.DocType, &d.FileURL, &d.FileKey,
		&d.VerificationStatus, &d.RejectionNote, &vuid, &d.VerifiedAt, &d.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return DocumentDTO{}, ErrNotFound
	}
	if err != nil {
		return DocumentDTO{}, err
	}
	d.VerifiedByUserID = intPtrFromNull(vuid)
	return d, nil
}

func (r *Repository) VerifyDocument(ctx context.Context, exec shared.SQLExecutor, docID, userID int, status, note string) (DocumentDTO, error) {
	var uid any
	if userID > 0 {
		uid = userID
	}
	res, err := exec.ExecContext(ctx, `
		UPDATE ppdb_documents
		SET verification_status = ?, rejection_note = ?, verified_by_user_id = ?, verified_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, status, note, uid, docID)
	if err != nil {
		return DocumentDTO{}, err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return DocumentDTO{}, ErrNotFound
	}
	return r.GetDocumentByID(ctx, exec, docID)
}

func (r *Repository) ListInvoicesByApplicant(ctx context.Context, exec shared.SQLExecutor, applicantID int) ([]ApplicantInvoiceDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT inv.id, COALESCE(inv.invoice_no, ''), inv.student_id, inv.ppdb_applicant_id,
		       COALESCE(inv.academic_year, ''), inv.fee_type_id, COALESCE(ft.name, ''),
		       inv.period, COALESCE(inv.gross_amount, 0), COALESCE(inv.discount_amount, 0),
		       COALESCE(inv.discount_reason, ''), inv.amount, inv.paid_amount, inv.status,
		       COALESCE(CAST(inv.due_date AS %s), '')
		FROM student_invoices inv
		JOIN fee_types ft ON ft.id = inv.fee_type_id
		WHERE inv.ppdb_applicant_id = ?
		ORDER BY inv.id DESC
	`, castType)
	rows, err := exec.QueryContext(ctx, query, applicantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ApplicantInvoiceDTO, 0)
	for rows.Next() {
		var item ApplicantInvoiceDTO
		var sid, pid sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.InvoiceNo, &sid, &pid,
			&item.AcademicYear, &item.FeeTypeID, &item.FeeTypeName,
			&item.Period, &item.GrossAmount, &item.DiscountAmount,
			&item.DiscountReason, &item.Amount, &item.PaidAmount, &item.Status, &item.DueDate,
		); err != nil {
			return nil, err
		}
		item.StudentID = intPtrFromNull(sid)
		item.PPDBApplicantID = intPtrFromNull(pid)
		item.DueDate = normalizeDateString(item.DueDate)
		out = append(out, item)
	}
	return out, rows.Err()
}

// FindActiveSiblingByPhones looks up an active sibling via normalized guardian/parent phone numbers.
func (r *Repository) FindActiveSiblingByPhones(ctx context.Context, exec shared.SQLExecutor, phones ...string) (*SiblingMatchDTO, error) {
	cleaned := make([]string, 0, len(phones))
	seen := make(map[string]bool)
	for _, p := range phones {
		trimmed := strings.TrimSpace(p)
		if len(trimmed) < 6 || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		cleaned = append(cleaned, trimmed)
	}
	if len(cleaned) == 0 {
		return nil, nil
	}

	ph := shared.Placeholders(len(cleaned))
	args := make([]any, len(cleaned))
	for i, v := range cleaned {
		args[i] = v
	}

	var m SiblingMatchDTO
	// 1. Prioritize normalized student_guardians + guardians link
	err := exec.QueryRowContext(ctx, `
		SELECT s.id, COALESCE(s.nis, ''), s.name, COALESCE(c.name, ''), g.id, g.full_name
		FROM guardians g
		JOIN student_guardians sg ON sg.guardian_id = g.id
		JOIN students s ON s.id = sg.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		WHERE g.phone IN (`+ph+`) AND COALESCE(s.status, 'active') = 'active'
		ORDER BY s.id DESC
		LIMIT 1
	`, args...).Scan(&m.StudentID, &m.NIS, &m.Name, &m.ClassName, &m.GuardianID, &m.GuardianName)
	if err == nil && m.StudentID > 0 {
		m.MatchSource = "student_guardians"
		return &m, nil
	}

	// 2. Fallback to students.parent_phone if guardians row hasn't been populated
	err = exec.QueryRowContext(ctx, `
		SELECT s.id, COALESCE(s.nis, ''), s.name, COALESCE(c.name, ''), COALESCE(s.parent_name, '')
		FROM students s
		LEFT JOIN classes c ON c.id = s.class_id
		WHERE s.parent_phone IN (`+ph+`) AND COALESCE(s.status, 'active') = 'active'
		ORDER BY s.id DESC
		LIMIT 1
	`, args...).Scan(&m.StudentID, &m.NIS, &m.Name, &m.ClassName, &m.GuardianName)
	if err == nil && m.StudentID > 0 {
		m.MatchSource = "students_parent_phone"
		return &m, nil
	}

	return nil, nil
}

func (r *Repository) ResolveFeeAmount(ctx context.Context, exec shared.SQLExecutor, feeTypeID int, academicYear string, majorID int) (int64, string, error) {
	var ftName string
	var defaultAmt int64
	if err := exec.QueryRowContext(ctx, `SELECT name, default_amount FROM fee_types WHERE id = ?`, feeTypeID).Scan(&ftName, &defaultAmt); err != nil {
		if err == sql.ErrNoRows {
			return 0, "", ErrNotFound
		}
		return 0, "", err
	}

	var tariffAmt int64
	if err := exec.QueryRowContext(ctx, `
		SELECT amount
		FROM fee_tariffs
		WHERE fee_type_id = ? AND academic_year = ?
		  AND grade_level IN ('X', 'ALL')
		  AND (major_id = ? OR major_id IS NULL)
		ORDER BY
		  CASE WHEN major_id = ? THEN 0 ELSE 1 END,
		  CASE WHEN grade_level = 'X' THEN 0 ELSE 1 END
		LIMIT 1
	`, feeTypeID, academicYear, majorID, majorID).Scan(&tariffAmt); err == nil && tariffAmt > 0 {
		return tariffAmt, ftName, nil
	}
	return defaultAmt, ftName, nil
}

func (r *Repository) ListOverviewStats(ctx context.Context, exec shared.SQLExecutor, periodID int) (int, map[string]int, int64, int64, error) {
	where := "1=1"
	args := make([]any, 0, 1)
	if periodID > 0 {
		where = "period_id = ?"
		args = append(args, periodID)
	}

	stageCounts := map[string]int{
		StageEnquiry:    0,
		StageRegistered: 0,
		StageTested:     0,
		StageAccepted:   0,
		StagePaidRereg:  0,
		StageEnrolled:   0,
		StageRejected:   0,
	}
	total := 0

	rows, err := exec.QueryContext(ctx, `
		SELECT COALESCE(stage, 'registered'), COUNT(*)
		FROM ppdb_applicants
		WHERE `+where+`
		GROUP BY COALESCE(stage, 'registered')`, args...)
	if err != nil {
		return 0, nil, 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var cnt int
		if rows.Scan(&st, &cnt) == nil {
			stageCounts[st] += cnt
			total += cnt
		}
	}

	var billed, paid int64
	invWhere := "inv.ppdb_applicant_id IS NOT NULL"
	invArgs := make([]any, 0, 1)
	if periodID > 0 {
		invWhere += " AND a.period_id = ?"
		invArgs = append(invArgs, periodID)
	}
	_ = exec.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(inv.amount), 0), COALESCE(SUM(inv.paid_amount), 0)
		FROM student_invoices inv
		JOIN ppdb_applicants a ON a.id = inv.ppdb_applicant_id
		WHERE `+invWhere, invArgs...).Scan(&billed, &paid)

	return total, stageCounts, billed, paid, nil
}
