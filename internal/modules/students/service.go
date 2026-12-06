package students

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/pkg/utils"
)

// Service orchestrates validation, transactions, and auditing for Buku Induk Dapodik.
type Service struct {
	db      *sql.DB
	repo    *Repository
	iamRepo *iam.Repository
}

// NewService creates a new Buku Induk service.
func NewService(db *sql.DB) *Service {
	return &Service{
		db:      db,
		repo:    NewRepository(db),
		iamRepo: iam.NewRepository(db),
	}
}

func (s *Service) ensureStudentExists(ctx context.Context, exec shared.SQLExecutor, studentID int) (StudentCore, error) {
	return s.repo.GetStudentCore(ctx, exec, studentID)
}

// GetBukuIndukBundle returns full Buku Induk state + reference dropdowns for one student.
func (s *Service) GetBukuIndukBundle(ctx context.Context, studentID int, includeSchool bool) (BukuIndukBundle, error) {
	core, err := s.repo.GetStudentCore(ctx, s.db, studentID)
	if err != nil {
		return BukuIndukBundle{}, err
	}
	profile, err := s.repo.GetDapodikProfile(ctx, s.db, studentID)
	if err != nil {
		return BukuIndukBundle{}, err
	}
	guardians, err := s.repo.ListGuardiansByStudentID(ctx, s.db, studentID)
	if err != nil {
		return BukuIndukBundle{}, err
	}
	siblings, err := s.repo.ListSiblingsByStudentID(ctx, s.db, studentID)
	if err != nil {
		return BukuIndukBundle{}, err
	}
	reg, err := s.repo.GetRegistration(ctx, s.db, studentID)
	if err != nil {
		return BukuIndukBundle{}, err
	}
	periodic, err := s.repo.ListPeriodicRecords(ctx, s.db, studentID)
	if err != nil {
		return BukuIndukBundle{}, err
	}
	welfare, err := s.repo.GetWelfareProgram(ctx, s.db, studentID)
	if err != nil {
		return BukuIndukBundle{}, err
	}
	feeders, ays, classes, majors, err := s.repo.ListReferenceOptions(ctx)
	if err != nil {
		return BukuIndukBundle{}, err
	}

	bundle := BukuIndukBundle{
		Student:         core,
		Profile:         profile,
		Guardians:       guardians,
		Siblings:        siblings,
		Registration:    reg,
		PeriodicRecords: periodic,
		Welfare:         welfare,
		FeederSchools:   feeders,
		AcademicYears:   ays,
		Classes:         classes,
		Majors:          majors,
	}
	if includeSchool {
		sp, err := s.iamRepo.GetSchoolProfile(ctx)
		if err == nil {
			bundle.SchoolProfile = &sp
		}
	}
	bundle.Validation = ValidateDapodik(bundle)
	return bundle, nil
}

func (s *Service) recordStudentAudit(ctx context.Context, exec shared.SQLExecutor, actor iam.ActorContext, studentID int, action, entityType string, entityID int, oldVal, newVal any, reason string) error {
	actorName := actor.FullName
	if actorName == "" {
		actorName = actor.Username
	}
	sid := studentID
	return s.iamRepo.RecordAuditLog(ctx, exec, iam.AuditLogInput{
		ActorType:  "user",
		ActorID:    actor.UserID,
		ActorName:  actorName,
		Action:     action,
		Module:     "students",
		EntityType: entityType,
		EntityID:   entityID,
		StudentID:  &sid,
		OldValues:  oldVal,
		NewValues:  newVal,
		Reason:     reason,
		IPAddress:  actor.IPAddress,
		UserAgent:  actor.UserAgent,
	})
}

// UpdateCore updates core identity attributes and records an audit entry.
func (s *Service) UpdateCore(ctx context.Context, actor iam.ActorContext, studentID int, req UpdateCoreRequest) (BukuIndukBundle, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.NIS = strings.TrimSpace(req.NIS)
	req.NISN = strings.TrimSpace(req.NISN)
	req.NIK = strings.TrimSpace(req.NIK)
	req.RFIDUID = strings.TrimSpace(req.RFIDUID)
	req.Nickname = strings.TrimSpace(req.Nickname)
	req.Gender = strings.ToUpper(strings.TrimSpace(req.Gender))
	req.BirthPlace = strings.TrimSpace(req.BirthPlace)
	req.BirthDate = strings.TrimSpace(req.BirthDate)
	req.Email = strings.TrimSpace(req.Email)
	req.Status = strings.TrimSpace(req.Status)

	if req.Name == "" {
		return BukuIndukBundle{}, errors.New("nama lengkap siswa wajib diisi")
	}
	if req.NIS == "" {
		return BukuIndukBundle{}, errors.New("NIS sekolah wajib diisi")
	}
	if req.NIK != "" && !isExactDigits(req.NIK, 16) {
		return BukuIndukBundle{}, errors.New("NIK siswa harus terdiri dari 16 digit angka")
	}
	if req.NISN != "" && !isExactDigits(req.NISN, 10) {
		return BukuIndukBundle{}, errors.New("NISN harus terdiri dari 10 digit angka")
	}
	if req.Gender != "" && req.Gender != "L" && req.Gender != "P" {
		return BukuIndukBundle{}, errors.New("jenis kelamin harus 'L' atau 'P'")
	}
	if req.Status == "" {
		req.Status = "active"
	}

	err := shared.WithTx(ctx, s.db, func(txCtx context.Context, tx *sql.Tx) error {
		before, err := s.ensureStudentExists(txCtx, tx, studentID)
		if err != nil {
			return err
		}
		if req.RFIDUID == "" {
			req.RFIDUID = before.RFIDUID
		}
		if err := s.repo.UpdateCore(txCtx, tx, studentID, req); err != nil {
			return err
		}
		return s.recordStudentAudit(txCtx, tx, actor, studentID, "UPDATE", "student", studentID, before, req, "Perbarui identitas inti Dapodik siswa")
	})
	if err != nil {
		return BukuIndukBundle{}, err
	}
	return s.GetBukuIndukBundle(ctx, studentID, false)
}

// UpdateProfile updates population & address profile inside a transaction.
func (s *Service) UpdateProfile(ctx context.Context, actor iam.ActorContext, studentID int, req DapodikProfile) (BukuIndukBundle, error) {
	req.StudentID = studentID
	req.NoKK = strings.TrimSpace(req.NoKK)
	req.BirthCertRegNo = strings.TrimSpace(req.BirthCertRegNo)
	req.Religion = strings.TrimSpace(req.Religion)
	req.Citizenship = strings.ToUpper(strings.TrimSpace(req.Citizenship))
	req.SpecialNeeds = strings.TrimSpace(req.SpecialNeeds)
	req.DailyLanguage = strings.TrimSpace(req.DailyLanguage)
	req.AddressStreet = strings.TrimSpace(req.AddressStreet)
	req.RT = strings.TrimSpace(req.RT)
	req.RW = strings.TrimSpace(req.RW)
	req.Hamlet = strings.TrimSpace(req.Hamlet)
	req.Kelurahan = strings.TrimSpace(req.Kelurahan)
	req.Kecamatan = strings.TrimSpace(req.Kecamatan)
	req.City = strings.TrimSpace(req.City)
	req.Province = strings.TrimSpace(req.Province)
	req.PostalCode = strings.TrimSpace(req.PostalCode)
	req.ResidenceType = strings.TrimSpace(req.ResidenceType)
	req.TransportationMode = strings.TrimSpace(req.TransportationMode)

	if req.NoKK != "" && !isExactDigits(req.NoKK, 16) {
		return BukuIndukBundle{}, errors.New("Nomor KK harus terdiri dari 16 digit angka")
	}
	if req.Religion == "" {
		req.Religion = "Islam"
	}
	if req.Citizenship == "" {
		req.Citizenship = "WNI"
	}
	if req.Citizenship != "WNI" && req.Citizenship != "WNA" {
		return BukuIndukBundle{}, errors.New("kewarganegaraan harus WNI atau WNA")
	}
	if req.SpecialNeeds == "" {
		req.SpecialNeeds = "Tidak"
	}
	if req.ChildOrder < 1 {
		req.ChildOrder = 1
	}
	if req.SiblingsCount < 0 {
		return BukuIndukBundle{}, errors.New("jumlah saudara kandung tidak boleh negatif")
	}

	err := shared.WithTx(ctx, s.db, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := s.ensureStudentExists(txCtx, tx, studentID); err != nil {
			return err
		}
		before, err := s.repo.GetDapodikProfile(txCtx, tx, studentID)
		if err != nil {
			return err
		}
		if err := s.repo.UpsertDapodikProfile(txCtx, tx, req); err != nil {
			return err
		}
		return s.recordStudentAudit(txCtx, tx, actor, studentID, "UPDATE", "student_dapodik_profile", studentID, before, req, "Perbarui data kependudukan & alamat siswa")
	})
	if err != nil {
		return BukuIndukBundle{}, err
	}
	return s.GetBukuIndukBundle(ctx, studentID, false)
}

var validRelationships = map[string]bool{
	"ayah_kandung": true,
	"ibu_kandung":  true,
	"wali":         true,
	"ayah_tiri":    true,
	"ibu_tiri":     true,
}

var validLifeStatuses = map[string]bool{
	"Masih Hidup":     true,
	"Meninggal":       true,
	"Tidak Diketahui": true,
}

// UpdateGuardians saves normalized parent/guardian links and refreshes sibling detection.
func (s *Service) UpdateGuardians(ctx context.Context, actor iam.ActorContext, studentID int, req UpsertGuardiansRequest) (BukuIndukBundle, error) {
	cleaned := make([]GuardianLink, 0, len(req.Guardians))
	seenRel := make(map[string]bool)

	for _, g := range req.Guardians {
		g.FullName = strings.TrimSpace(g.FullName)
		g.Relationship = strings.TrimSpace(g.Relationship)
		if g.FullName == "" && g.Phone == "" && g.NIK == "" {
			continue
		}
		if g.FullName == "" {
			return BukuIndukBundle{}, errors.New("nama lengkap orang tua/wali wajib diisi")
		}
		if !validRelationships[g.Relationship] {
			return BukuIndukBundle{}, fmt.Errorf("hubungan keluarga tidak valid: %s", g.Relationship)
		}
		g.NIK = strings.TrimSpace(g.NIK)
		if g.NIK != "" && !isExactDigits(g.NIK, 16) {
			return BukuIndukBundle{}, fmt.Errorf("NIK %s (%s) harus 16 digit angka", g.FullName, g.Relationship)
		}
		if g.Gender == "" {
			if g.Relationship == "ibu_kandung" || g.Relationship == "ibu_tiri" {
				g.Gender = "P"
			} else {
				g.Gender = "L"
			}
		}
		if g.Gender != "L" && g.Gender != "P" {
			return BukuIndukBundle{}, errors.New("jenis kelamin orang tua harus 'L' atau 'P'")
		}
		if g.LifeStatus == "" {
			g.LifeStatus = "Masih Hidup"
		}
		if !validLifeStatuses[g.LifeStatus] {
			return BukuIndukBundle{}, fmt.Errorf("status hidup tidak valid: %s", g.LifeStatus)
		}
		if g.SpecialNeeds == "" {
			g.SpecialNeeds = "Tidak"
		}
		if g.BirthYear != nil && (*g.BirthYear < 1920 || *g.BirthYear > 2020) {
			return BukuIndukBundle{}, errors.New("tahun lahir orang tua harus antara 1920 sampai 2020")
		}
		rawPhone := strings.TrimSpace(g.Phone)
		if rawPhone != "" {
			g.Phone = utils.FormatPhone(rawPhone)
		}

		// Prevent duplicate same-relationship rows within one submission
		if seenRel[g.Relationship] {
			return BukuIndukBundle{}, fmt.Errorf("hubungan %s hanya dapat didaftarkan satu kali per siswa", g.Relationship)
		}
		seenRel[g.Relationship] = true
		cleaned = append(cleaned, g)
	}

	err := shared.WithTx(ctx, s.db, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := s.ensureStudentExists(txCtx, tx, studentID); err != nil {
			return err
		}
		before, err := s.repo.ListGuardiansByStudentID(txCtx, tx, studentID)
		if err != nil {
			return err
		}
		if err := s.repo.ReplaceGuardians(txCtx, tx, studentID, cleaned); err != nil {
			return err
		}
		return s.recordStudentAudit(txCtx, tx, actor, studentID, "UPDATE", "student_guardians", studentID, before, cleaned, "Perbarui data orang tua/wali Dapodik")
	})
	if err != nil {
		return BukuIndukBundle{}, err
	}
	return s.GetBukuIndukBundle(ctx, studentID, false)
}

var validRegTypes = map[string]bool{
	"Siswa Baru":        true,
	"Pindahan":          true,
	"Kembali Bersekolah": true,
}

var validExitReasons = map[string]bool{
	"":                  true,
	"Lulus":             true,
	"Mutasi":            true,
	"Dikeluarkan":       true,
	"Mengundurkan Diri": true,
	"Putus Sekolah":     true,
	"Wafat":             true,
}

// UpdateRegistration updates enrollment, feeder school, and graduation/exit records.
func (s *Service) UpdateRegistration(ctx context.Context, actor iam.ActorContext, studentID int, req StudentRegistration) (BukuIndukBundle, error) {
	req.StudentID = studentID
	req.RegistrationType = strings.TrimSpace(req.RegistrationType)
	if req.RegistrationType == "" {
		req.RegistrationType = "Siswa Baru"
	}
	if !validRegTypes[req.RegistrationType] {
		return BukuIndukBundle{}, errors.New("jenis pendaftaran tidak valid")
	}
	req.EnrollmentPathway = strings.TrimSpace(req.EnrollmentPathway)
	if req.EnrollmentPathway == "" {
		req.EnrollmentPathway = "Reguler"
	}
	req.ExitReason = strings.TrimSpace(req.ExitReason)
	if !validExitReasons[req.ExitReason] {
		return BukuIndukBundle{}, errors.New("alasan keluar tidak valid")
	}

	err := shared.WithTx(ctx, s.db, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := s.ensureStudentExists(txCtx, tx, studentID); err != nil {
			return err
		}
		before, err := s.repo.GetRegistration(txCtx, tx, studentID)
		if err != nil {
			return err
		}
		if err := s.repo.UpsertRegistration(txCtx, tx, req); err != nil {
			return err
		}
		return s.recordStudentAudit(txCtx, tx, actor, studentID, "UPDATE", "student_registration", studentID, before, req, "Perbarui data registrasi masuk/keluar siswa")
	})
	if err != nil {
		return BukuIndukBundle{}, err
	}
	return s.GetBukuIndukBundle(ctx, studentID, false)
}

// UpsertPeriodicRecord saves a semester physical & distance record.
func (s *Service) UpsertPeriodicRecord(ctx context.Context, actor iam.ActorContext, studentID int, req PeriodicRecord) (BukuIndukBundle, error) {
	req.StudentID = studentID
	if req.AcademicYearID <= 0 {
		return BukuIndukBundle{}, errors.New("tahun ajaran wajib dipilih")
	}
	req.MeasuredDate = strings.TrimSpace(req.MeasuredDate)
	if req.MeasuredDate == "" {
		req.MeasuredDate = time.Now().Format("2006-01-02")
	}
	if req.HeightCM != nil && *req.HeightCM <= 0 {
		return BukuIndukBundle{}, errors.New("tinggi badan harus lebih besar dari 0")
	}
	if req.WeightKG != nil && *req.WeightKG <= 0 {
		return BukuIndukBundle{}, errors.New("berat badan harus lebih besar dari 0")
	}
	if req.DistanceToSchoolKM != nil && *req.DistanceToSchoolKM < 0 {
		return BukuIndukBundle{}, errors.New("jarak ke sekolah tidak boleh negatif")
	}
	if req.TravelTimeMinutes != nil && *req.TravelTimeMinutes < 0 {
		return BukuIndukBundle{}, errors.New("waktu tempuh tidak boleh negatif")
	}

	err := shared.WithTx(ctx, s.db, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := s.ensureStudentExists(txCtx, tx, studentID); err != nil {
			return err
		}
		recID, err := s.repo.UpsertPeriodicRecord(txCtx, tx, req)
		if err != nil {
			return err
		}
		return s.recordStudentAudit(txCtx, tx, actor, studentID, "UPSERT", "student_periodic_record", recID, nil, req, "Simpan data periodik semester siswa")
	})
	if err != nil {
		return BukuIndukBundle{}, err
	}
	return s.GetBukuIndukBundle(ctx, studentID, false)
}

// DeletePeriodicRecord removes a periodic entry.
func (s *Service) DeletePeriodicRecord(ctx context.Context, actor iam.ActorContext, studentID, recordID int) error {
	return shared.WithTx(ctx, s.db, func(txCtx context.Context, tx *sql.Tx) error {
		if err := s.repo.DeletePeriodicRecord(txCtx, tx, studentID, recordID); err != nil {
			return err
		}
		return s.recordStudentAudit(txCtx, tx, actor, studentID, "DELETE", "student_periodic_record", recordID, nil, nil, "Hapus catatan periodik siswa")
	})
}

// UpdateWelfare saves KPS/PKH, KIP, and PIP bank details.
func (s *Service) UpdateWelfare(ctx context.Context, actor iam.ActorContext, studentID int, req WelfareProgram) (BukuIndukBundle, error) {
	req.StudentID = studentID
	req.KPSPKHNumber = strings.TrimSpace(req.KPSPKHNumber)
	req.KIPNumber = strings.TrimSpace(req.KIPNumber)
	req.KIPName = strings.TrimSpace(req.KIPName)
	req.PIPEligibilityReason = strings.TrimSpace(req.PIPEligibilityReason)
	req.PIPBankName = strings.TrimSpace(req.PIPBankName)
	req.PIPBankAccountNo = strings.TrimSpace(req.PIPBankAccountNo)
	req.PIPBankAccountHolder = strings.TrimSpace(req.PIPBankAccountHolder)

	err := shared.WithTx(ctx, s.db, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := s.ensureStudentExists(txCtx, tx, studentID); err != nil {
			return err
		}
		before, err := s.repo.GetWelfareProgram(txCtx, tx, studentID)
		if err != nil {
			return err
		}
		if err := s.repo.UpsertWelfareProgram(txCtx, tx, req); err != nil {
			return err
		}
		return s.recordStudentAudit(txCtx, tx, actor, studentID, "UPDATE", "student_welfare_program", studentID, before, req, "Perbarui program kesejahteraan KIP/PIP siswa")
	})
	if err != nil {
		return BukuIndukBundle{}, err
	}
	return s.GetBukuIndukBundle(ctx, studentID, false)
}

// ValidateStudent returns the Dapodik validation report for one student.
func (s *Service) ValidateStudent(ctx context.Context, studentID int) (DapodikValidationReport, error) {
	bundle, err := s.GetBukuIndukBundle(ctx, studentID, false)
	if err != nil {
		return DapodikValidationReport{}, err
	}
	return bundle.Validation, nil
}

// ValidateBatch computes batch Dapodik completeness reports without N+1 queries.
func (s *Service) ValidateBatch(ctx context.Context, classID int, statusFilter string) (BatchValidationSummary, error) {
	bundles, err := s.repo.LoadBundlesBatch(ctx, classID, statusFilter)
	if err != nil {
		return BatchValidationSummary{}, err
	}

	items := make([]DapodikValidationReport, 0, len(bundles))
	readyCount := 0
	scoreSum := 0
	for _, b := range bundles {
		rep := ValidateDapodik(b)
		if rep.IsDapodikReady {
			readyCount++
		}
		scoreSum += rep.CompletenessScore
		items = append(items, rep)
	}

	avg := 0
	if len(items) > 0 {
		avg = scoreSum / len(items)
	}

	return BatchValidationSummary{
		TotalStudents: len(items),
		ReadyCount:    readyCount,
		AverageScore:  avg,
		Items:         items,
	}, nil
}

// ExportCSV builds a clean CSV export of Buku Induk Dapodik rows.
func (s *Service) ExportCSV(ctx context.Context, classID int, statusFilter string) ([]byte, error) {
	bundles, err := s.repo.LoadBundlesBatch(ctx, classID, statusFilter)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	// Write UTF-8 BOM for clean Excel opening in Windows
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)

	headers := []string{
		"ID", "NIS", "NISN", "NIK", "Nama Lengkap", "JK", "Tempat Lahir", "Tanggal Lahir",
		"Kelas", "Jurusan", "Status", "No KK", "Agama", "Alamat", "Kelurahan", "Kecamatan",
		"Kota/Kab", "Kode Pos", "Nama Ayah", "HP Ayah", "Nama Ibu", "HP Ibu",
		"Jenis Daftar", "Tanggal Masuk", "Asal Sekolah", "No KIP", "Layak PIP", "Skor Dapodik (%)",
	}
	if err := w.Write(headers); err != nil {
		return nil, err
	}

	for _, b := range bundles {
		rep := ValidateDapodik(b)
		var fatherName, fatherPhone, motherName, motherPhone string
		for _, g := range b.Guardians {
			switch g.Relationship {
			case "ayah_kandung", "ayah_tiri":
				if fatherName == "" {
					fatherName = g.FullName
					fatherPhone = g.Phone
				}
			case "ibu_kandung", "ibu_tiri":
				if motherName == "" {
					motherName = g.FullName
					motherPhone = g.Phone
				}
			}
		}
		origin := b.Registration.OriginSchoolName
		if origin == "" {
			origin = b.Registration.FeederSchoolName
		}
		pipLabel := "Tidak"
		if b.Welfare.IsPIPEligible {
			pipLabel = "Ya"
		}

		row := []string{
			fmt.Sprintf("%d", b.Student.ID),
			b.Student.NIS,
			b.Student.NISN,
			b.Student.NIK,
			b.Student.Name,
			b.Student.Gender,
			b.Student.BirthPlace,
			b.Student.BirthDate,
			b.Student.ClassName,
			b.Student.MajorName,
			b.Student.Status,
			b.Profile.NoKK,
			b.Profile.Religion,
			b.Profile.AddressStreet,
			b.Profile.Kelurahan,
			b.Profile.Kecamatan,
			b.Profile.City,
			b.Profile.PostalCode,
			fatherName,
			fatherPhone,
			motherName,
			motherPhone,
			b.Registration.RegistrationType,
			b.Registration.EnrolledDate,
			origin,
			b.Welfare.KIPNumber,
			pipLabel,
			fmt.Sprintf("%d", rep.CompletenessScore),
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ListFeederSchools lists registered origin SMP/MTs feeder schools.
func (s *Service) ListFeederSchools(ctx context.Context) ([]FeederSchool, error) {
	return s.repo.ListFeederSchools(ctx)
}

// CreateFeederSchool adds a new origin feeder school record.
func (s *Service) CreateFeederSchool(ctx context.Context, actor iam.ActorContext, req CreateFeederSchoolRequest) (FeederSchool, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.NPSN = strings.TrimSpace(req.NPSN)
	req.SchoolType = strings.TrimSpace(req.SchoolType)
	req.City = strings.TrimSpace(req.City)
	req.PICName = strings.TrimSpace(req.PICName)
	req.PICPhone = strings.TrimSpace(req.PICPhone)
	if req.Name == "" {
		return FeederSchool{}, errors.New("nama sekolah asal wajib diisi")
	}
	if req.SchoolType == "" {
		req.SchoolType = "SMP"
	}
	if req.PICPhone != "" {
		req.PICPhone = utils.FormatPhone(req.PICPhone)
	}

	var created FeederSchool
	err := shared.WithTx(ctx, s.db, func(txCtx context.Context, tx *sql.Tx) error {
		var err error
		created, err = s.repo.CreateFeederSchool(txCtx, tx, req)
		if err != nil {
			return err
		}
		return s.iamRepo.RecordAuditLog(txCtx, tx, iam.AuditLogInput{
			ActorType:  "user",
			ActorID:    actor.UserID,
			ActorName:  firstNonEmpty(actor.FullName, actor.Username),
			Action:     "CREATE",
			Module:     "students",
			EntityType: "feeder_school",
			EntityID:   created.ID,
			NewValues:  created,
			Reason:     "Tambah master sekolah asal (feeder)",
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
	})
	return created, err
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
