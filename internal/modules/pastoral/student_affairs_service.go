package pastoral

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

var (
	validEkskulAttendanceStatus = map[string]bool{"H": true, "S": true, "I": true, "A": true}
	validDisciplinaryTypes      = map[string]bool{
		"sp1":        true,
		"sp2":        true,
		"sp3":        true,
		"suspension": true,
		"expulsion":  true,
		"withdrawal": true,
	}
)

func (s *Service) ListExtracurricularsWithQuota(ctx context.Context, academicYearID int) ([]ExtracurricularDTO, error) {
	if academicYearID <= 0 {
		id, err := s.repo.GetActiveAcademicYearID(ctx, s.db)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		academicYearID = id
	}
	return s.repo.ListExtracurricularsWithQuota(ctx, academicYearID)
}

func (s *Service) UpdateExtracurricularQuota(ctx context.Context, actor iam.ActorContext, ekskulID int, req UpdateExtracurricularQuotaRequest) error {
	if ekskulID <= 0 {
		return fmt.Errorf("%w: ID ekstrakurikuler tidak valid", ErrValidation)
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return fmt.Errorf("%w: nama ekstrakurikuler wajib diisi", ErrValidation)
	}
	if req.MaxQuota < 0 {
		return fmt.Errorf("%w: kuota maksimal tidak boleh negatif", ErrValidation)
	}
	req.Category = strings.TrimSpace(req.Category)
	if req.Category == "" {
		req.Category = "umum"
	}
	req.ScheduleInfo = strings.TrimSpace(req.ScheduleInfo)
	req.Description = strings.TrimSpace(req.Description)

	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if req.CoachStaffID != nil && *req.CoachStaffID > 0 {
			ok, err := s.repo.StaffExists(ctx, tx, *req.CoachStaffID)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("%w: pembina staf tidak ditemukan", ErrValidation)
			}
		}
		if err := s.repo.UpdateExtracurricularQuota(ctx, tx, ekskulID, req); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "pastoral", "extracurricular", ekskulID, nil, nil, req,
			fmt.Sprintf("Memperbarui kuota/info ekstrakurikuler %s (max_quota=%d)", req.Name, req.MaxQuota))
	})
}

func isSQLiteLockErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "SQLITE_BUSY") || strings.Contains(msg, "DATABASE IS LOCKED")
}

// EnrollExtracurricular atomically registers a student into an extracurricular while enforcing max_quota (anti-overbooking).
func (s *Service) EnrollExtracurricular(ctx context.Context, actor iam.ActorContext, req EnrollExtracurricularRequest) (ExtracurricularEnrollmentDTO, error) {
	if req.ExtracurricularID <= 0 || req.StudentID <= 0 {
		return ExtracurricularEnrollmentDTO{}, fmt.Errorf("%w: ekstrakurikuler dan siswa wajib dipilih", ErrValidation)
	}

	ayID := req.AcademicYearID
	if ayID <= 0 {
		var err error
		ayID, err = s.repo.GetActiveAcademicYearID(ctx, s.db)
		if err != nil {
			return ExtracurricularEnrollmentDTO{}, fmt.Errorf("%w: tahun ajaran aktif tidak ditemukan", ErrValidation)
		}
	}

	var enrollmentID int
	var ekskulName string

	// Retry up to 5 times on transient SQLite lock contention during concurrent quota checks.
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		lastErr = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
			maxQuota, isActive, name, err := s.repo.LockAndReadExtracurricularQuota(ctx, tx, req.ExtracurricularID)
			if err != nil {
				return err
			}
			if !isActive {
				return fmt.Errorf("%w: ekstrakurikuler sedang nonaktif", ErrValidation)
			}
			ekskulName = name

			stuOK, err := s.repo.StudentExists(ctx, tx, req.StudentID)
			if err != nil {
				return err
			}
			if !stuOK {
				return ErrNotFound
			}
			ayOK, err := s.repo.AcademicYearExists(ctx, tx, ayID)
			if err != nil {
				return err
			}
			if !ayOK {
				return ErrNotFound
			}

			existingID, existingStatus, found, err := s.repo.GetEnrollmentStatusTx(ctx, tx, req.ExtracurricularID, req.StudentID, ayID)
			if err != nil {
				return err
			}
			if found && existingStatus == "active" {
				return fmt.Errorf("%w: siswa sudah terdaftar aktif di %s", ErrConflict, name)
			}

			if maxQuota > 0 {
				currentCount, err := s.repo.CountActiveExtracurricularEnrollments(ctx, tx, req.ExtracurricularID, ayID)
				if err != nil {
					return err
				}
				if currentCount >= maxQuota {
					return fmt.Errorf("%w: kuota %s penuh (%d/%d)", ErrQuotaFull, name, currentCount, maxQuota)
				}
			}

			if found {
				if err := s.repo.ReactivateExtracurricularEnrollment(ctx, tx, existingID); err != nil {
					return err
				}
				enrollmentID = existingID
			} else {
				id, err := s.repo.InsertExtracurricularEnrollment(ctx, tx, req.ExtracurricularID, req.StudentID, ayID)
				if err != nil {
					return err
				}
				enrollmentID = id
			}

			sid := req.StudentID
			return s.recordAudit(ctx, tx, actor, "CREATE", "pastoral", "extracurricular_enrollment", enrollmentID, &sid, nil, map[string]any{
				"extracurricular_id": req.ExtracurricularID,
				"academic_year_id":   ayID,
			}, fmt.Sprintf("Mendaftarkan siswa #%d ke ekstrakurikuler %s", req.StudentID, name))
		})

		if lastErr == nil || !isSQLiteLockErr(lastErr) {
			break
		}
		time.Sleep(time.Duration(10*(attempt+1)) * time.Millisecond)
	}
	if lastErr != nil {
		return ExtracurricularEnrollmentDTO{}, lastErr
	}

	return ExtracurricularEnrollmentDTO{
		ID:                enrollmentID,
		ExtracurricularID: req.ExtracurricularID,
		Extracurricular:   ekskulName,
		StudentID:         req.StudentID,
		AcademicYearID:    ayID,
		Status:            "active",
		EnrolledAt:        time.Now().Format("2006-01-02 15:04:05"),
	}, nil
}

func (s *Service) WithdrawExtracurricular(ctx context.Context, actor iam.ActorContext, enrollmentID int) error {
	if enrollmentID <= 0 {
		return fmt.Errorf("%w: ID pendaftaran tidak valid", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		studentID, ekskulID, err := s.repo.WithdrawExtracurricularEnrollment(ctx, tx, enrollmentID)
		if err != nil {
			return err
		}
		sid := studentID
		return s.recordAudit(ctx, tx, actor, "UPDATE", "pastoral", "extracurricular_enrollment", enrollmentID, &sid, nil,
			map[string]any{"status": "withdrawn", "extracurricular_id": ekskulID},
			fmt.Sprintf("Mengundurkan siswa #%d dari ekskul #%d", studentID, ekskulID))
	})
}

func (s *Service) ListExtracurricularEnrollments(ctx context.Context, ekskulID, studentID, ayID int, status string, page shared.PageRequest) (shared.PageResponse[ExtracurricularEnrollmentDTO], error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "" && status != "active" && status != "withdrawn" {
		return shared.PageResponse[ExtracurricularEnrollmentDTO]{}, fmt.Errorf("%w: status harus active atau withdrawn", ErrValidation)
	}
	return s.repo.ListExtracurricularEnrollments(ctx, ekskulID, studentID, ayID, status, page)
}

func (s *Service) SaveExtracurricularAttendance(ctx context.Context, actor iam.ActorContext, req SaveExtracurricularAttendanceRequest) (int, error) {
	if req.ExtracurricularID <= 0 {
		return 0, fmt.Errorf("%w: ekstrakurikuler wajib dipilih", ErrValidation)
	}
	sd, err := time.Parse("2006-01-02", strings.TrimSpace(req.SessionDate))
	if err != nil {
		return 0, fmt.Errorf("%w: format session_date harus YYYY-MM-DD", ErrValidation)
	}
	sessionDate := sd.Format("2006-01-02")
	if len(req.Items) == 0 {
		return 0, fmt.Errorf("%w: daftar presensi siswa tidak boleh kosong", ErrValidation)
	}

	cleaned := make([]ExtracurricularAttendanceItem, 0, len(req.Items))
	for _, it := range req.Items {
		if it.StudentID <= 0 {
			return 0, fmt.Errorf("%w: student_id presensi tidak valid", ErrValidation)
		}
		st := strings.ToUpper(strings.TrimSpace(it.Status))
		if st == "" {
			st = "H"
		}
		if !validEkskulAttendanceStatus[st] {
			return 0, fmt.Errorf("%w: status presensi ekskul harus H, S, I, atau A", ErrValidation)
		}
		cleaned = append(cleaned, ExtracurricularAttendanceItem{
			StudentID: it.StudentID,
			Status:    st,
			Notes:     strings.TrimSpace(it.Notes),
		})
	}

	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		for _, it := range cleaned {
			if err := s.repo.UpsertExtracurricularAttendance(ctx, tx, req.ExtracurricularID, sessionDate, it, req.MarkedByStaffID); err != nil {
				return err
			}
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "pastoral", "extracurricular_attendance", req.ExtracurricularID, nil, nil,
			map[string]any{"session_date": sessionDate, "count": len(cleaned)},
			fmt.Sprintf("Menyimpan presensi ekskul #%d tanggal %s (%d siswa)", req.ExtracurricularID, sessionDate, len(cleaned)))
	})
	if err != nil {
		return 0, err
	}
	return len(cleaned), nil
}

func (s *Service) ListExtracurricularAttendances(ctx context.Context, ekskulID int, sessionDate, startDate, endDate string, page shared.PageRequest) (shared.PageResponse[ExtracurricularAttendanceDTO], error) {
	if sessionDate = strings.TrimSpace(sessionDate); sessionDate != "" {
		if _, err := time.Parse("2006-01-02", sessionDate); err != nil {
			return shared.PageResponse[ExtracurricularAttendanceDTO]{}, fmt.Errorf("%w: format session_date harus YYYY-MM-DD", ErrValidation)
		}
	}
	if strings.TrimSpace(startDate) != "" || strings.TrimSpace(endDate) != "" {
		if _, _, err := shared.DateRangeStrings(startDate, endDate); err != nil {
			return shared.PageResponse[ExtracurricularAttendanceDTO]{}, fmt.Errorf("%w: %v", ErrValidation, err)
		}
	}
	return s.repo.ListExtracurricularAttendances(ctx, ekskulID, sessionDate, strings.TrimSpace(startDate), strings.TrimSpace(endDate), page)
}

// --- Custom Registers (Kohort Khusus) ---

func (s *Service) ListCustomRegisters(ctx context.Context, academicYearID int) ([]CustomRegisterDTO, error) {
	if academicYearID <= 0 {
		if id, err := s.repo.GetActiveAcademicYearID(ctx, s.db); err == nil {
			academicYearID = id
		}
	}
	return s.repo.ListCustomRegisters(ctx, academicYearID)
}

func (s *Service) SaveCustomRegister(ctx context.Context, actor iam.ActorContext, id int, req SaveCustomRegisterRequest) (int, error) {
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	req.Category = strings.ToLower(strings.TrimSpace(req.Category))
	req.Description = strings.TrimSpace(req.Description)
	if req.Code == "" || req.Name == "" {
		return 0, fmt.Errorf("%w: kode dan nama kohort wajib diisi", ErrValidation)
	}
	if req.Category == "" {
		req.Category = "general"
	}

	var savedID int
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if id <= 0 {
			newID, err := s.repo.InsertCustomRegister(ctx, tx, req)
			if err != nil {
				return err
			}
			savedID = newID
			return s.recordAudit(ctx, tx, actor, "CREATE", "pastoral", "custom_register", savedID, nil, nil, req,
				fmt.Sprintf("Membuat kohort khusus %s (%s)", req.Code, req.Name))
		}
		if err := s.repo.UpdateCustomRegister(ctx, tx, id, req); err != nil {
			return err
		}
		savedID = id
		return s.recordAudit(ctx, tx, actor, "UPDATE", "pastoral", "custom_register", id, nil, nil, req,
			fmt.Sprintf("Memperbarui kohort khusus %s", req.Code))
	})
	return savedID, err
}

func (s *Service) ListCustomRegisterMembers(ctx context.Context, registerID, ayID int) ([]CustomRegisterMemberDTO, error) {
	if ayID <= 0 {
		if id, err := s.repo.GetActiveAcademicYearID(ctx, s.db); err == nil {
			ayID = id
		}
	}
	return s.repo.ListCustomRegisterMembers(ctx, registerID, ayID)
}

func (s *Service) AddCustomRegisterMember(ctx context.Context, actor iam.ActorContext, registerID int, req AddRegisterMemberRequest) error {
	if registerID <= 0 || req.StudentID <= 0 {
		return fmt.Errorf("%w: register dan siswa wajib dipilih", ErrValidation)
	}
	ayID := req.AcademicYearID
	if ayID <= 0 {
		var err error
		ayID, err = s.repo.GetActiveAcademicYearID(ctx, s.db)
		if err != nil {
			return fmt.Errorf("%w: tahun ajaran aktif tidak ditemukan", ErrValidation)
		}
	}
	req.Notes = strings.TrimSpace(req.Notes)

	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		regOK, err := s.repo.CustomRegisterExists(ctx, tx, registerID)
		if err != nil {
			return err
		}
		if !regOK {
			return ErrNotFound
		}
		stuOK, err := s.repo.StudentExists(ctx, tx, req.StudentID)
		if err != nil {
			return err
		}
		if !stuOK {
			return ErrNotFound
		}
		if err := s.repo.UpsertCustomRegisterMember(ctx, tx, registerID, req.StudentID, ayID, req.Notes); err != nil {
			return err
		}
		sid := req.StudentID
		return s.recordAudit(ctx, tx, actor, "CREATE", "pastoral", "custom_register_member", registerID, &sid, nil, map[string]any{
			"register_id":      registerID,
			"academic_year_id": ayID,
		}, fmt.Sprintf("Menambahkan siswa #%d ke kohort #%d", req.StudentID, registerID))
	})
}

func (s *Service) RemoveCustomRegisterMember(ctx context.Context, actor iam.ActorContext, registerID, studentID, ayID int) error {
	if registerID <= 0 || studentID <= 0 {
		return fmt.Errorf("%w: register dan siswa wajib dipilih", ErrValidation)
	}
	if ayID <= 0 {
		var err error
		ayID, err = s.repo.GetActiveAcademicYearID(ctx, s.db)
		if err != nil {
			return fmt.Errorf("%w: tahun ajaran aktif tidak ditemukan", ErrValidation)
		}
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.repo.DeleteCustomRegisterMember(ctx, tx, registerID, studentID, ayID); err != nil {
			return err
		}
		sid := studentID
		return s.recordAudit(ctx, tx, actor, "DELETE", "pastoral", "custom_register_member", registerID, &sid, nil, nil,
			fmt.Sprintf("Mengeluarkan siswa #%d dari kohort #%d", studentID, registerID))
	})
}

// --- Disciplinary Actions (SP1/SP2/SP3/Suspension) ---

func (s *Service) ListDisciplinaryActions(ctx context.Context, studentID int, actionType, startDate, endDate string, page shared.PageRequest) (shared.PageResponse[DisciplinaryActionDTO], error) {
	actionType = strings.ToLower(strings.TrimSpace(actionType))
	if actionType != "" && !validDisciplinaryTypes[actionType] {
		return shared.PageResponse[DisciplinaryActionDTO]{}, fmt.Errorf("%w: jenis sanksi tidak valid", ErrValidation)
	}
	if strings.TrimSpace(startDate) != "" || strings.TrimSpace(endDate) != "" {
		if _, _, err := shared.DateRangeStrings(startDate, endDate); err != nil {
			return shared.PageResponse[DisciplinaryActionDTO]{}, fmt.Errorf("%w: %v", ErrValidation, err)
		}
	}
	return s.repo.ListDisciplinaryActions(ctx, studentID, actionType, strings.TrimSpace(startDate), strings.TrimSpace(endDate), page)
}

func (s *Service) CreateDisciplinaryAction(ctx context.Context, actor iam.ActorContext, req CreateDisciplinaryActionRequest) (DisciplinaryActionDTO, error) {
	if req.StudentID <= 0 {
		return DisciplinaryActionDTO{}, fmt.Errorf("%w: siswa wajib dipilih", ErrValidation)
	}
	req.ActionType = strings.ToLower(strings.TrimSpace(req.ActionType))
	if !validDisciplinaryTypes[req.ActionType] {
		return DisciplinaryActionDTO{}, fmt.Errorf("%w: jenis sanksi harus sp1, sp2, sp3, suspension, expulsion, atau withdrawal", ErrValidation)
	}
	req.LetterNumber = strings.TrimSpace(req.LetterNumber)
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		return DisciplinaryActionDTO{}, fmt.Errorf("%w: alasan/pertimbangan sanksi wajib diisi", ErrValidation)
	}
	req.AttachmentURL = strings.TrimSpace(req.AttachmentURL)
	req.EvidenceURL = strings.TrimSpace(req.EvidenceURL)
	req.DocumentURL = strings.TrimSpace(req.DocumentURL)
	if req.DocumentURL == "" {
		req.DocumentURL = req.AttachmentURL
	}
	if req.AttachmentURL == "" {
		req.AttachmentURL = req.DocumentURL
	}

	sd, err := time.Parse("2006-01-02", strings.TrimSpace(req.StartDate))
	if err != nil {
		return DisciplinaryActionDTO{}, fmt.Errorf("%w: format start_date harus YYYY-MM-DD", ErrValidation)
	}
	req.StartDate = sd.Format("2006-01-02")
	if edRaw := strings.TrimSpace(req.EndDate); edRaw != "" {
		ed, err := time.Parse("2006-01-02", edRaw)
		if err != nil {
			return DisciplinaryActionDTO{}, fmt.Errorf("%w: format end_date harus YYYY-MM-DD", ErrValidation)
		}
		if ed.Before(sd) {
			return DisciplinaryActionDTO{}, fmt.Errorf("%w: tanggal berakhir tidak boleh sebelum tanggal mulai", ErrValidation)
		}
		req.EndDate = ed.Format("2006-01-02")
	} else {
		req.EndDate = ""
	}

	var id int
	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		ok, err := s.repo.StudentExists(ctx, tx, req.StudentID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		id, err = s.repo.InsertDisciplinaryAction(ctx, tx, req, actor.UserID)
		if err != nil {
			return err
		}
		sid := req.StudentID
		return s.recordAudit(ctx, tx, actor, "CREATE", "pastoral", "student_disciplinary_action", id, &sid, nil, req,
			fmt.Sprintf("Menerbitkan sanksi formal %s (%s) untuk siswa #%d", strings.ToUpper(req.ActionType), req.LetterNumber, req.StudentID))
	})
	if err != nil {
		return DisciplinaryActionDTO{}, err
	}

	return DisciplinaryActionDTO{
		ID:                 id,
		StudentID:          req.StudentID,
		ActionType:         req.ActionType,
		LetterNumber:       req.LetterNumber,
		StartDate:          req.StartDate,
		EndDate:            req.EndDate,
		Reason:             req.Reason,
		AttachmentURL:      req.AttachmentURL,
		EvidenceURL:        req.EvidenceURL,
		DocumentURL:        req.DocumentURL,
		ParentAcknowledged: req.ParentAcknowledged,
		IssuedByUserID:     actor.UserID,
		IssuedByName:       s.resolveActorName(actor),
		CreatedAt:          time.Now().Format("2006-01-02 15:04:05"),
	}, nil
}

func (s *Service) UpdateDisciplinaryAction(ctx context.Context, actor iam.ActorContext, actionID int, req CreateDisciplinaryActionRequest) (DisciplinaryActionDTO, error) {
	if actionID <= 0 {
		return DisciplinaryActionDTO{}, fmt.Errorf("%w: ID sanksi tidak valid", ErrValidation)
	}
	if req.StudentID <= 0 {
		return DisciplinaryActionDTO{}, fmt.Errorf("%w: siswa wajib dipilih", ErrValidation)
	}
	req.ActionType = strings.ToLower(strings.TrimSpace(req.ActionType))
	if !validDisciplinaryTypes[req.ActionType] {
		return DisciplinaryActionDTO{}, fmt.Errorf("%w: jenis sanksi harus sp1, sp2, sp3, suspension, expulsion, atau withdrawal", ErrValidation)
	}
	req.LetterNumber = strings.TrimSpace(req.LetterNumber)
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		return DisciplinaryActionDTO{}, fmt.Errorf("%w: alasan/pertimbangan sanksi wajib diisi", ErrValidation)
	}
	req.AttachmentURL = strings.TrimSpace(req.AttachmentURL)
	req.EvidenceURL = strings.TrimSpace(req.EvidenceURL)
	req.DocumentURL = strings.TrimSpace(req.DocumentURL)
	if req.DocumentURL == "" {
		req.DocumentURL = req.AttachmentURL
	}
	if req.AttachmentURL == "" {
		req.AttachmentURL = req.DocumentURL
	}
	sd, err := time.Parse("2006-01-02", strings.TrimSpace(req.StartDate))
	if err != nil {
		return DisciplinaryActionDTO{}, fmt.Errorf("%w: format start_date harus YYYY-MM-DD", ErrValidation)
	}
	req.StartDate = sd.Format("2006-01-02")
	if edRaw := strings.TrimSpace(req.EndDate); edRaw != "" {
		ed, err := time.Parse("2006-01-02", edRaw)
		if err != nil {
			return DisciplinaryActionDTO{}, fmt.Errorf("%w: format end_date harus YYYY-MM-DD", ErrValidation)
		}
		if ed.Before(sd) {
			return DisciplinaryActionDTO{}, fmt.Errorf("%w: tanggal berakhir tidak boleh sebelum tanggal mulai", ErrValidation)
		}
		req.EndDate = ed.Format("2006-01-02")
	} else {
		req.EndDate = ""
	}

	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		sid, err := s.repo.UpdateDisciplinaryAction(ctx, tx, actionID, req)
		if err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "pastoral", "student_disciplinary_action", actionID, &sid, nil, req,
			fmt.Sprintf("Memperbarui sanksi formal #%d (%s)", actionID, strings.ToUpper(req.ActionType)))
	})
	if err != nil {
		return DisciplinaryActionDTO{}, err
	}
	return DisciplinaryActionDTO{
		ID:                 actionID,
		StudentID:          req.StudentID,
		ActionType:         req.ActionType,
		LetterNumber:       req.LetterNumber,
		StartDate:          req.StartDate,
		EndDate:            req.EndDate,
		Reason:             req.Reason,
		AttachmentURL:      req.AttachmentURL,
		EvidenceURL:        req.EvidenceURL,
		DocumentURL:        req.DocumentURL,
		ParentAcknowledged: req.ParentAcknowledged,
	}, nil
}

func (s *Service) DeleteDisciplinaryAction(ctx context.Context, actor iam.ActorContext, actionID int) error {
	if actionID <= 0 {
		return fmt.Errorf("%w: ID sanksi tidak valid", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		sid, err := s.repo.DeleteDisciplinaryAction(ctx, tx, actionID)
		if err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "DELETE", "pastoral", "student_disciplinary_action", actionID, &sid, nil, nil,
			fmt.Sprintf("Menghapus sanksi formal #%d", actionID))
	})
}

func (s *Service) AcknowledgeDisciplinaryAction(ctx context.Context, actor iam.ActorContext, actionID int, acknowledged bool) error {
	if actionID <= 0 {
		return fmt.Errorf("%w: ID sanksi tidak valid", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		studentID, err := s.repo.UpdateDisciplinaryAcknowledged(ctx, tx, actionID, acknowledged)
		if err != nil {
			return err
		}
		sid := studentID
		return s.recordAudit(ctx, tx, actor, "UPDATE", "pastoral", "student_disciplinary_action", actionID, &sid, nil,
			map[string]any{"parent_acknowledged": acknowledged},
			fmt.Sprintf("Memperbarui konfirmasi orang tua sanksi #%d = %v", actionID, acknowledged))
	})
}
