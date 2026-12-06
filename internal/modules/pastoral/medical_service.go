package pastoral

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/internal/service"
)

var (
	validBloodTypes = map[string]bool{"": true, "A": true, "B": true, "AB": true, "O": true}
	validRhesus     = map[string]bool{"": true, "+": true, "-": true}
	validUKSOutcomes = map[string]bool{
		"returned_to_class": true,
		"rest_at_uks":       true,
		"sent_home":         true,
		"hospital_referral": true,
	}
	validExemptionScopes = map[string]bool{
		"pjok":            true,
		"praktik_bengkel": true,
		"upacara":         true,
		"all_physical":    true,
	}
)

func (s *Service) ListMedicalProfiles(ctx context.Context, actor iam.ActorContext, search string, page shared.PageRequest) (shared.PageResponse[MedicalProfileDTO], error) {
	res, err := s.repo.ListMedicalProfiles(ctx, search, page)
	if err != nil {
		return shared.PageResponse[MedicalProfileDTO]{}, err
	}
	if actor.UserID > 0 {
		_ = s.recordAudit(ctx, s.db, actor, "VIEW_SENSITIVE", "medical", "student_medical_profile_list", 0, nil, nil,
			map[string]any{"count": len(res.Items)}, "Membuka daftar rekam medis UKS")
	}
	return res, nil
}

func (s *Service) GetMedicalProfile(ctx context.Context, actor iam.ActorContext, studentID int) (MedicalProfileDTO, error) {
	if studentID <= 0 {
		return MedicalProfileDTO{}, fmt.Errorf("%w: ID siswa tidak valid", ErrValidation)
	}
	prof, err := s.repo.GetMedicalProfile(ctx, s.db, studentID)
	if err != nil {
		return MedicalProfileDTO{}, err
	}
	if actor.UserID > 0 {
		sid := studentID
		_ = s.recordAudit(ctx, s.db, actor, "VIEW_SENSITIVE", "medical", "student_medical_profile", studentID, &sid, nil, nil,
			fmt.Sprintf("Membuka rekam medis UKS siswa #%d", studentID))
	}
	return prof, nil
}

func (s *Service) UpsertMedicalProfile(ctx context.Context, actor iam.ActorContext, studentID int, req UpsertMedicalProfileRequest) (MedicalProfileDTO, error) {
	if studentID <= 0 {
		return MedicalProfileDTO{}, fmt.Errorf("%w: ID siswa tidak valid", ErrValidation)
	}
	req.BloodType = strings.ToUpper(strings.TrimSpace(req.BloodType))
	if !validBloodTypes[req.BloodType] {
		return MedicalProfileDTO{}, fmt.Errorf("%w: golongan darah harus A, B, AB, O, atau kosong", ErrValidation)
	}
	req.Rhesus = strings.TrimSpace(req.Rhesus)
	if !validRhesus[req.Rhesus] {
		return MedicalProfileDTO{}, fmt.Errorf("%w: rhesus harus +, -, atau kosong", ErrValidation)
	}
	req.Allergies = strings.TrimSpace(req.Allergies)
	req.ChronicConditions = strings.TrimSpace(req.ChronicConditions)
	req.ImmunizationNotes = strings.TrimSpace(req.ImmunizationNotes)
	req.EmergencyNotes = strings.TrimSpace(req.EmergencyNotes)

	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		oldProf, err := s.repo.GetMedicalProfile(ctx, tx, studentID)
		if err != nil {
			return err
		}
		if err := s.repo.UpsertMedicalProfile(ctx, tx, studentID, req); err != nil {
			return err
		}
		sid := studentID
		return s.recordAudit(ctx, tx, actor, "UPDATE", "medical", "student_medical_profile", studentID, &sid, oldProf, req,
			fmt.Sprintf("Memperbarui profil medis UKS siswa #%d", studentID))
	})
	if err != nil {
		return MedicalProfileDTO{}, err
	}
	return s.repo.GetMedicalProfile(ctx, s.db, studentID)
}

func (s *Service) ListUKSVisits(ctx context.Context, actor iam.ActorContext, studentID int, startDate, endDate, outcome string, page shared.PageRequest) (shared.PageResponse[UKSVisitLogDTO], error) {
	var startTS, endTS string
	if strings.TrimSpace(startDate) != "" || strings.TrimSpace(endDate) != "" {
		sd := strings.TrimSpace(startDate)
		ed := strings.TrimSpace(endDate)
		if sd == "" {
			sd = ed
		}
		if ed == "" {
			ed = sd
		}
		var err error
		startTS, endTS, err = shared.DateRangeStrings(sd, ed)
		if err != nil {
			return shared.PageResponse[UKSVisitLogDTO]{}, fmt.Errorf("%w: %v", ErrValidation, err)
		}
	}
	outcome = strings.ToLower(strings.TrimSpace(outcome))
	if outcome != "" && !validUKSOutcomes[outcome] {
		return shared.PageResponse[UKSVisitLogDTO]{}, fmt.Errorf("%w: outcome UKS tidak valid", ErrValidation)
	}

	res, err := s.repo.ListUKSVisits(ctx, studentID, startTS, endTS, outcome, page)
	if err != nil {
		return shared.PageResponse[UKSVisitLogDTO]{}, err
	}
	if actor.UserID > 0 {
		var sid *int
		if studentID > 0 {
			sid = &studentID
		}
		_ = s.recordAudit(ctx, s.db, actor, "VIEW_SENSITIVE", "medical", "uks_visit_log", 0, sid, nil,
			map[string]any{"count": len(res.Items)}, "Membuka log kunjungan UKS")
	}
	return res, nil
}

func (s *Service) CreateUKSVisit(ctx context.Context, actor iam.ActorContext, req CreateUKSVisitRequest) (UKSVisitLogDTO, error) {
	if req.StudentID <= 0 {
		return UKSVisitLogDTO{}, fmt.Errorf("%w: siswa wajib dipilih", ErrValidation)
	}
	req.Complaints = strings.TrimSpace(req.Complaints)
	if req.Complaints == "" {
		return UKSVisitLogDTO{}, fmt.Errorf("%w: keluhan siswa wajib diisi", ErrValidation)
	}
	req.VitalSigns = strings.TrimSpace(req.VitalSigns)
	req.TreatmentGiven = strings.TrimSpace(req.TreatmentGiven)
	req.Outcome = strings.ToLower(strings.TrimSpace(req.Outcome))
	if req.Outcome == "" {
		req.Outcome = "returned_to_class"
	}
	if !validUKSOutcomes[req.Outcome] {
		return UKSVisitLogDTO{}, fmt.Errorf("%w: tindak lanjut UKS tidak valid", ErrValidation)
	}

	var studentName, parentPhone string
	var visitID int
	notifiedFlag := false

	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		studentName, parentPhone, err = s.repo.GetStudentParentPhone(ctx, tx, req.StudentID)
		if err != nil {
			return err
		}

		// Mark notified if requested and phone is available; actual WA HTTP dispatch executes after commit.
		if req.NotifyParent && parentPhone != "" {
			notifiedFlag = true
		}

		visitID, err = s.repo.InsertUKSVisit(ctx, tx, req, notifiedFlag, actor.UserID)
		if err != nil {
			return err
		}
		sid := req.StudentID
		return s.recordAudit(ctx, tx, actor, "CREATE", "medical", "uks_visit_log", visitID, &sid, nil, map[string]any{
			"outcome":         req.Outcome,
			"notified_parent": notifiedFlag,
		}, fmt.Sprintf("Mencatat kunjungan UKS untuk %s (%s)", studentName, req.Outcome))
	})
	if err != nil {
		return UKSVisitLogDTO{}, err
	}

	if notifiedFlag && s.repo.hasAttendanceSettingsTable(ctx) {
		msg := fmt.Sprintf("*Info UKS Sekolah*\nAnanda *%s* sedang ditangani di UKS.\nKeluhan: %s\nStatus: %s",
			studentName, req.Complaints, req.Outcome)
		_ = service.NewWhatsAppService(s.db).Send(parentPhone, msg, "individual")
	}

	return UKSVisitLogDTO{
		ID:              visitID,
		StudentID:       req.StudentID,
		StudentName:     studentName,
		VisitedAt:       time.Now().Format("2006-01-02 15:04:05"),
		Complaints:      req.Complaints,
		VitalSigns:      req.VitalSigns,
		TreatmentGiven:  req.TreatmentGiven,
		Outcome:         req.Outcome,
		NotifiedParent:  notifiedFlag,
		HandledByUserID: actor.UserID,
		HandledByName:   s.resolveActorName(actor),
	}, nil
}

func (s *Service) ListActivityExemptions(ctx context.Context, studentID int, scope string, activeOnly bool, activeOnDate string, page shared.PageRequest) (shared.PageResponse[ActivityExemptionDTO], error) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope != "" && !validExemptionScopes[scope] {
		return shared.PageResponse[ActivityExemptionDTO]{}, fmt.Errorf("%w: scope dispensasi tidak valid", ErrValidation)
	}
	if activeOnDate = strings.TrimSpace(activeOnDate); activeOnDate != "" {
		if _, err := time.Parse("2006-01-02", activeOnDate); err != nil {
			return shared.PageResponse[ActivityExemptionDTO]{}, fmt.Errorf("%w: format tanggal filter harus YYYY-MM-DD", ErrValidation)
		}
	}
	return s.repo.ListActivityExemptions(ctx, studentID, scope, activeOnly, activeOnDate, page)
}

func (s *Service) CreateActivityExemption(ctx context.Context, actor iam.ActorContext, req CreateExemptionRequest) (ActivityExemptionDTO, error) {
	if req.StudentID <= 0 {
		return ActivityExemptionDTO{}, fmt.Errorf("%w: siswa wajib dipilih", ErrValidation)
	}
	req.ExemptionScope = strings.ToLower(strings.TrimSpace(req.ExemptionScope))
	if !validExemptionScopes[req.ExemptionScope] {
		return ActivityExemptionDTO{}, fmt.Errorf("%w: scope dispensasi harus pjok, praktik_bengkel, upacara, atau all_physical", ErrValidation)
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		return ActivityExemptionDTO{}, fmt.Errorf("%w: alasan dispensasi wajib diisi", ErrValidation)
	}
	req.MedicalNoteURL = strings.TrimSpace(req.MedicalNoteURL)

	sd, err := time.Parse("2006-01-02", strings.TrimSpace(req.StartDate))
	if err != nil {
		return ActivityExemptionDTO{}, fmt.Errorf("%w: format start_date harus YYYY-MM-DD", ErrValidation)
	}
	ed, err := time.Parse("2006-01-02", strings.TrimSpace(req.EndDate))
	if err != nil {
		return ActivityExemptionDTO{}, fmt.Errorf("%w: format end_date harus YYYY-MM-DD", ErrValidation)
	}
	if ed.Before(sd) {
		return ActivityExemptionDTO{}, fmt.Errorf("%w: tanggal berakhir tidak boleh sebelum tanggal mulai", ErrValidation)
	}
	req.StartDate = sd.Format("2006-01-02")
	req.EndDate = ed.Format("2006-01-02")

	var exID int
	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		ok, err := s.repo.StudentExists(ctx, tx, req.StudentID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		exID, err = s.repo.InsertActivityExemption(ctx, tx, req, actor.UserID)
		if err != nil {
			return err
		}
		sid := req.StudentID
		return s.recordAudit(ctx, tx, actor, "CREATE", "medical", "student_activity_exemption", exID, &sid, nil, req,
			fmt.Sprintf("Menerbitkan dispensasi %s (%s s/d %s)", req.ExemptionScope, req.StartDate, req.EndDate))
	})
	if err != nil {
		return ActivityExemptionDTO{}, err
	}

	return ActivityExemptionDTO{
		ID:             exID,
		StudentID:      req.StudentID,
		ExemptionScope: req.ExemptionScope,
		StartDate:      req.StartDate,
		EndDate:        req.EndDate,
		Reason:         req.Reason,
		MedicalNoteURL: req.MedicalNoteURL,
		IssuedByUserID: actor.UserID,
		IssuedByName:   s.resolveActorName(actor),
		IsActive:       true,
		CreatedAt:      time.Now().Format("2006-01-02 15:04:05"),
	}, nil
}

func (s *Service) ToggleActivityExemption(ctx context.Context, actor iam.ActorContext, exemptionID int, isActive bool) error {
	if exemptionID <= 0 {
		return fmt.Errorf("%w: ID dispensasi tidak valid", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		studentID, err := s.repo.SetActivityExemptionActive(ctx, tx, exemptionID, isActive)
		if err != nil {
			return err
		}
		sid := studentID
		return s.recordAudit(ctx, tx, actor, "UPDATE", "medical", "student_activity_exemption", exemptionID, &sid, nil,
			map[string]any{"is_active": isActive}, fmt.Sprintf("Mengubah status dispensasi #%d menjadi active=%v", exemptionID, isActive))
	})
}
