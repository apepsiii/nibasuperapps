package admissions

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/internal/modules/students"
	"nibasuperapps/internal/service"
)

// Service orchestrates PPDB pipeline, quota locking, auto-billing, sibling discounts, and Buku Induk conversion.
type Service struct {
	db       *sql.DB
	repo     *Repository
	studRepo *students.Repository
	iamRepo  *iam.Repository
	storage  *service.StorageService
}

// NewService creates a new Admissions service.
func NewService(db *sql.DB, storage *service.StorageService) *Service {
	return &Service{
		db:       db,
		repo:     NewRepository(db),
		studRepo: students.NewRepository(db),
		iamRepo:  iam.NewRepository(db),
		storage:  storage,
	}
}

func randomHexUpper(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

func (s *Service) recordAudit(ctx context.Context, exec shared.SQLExecutor, actor iam.ActorContext, action, entityType string, entityID int, studentID *int, oldVal, newVal any, reason string) error {
	actorType := "user"
	actorName := strings.TrimSpace(actor.FullName)
	if actorName == "" {
		actorName = strings.TrimSpace(actor.Username)
	}
	if actorName == "" {
		actorName = "system"
		actorType = "system"
	}
	return s.iamRepo.RecordAuditLog(ctx, exec, iam.AuditLogInput{
		ActorType:  actorType,
		ActorID:    actor.UserID,
		ActorName:  actorName,
		Action:     action,
		Module:     "ppdb",
		EntityType: entityType,
		EntityID:   entityID,
		StudentID:  studentID,
		OldValues:  oldVal,
		NewValues:  newVal,
		Reason:     reason,
		IPAddress:  actor.IPAddress,
		UserAgent:  actor.UserAgent,
	})
}

func (s *Service) resolveSiblingDiscountPct(ctx context.Context, exec shared.SQLExecutor) int {
	var raw string
	if err := exec.QueryRowContext(ctx, `SELECT setting_value FROM attendance_settings WHERE setting_key = 'PPDB_SIBLING_DISCOUNT_PCT' LIMIT 1`).Scan(&raw); err == nil {
		if v, convErr := strconv.Atoi(strings.TrimSpace(raw)); convErr == nil && v >= 0 && v <= 100 {
			return v
		}
	}
	return DefaultSiblingDiscountPct
}

func (s *Service) resolveActiveAcademicYear(ctx context.Context, exec shared.SQLExecutor) (string, int) {
	var year string
	var sem int
	if err := exec.QueryRowContext(ctx, `SELECT name, semester FROM academic_years WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&year, &sem); err == nil && strings.TrimSpace(year) != "" {
		if sem <= 0 {
			sem = 1
		}
		return year, sem
	}
	return "2026/2027", 1
}

// GetOverview returns active PPDB period, stage distribution, billing totals, and major quota occupancy.
func (s *Service) GetOverview(ctx context.Context, periodID int) (OverviewDTO, error) {
	active, err := s.repo.GetActivePeriod(ctx, s.db)
	if err != nil {
		return OverviewDTO{}, err
	}
	if periodID <= 0 && active != nil {
		periodID = active.ID
	}

	total, counts, billed, paid, err := s.repo.ListOverviewStats(ctx, s.db, periodID)
	if err != nil {
		return OverviewDTO{}, err
	}
	quotas, err := s.repo.ListQuotas(ctx, s.db, periodID)
	if err != nil {
		return OverviewDTO{}, err
	}
	return OverviewDTO{
		ActivePeriod:    active,
		TotalApplicants: total,
		StageCounts:     counts,
		TotalBilled:     billed,
		TotalPaid:       paid,
		Quotas:          quotas,
	}, nil
}

// ListQuotas returns configured major quotas and real-time occupancy.
func (s *Service) ListQuotas(ctx context.Context, periodID int) ([]QuotaDTO, error) {
	return s.repo.ListQuotas(ctx, s.db, periodID)
}

// UpsertQuota configures quota and optional auto-billing fee types for a period, major, and wave.
func (s *Service) UpsertQuota(ctx context.Context, actor iam.ActorContext, req UpsertQuotaRequest) (QuotaDTO, error) {
	if req.PeriodID <= 0 || req.MajorID <= 0 {
		return QuotaDTO{}, fmt.Errorf("%w: period_id dan major_id wajib diisi", ErrValidation)
	}
	if req.WaveNumber <= 0 {
		req.WaveNumber = 1
	}
	if req.Quota < 0 {
		return QuotaDTO{}, fmt.Errorf("%w: kuota tidak boleh negatif", ErrValidation)
	}

	var out QuotaDTO
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		var cnt int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ppdb_periods WHERE id = ?`, req.PeriodID).Scan(&cnt); err != nil || cnt == 0 {
			return fmt.Errorf("%w: periode PPDB tidak ditemukan", ErrNotFound)
		}
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM majors WHERE id = ?`, req.MajorID).Scan(&cnt); err != nil || cnt == 0 {
			return fmt.Errorf("%w: jurusan tidak ditemukan", ErrNotFound)
		}
		if req.RegistrationFeeTypeID != nil && *req.RegistrationFeeTypeID > 0 {
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM fee_types WHERE id = ?`, *req.RegistrationFeeTypeID).Scan(&cnt); err != nil || cnt == 0 {
				return fmt.Errorf("%w: jenis biaya pendaftaran tidak ditemukan", ErrValidation)
			}
		}
		if req.ReregistrationFeeTypeID != nil && *req.ReregistrationFeeTypeID > 0 {
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM fee_types WHERE id = ?`, *req.ReregistrationFeeTypeID).Scan(&cnt); err != nil || cnt == 0 {
				return fmt.Errorf("%w: jenis biaya daftar ulang tidak ditemukan", ErrValidation)
			}
		}

		if err := s.repo.UpsertQuota(ctx, tx, req); err != nil {
			return err
		}
		list, err := s.repo.ListQuotas(ctx, tx, req.PeriodID)
		if err == nil {
			for _, q := range list {
				if q.MajorID == req.MajorID && q.WaveNumber == req.WaveNumber {
					out = q
					break
				}
			}
		}
		return s.recordAudit(ctx, tx, actor, "UPSERT_QUOTA", "ppdb_major_quotas", req.MajorID, nil, nil, req, fmt.Sprintf("Set kuota PPDB jurusan #%d gelombang %d = %d", req.MajorID, req.WaveNumber, req.Quota))
	})
	return out, err
}

// ListApplicants returns paginated applicants filtered by period, major, stage, wave, or query prefix.
func (s *Service) ListApplicants(ctx context.Context, periodID, majorID, waveNumber int, stage, q string, page shared.PageRequest) (shared.PageResponse[ApplicantDTO], error) {
	return s.repo.ListApplicants(ctx, periodID, majorID, waveNumber, strings.TrimSpace(stage), strings.TrimSpace(q), page)
}

// GetApplicantDetail returns full applicant details, sibling match, documents, and PPDB invoices.
func (s *Service) GetApplicantDetail(ctx context.Context, id int) (ApplicantDTO, error) {
	app, err := s.repo.GetApplicantByID(ctx, s.db, id)
	if err != nil {
		return ApplicantDTO{}, err
	}
	docs, err := s.repo.ListDocumentsByApplicant(ctx, s.db, id)
	if err != nil {
		return ApplicantDTO{}, err
	}
	invs, err := s.repo.ListInvoicesByApplicant(ctx, s.db, id)
	if err != nil {
		return ApplicantDTO{}, err
	}
	app.Documents = docs
	app.DocumentCount = len(docs)
	for _, d := range docs {
		if d.VerificationStatus == "valid" {
			app.ValidDocumentCount++
		}
	}
	app.Invoices = invs
	for _, inv := range invs {
		app.TotalBilled += inv.Amount
		app.TotalPaid += inv.PaidAmount
	}

	if app.HasSiblingStudentID != nil && *app.HasSiblingStudentID > 0 {
		var nis, name, cls string
		if err := s.db.QueryRowContext(ctx, `
			SELECT COALESCE(s.nis, ''), s.name, COALESCE(c.name, '')
			FROM students s LEFT JOIN classes c ON c.id = s.class_id
			WHERE s.id = ? AND COALESCE(s.status, 'active') = 'active'
		`, *app.HasSiblingStudentID).Scan(&nis, &name, &cls); err == nil {
			app.DetectedSibling = &SiblingMatchDTO{
				StudentID:   *app.HasSiblingStudentID,
				NIS:         nis,
				Name:        name,
				ClassName:   cls,
				MatchSource: "declared",
			}
		}
	}
	if app.DetectedSibling == nil {
		if matched, mErr := s.repo.FindActiveSiblingByPhones(ctx, s.db, app.GuardianPhone, app.Phone); mErr == nil && matched != nil {
			app.DetectedSibling = matched
		}
	}
	return app, nil
}

// SubmitPublicRegistration registers a prospective student cleanly, detects sibling, and optionally bills registration fee.
func (s *Service) SubmitPublicRegistration(ctx context.Context, req PublicRegisterRequest) (ApplicantDTO, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.NISN = strings.TrimSpace(req.NISN)
	req.Phone = strings.TrimSpace(req.Phone)
	req.OriginSchool = strings.TrimSpace(req.OriginSchool)
	req.AttachmentURL = strings.TrimSpace(req.AttachmentURL)
	req.GuardianName = strings.TrimSpace(req.GuardianName)
	req.GuardianPhone = strings.TrimSpace(req.GuardianPhone)
	req.MedicalAllergies = strings.TrimSpace(req.MedicalAllergies)
	req.ReferrerLabel = strings.TrimSpace(req.ReferrerLabel)

	if req.Name == "" || req.MajorID <= 0 {
		return ApplicantDTO{}, fmt.Errorf("%w: nama lengkap dan jurusan pilihan wajib diisi", ErrValidation)
	}
	if req.WaveNumber <= 0 {
		req.WaveNumber = 1
	}

	var createdID int
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		var period *PeriodDTO
		var err error
		if req.PeriodID > 0 {
			period, err = s.repo.GetPeriodByID(ctx, tx, req.PeriodID)
			if err != nil {
				return fmt.Errorf("%w: periode PPDB tidak ditemukan", ErrValidation)
			}
		} else {
			period, err = s.repo.GetActivePeriod(ctx, tx)
			if err != nil {
				return err
			}
		}
		if period == nil {
			return fmt.Errorf("%w: tidak ada periode PPDB yang aktif", ErrValidation)
		}

		var majorCnt int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM majors WHERE id = ?`, req.MajorID).Scan(&majorCnt); err != nil || majorCnt == 0 {
			return fmt.Errorf("%w: jurusan tidak ditemukan", ErrValidation)
		}

		policy, err := s.repo.LockQuotaPolicyTx(ctx, tx, period.ID, req.MajorID, req.WaveNumber)
		if err != nil {
			return err
		}
		if policy.Found && policy.Quota == 0 {
			return fmt.Errorf("%w: pendaftaran jurusan untuk gelombang ini sudah ditutup (kuota 0)", ErrConflict)
		}

		if req.FeederSchoolID != nil && *req.FeederSchoolID > 0 && req.OriginSchool == "" {
			var fsName string
			if tx.QueryRowContext(ctx, `SELECT name FROM feeder_schools WHERE id = ?`, *req.FeederSchoolID).Scan(&fsName) == nil {
				req.OriginSchool = fsName
			}
		}

		if req.HasSiblingStudentID == nil || *req.HasSiblingStudentID <= 0 {
			if match, mErr := s.repo.FindActiveSiblingByPhones(ctx, tx, req.GuardianPhone, req.Phone); mErr == nil && match != nil {
				id := match.StudentID
				req.HasSiblingStudentID = &id
			}
		} else {
			var sibCnt int
			if tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM students WHERE id = ? AND COALESCE(status, 'active') = 'active'`, *req.HasSiblingStudentID).Scan(&sibCnt) != nil || sibCnt == 0 {
				req.HasSiblingStudentID = nil
			}
		}

		regNum := fmt.Sprintf("PPDB-%s-%s", time.Now().Format("2006"), randomHexUpper(3))
		createdID, err = s.repo.InsertApplicantTx(ctx, tx, period.ID, regNum, req)
		if err != nil {
			return err
		}

		// Optional auto-invoice for registration fee if configured in ppdb_major_quotas.
		if policy.Found && policy.RegistrationFeeTypeID != nil && *policy.RegistrationFeeTypeID > 0 {
			zeroPct := 0
			_, err = s.generateApplicantInvoiceTx(ctx, tx, createdID, period.AcademicYear, req.MajorID, GenerateInvoiceRequest{
				FeeTypeID:          *policy.RegistrationFeeTypeID,
				PeriodLabel:        fmt.Sprintf("PPDB-REG-G%d", req.WaveNumber),
				SiblingDiscountPct: &zeroPct,
			})
			if err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return ApplicantDTO{}, err
	}
	return s.GetApplicantDetail(ctx, createdID)
}

// PublicListOptions returns active period, majors with configured quota availability, and feeder schools.
func (s *Service) PublicListOptions(ctx context.Context) (map[string]any, error) {
	period, err := s.repo.GetActivePeriod(ctx, s.db)
	if err != nil {
		return nil, err
	}
	var quotas []QuotaDTO
	if period != nil {
		quotas, err = s.repo.ListQuotas(ctx, s.db, period.ID)
		if err != nil {
			return nil, err
		}
	} else {
		quotas = []QuotaDTO{}
	}

	feeders := make([]ReferenceOption, 0)
	if fRows, ferr := s.db.QueryContext(ctx, `SELECT id, name, COALESCE(npsn, '') FROM feeder_schools ORDER BY name ASC`); ferr == nil {
		defer fRows.Close()
		for fRows.Next() {
			var opt ReferenceOption
			if fRows.Scan(&opt.ID, &opt.Name, &opt.Extra) == nil {
				feeders = append(feeders, opt)
			}
		}
	}

	return map[string]any{
		"period":         period,
		"quotas":         quotas,
		"feeder_schools": feeders,
	}, nil
}

// ListReferenceOptions returns feeder schools and fee types for Admin PPDB modal controls.
func (s *Service) ListReferenceOptions(ctx context.Context) (map[string]any, error) {
	feeders := make([]ReferenceOption, 0)
	if rows, err := s.db.QueryContext(ctx, `SELECT id, name, COALESCE(npsn, '') FROM feeder_schools ORDER BY name ASC`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var opt ReferenceOption
			if rows.Scan(&opt.ID, &opt.Name, &opt.Extra) == nil {
				feeders = append(feeders, opt)
			}
		}
	}

	feeTypes := make([]ReferenceOption, 0)
	if rows, err := s.db.QueryContext(ctx, `SELECT id, name, default_amount FROM fee_types ORDER BY name ASC`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var opt ReferenceOption
			if rows.Scan(&opt.ID, &opt.Name, &opt.Amount) == nil {
				feeTypes = append(feeTypes, opt)
			}
		}
	}

	periods := make([]PeriodDTO, 0)
	castType := s.repo.charCastType()
	if rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, academic_year, title, is_active, COALESCE(CAST(start_date AS %s), ''), COALESCE(CAST(end_date AS %s), '')
		FROM ppdb_periods ORDER BY id DESC`, castType, castType)); err == nil {
		defer rows.Close()
		for rows.Next() {
			var p PeriodDTO
			var act int
			if rows.Scan(&p.ID, &p.AcademicYear, &p.Title, &act, &p.StartDate, &p.EndDate) == nil {
				p.IsActive = act == 1
				p.StartDate = normalizeDateString(p.StartDate)
				p.EndDate = normalizeDateString(p.EndDate)
				periods = append(periods, p)
			}
		}
	}

	return map[string]any{
		"feeder_schools": feeders,
		"fee_types":      feeTypes,
		"periods":        periods,
	}, nil
}

// PublicCheckStatus returns sanitized status, offer letter reference, documents, and invoice summary.
func (s *Service) PublicCheckStatus(ctx context.Context, regNumber string) (map[string]any, error) {
	regNumber = strings.TrimSpace(regNumber)
	if regNumber == "" {
		return nil, fmt.Errorf("%w: nomor pendaftaran wajib diisi", ErrValidation)
	}
	app, err := s.repo.GetApplicantByRegNumber(ctx, s.db, regNumber)
	if err != nil {
		return nil, err
	}
	docs, err := s.repo.ListDocumentsByApplicant(ctx, s.db, app.ID)
	if err != nil {
		return nil, err
	}
	invs, err := s.repo.ListInvoicesByApplicant(ctx, s.db, app.ID)
	if err != nil {
		return nil, err
	}
	type pubDoc struct {
		ID                 int    `json:"id"`
		DocType            string `json:"doc_type"`
		VerificationStatus string `json:"verification_status"`
		RejectionNote      string `json:"rejection_note,omitempty"`
		CreatedAt          string `json:"created_at"`
	}
	pDocs := make([]pubDoc, 0, len(docs))
	for _, d := range docs {
		pDocs = append(pDocs, pubDoc{
			ID:                 d.ID,
			DocType:            d.DocType,
			VerificationStatus: d.VerificationStatus,
			RejectionNote:      d.RejectionNote,
			CreatedAt:          d.CreatedAt,
		})
	}
	return map[string]any{
		"id":                   app.ID,
		"period_id":            app.PeriodID,
		"reg_number":           app.RegNumber,
		"name":                 app.Name,
		"origin_school":        app.OriginSchool,
		"major_id":             app.MajorID,
		"major_name":           app.MajorName,
		"wave_number":          app.WaveNumber,
		"status":               app.Status,
		"stage":                app.Stage,
		"offer_letter_no":      app.OfferLetterNo,
		"test_schedule":        app.TestSchedule,
		"converted_student_id": app.ConvertedStudentID,
		"documents":            pDocs,
		"invoices":             invs,
	}, nil
}

func phonesMatch(input string, candidates ...string) bool {
	clean := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			if r >= '0' && r <= '9' {
				b.WriteRune(r)
			}
		}
		res := b.String()
		if strings.HasPrefix(res, "62") {
			res = "0" + res[2:]
		}
		return res
	}
	in := clean(input)
	if len(in) < 6 {
		return false
	}
	for _, cand := range candidates {
		c := clean(cand)
		if c != "" && c == in {
			return true
		}
	}
	return false
}

// PublicUploadDocument allows prospective students to upload verified docs after reg_number + phone verification.
func (s *Service) PublicUploadDocument(ctx context.Context, regNumber, phone, docType, fileName string, data []byte) (DocumentDTO, error) {
	app, err := s.repo.GetApplicantByRegNumber(ctx, s.db, strings.TrimSpace(regNumber))
	if err != nil {
		return DocumentDTO{}, err
	}
	if !phonesMatch(phone, app.Phone, app.GuardianPhone) {
		return DocumentDTO{}, fmt.Errorf("%w: nomor HP tidak cocok dengan data pendaftaran", ErrForbidden)
	}
	return s.storeDocument(ctx, iam.ActorContext{Username: app.RegNumber}, app.ID, docType, fileName, data)
}

// AdminUploadDocument lets admissions staff upload a document for an applicant.
func (s *Service) AdminUploadDocument(ctx context.Context, actor iam.ActorContext, applicantID int, docType, fileName string, data []byte) (DocumentDTO, error) {
	if _, err := s.repo.GetApplicantByID(ctx, s.db, applicantID); err != nil {
		return DocumentDTO{}, err
	}
	return s.storeDocument(ctx, actor, applicantID, docType, fileName, data)
}

func (s *Service) storeDocument(ctx context.Context, actor iam.ActorContext, applicantID int, docType, fileName string, data []byte) (DocumentDTO, error) {
	docType = strings.TrimSpace(docType)
	if !AllowedPPDBDocTypes[docType] {
		return DocumentDTO{}, fmt.Errorf("%w: jenis dokumen tidak valid", ErrValidation)
	}
	if len(data) == 0 || len(data) > MaxPPDBDocBytes {
		return DocumentDTO{}, fmt.Errorf("%w: ukuran dokumen wajib 1 byte - 5 MB", ErrValidation)
	}
	ext := strings.ToLower(filepath.Ext(fileName))
	expectedMime, ok := AllowedPPDBDocExts[ext]
	if !ok {
		return DocumentDTO{}, fmt.Errorf("%w: format berkas harus JPG, PNG, WEBP, atau PDF", ErrValidation)
	}
	sniffed := http.DetectContentType(data)
	if sniffed != "image/jpeg" && sniffed != "image/png" && sniffed != "image/webp" && sniffed != "application/pdf" {
		return DocumentDTO{}, fmt.Errorf("%w: konten berkas tidak valid (%s)", ErrValidation, sniffed)
	}
	if s.storage == nil {
		return DocumentDTO{}, fmt.Errorf("storage service belum diinisialisasi")
	}

	safeName := sanitizeFileSegment(filepath.Base(fileName))
	if safeName == "" {
		safeName = docType + ext
	}
	fileKey := fmt.Sprintf("ppdb/%d/%s_%d_%s", applicantID, docType, time.Now().UnixNano(), safeName)
	uploadedURL, err := s.storage.UploadFile(ctx, fileKey, stringsReaderBytes(data), expectedMime)
	if err != nil {
		return DocumentDTO{}, err
	}

	var doc DocumentDTO
	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		var insErr error
		doc, insErr = s.repo.InsertDocument(ctx, tx, applicantID, docType, uploadedURL, fileKey)
		if insErr != nil {
			return insErr
		}
		if actor.UserID > 0 {
			_ = s.recordAudit(ctx, tx, actor, "UPLOAD_DOCUMENT", "ppdb_documents", doc.ID, nil, nil, doc, "Upload dokumen PPDB "+docType)
		}
		return nil
	})
	return doc, err
}

// VerifyDocument updates verification status (pending/valid/invalid) with audit logging.
func (s *Service) VerifyDocument(ctx context.Context, actor iam.ActorContext, docID int, req VerifyDocumentRequest) (DocumentDTO, error) {
	req.VerificationStatus = strings.TrimSpace(req.VerificationStatus)
	req.RejectionNote = strings.TrimSpace(req.RejectionNote)
	if req.VerificationStatus != "pending" && req.VerificationStatus != "valid" && req.VerificationStatus != "invalid" {
		return DocumentDTO{}, fmt.Errorf("%w: status verifikasi harus pending, valid, atau invalid", ErrValidation)
	}
	var updated DocumentDTO
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		oldDoc, err := s.repo.GetDocumentByID(ctx, tx, docID)
		if err != nil {
			return err
		}
		updated, err = s.repo.VerifyDocument(ctx, tx, docID, actor.UserID, req.VerificationStatus, req.RejectionNote)
		if err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "VERIFY_DOCUMENT", "ppdb_documents", docID, nil, oldDoc, updated, "Verifikasi dokumen PPDB -> "+req.VerificationStatus)
	})
	return updated, err
}

func (s *Service) generateApplicantInvoiceTx(ctx context.Context, tx *sql.Tx, applicantID int, academicYear string, majorID int, req GenerateInvoiceRequest) (ApplicantInvoiceDTO, error) {
	app, err := s.repo.GetApplicantByID(ctx, tx, applicantID)
	if err != nil {
		return ApplicantInvoiceDTO{}, err
	}
	if req.FeeTypeID <= 0 {
		policy, pErr := s.repo.LockQuotaPolicyTx(ctx, tx, app.PeriodID, app.MajorID, app.WaveNumber)
		if pErr == nil && policy.ReregistrationFeeType != nil && *policy.ReregistrationFeeType > 0 {
			req.FeeTypeID = *policy.ReregistrationFeeType
		}
	}
	if req.FeeTypeID <= 0 {
		return ApplicantInvoiceDTO{}, fmt.Errorf("%w: fee_type_id atau tarif daftar ulang pada kuota belum diatur", ErrValidation)
	}

	if strings.TrimSpace(academicYear) == "" {
		academicYear = app.AcademicYear
	}
	if strings.TrimSpace(academicYear) == "" {
		academicYear, _ = s.resolveActiveAcademicYear(ctx, tx)
	}
	periodLabel := strings.TrimSpace(req.PeriodLabel)
	if periodLabel == "" {
		periodLabel = fmt.Sprintf("PPDB-REREG-G%d", app.WaveNumber)
	}

	// Idempotent lookup: do not duplicate PPDB invoice for same applicant/fee/year/period.
	var existingID int64
	if err := tx.QueryRowContext(ctx, `
		SELECT id FROM student_invoices
		WHERE ppdb_applicant_id = ? AND fee_type_id = ? AND academic_year = ? AND period = ?
		LIMIT 1
	`, applicantID, req.FeeTypeID, academicYear, periodLabel).Scan(&existingID); err == nil && existingID > 0 {
		invs, lErr := s.repo.ListInvoicesByApplicant(ctx, tx, applicantID)
		if lErr == nil {
			for _, inv := range invs {
				if inv.ID == existingID {
					return inv, nil
				}
			}
		}
	}

	grossAmt := req.Amount
	if grossAmt <= 0 {
		var rErr error
		grossAmt, _, rErr = s.repo.ResolveFeeAmount(ctx, tx, req.FeeTypeID, academicYear, majorID)
		if rErr != nil {
			return ApplicantInvoiceDTO{}, rErr
		}
	}
	if grossAmt < 0 {
		grossAmt = 0
	}

	// Sibling discount computation (BIGINT Rupiah)
	var discAmt int64
	discReason := strings.TrimSpace(req.DiscountReason)

	if req.SiblingDiscountAmt != nil && *req.SiblingDiscountAmt > 0 {
		discAmt = *req.SiblingDiscountAmt
		if discReason == "" {
			discReason = "Potongan Biaya PPDB"
		}
	} else {
		var sibID int
		if req.SiblingStudentID != nil && *req.SiblingStudentID > 0 {
			sibID = *req.SiblingStudentID
		} else if app.HasSiblingStudentID != nil && *app.HasSiblingStudentID > 0 {
			sibID = *app.HasSiblingStudentID
		} else if match, mErr := s.repo.FindActiveSiblingByPhones(ctx, tx, app.GuardianPhone, app.Phone); mErr == nil && match != nil {
			sibID = match.StudentID
		}

		if sibID > 0 {
			var sibName string
			if err := tx.QueryRowContext(ctx, `SELECT name FROM students WHERE id = ? AND COALESCE(status, 'active') = 'active'`, sibID).Scan(&sibName); err == nil {
				pct := s.resolveSiblingDiscountPct(ctx, tx)
				if req.SiblingDiscountPct != nil && *req.SiblingDiscountPct >= 0 && *req.SiblingDiscountPct <= 100 {
					pct = *req.SiblingDiscountPct
				}
				if pct > 0 {
					discAmt = (grossAmt * int64(pct)) / 100
					if discReason == "" {
						discReason = fmt.Sprintf("Diskon Saudara Kandung %d%% (%s)", pct, sibName)
					}
					_, _ = tx.ExecContext(ctx, `UPDATE ppdb_applicants SET has_sibling_student_id = COALESCE(has_sibling_student_id, ?) WHERE id = ?`, sibID, applicantID)
				}
			}
		}
	}
	if discAmt > grossAmt {
		discAmt = grossAmt
	}
	netAmt := grossAmt - discAmt

	dueDate, ok := parseDateInput(req.DueDate)
	if !ok {
		return ApplicantInvoiceDTO{}, fmt.Errorf("%w: format due_date harus YYYY-MM-DD", ErrValidation)
	}
	var dueArg any
	if dueDate != "" {
		dueArg = dueDate
	} else {
		dueArg = time.Now().AddDate(0, 0, 14).Format("2006-01-02")
	}

	invNo := fmt.Sprintf("TAG-PPDB-%s-%s", time.Now().Format("200601"), randomHexUpper(3))
	res, err := tx.ExecContext(ctx, `
		INSERT INTO student_invoices (
			invoice_no, student_id, ppdb_applicant_id, class_id, academic_year, fee_type_id,
			period, gross_amount, discount_amount, discount_reason, amount, paid_amount, status, due_date
		) VALUES (?, NULL, ?, 0, ?, ?, ?, ?, ?, ?, ?, 0, 'unpaid', ?)
	`, invNo, applicantID, academicYear, req.FeeTypeID, periodLabel, grossAmt, discAmt, discReason, netAmt, dueArg)
	if err != nil {
		return ApplicantInvoiceDTO{}, err
	}
	invID, _ := res.LastInsertId()

	invs, err := s.repo.ListInvoicesByApplicant(ctx, tx, applicantID)
	if err != nil {
		return ApplicantInvoiceDTO{}, err
	}
	for _, inv := range invs {
		if inv.ID == invID {
			return inv, nil
		}
	}
	return ApplicantInvoiceDTO{}, nil
}

// GenerateApplicantInvoice exposes idempotent PPDB invoice generation wrapped in a transaction.
func (s *Service) GenerateApplicantInvoice(ctx context.Context, actor iam.ActorContext, applicantID int, req GenerateInvoiceRequest) (ApplicantInvoiceDTO, error) {
	var created ApplicantInvoiceDTO
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		app, err := s.repo.GetApplicantByID(ctx, tx, applicantID)
		if err != nil {
			return err
		}
		created, err = s.generateApplicantInvoiceTx(ctx, tx, applicantID, app.AcademicYear, app.MajorID, req)
		if err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "GENERATE_INVOICE", "student_invoices", int(created.ID), nil, nil, created, "Terbitkan tagihan PPDB "+created.InvoiceNo)
	})
	return created, err
}

// AdvanceStage transitions PPDB stage, checks major quota on acceptance, creates offer letter, and triggers auto-billing.
func (s *Service) AdvanceStage(ctx context.Context, actor iam.ActorContext, applicantID int, req AdvanceStageRequest) (ApplicantDTO, error) {
	req.Stage = strings.TrimSpace(req.Stage)
	if !AllowedPPDBStages[req.Stage] {
		return ApplicantDTO{}, fmt.Errorf("%w: stage PPDB tidak valid", ErrValidation)
	}
	if req.Stage == StageEnrolled {
		return ApplicantDTO{}, fmt.Errorf("%w: gunakan proses Konversi Siswa untuk mengubah status menjadi enrolled", ErrValidation)
	}

	var generatedInv *ApplicantInvoiceDTO
	var offerNo string

	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		app, err := s.repo.GetApplicantByID(ctx, tx, applicantID)
		if err != nil {
			return err
		}
		if app.Stage == StageEnrolled || (app.ConvertedStudentID != nil && *app.ConvertedStudentID > 0) {
			return fmt.Errorf("%w: pendaftar sudah dikonversi menjadi siswa aktif", ErrConflict)
		}

		// Strict atomic quota enforcement when transitioning to accepted/paid_rereg
		if req.Stage == StageAccepted || req.Stage == StagePaidRereg {
			policy, pErr := s.repo.LockQuotaPolicyTx(ctx, tx, app.PeriodID, app.MajorID, app.WaveNumber)
			if pErr != nil {
				return pErr
			}
			if policy.Found {
				used, cErr := s.repo.CountAcceptedInQuota(ctx, tx, app.PeriodID, app.MajorID, app.WaveNumber, app.ID)
				if cErr != nil {
					return cErr
				}
				if used >= policy.Quota {
					return fmt.Errorf("%w: kuota jurusan %s gelombang %d sudah penuh (%d/%d)", ErrConflict, app.MajorName, app.WaveNumber, used, policy.Quota)
				}
			}

			offerNo = app.OfferLetterNo
			if offerNo == "" && (req.IssueOfferLetter == nil || *req.IssueOfferLetter) {
				yr := time.Now().Format("2006")
				if len(app.AcademicYear) >= 4 {
					yr = app.AcademicYear[:4]
				}
				offerNo = fmt.Sprintf("OL/%s/%s", yr, app.RegNumber)
			}

			if req.AutoBill == nil || *req.AutoBill {
				feeTypeID := req.FeeTypeID
				if feeTypeID <= 0 && policy.Found && policy.ReregistrationFeeType != nil {
					feeTypeID = *policy.ReregistrationFeeType
				}
				if feeTypeID > 0 {
					inv, invErr := s.generateApplicantInvoiceTx(ctx, tx, app.ID, app.AcademicYear, app.MajorID, GenerateInvoiceRequest{
						FeeTypeID:          feeTypeID,
						DueDate:            req.DueDate,
						SiblingStudentID:   req.SiblingStudentID,
						SiblingDiscountPct: req.SiblingDiscountPct,
						SiblingDiscountAmt: req.SiblingDiscountAmt,
					})
					if invErr != nil {
						return invErr
					}
					generatedInv = &inv
				}
			}
		}

		legacyStatus := legacyStatusForStage(req.Stage)
		testSched := strings.TrimSpace(req.TestSchedule)
		if testSched == "" {
			testSched = app.TestSchedule
		}
		var schedArg any
		if testSched != "" {
			schedArg = testSched
		}
		testScore := app.TestScore
		if req.TestScore != nil {
			testScore = *req.TestScore
		}
		if offerNo == "" {
			offerNo = app.OfferLetterNo
		}
		sibIDArg := nullableInt(app.HasSiblingStudentID)
		if req.SiblingStudentID != nil && *req.SiblingStudentID > 0 {
			sibIDArg = *req.SiblingStudentID
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE ppdb_applicants
			SET stage = ?, status = ?, test_schedule = ?, test_score = ?,
			    offer_letter_no = ?, has_sibling_student_id = ?
			WHERE id = ?
		`, req.Stage, legacyStatus, schedArg, testScore, offerNo, sibIDArg, applicantID); err != nil {
			return err
		}

		return s.recordAudit(ctx, tx, actor, "ADVANCE_STAGE", "ppdb_applicants", applicantID, nil,
			map[string]any{"stage": app.Stage, "status": app.Status},
			map[string]any{"stage": req.Stage, "status": legacyStatus, "offer_letter_no": offerNo},
			"Ubah tahap PPDB ke "+req.Stage)
	})
	if err != nil {
		return ApplicantDTO{}, err
	}

	detail, err := s.GetApplicantDetail(ctx, applicantID)
	if err != nil {
		return ApplicantDTO{}, err
	}

	if req.Stage == StageAccepted && (req.SendWA == nil || *req.SendWA) {
		targetPhone := detail.GuardianPhone
		if targetPhone == "" {
			targetPhone = detail.Phone
		}
		if targetPhone != "" {
			go s.sendAcceptanceWA(targetPhone, detail, generatedInv)
		}
	}

	return detail, nil
}

func (s *Service) sendAcceptanceWA(phone string, app ApplicantDTO, inv *ApplicantInvoiceDTO) {
	msg := fmt.Sprintf("Assalamu'alaikum Wr. Wb.\n\nSelamat! Calon siswa *%s* (%s) dinyatakan *DITERIMA* pada jurusan *%s* (%s).\nNomor Surat Diterima: *%s*",
		app.Name, app.RegNumber, app.MajorName, app.PeriodTitle, app.OfferLetterNo)
	if inv != nil {
		msg += fmt.Sprintf("\n\nRincian Tagihan Daftar Ulang (%s):\n• Total Tagihan: Rp %d", inv.InvoiceNo, inv.Amount)
		if inv.DiscountAmount > 0 {
			msg += fmt.Sprintf(" (Termasuk potongan Rp %d — %s)", inv.DiscountAmount, inv.DiscountReason)
		}
		msg += "\nSilakan lakukan pembayaran melalui kasir sekolah atau kanal resmi sekolah."
	}
	_ = service.NewWhatsAppService(s.db).Send(phone, msg, "ppdb")
}

// ConvertApplicantTx atomically converts an accepted/paid PPDB applicant into an active student
// complete with Buku Induk Dapodik (guardians, registrations, dapodik/welfare), enrollments,
// re-linked finance invoices/transactions, savings account, and conditional medical/cohort records.
func (s *Service) ConvertApplicantTx(ctx context.Context, actor iam.ActorContext, applicantID int, req ConvertApplicantRequest) (int, error) {
	if applicantID <= 0 || req.ClassID <= 0 {
		return 0, fmt.Errorf("%w: ID pendaftar dan class_id tujuan wajib diisi", ErrValidation)
	}

	var newStudentID int
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		app, err := s.repo.GetApplicantByID(ctx, tx, applicantID)
		if err != nil {
			return err
		}
		if app.ConvertedStudentID != nil && *app.ConvertedStudentID > 0 {
			return fmt.Errorf("%w: pendaftar sudah dikonversi menjadi siswa #%d", ErrConflict, *app.ConvertedStudentID)
		}
		if app.Stage != StageAccepted && app.Stage != StagePaidRereg && app.Status != "accepted" {
			return fmt.Errorf("%w: hanya pendaftar berstatus accepted/paid_rereg yang dapat dikonversi", ErrValidation)
		}

		var className string
		var classMajor sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT name, major_id FROM classes WHERE id = ?`, req.ClassID).Scan(&className, &classMajor); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("%w: kelas tujuan tidak ditemukan", ErrNotFound)
			}
			return err
		}

		majorID := app.MajorID
		if majorID <= 0 && classMajor.Valid {
			majorID = int(classMajor.Int64)
		}

		nis := strings.TrimSpace(req.NIS)
		if nis == "" {
			nis = strings.TrimSpace(app.NISN)
		}
		if nis == "" {
			nis = app.RegNumber
		}
		var dupNIS int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM students WHERE nis = ?`, nis).Scan(&dupNIS); err != nil {
			return err
		}
		if dupNIS > 0 {
			return fmt.Errorf("%w: NIS %s sudah terdaftar pada siswa lain", ErrConflict, nis)
		}

		ay := strings.TrimSpace(req.AcademicYear)
		sem := req.Semester
		if ay == "" {
			ay = strings.TrimSpace(app.AcademicYear)
		}
		if ay == "" {
			ay, sem = s.resolveActiveAcademicYear(ctx, tx)
		}
		if sem <= 0 {
			sem = 1
		}

		gender := strings.ToUpper(strings.TrimSpace(req.Gender))
		birthDate, ok := parseDateInput(req.BirthDate)
		if !ok {
			return fmt.Errorf("%w: format birth_date harus YYYY-MM-DD", ErrValidation)
		}
		var birthDateArg any
		if birthDate != "" {
			birthDateArg = birthDate
		}
		enrolledDate := strings.TrimSpace(req.EnrolledDate)
		if enrolledDate == "" {
			enrolledDate = time.Now().Format("2006-01-02")
		}

		parentPhone := strings.TrimSpace(app.GuardianPhone)
		if parentPhone == "" {
			parentPhone = strings.TrimSpace(app.Phone)
		}
		parentName := strings.TrimSpace(app.GuardianName)
		if parentName == "" {
			parentName = "Wali " + app.Name
		}

		var majorArg any
		if majorID > 0 {
			majorArg = majorID
		}

		res, err := tx.ExecContext(ctx, `
			INSERT INTO students (
				nis, nisn, nis_siswa, name, gender, birth_place, birth_date, birthday,
				parent_name, parent_phone, class_id, major_id, status
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'active')
		`,
			nis, app.NISN, app.NISN, app.Name, gender, strings.TrimSpace(req.BirthPlace),
			birthDateArg, birthDate, parentName, parentPhone, req.ClassID, majorArg,
		)
		if err != nil {
			return err
		}
		sid64, err := res.LastInsertId()
		if err != nil || sid64 <= 0 {
			return fmt.Errorf("gagal mendapatkan ID siswa baru")
		}
		newStudentID = int(sid64)

		insVerb := shared.DetectDialect(s.db).InsertIgnoreVerb()
		if _, err := tx.ExecContext(ctx, insVerb+` INTO student_enrollments (student_id, class_id, academic_year, semester, status) VALUES (?, ?, ?, ?, 'active')`,
			newStudentID, req.ClassID, ay, sem); err != nil {
			return err
		}

		// Buku Induk Dapodik: Guardians + sibling linking
		rel := "wali"
		guardianGender := "L"
		switch strings.ToLower(strings.TrimSpace(req.GuardianRelation)) {
		case "ayah", "ayah_kandung":
			rel = "ayah_kandung"
			guardianGender = "L"
		case "ibu", "ibu_kandung":
			rel = "ibu_kandung"
			guardianGender = "P"
		case "ayah_tiri":
			rel = "ayah_tiri"
			guardianGender = "L"
		case "ibu_tiri":
			rel = "ibu_tiri"
			guardianGender = "P"
		case "wali", "":
			rel = "wali"
			guardianGender = "L"
		}
		guardiansList := []students.GuardianLink{
			{
				NIK:              strings.TrimSpace(req.GuardianNIK),
				FullName:         parentName,
				Gender:           guardianGender,
				LifeStatus:       "Masih Hidup",
				SpecialNeeds:     "Tidak",
				Phone:            parentPhone,
				Relationship:     rel,
				IsPrimaryContact: true,
				IsBillingContact: true,
				HasCustody:       true,
				LivesWithStudent: true,
				IsPortalActive:   true,
			},
		}
		if app.HasSiblingStudentID != nil && *app.HasSiblingStudentID > 0 {
			if existingG, gErr := s.studRepo.ListGuardiansByStudentID(ctx, tx, *app.HasSiblingStudentID); gErr == nil && len(existingG) > 0 {
				for _, eg := range existingG {
					if eg.Phone != "" && eg.Phone == parentPhone {
						guardiansList[0].GuardianID = eg.GuardianID
						if eg.Gender == "L" || eg.Gender == "P" {
							guardiansList[0].Gender = eg.Gender
						}
						break
					}
				}
			}
		}
		if err := s.studRepo.ReplaceGuardians(ctx, tx, newStudentID, guardiansList); err != nil {
			return err
		}

		// Buku Induk Dapodik: Registration record
		pathway := strings.TrimSpace(req.EnrollmentPathway)
		if pathway == "" {
			pathway = fmt.Sprintf("PPDB Gelombang %d", app.WaveNumber)
		}
		if err := s.studRepo.UpsertRegistration(ctx, tx, students.StudentRegistration{
			StudentID:         newStudentID,
			RegistrationType:  "Siswa Baru",
			EnrollmentPathway: pathway,
			EnrolledDate:      enrolledDate,
			EntryAcademicYear: ay,
			EntryClassName:    className,
			FeederSchoolID:    app.FeederSchoolID,
			OriginSchoolName:  app.OriginSchool,
		}); err != nil {
			return err
		}

		if strings.TrimSpace(req.NoKK) != "" {
			if err := s.studRepo.UpsertDapodikProfile(ctx, tx, students.DapodikProfile{
				StudentID:          newStudentID,
				NoKK:               strings.TrimSpace(req.NoKK),
				Religion:           "Islam",
				Citizenship:        "WNI",
				SpecialNeeds:       "Tidak",
				DailyLanguage:      "Indonesia",
				ChildOrder:         1,
				SiblingsCount:      0,
				ResidenceType:      "Bersama Orang Tua",
				TransportationMode: "Kendaraan Pribadi",
			}); err != nil {
				return err
			}
		}

		// Detect KIP/PKH welfare program from explicit input or uploaded PPDB document
		hasKIPDoc := false
		var docKIPCnt int
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ppdb_documents WHERE applicant_id = ? AND doc_type = 'kip_pkh'`, applicantID).Scan(&docKIPCnt)
		if docKIPCnt > 0 {
			hasKIPDoc = true
		}
		if req.HasKIP || strings.TrimSpace(req.KIPNumber) != "" || hasKIPDoc {
			if err := s.studRepo.UpsertWelfareProgram(ctx, tx, students.WelfareProgram{
				StudentID: newStudentID,
				HasKIP:    req.HasKIP || strings.TrimSpace(req.KIPNumber) != "" || hasKIPDoc,
				KIPNumber: strings.TrimSpace(req.KIPNumber),
				KIPName:   app.Name,
			}); err != nil {
				return err
			}
		}

		// UU PDP data privacy consent record
		if s.repo.tableExists(ctx, tx, "data_privacy_consents") {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO data_privacy_consents (subject_type, subject_id, consent_type, is_granted, granted_by_name, source_channel)
				VALUES ('student', ?, 'ppdb_data_processing', 1, ?, 'ppdb')
			`, newStudentID, parentName); err != nil {
				return err
			}
		}

		// Re-link pre-conversion PPDB invoices & payment transactions to official student_id
		if _, err := tx.ExecContext(ctx, `
			UPDATE student_invoices
			SET student_id = ?, class_id = CASE WHEN class_id = 0 THEN ? ELSE class_id END
			WHERE ppdb_applicant_id = ? AND student_id IS NULL
		`, newStudentID, req.ClassID, applicantID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE payment_transactions
			SET student_id = ?
			WHERE ppdb_applicant_id = ? AND student_id IS NULL
		`, newStudentID, applicantID); err != nil {
			return err
		}

		// Open student savings account idempotently
		if (req.CreateSavingsAccount == nil || *req.CreateSavingsAccount) && s.repo.tableExists(ctx, tx, "student_savings_accounts") {
			if _, err := tx.ExecContext(ctx, insVerb+` INTO student_savings_accounts (student_id, balance) VALUES (?, 0)`, newStudentID); err != nil {
				return err
			}
		}

		// Optional recurring SPP sibling discount registration upon enrollment
		if req.RegisterSiblingDiscFee > 0 && req.RegisterSiblingDiscPct > 0 && req.RegisterSiblingDiscPct <= 100 && app.HasSiblingStudentID != nil && *app.HasSiblingStudentID > 0 {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO student_fee_discounts (student_id, fee_type_id, academic_year, discount_type, discount_value, reason, is_active)
				VALUES (?, ?, ?, 'percent', ?, ?, 1)
			`, newStudentID, req.RegisterSiblingDiscFee, ay, req.RegisterSiblingDiscPct, "Diskon Saudara Kandung (PPDB)"); err != nil {
				return err
			}
		}

		// Conditional Pastoral onboarding: copy medical allergies to student_medical_profiles if table exists
		if strings.TrimSpace(app.MedicalAllergies) != "" && s.repo.tableExists(ctx, tx, "student_medical_profiles") {
			if s.repo.dialect.IsMySQL() {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO student_medical_profiles (student_id, allergies, emergency_notes)
					VALUES (?, ?, 'Diimpor dari formulir PPDB')
					ON DUPLICATE KEY UPDATE
						allergies = CASE WHEN COALESCE(allergies, '') = '' THEN VALUES(allergies) ELSE allergies END,
						updated_at = CURRENT_TIMESTAMP
				`, newStudentID, app.MedicalAllergies); err != nil {
					return err
				}
			} else {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO student_medical_profiles (student_id, allergies, emergency_notes)
					VALUES (?, ?, 'Diimpor dari formulir PPDB')
					ON CONFLICT(student_id) DO UPDATE SET
						allergies = CASE WHEN COALESCE(allergies, '') = '' THEN excluded.allergies ELSE allergies END,
						updated_at = CURRENT_TIMESTAMP
				`, newStudentID, app.MedicalAllergies); err != nil {
					return err
				}
			}
		}

		// Conditional Cohort onboarding: register to KIP_PIP / requested custom_registers
		cohortCode := strings.TrimSpace(req.CohortCode)
		if cohortCode == "" && (req.HasKIP || hasKIPDoc) {
			cohortCode = "KIP_PIP"
		}
		if cohortCode != "" && s.repo.tableExists(ctx, tx, "custom_registers") && s.repo.tableExists(ctx, tx, "custom_register_members") {
			var regID int
			if tx.QueryRowContext(ctx, `SELECT id FROM custom_registers WHERE code = ? LIMIT 1`, cohortCode).Scan(&regID) == nil && regID > 0 {
				var ayID int
				_ = tx.QueryRowContext(ctx, `SELECT id FROM academic_years WHERE name = ? AND semester = ? ORDER BY is_active DESC, id DESC LIMIT 1`, ay, sem).Scan(&ayID)
				if ayID <= 0 {
					_ = tx.QueryRowContext(ctx, `SELECT id FROM academic_years WHERE name = ? ORDER BY is_active DESC, id DESC LIMIT 1`, ay).Scan(&ayID)
				}
				if ayID <= 0 {
					_ = tx.QueryRowContext(ctx, `SELECT id FROM academic_years ORDER BY is_active DESC, id DESC LIMIT 1`).Scan(&ayID)
				}
				if ayID > 0 {
					noteVal := "Auto-enroll PPDB " + app.RegNumber
					if s.repo.dialect.IsMySQL() {
						if _, err := tx.ExecContext(ctx, `
							INSERT INTO custom_register_members (register_id, student_id, academic_year_id, notes)
							VALUES (?, ?, ?, ?)
							ON DUPLICATE KEY UPDATE notes = VALUES(notes), added_at = CURRENT_TIMESTAMP
						`, regID, newStudentID, ayID, noteVal); err != nil {
							return err
						}
					} else {
						if _, err := tx.ExecContext(ctx, `
							INSERT INTO custom_register_members (register_id, student_id, academic_year_id, notes)
							VALUES (?, ?, ?, ?)
							ON CONFLICT(register_id, student_id, academic_year_id) DO UPDATE SET
								notes = excluded.notes,
								added_at = CURRENT_TIMESTAMP
						`, regID, newStudentID, ayID, noteVal); err != nil {
							return err
						}
					}
				}
			}
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE ppdb_applicants
			SET stage = 'enrolled', status = 'accepted', converted_student_id = ?
			WHERE id = ?
		`, newStudentID, applicantID); err != nil {
			return err
		}

		return s.recordAudit(ctx, tx, actor, "CONVERT_PPDB", "ppdb_applicants", applicantID, &newStudentID,
			map[string]any{"stage": app.Stage, "reg_number": app.RegNumber},
			map[string]any{"student_id": newStudentID, "nis": nis, "class_id": req.ClassID},
			fmt.Sprintf("Konversi PPDB %s menjadi siswa aktif #%d (%s)", app.RegNumber, newStudentID, nis))
	})
	return newStudentID, err
}

// GetOfferLetterViewData builds printable offer letter data for an accepted PPDB applicant.
func (s *Service) GetOfferLetterViewData(ctx context.Context, applicantID int) (OfferLetterViewData, error) {
	app, err := s.GetApplicantDetail(ctx, applicantID)
	if err != nil {
		return OfferLetterViewData{}, err
	}
	if app.Stage != StageAccepted && app.Stage != StagePaidRereg && app.Stage != StageEnrolled && app.Status != "accepted" {
		return OfferLetterViewData{}, fmt.Errorf("%w: surat diterima hanya tersedia untuk pendaftar berstatus accepted/paid_rereg/enrolled", ErrValidation)
	}

	var schoolName, schoolAddr, schoolPhone string
	if sp, spErr := s.iamRepo.GetSchoolProfile(ctx); spErr == nil {
		schoolName = sp.SchoolName
		schoolAddr = strings.TrimSpace(sp.AddressStreet)
		if sp.City != "" {
			if schoolAddr != "" {
				schoolAddr += ", " + sp.City
			} else {
				schoolAddr = sp.City
			}
		}
		schoolPhone = sp.Phone
	}
	if schoolName == "" {
		schoolName = "SMK NIBA"
	}

	var totalNet, totalDisc int64
	for _, inv := range app.Invoices {
		totalNet += inv.Amount
		totalDisc += inv.DiscountAmount
	}

	return OfferLetterViewData{
		Applicant:     app,
		SchoolName:    schoolName,
		SchoolAddress: schoolAddr,
		SchoolPhone:   schoolPhone,
		AcademicYear:  app.AcademicYear,
		IssuedDate:    time.Now().Format("02 January 2006"),
		TotalNet:      totalNet,
		TotalDiscount: totalDisc,
	}, nil
}

func sanitizeFileSegment(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

func stringsReaderBytes(data []byte) io.Reader {
	return &bytesReader{b: data}
}

type bytesReader struct {
	b   []byte
	off int
}

func (r *bytesReader) Read(p []byte) (int, error) {
	if r.off >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.off:])
	r.off += n
	return n, nil
}

var _ = json.Marshal
