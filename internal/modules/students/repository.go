package students

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

var ErrNotFound = errors.New("record not found")

// Repository handles Dual-Engine persistence for Student Master & Buku Induk Dapodik.
type Repository struct {
	db      *sql.DB
	dialect shared.Dialect
}

// NewRepository constructs a students repository using detected DB dialect.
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

func nullableFloatPtr(p *float64) sql.NullFloat64 {
	if p == nil {
		return sql.NullFloat64{Valid: false}
	}
	return sql.NullFloat64{Float64: *p, Valid: true}
}

func intPtrFromNull(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

func floatPtrFromNull(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := n.Float64
	return &v
}

// GetStudentCore loads core identity fields for a single student.
func (r *Repository) GetStudentCore(ctx context.Context, exec shared.SQLExecutor, studentID int) (StudentCore, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT s.id, COALESCE(s.nis, ''), COALESCE(s.nisn, s.nis_siswa, ''), COALESCE(s.nik, ''),
		       COALESCE(s.rfid_uid, ''), COALESCE(s.name, ''), COALESCE(s.nickname, ''),
		       COALESCE(s.gender, ''), COALESCE(s.birth_place, ''), COALESCE(CAST(s.birth_date AS %s), ''),
		       COALESCE(s.birthday, ''), COALESCE(s.email, ''), COALESCE(s.parent_phone, ''),
		       COALESCE(s.parent_name, ''), s.class_id, COALESCE(c.name, ''),
		       s.major_id, COALESCE(m.name, COALESCE(cm.name, '')), COALESCE(s.photo, ''),
		       COALESCE(s.status, 'active'), COALESCE(CAST(s.created_at AS %s), ''), COALESCE(CAST(s.updated_at AS %s), '')
		FROM students s
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN majors m ON m.id = s.major_id
		LEFT JOIN majors cm ON cm.id = c.major_id
		WHERE s.id = ?
	`, castType, castType, castType)

	var st StudentCore
	var clsID, majID sql.NullInt64
	err := exec.QueryRowContext(ctx, query, studentID).Scan(
		&st.ID, &st.NIS, &st.NISN, &st.NIK,
		&st.RFIDUID, &st.Name, &st.Nickname,
		&st.Gender, &st.BirthPlace, &st.BirthDate,
		&st.Birthday, &st.Email, &st.Phone,
		&st.ParentName, &clsID, &st.ClassName,
		&majID, &st.MajorName, &st.Photo,
		&st.Status, &st.CreatedAt, &st.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return st, ErrNotFound
	}
	if err != nil {
		return st, err
	}
	st.ClassID = intPtrFromNull(clsID)
	st.MajorID = intPtrFromNull(majID)
	st.BirthDate = normalizeDateOut(st.BirthDate)
	if st.BirthDate == "" {
		st.BirthDate = normalizeDateOut(st.Birthday)
	}
	return st, nil
}

// GetDapodikProfile returns population & address profile or sensible defaults.
func (r *Repository) GetDapodikProfile(ctx context.Context, exec shared.SQLExecutor, studentID int) (DapodikProfile, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT student_id, COALESCE(no_kk, ''), COALESCE(birth_cert_reg_no, ''),
		       COALESCE(religion, 'Islam'), COALESCE(citizenship, 'WNI'),
		       COALESCE(special_needs, 'Tidak'), COALESCE(daily_language, 'Indonesia'),
		       child_order, siblings_count, COALESCE(address_street, ''),
		       COALESCE(rt, ''), COALESCE(rw, ''), COALESCE(hamlet, ''),
		       COALESCE(kelurahan, ''), COALESCE(kecamatan, ''), COALESCE(city, ''),
		       COALESCE(province, ''), COALESCE(postal_code, ''), latitude, longitude,
		       COALESCE(residence_type, 'Bersama Orang Tua'), COALESCE(transportation_mode, 'Kendaraan Pribadi'),
		       COALESCE(CAST(updated_at AS %s), '')
		FROM student_dapodik_profiles
		WHERE student_id = ?
	`, castType)

	var p DapodikProfile
	var lat, lng sql.NullFloat64
	err := exec.QueryRowContext(ctx, query, studentID).Scan(
		&p.StudentID, &p.NoKK, &p.BirthCertRegNo,
		&p.Religion, &p.Citizenship,
		&p.SpecialNeeds, &p.DailyLanguage,
		&p.ChildOrder, &p.SiblingsCount, &p.AddressStreet,
		&p.RT, &p.RW, &p.Hamlet,
		&p.Kelurahan, &p.Kecamatan, &p.City,
		&p.Province, &p.PostalCode, &lat, &lng,
		&p.ResidenceType, &p.TransportationMode, &p.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return DapodikProfile{
			StudentID:          studentID,
			Religion:           "Islam",
			Citizenship:        "WNI",
			SpecialNeeds:       "Tidak",
			DailyLanguage:      "Indonesia",
			ChildOrder:         1,
			ResidenceType:      "Bersama Orang Tua",
			TransportationMode: "Kendaraan Pribadi",
		}, nil
	}
	if err != nil {
		return p, err
	}
	p.Latitude = floatPtrFromNull(lat)
	p.Longitude = floatPtrFromNull(lng)
	return p, nil
}

// ListGuardiansByStudentID returns linked guardians in structured order.
func (r *Repository) ListGuardiansByStudentID(ctx context.Context, exec shared.SQLExecutor, studentID int) ([]GuardianLink, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT sg.id, sg.guardian_id, sg.relationship, COALESCE(sg.guardian_relation_detail, ''),
		       sg.is_primary_contact, sg.is_billing_contact, sg.has_custody, sg.lives_with_student,
		       COALESCE(g.nik, ''), g.full_name, COALESCE(g.gender, 'L'), g.birth_year,
		       COALESCE(CAST(g.birth_date AS %s), ''), COALESCE(g.life_status, 'Masih Hidup'),
		       COALESCE(g.education_level, ''), COALESCE(g.occupation, ''),
		       COALESCE(g.monthly_income_range, ''), COALESCE(g.special_needs, 'Tidak'),
		       COALESCE(g.phone, ''), COALESCE(g.email, ''), COALESCE(g.address, ''), g.is_portal_active
		FROM student_guardians sg
		JOIN guardians g ON g.id = sg.guardian_id
		WHERE sg.student_id = ?
		ORDER BY sg.is_primary_contact DESC,
		         CASE sg.relationship
		             WHEN 'ayah_kandung' THEN 1
		             WHEN 'ibu_kandung' THEN 2
		             WHEN 'wali' THEN 3
		             ELSE 4
		         END ASC,
		         sg.id ASC
	`, castType)

	rows, err := exec.QueryContext(ctx, query, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]GuardianLink, 0)
	for rows.Next() {
		var item GuardianLink
		var isPrimary, isBilling, hasCustody, livesWith, isPortal int
		var birthYear sql.NullInt64
		if err := rows.Scan(
			&item.LinkID, &item.GuardianID, &item.Relationship, &item.GuardianRelationDetail,
			&isPrimary, &isBilling, &hasCustody, &livesWith,
			&item.NIK, &item.FullName, &item.Gender, &birthYear,
			&item.BirthDate, &item.LifeStatus,
			&item.EducationLevel, &item.Occupation,
			&item.MonthlyIncomeRange, &item.SpecialNeeds,
			&item.Phone, &item.Email, &item.Address, &isPortal,
		); err != nil {
			return nil, err
		}
		item.IsPrimaryContact = isPrimary == 1
		item.IsBillingContact = isBilling == 1
		item.HasCustody = hasCustody == 1
		item.LivesWithStudent = livesWith == 1
		item.IsPortalActive = isPortal == 1
		item.BirthYear = intPtrFromNull(birthYear)
		item.BirthDate = normalizeDateOut(item.BirthDate)
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListSiblingsByStudentID detects siblings linked to the same guardian_id.
func (r *Repository) ListSiblingsByStudentID(ctx context.Context, exec shared.SQLExecutor, studentID int) ([]SiblingSummary, error) {
	rows, err := exec.QueryContext(ctx, `
		SELECT DISTINCT s.id, COALESCE(s.nis, ''), COALESCE(s.nisn, s.nis_siswa, ''),
		       COALESCE(s.name, ''), COALESCE(c.name, ''), COALESCE(s.status, 'active'),
		       sg2.relationship, g.full_name
		FROM student_guardians sg1
		JOIN student_guardians sg2 ON sg2.guardian_id = sg1.guardian_id AND sg2.student_id <> sg1.student_id
		JOIN students s ON s.id = sg2.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		JOIN guardians g ON g.id = sg1.guardian_id
		WHERE sg1.student_id = ?
		ORDER BY s.name ASC
	`, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	seen := make(map[int]struct{})
	out := make([]SiblingSummary, 0)
	for rows.Next() {
		var item SiblingSummary
		if err := rows.Scan(
			&item.StudentID, &item.NIS, &item.NISN,
			&item.Name, &item.ClassName, &item.Status,
			&item.Relationship, &item.SharedGuardianName,
		); err != nil {
			return nil, err
		}
		if _, exists := seen[item.StudentID]; exists {
			continue
		}
		seen[item.StudentID] = struct{}{}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetRegistration returns entry/exit registration metadata for a student.
func (r *Repository) GetRegistration(ctx context.Context, exec shared.SQLExecutor, studentID int) (StudentRegistration, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT sr.student_id, COALESCE(sr.registration_type, 'Siswa Baru'), COALESCE(sr.enrollment_pathway, 'Reguler'),
		       COALESCE(CAST(sr.enrolled_date AS %s), ''), COALESCE(sr.entry_academic_year, ''), COALESCE(sr.entry_class_name, ''),
		       sr.feeder_school_id, COALESCE(fs.name, ''), COALESCE(sr.origin_school_name, ''),
		       COALESCE(sr.prev_exam_participant_no, ''), COALESCE(sr.prev_diploma_no, ''), COALESCE(sr.prev_skhun_no, ''),
		       sr.prev_diploma_year, COALESCE(CAST(sr.exit_date AS %s), ''), COALESCE(sr.exit_reason, ''),
		       COALESCE(sr.exit_note, ''), COALESCE(sr.smk_diploma_no, ''), COALESCE(CAST(sr.smk_diploma_date AS %s), ''),
		       COALESCE(sr.smk_skhun_no, ''), COALESCE(sr.destination_after_exit, ''),
		       COALESCE(CAST(sr.updated_at AS %s), '')
		FROM student_registrations sr
		LEFT JOIN feeder_schools fs ON fs.id = sr.feeder_school_id
		WHERE sr.student_id = ?
	`, castType, castType, castType, castType)

	var reg StudentRegistration
	var feederID, prevYear sql.NullInt64
	err := exec.QueryRowContext(ctx, query, studentID).Scan(
		&reg.StudentID, &reg.RegistrationType, &reg.EnrollmentPathway,
		&reg.EnrolledDate, &reg.EntryAcademicYear, &reg.EntryClassName,
		&feederID, &reg.FeederSchoolName, &reg.OriginSchoolName,
		&reg.PrevExamParticipantNo, &reg.PrevDiplomaNo, &reg.PrevSKHUNNo,
		&prevYear, &reg.ExitDate, &reg.ExitReason,
		&reg.ExitNote, &reg.SMKDiplomaNo, &reg.SMKDiplomaDate,
		&reg.SMKSkhunNo, &reg.DestinationAfterExit, &reg.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return StudentRegistration{
			StudentID:         studentID,
			RegistrationType:  "Siswa Baru",
			EnrollmentPathway: "Reguler",
		}, nil
	}
	if err != nil {
		return reg, err
	}
	reg.FeederSchoolID = intPtrFromNull(feederID)
	reg.PrevDiplomaYear = intPtrFromNull(prevYear)
	reg.EnrolledDate = normalizeDateOut(reg.EnrolledDate)
	reg.ExitDate = normalizeDateOut(reg.ExitDate)
	reg.SMKDiplomaDate = normalizeDateOut(reg.SMKDiplomaDate)
	return reg, nil
}

// ListPeriodicRecords lists physical & distance measurements per academic year.
func (r *Repository) ListPeriodicRecords(ctx context.Context, exec shared.SQLExecutor, studentID int) ([]PeriodicRecord, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT pr.id, pr.student_id, pr.academic_year_id,
		       COALESCE(ay.name, ''), COALESCE(ay.semester, 1),
		       COALESCE(CAST(pr.measured_date AS %s), ''),
		       pr.height_cm, pr.weight_kg, pr.head_circumference_cm,
		       pr.distance_to_school_km, pr.travel_time_minutes,
		       COALESCE(pr.notes, ''), COALESCE(CAST(pr.created_at AS %s), '')
		FROM student_periodic_records pr
		LEFT JOIN academic_years ay ON ay.id = pr.academic_year_id
		WHERE pr.student_id = ?
		ORDER BY pr.measured_date DESC, pr.id DESC
	`, castType, castType)

	rows, err := exec.QueryContext(ctx, query, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PeriodicRecord, 0)
	for rows.Next() {
		var rec PeriodicRecord
		var h, w, hc, dist sql.NullFloat64
		var travel sql.NullInt64
		if err := rows.Scan(
			&rec.ID, &rec.StudentID, &rec.AcademicYearID,
			&rec.AcademicYearName, &rec.Semester, &rec.MeasuredDate,
			&h, &w, &hc, &dist, &travel, &rec.Notes, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		rec.MeasuredDate = normalizeDateOut(rec.MeasuredDate)
		rec.HeightCM = floatPtrFromNull(h)
		rec.WeightKG = floatPtrFromNull(w)
		rec.HeadCircumferenceCM = floatPtrFromNull(hc)
		rec.DistanceToSchoolKM = floatPtrFromNull(dist)
		rec.TravelTimeMinutes = intPtrFromNull(travel)
		out = append(out, rec)
	}
	return out, rows.Err()
}

// GetWelfareProgram returns KPS/PKH, KIP, and PIP welfare data.
func (r *Repository) GetWelfareProgram(ctx context.Context, exec shared.SQLExecutor, studentID int) (WelfareProgram, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT student_id, has_kps_pkh, COALESCE(kps_pkh_number, ''),
		       has_kip, COALESCE(kip_number, ''), COALESCE(kip_name, ''),
		       is_pip_eligible, COALESCE(pip_eligibility_reason, ''),
		       COALESCE(pip_bank_name, ''), COALESCE(pip_bank_account_no, ''),
		       COALESCE(pip_bank_account_holder, ''), COALESCE(CAST(updated_at AS %s), '')
		FROM student_welfare_programs
		WHERE student_id = ?
	`, castType)

	var w WelfareProgram
	var kps, kip, pip int
	err := exec.QueryRowContext(ctx, query, studentID).Scan(
		&w.StudentID, &kps, &w.KPSPKHNumber,
		&kip, &w.KIPNumber, &w.KIPName,
		&pip, &w.PIPEligibilityReason,
		&w.PIPBankName, &w.PIPBankAccountNo,
		&w.PIPBankAccountHolder, &w.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return WelfareProgram{StudentID: studentID}, nil
	}
	if err != nil {
		return w, err
	}
	w.HasKPSPKH = kps == 1
	w.HasKIP = kip == 1
	w.IsPIPEligible = pip == 1
	return w, nil
}

// ListReferenceOptions fetches feeder schools, academic years, classes, and majors in compact queries.
func (r *Repository) ListReferenceOptions(ctx context.Context) ([]FeederSchool, []ReferenceOption, []ReferenceOption, []ReferenceOption, error) {
	feeders, err := r.ListFeederSchools(ctx)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	ayRows, err := r.db.QueryContext(ctx, `SELECT id, name, semester, is_active FROM academic_years ORDER BY is_active DESC, id DESC`)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	defer ayRows.Close()
	ays := make([]ReferenceOption, 0)
	for ayRows.Next() {
		var item ReferenceOption
		var active int
		if err := ayRows.Scan(&item.ID, &item.Name, &item.Semester, &active); err != nil {
			return nil, nil, nil, nil, err
		}
		item.IsActive = active == 1
		ays = append(ays, item)
	}
	if err := ayRows.Err(); err != nil {
		return nil, nil, nil, nil, err
	}

	clsRows, err := r.db.QueryContext(ctx, `SELECT id, COALESCE(name, '') FROM classes ORDER BY name ASC`)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	defer clsRows.Close()
	classes := make([]ReferenceOption, 0)
	for clsRows.Next() {
		var item ReferenceOption
		if err := clsRows.Scan(&item.ID, &item.Name); err != nil {
			return nil, nil, nil, nil, err
		}
		classes = append(classes, item)
	}
	if err := clsRows.Err(); err != nil {
		return nil, nil, nil, nil, err
	}

	majRows, err := r.db.QueryContext(ctx, `SELECT id, COALESCE(name, '') FROM majors ORDER BY name ASC`)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	defer majRows.Close()
	majors := make([]ReferenceOption, 0)
	for majRows.Next() {
		var item ReferenceOption
		if err := majRows.Scan(&item.ID, &item.Name); err != nil {
			return nil, nil, nil, nil, err
		}
		majors = append(majors, item)
	}
	if err := majRows.Err(); err != nil {
		return nil, nil, nil, nil, err
	}

	return feeders, ays, classes, majors, nil
}

// ListFeederSchools lists all registered SMP/MTs origin schools.
func (r *Repository) ListFeederSchools(ctx context.Context) ([]FeederSchool, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, COALESCE(npsn, ''), name, COALESCE(school_type, 'SMP'),
		       COALESCE(city, ''), is_partner, COALESCE(pic_name, ''), COALESCE(pic_phone, '')
		FROM feeder_schools
		ORDER BY is_partner DESC, name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]FeederSchool, 0)
	for rows.Next() {
		var f FeederSchool
		var partner int
		if err := rows.Scan(&f.ID, &f.NPSN, &f.Name, &f.SchoolType, &f.City, &partner, &f.PICName, &f.PICPhone); err != nil {
			return nil, err
		}
		f.IsPartner = partner == 1
		out = append(out, f)
	}
	return out, rows.Err()
}

// CreateFeederSchool inserts a new feeder school master entry.
func (r *Repository) CreateFeederSchool(ctx context.Context, exec shared.SQLExecutor, req CreateFeederSchoolRequest) (FeederSchool, error) {
	partner := 0
	if req.IsPartner {
		partner = 1
	}
	res, err := exec.ExecContext(ctx, `
		INSERT INTO feeder_schools (npsn, name, school_type, city, is_partner, pic_name, pic_phone)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, req.NPSN, req.Name, req.SchoolType, req.City, partner, req.PICName, req.PICPhone)
	if err != nil {
		return FeederSchool{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return FeederSchool{}, err
	}
	return FeederSchool{
		ID:         int(id),
		NPSN:       req.NPSN,
		Name:       req.Name,
		SchoolType: req.SchoolType,
		City:       req.City,
		IsPartner:  req.IsPartner,
		PICName:    req.PICName,
		PICPhone:   req.PICPhone,
	}, nil
}

// UpdateCore updates core student columns and preserves v1 mirror columns (nis_siswa, birthday).
func (r *Repository) UpdateCore(ctx context.Context, exec shared.SQLExecutor, studentID int, req UpdateCoreRequest) error {
	res, err := exec.ExecContext(ctx, `
		UPDATE students
		SET nis = ?, nisn = ?, nis_siswa = ?, nik = ?, rfid_uid = ?,
		    name = ?, nickname = ?, gender = ?, birth_place = ?,
		    birth_date = ?, birthday = ?, email = ?, class_id = ?, major_id = ?,
		    status = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`,
		req.NIS, req.NISN, req.NISN, req.NIK, req.RFIDUID,
		req.Name, req.Nickname, req.Gender, req.BirthPlace,
		nullableDate(req.BirthDate), req.BirthDate, req.Email,
		nullableIntPtr(req.ClassID), nullableIntPtr(req.MajorID),
		req.Status, studentID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		var exists int
		if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM students WHERE id = ?`, studentID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
	}
	return nil
}

// UpsertDapodikProfile inserts or updates student_dapodik_profiles.
func (r *Repository) UpsertDapodikProfile(ctx context.Context, exec shared.SQLExecutor, p DapodikProfile) error {
	var count int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM student_dapodik_profiles WHERE student_id = ?`, p.StudentID).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		_, err := exec.ExecContext(ctx, `
			INSERT INTO student_dapodik_profiles (
				student_id, no_kk, birth_cert_reg_no, religion, citizenship, special_needs, daily_language,
				child_order, siblings_count, address_street, rt, rw, hamlet, kelurahan, kecamatan,
				city, province, postal_code, latitude, longitude, residence_type, transportation_mode, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		`,
			p.StudentID, p.NoKK, p.BirthCertRegNo, p.Religion, p.Citizenship, p.SpecialNeeds, p.DailyLanguage,
			p.ChildOrder, p.SiblingsCount, p.AddressStreet, p.RT, p.RW, p.Hamlet, p.Kelurahan, p.Kecamatan,
			p.City, p.Province, p.PostalCode, nullableFloatPtr(p.Latitude), nullableFloatPtr(p.Longitude),
			p.ResidenceType, p.TransportationMode,
		)
		return err
	}
	_, err := exec.ExecContext(ctx, `
		UPDATE student_dapodik_profiles
		SET no_kk = ?, birth_cert_reg_no = ?, religion = ?, citizenship = ?, special_needs = ?, daily_language = ?,
		    child_order = ?, siblings_count = ?, address_street = ?, rt = ?, rw = ?, hamlet = ?,
		    kelurahan = ?, kecamatan = ?, city = ?, province = ?, postal_code = ?, latitude = ?, longitude = ?,
		    residence_type = ?, transportation_mode = ?, updated_at = CURRENT_TIMESTAMP
		WHERE student_id = ?
	`,
		p.NoKK, p.BirthCertRegNo, p.Religion, p.Citizenship, p.SpecialNeeds, p.DailyLanguage,
		p.ChildOrder, p.SiblingsCount, p.AddressStreet, p.RT, p.RW, p.Hamlet,
		p.Kelurahan, p.Kecamatan, p.City, p.Province, p.PostalCode, nullableFloatPtr(p.Latitude), nullableFloatPtr(p.Longitude),
		p.ResidenceType, p.TransportationMode, p.StudentID,
	)
	return err
}

// ReplaceGuardians upserts guardian entities, re-links student_guardians, and syncs v1 parent columns.
func (r *Repository) ReplaceGuardians(ctx context.Context, exec shared.SQLExecutor, studentID int, items []GuardianLink) error {
	if _, err := exec.ExecContext(ctx, `DELETE FROM student_guardians WHERE student_id = ?`, studentID); err != nil {
		return err
	}

	var primaryName, primaryPhone string

	for idx, g := range items {
		guardianID, err := r.upsertSingleGuardian(ctx, exec, g)
		if err != nil {
			return err
		}

		isPrimary := 0
		if g.IsPrimaryContact {
			isPrimary = 1
		}
		isBilling := 0
		if g.IsBillingContact {
			isBilling = 1
		}
		hasCustody := 0
		if g.HasCustody {
			hasCustody = 1
		}
		livesWith := 0
		if g.LivesWithStudent {
			livesWith = 1
		}

		if _, err := exec.ExecContext(ctx, `
			INSERT INTO student_guardians (
				student_id, guardian_id, relationship, guardian_relation_detail,
				is_primary_contact, is_billing_contact, has_custody, lives_with_student
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, studentID, guardianID, g.Relationship, g.GuardianRelationDetail,
			isPrimary, isBilling, hasCustody, livesWith,
		); err != nil {
			return err
		}

		if g.IsPrimaryContact || (idx == 0 && primaryPhone == "") || (primaryPhone == "" && g.Phone != "") {
			if g.FullName != "" {
				primaryName = g.FullName
			}
			if g.Phone != "" {
				primaryPhone = g.Phone
			}
		}
	}

	if primaryName != "" || primaryPhone != "" {
		if _, err := exec.ExecContext(ctx, `
			UPDATE students
			SET parent_name = COALESCE(NULLIF(?, ''), parent_name),
			    parent_phone = COALESCE(NULLIF(?, ''), parent_phone),
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = ?
		`, primaryName, primaryPhone, studentID); err != nil {
			return err
		}
	}

	return nil
}

func (r *Repository) upsertSingleGuardian(ctx context.Context, exec shared.SQLExecutor, g GuardianLink) (int, error) {
	guardianID := g.GuardianID

	if guardianID > 0 {
		var exists int
		if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM guardians WHERE id = ?`, guardianID).Scan(&exists); err != nil {
			return 0, err
		}
		if exists == 0 {
			guardianID = 0
		}
	}

	if guardianID == 0 && g.NIK != "" {
		err := exec.QueryRowContext(ctx, `SELECT id FROM guardians WHERE nik = ? LIMIT 1`, g.NIK).Scan(&guardianID)
		if err != nil && err != sql.ErrNoRows {
			return 0, err
		}
	}

	if guardianID == 0 && g.Phone != "" {
		err := exec.QueryRowContext(ctx, `SELECT id FROM guardians WHERE phone = ? AND gender = ? LIMIT 1`, g.Phone, g.Gender).Scan(&guardianID)
		if err != nil && err != sql.ErrNoRows {
			return 0, err
		}
	}

	isPortal := 0
	if g.IsPortalActive {
		isPortal = 1
	}

	if guardianID > 0 {
		_, err := exec.ExecContext(ctx, `
			UPDATE guardians
			SET nik = ?, full_name = ?, gender = ?, birth_year = ?, birth_date = ?,
			    life_status = ?, education_level = ?, occupation = ?, monthly_income_range = ?,
			    special_needs = ?, phone = ?, email = ?, address = ?, is_portal_active = ?,
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = ?
		`,
			g.NIK, g.FullName, g.Gender, nullableIntPtr(g.BirthYear), nullableDate(g.BirthDate),
			g.LifeStatus, g.EducationLevel, g.Occupation, g.MonthlyIncomeRange,
			g.SpecialNeeds, g.Phone, g.Email, g.Address, isPortal, guardianID,
		)
		return guardianID, err
	}

	res, err := exec.ExecContext(ctx, `
		INSERT INTO guardians (
			nik, full_name, gender, birth_year, birth_date, life_status,
			education_level, occupation, monthly_income_range, special_needs,
			phone, email, address, is_portal_active, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`,
		g.NIK, g.FullName, g.Gender, nullableIntPtr(g.BirthYear), nullableDate(g.BirthDate), g.LifeStatus,
		g.EducationLevel, g.Occupation, g.MonthlyIncomeRange, g.SpecialNeeds,
		g.Phone, g.Email, g.Address, isPortal,
	)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

// UpsertRegistration saves enrollment/mutation/graduation data and syncs students.status if exited.
func (r *Repository) UpsertRegistration(ctx context.Context, exec shared.SQLExecutor, reg StudentRegistration) error {
	var count int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM student_registrations WHERE student_id = ?`, reg.StudentID).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err := exec.ExecContext(ctx, `
			INSERT INTO student_registrations (
				student_id, registration_type, enrollment_pathway, enrolled_date, entry_academic_year, entry_class_name,
				feeder_school_id, origin_school_name, prev_exam_participant_no, prev_diploma_no, prev_skhun_no,
				prev_diploma_year, exit_date, exit_reason, exit_note, smk_diploma_no, smk_diploma_date,
				smk_skhun_no, destination_after_exit, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		`,
			reg.StudentID, reg.RegistrationType, reg.EnrollmentPathway, nullableDate(reg.EnrolledDate), reg.EntryAcademicYear, reg.EntryClassName,
			nullableIntPtr(reg.FeederSchoolID), reg.OriginSchoolName, reg.PrevExamParticipantNo, reg.PrevDiplomaNo, reg.PrevSKHUNNo,
			nullableIntPtr(reg.PrevDiplomaYear), nullableDate(reg.ExitDate), reg.ExitReason, reg.ExitNote, reg.SMKDiplomaNo, nullableDate(reg.SMKDiplomaDate),
			reg.SMKSkhunNo, reg.DestinationAfterExit,
		); err != nil {
			return err
		}
	} else {
		if _, err := exec.ExecContext(ctx, `
			UPDATE student_registrations
			SET registration_type = ?, enrollment_pathway = ?, enrolled_date = ?, entry_academic_year = ?, entry_class_name = ?,
			    feeder_school_id = ?, origin_school_name = ?, prev_exam_participant_no = ?, prev_diploma_no = ?, prev_skhun_no = ?,
			    prev_diploma_year = ?, exit_date = ?, exit_reason = ?, exit_note = ?, smk_diploma_no = ?, smk_diploma_date = ?,
			    smk_skhun_no = ?, destination_after_exit = ?, updated_at = CURRENT_TIMESTAMP
			WHERE student_id = ?
		`,
			reg.RegistrationType, reg.EnrollmentPathway, nullableDate(reg.EnrolledDate), reg.EntryAcademicYear, reg.EntryClassName,
			nullableIntPtr(reg.FeederSchoolID), reg.OriginSchoolName, reg.PrevExamParticipantNo, reg.PrevDiplomaNo, reg.PrevSKHUNNo,
			nullableIntPtr(reg.PrevDiplomaYear), nullableDate(reg.ExitDate), reg.ExitReason, reg.ExitNote, reg.SMKDiplomaNo, nullableDate(reg.SMKDiplomaDate),
			reg.SMKSkhunNo, reg.DestinationAfterExit, reg.StudentID,
		); err != nil {
			return err
		}
	}

	if reg.ExitReason != "" {
		newStatus := "inactive"
		switch reg.ExitReason {
		case "Lulus":
			newStatus = "graduated"
		case "Mutasi":
			newStatus = "transferred"
		}
		if _, err := exec.ExecContext(ctx, `UPDATE students SET status = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, newStatus, reg.StudentID); err != nil {
			return err
		}
	}

	return nil
}

// UpsertPeriodicRecord inserts or updates one semester measurement for (student_id, academic_year_id).
func (r *Repository) UpsertPeriodicRecord(ctx context.Context, exec shared.SQLExecutor, rec PeriodicRecord) (int, error) {
	var existingID int
	err := exec.QueryRowContext(ctx, `
		SELECT id FROM student_periodic_records
		WHERE student_id = ? AND academic_year_id = ?
	`, rec.StudentID, rec.AcademicYearID).Scan(&existingID)
	if err != nil && err != sql.ErrNoRows {
		return 0, err
	}

	if existingID > 0 {
		_, err := exec.ExecContext(ctx, `
			UPDATE student_periodic_records
			SET measured_date = ?, height_cm = ?, weight_kg = ?, head_circumference_cm = ?,
			    distance_to_school_km = ?, travel_time_minutes = ?, notes = ?
			WHERE id = ?
		`,
			nullableDate(rec.MeasuredDate), nullableFloatPtr(rec.HeightCM), nullableFloatPtr(rec.WeightKG), nullableFloatPtr(rec.HeadCircumferenceCM),
			nullableFloatPtr(rec.DistanceToSchoolKM), nullableIntPtr(rec.TravelTimeMinutes), rec.Notes, existingID,
		)
		return existingID, err
	}

	res, err := exec.ExecContext(ctx, `
		INSERT INTO student_periodic_records (
			student_id, academic_year_id, measured_date, height_cm, weight_kg,
			head_circumference_cm, distance_to_school_km, travel_time_minutes, notes, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
	`,
		rec.StudentID, rec.AcademicYearID, nullableDate(rec.MeasuredDate), nullableFloatPtr(rec.HeightCM), nullableFloatPtr(rec.WeightKG),
		nullableFloatPtr(rec.HeadCircumferenceCM), nullableFloatPtr(rec.DistanceToSchoolKM), nullableIntPtr(rec.TravelTimeMinutes), rec.Notes,
	)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

// DeletePeriodicRecord removes a single periodic record scoped to the student.
func (r *Repository) DeletePeriodicRecord(ctx context.Context, exec shared.SQLExecutor, studentID, recordID int) error {
	res, err := exec.ExecContext(ctx, `DELETE FROM student_periodic_records WHERE id = ? AND student_id = ?`, recordID, studentID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpsertWelfareProgram saves KPS/PKH, KIP, and PIP welfare data.
func (r *Repository) UpsertWelfareProgram(ctx context.Context, exec shared.SQLExecutor, w WelfareProgram) error {
	kps, kip, pip := 0, 0, 0
	if w.HasKPSPKH {
		kps = 1
	}
	if w.HasKIP {
		kip = 1
	}
	if w.IsPIPEligible {
		pip = 1
	}

	var count int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM student_welfare_programs WHERE student_id = ?`, w.StudentID).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		_, err := exec.ExecContext(ctx, `
			INSERT INTO student_welfare_programs (
				student_id, has_kps_pkh, kps_pkh_number, has_kip, kip_number, kip_name,
				is_pip_eligible, pip_eligibility_reason, pip_bank_name, pip_bank_account_no,
				pip_bank_account_holder, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		`,
			w.StudentID, kps, w.KPSPKHNumber, kip, w.KIPNumber, w.KIPName,
			pip, w.PIPEligibilityReason, w.PIPBankName, w.PIPBankAccountNo, w.PIPBankAccountHolder,
		)
		return err
	}
	_, err := exec.ExecContext(ctx, `
		UPDATE student_welfare_programs
		SET has_kps_pkh = ?, kps_pkh_number = ?, has_kip = ?, kip_number = ?, kip_name = ?,
		    is_pip_eligible = ?, pip_eligibility_reason = ?, pip_bank_name = ?, pip_bank_account_no = ?,
		    pip_bank_account_holder = ?, updated_at = CURRENT_TIMESTAMP
		WHERE student_id = ?
	`,
		kps, w.KPSPKHNumber, kip, w.KIPNumber, w.KIPName,
		pip, w.PIPEligibilityReason, w.PIPBankName, w.PIPBankAccountNo, w.PIPBankAccountHolder, w.StudentID,
	)
	return err
}

// LoadBundlesBatch efficiently loads all Buku Induk sections across matching students with zero N+1 queries.
func (r *Repository) LoadBundlesBatch(ctx context.Context, classID int, statusFilter string) ([]BukuIndukBundle, error) {
	castType := r.charCastType()
	conds := []string{"1=1"}
	args := make([]any, 0, 2)
	if classID > 0 {
		conds = append(conds, "s.class_id = ?")
		args = append(args, classID)
	}
	if statusFilter != "" {
		conds = append(conds, "COALESCE(s.status, 'active') = ?")
		args = append(args, statusFilter)
	}

	stQuery := fmt.Sprintf(`
		SELECT s.id, COALESCE(s.nis, ''), COALESCE(s.nisn, s.nis_siswa, ''), COALESCE(s.nik, ''),
		       COALESCE(s.rfid_uid, ''), COALESCE(s.name, ''), COALESCE(s.nickname, ''),
		       COALESCE(s.gender, ''), COALESCE(s.birth_place, ''), COALESCE(CAST(s.birth_date AS %s), ''),
		       COALESCE(s.birthday, ''), COALESCE(s.email, ''), COALESCE(s.parent_phone, ''),
		       COALESCE(s.parent_name, ''), s.class_id, COALESCE(c.name, ''),
		       s.major_id, COALESCE(m.name, COALESCE(cm.name, '')), COALESCE(s.photo, ''),
		       COALESCE(s.status, 'active')
		FROM students s
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN majors m ON m.id = s.major_id
		LEFT JOIN majors cm ON cm.id = c.major_id
		WHERE %s
		ORDER BY COALESCE(c.name, ''), s.name ASC
	`, castType, strings.Join(conds, " AND "))

	rows, err := r.db.QueryContext(ctx, stQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bundles := make([]BukuIndukBundle, 0)
	byID := make(map[int]int)
	idArgs := make([]any, 0)

	for rows.Next() {
		var st StudentCore
		var clsID, majID sql.NullInt64
		if err := rows.Scan(
			&st.ID, &st.NIS, &st.NISN, &st.NIK,
			&st.RFIDUID, &st.Name, &st.Nickname,
			&st.Gender, &st.BirthPlace, &st.BirthDate,
			&st.Birthday, &st.Email, &st.Phone,
			&st.ParentName, &clsID, &st.ClassName,
			&majID, &st.MajorName, &st.Photo, &st.Status,
		); err != nil {
			return nil, err
		}
		st.ClassID = intPtrFromNull(clsID)
		st.MajorID = intPtrFromNull(majID)
		st.BirthDate = normalizeDateOut(st.BirthDate)
		if st.BirthDate == "" {
			st.BirthDate = normalizeDateOut(st.Birthday)
		}

		byID[st.ID] = len(bundles)
		idArgs = append(idArgs, st.ID)
		bundles = append(bundles, BukuIndukBundle{
			Student: st,
			Profile: DapodikProfile{StudentID: st.ID},
			Registration: StudentRegistration{
				StudentID:         st.ID,
				RegistrationType:  "Siswa Baru",
				EnrollmentPathway: "Reguler",
			},
			Guardians:       []GuardianLink{},
			PeriodicRecords: []PeriodicRecord{},
			Welfare:         WelfareProgram{StudentID: st.ID},
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(bundles) == 0 {
		return bundles, nil
	}

	ph := shared.Placeholders(len(idArgs))

	// Batch 1: dapodik profiles
	pRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT student_id, COALESCE(no_kk, ''), COALESCE(birth_cert_reg_no, ''),
		       COALESCE(religion, 'Islam'), COALESCE(citizenship, 'WNI'),
		       COALESCE(special_needs, 'Tidak'), COALESCE(daily_language, 'Indonesia'),
		       child_order, siblings_count, COALESCE(address_street, ''),
		       COALESCE(rt, ''), COALESCE(rw, ''), COALESCE(hamlet, ''),
		       COALESCE(kelurahan, ''), COALESCE(kecamatan, ''), COALESCE(city, ''),
		       COALESCE(province, ''), COALESCE(postal_code, ''),
		       COALESCE(residence_type, 'Bersama Orang Tua'), COALESCE(transportation_mode, 'Kendaraan Pribadi')
		FROM student_dapodik_profiles
		WHERE student_id IN (%s)
	`, ph), idArgs...)
	if err != nil {
		return nil, err
	}
	defer pRows.Close()
	for pRows.Next() {
		var p DapodikProfile
		if err := pRows.Scan(
			&p.StudentID, &p.NoKK, &p.BirthCertRegNo, &p.Religion, &p.Citizenship,
			&p.SpecialNeeds, &p.DailyLanguage, &p.ChildOrder, &p.SiblingsCount,
			&p.AddressStreet, &p.RT, &p.RW, &p.Hamlet, &p.Kelurahan, &p.Kecamatan,
			&p.City, &p.Province, &p.PostalCode, &p.ResidenceType, &p.TransportationMode,
		); err != nil {
			return nil, err
		}
		if idx, ok := byID[p.StudentID]; ok {
			bundles[idx].Profile = p
		}
	}
	if err := pRows.Err(); err != nil {
		return nil, err
	}

	// Batch 2: guardians
	gRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT sg.student_id, sg.id, sg.guardian_id, sg.relationship, COALESCE(sg.guardian_relation_detail, ''),
		       sg.is_primary_contact, sg.is_billing_contact, sg.has_custody, sg.lives_with_student,
		       COALESCE(g.nik, ''), g.full_name, COALESCE(g.gender, 'L'), g.birth_year,
		       COALESCE(g.life_status, 'Masih Hidup'), COALESCE(g.education_level, ''),
		       COALESCE(g.occupation, ''), COALESCE(g.monthly_income_range, ''),
		       COALESCE(g.special_needs, 'Tidak'), COALESCE(g.phone, ''), COALESCE(g.email, ''),
		       COALESCE(g.address, ''), g.is_portal_active
		FROM student_guardians sg
		JOIN guardians g ON g.id = sg.guardian_id
		WHERE sg.student_id IN (%s)
		ORDER BY sg.is_primary_contact DESC, sg.id ASC
	`, ph), idArgs...)
	if err != nil {
		return nil, err
	}
	defer gRows.Close()
	for gRows.Next() {
		var sid int
		var gl GuardianLink
		var isPrimary, isBilling, hasCustody, livesWith, isPortal int
		var birthYear sql.NullInt64
		if err := gRows.Scan(
			&sid, &gl.LinkID, &gl.GuardianID, &gl.Relationship, &gl.GuardianRelationDetail,
			&isPrimary, &isBilling, &hasCustody, &livesWith,
			&gl.NIK, &gl.FullName, &gl.Gender, &birthYear,
			&gl.LifeStatus, &gl.EducationLevel, &gl.Occupation, &gl.MonthlyIncomeRange,
			&gl.SpecialNeeds, &gl.Phone, &gl.Email, &gl.Address, &isPortal,
		); err != nil {
			return nil, err
		}
		gl.IsPrimaryContact = isPrimary == 1
		gl.IsBillingContact = isBilling == 1
		gl.HasCustody = hasCustody == 1
		gl.LivesWithStudent = livesWith == 1
		gl.IsPortalActive = isPortal == 1
		gl.BirthYear = intPtrFromNull(birthYear)
		if idx, ok := byID[sid]; ok {
			bundles[idx].Guardians = append(bundles[idx].Guardians, gl)
		}
	}
	if err := gRows.Err(); err != nil {
		return nil, err
	}

	// Batch 3: registrations
	rRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT sr.student_id, COALESCE(sr.registration_type, 'Siswa Baru'), COALESCE(sr.enrollment_pathway, 'Reguler'),
		       COALESCE(CAST(sr.enrolled_date AS %s), ''), COALESCE(sr.entry_academic_year, ''), COALESCE(sr.entry_class_name, ''),
		       sr.feeder_school_id, COALESCE(fs.name, ''), COALESCE(sr.origin_school_name, ''),
		       COALESCE(sr.prev_exam_participant_no, ''), COALESCE(sr.prev_diploma_no, ''), COALESCE(sr.prev_skhun_no, ''),
		       sr.prev_diploma_year, COALESCE(CAST(sr.exit_date AS %s), ''), COALESCE(sr.exit_reason, ''),
		       COALESCE(sr.exit_note, ''), COALESCE(sr.smk_diploma_no, ''), COALESCE(CAST(sr.smk_diploma_date AS %s), ''),
		       COALESCE(sr.smk_skhun_no, ''), COALESCE(sr.destination_after_exit, '')
		FROM student_registrations sr
		LEFT JOIN feeder_schools fs ON fs.id = sr.feeder_school_id
		WHERE sr.student_id IN (%s)
	`, castType, castType, castType, ph), idArgs...)
	if err != nil {
		return nil, err
	}
	defer rRows.Close()
	for rRows.Next() {
		var reg StudentRegistration
		var feederID, prevYear sql.NullInt64
		if err := rRows.Scan(
			&reg.StudentID, &reg.RegistrationType, &reg.EnrollmentPathway,
			&reg.EnrolledDate, &reg.EntryAcademicYear, &reg.EntryClassName,
			&feederID, &reg.FeederSchoolName, &reg.OriginSchoolName,
			&reg.PrevExamParticipantNo, &reg.PrevDiplomaNo, &reg.PrevSKHUNNo,
			&prevYear, &reg.ExitDate, &reg.ExitReason,
			&reg.ExitNote, &reg.SMKDiplomaNo, &reg.SMKDiplomaDate,
			&reg.SMKSkhunNo, &reg.DestinationAfterExit,
		); err != nil {
			return nil, err
		}
		reg.FeederSchoolID = intPtrFromNull(feederID)
		reg.PrevDiplomaYear = intPtrFromNull(prevYear)
		reg.EnrolledDate = normalizeDateOut(reg.EnrolledDate)
		reg.ExitDate = normalizeDateOut(reg.ExitDate)
		reg.SMKDiplomaDate = normalizeDateOut(reg.SMKDiplomaDate)
		if idx, ok := byID[reg.StudentID]; ok {
			bundles[idx].Registration = reg
		}
	}
	if err := rRows.Err(); err != nil {
		return nil, err
	}

	// Batch 4: periodic records
	perRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT pr.id, pr.student_id, pr.academic_year_id,
		       COALESCE(CAST(pr.measured_date AS %s), ''),
		       pr.height_cm, pr.weight_kg, pr.head_circumference_cm,
		       pr.distance_to_school_km, pr.travel_time_minutes, COALESCE(pr.notes, '')
		FROM student_periodic_records pr
		WHERE pr.student_id IN (%s)
		ORDER BY pr.measured_date DESC, pr.id DESC
	`, castType, ph), idArgs...)
	if err != nil {
		return nil, err
	}
	defer perRows.Close()
	for perRows.Next() {
		var pr PeriodicRecord
		var h, w, hc, dist sql.NullFloat64
		var travel sql.NullInt64
		if err := perRows.Scan(
			&pr.ID, &pr.StudentID, &pr.AcademicYearID, &pr.MeasuredDate,
			&h, &w, &hc, &dist, &travel, &pr.Notes,
		); err != nil {
			return nil, err
		}
		pr.MeasuredDate = normalizeDateOut(pr.MeasuredDate)
		pr.HeightCM = floatPtrFromNull(h)
		pr.WeightKG = floatPtrFromNull(w)
		pr.HeadCircumferenceCM = floatPtrFromNull(hc)
		pr.DistanceToSchoolKM = floatPtrFromNull(dist)
		pr.TravelTimeMinutes = intPtrFromNull(travel)
		if idx, ok := byID[pr.StudentID]; ok {
			bundles[idx].PeriodicRecords = append(bundles[idx].PeriodicRecords, pr)
		}
	}
	if err := perRows.Err(); err != nil {
		return nil, err
	}

	// Batch 5: welfare
	wRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT student_id, has_kps_pkh, COALESCE(kps_pkh_number, ''),
		       has_kip, COALESCE(kip_number, ''), COALESCE(kip_name, ''),
		       is_pip_eligible, COALESCE(pip_eligibility_reason, ''),
		       COALESCE(pip_bank_name, ''), COALESCE(pip_bank_account_no, ''),
		       COALESCE(pip_bank_account_holder, '')
		FROM student_welfare_programs
		WHERE student_id IN (%s)
	`, ph), idArgs...)
	if err != nil {
		return nil, err
	}
	defer wRows.Close()
	for wRows.Next() {
		var w WelfareProgram
		var kps, kip, pip int
		if err := wRows.Scan(
			&w.StudentID, &kps, &w.KPSPKHNumber, &kip, &w.KIPNumber, &w.KIPName,
			&pip, &w.PIPEligibilityReason, &w.PIPBankName, &w.PIPBankAccountNo, &w.PIPBankAccountHolder,
		); err != nil {
			return nil, err
		}
		w.HasKPSPKH = kps == 1
		w.HasKIP = kip == 1
		w.IsPIPEligible = pip == 1
		if idx, ok := byID[w.StudentID]; ok {
			bundles[idx].Welfare = w
		}
	}
	return bundles, wRows.Err()
}
