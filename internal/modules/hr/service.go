package hr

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

// Service orchestrates HR, Rooms, Subject Departments, Leave Requests, and Cover Manager workflows.
type Service struct {
	db      *sql.DB
	repo    *Repository
	iamRepo *iam.Repository
	dialect shared.Dialect
}

// NewService constructs an HR Service.
func NewService(db *sql.DB) *Service {
	return &Service{
		db:      db,
		repo:    NewRepository(db),
		iamRepo: iam.NewRepository(db),
		dialect: shared.DetectDialect(db),
	}
}

func (s *Service) recordAudit(ctx context.Context, exec shared.SQLExecutor, actor iam.ActorContext, action, entityType string, entityID int, oldVal, newVal any, reason string) error {
	actorName := strings.TrimSpace(actor.FullName)
	if actorName == "" {
		actorName = strings.TrimSpace(actor.Username)
	}
	if actorName == "" {
		actorName = "system"
	}
	return s.iamRepo.RecordAuditLog(ctx, exec, iam.AuditLogInput{
		ActorType:  "user",
		ActorID:    actor.UserID,
		ActorName:  actorName,
		Action:     action,
		Module:     "hr",
		EntityType: entityType,
		EntityID:   entityID,
		OldValues:  oldVal,
		NewValues:  newVal,
		Reason:     reason,
		IPAddress:  actor.IPAddress,
		UserAgent:  actor.UserAgent,
	})
}

func validateOptionalDate(raw, fieldName string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if len(v) >= 10 {
		v = v[:10]
	}
	if _, err := time.Parse("2006-01-02", v); err != nil {
		return "", fmt.Errorf("format %s harus YYYY-MM-DD", fieldName)
	}
	return v, nil
}

func (s *Service) ListStaffHRDirectory(ctx context.Context) ([]StaffSummary, error) {
	return s.repo.ListStaffHRDirectory(ctx)
}

func (s *Service) GetStaffHRBundle(ctx context.Context, staffID int) (StaffHRBundle, error) {
	if staffID <= 0 {
		return StaffHRBundle{}, errors.New("ID staf tidak valid")
	}
	summary, err := s.repo.GetStaffSummary(ctx, s.db, staffID)
	if err != nil {
		return StaffHRBundle{}, err
	}
	profile, err := s.repo.GetStaffHRProfile(ctx, s.db, staffID)
	if err != nil {
		return StaffHRBundle{}, err
	}
	docs, err := s.repo.ListStaffDocuments(ctx, s.db, staffID)
	if err != nil {
		return StaffHRBundle{}, err
	}
	leavesPage, err := s.repo.ListLeaveRequests(ctx, "", staffID, shared.PageRequest{Limit: 20, Desc: true})
	if err != nil {
		return StaffHRBundle{}, err
	}
	return StaffHRBundle{
		Staff:        summary,
		Profile:      profile,
		Documents:    docs,
		Leaves:       leavesPage.Items,
		TeachingLoad: summary.AssignedWeeklyJP,
	}, nil
}

func (s *Service) UpsertStaffHRProfile(ctx context.Context, actor iam.ActorContext, staffID int, req StaffHRProfile) (StaffHRBundle, error) {
	if staffID <= 0 {
		return StaffHRBundle{}, errors.New("ID staf tidak valid")
	}
	var err error
	if req.BirthDate, err = validateOptionalDate(req.BirthDate, "tanggal lahir"); err != nil {
		return StaffHRBundle{}, err
	}
	if req.TMTPengangkatan, err = validateOptionalDate(req.TMTPengangkatan, "TMT pengangkatan"); err != nil {
		return StaffHRBundle{}, err
	}
	if req.JoinDate, err = validateOptionalDate(req.JoinDate, "tanggal bergabung"); err != nil {
		return StaffHRBundle{}, err
	}
	if req.ContractEndDate, err = validateOptionalDate(req.ContractEndDate, "tanggal akhir kontrak"); err != nil {
		return StaffHRBundle{}, err
	}
	if req.BaseTeachingHours < 0 {
		return StaffHRBundle{}, errors.New("wajib jam mengajar tidak boleh negatif")
	}

	req.StaffID = staffID
	req.NIK = strings.TrimSpace(req.NIK)
	req.NUPTK = strings.TrimSpace(req.NUPTK)
	req.NIYNIGK = strings.TrimSpace(req.NIYNIGK)
	req.NRG = strings.TrimSpace(req.NRG)
	req.NPWP = strings.TrimSpace(req.NPWP)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.BirthPlace = strings.TrimSpace(req.BirthPlace)
	req.Address = strings.TrimSpace(req.Address)
	req.PTKType = strings.TrimSpace(req.PTKType)
	if req.PTKType == "" {
		req.PTKType = "Guru Mapel"
	}
	req.EmploymentStatus = strings.TrimSpace(req.EmploymentStatus)
	if req.EmploymentStatus == "" {
		req.EmploymentStatus = "GTY"
	}
	req.JobTitle = strings.TrimSpace(req.JobTitle)
	req.Department = strings.TrimSpace(req.Department)
	req.LastEducation = strings.TrimSpace(req.LastEducation)
	req.MajorEducation = strings.TrimSpace(req.MajorEducation)
	req.BankName = strings.TrimSpace(req.BankName)
	req.BankAccountNo = strings.TrimSpace(req.BankAccountNo)
	req.EmergencyContactName = strings.TrimSpace(req.EmergencyContactName)
	req.EmergencyContactPhone = strings.TrimSpace(req.EmergencyContactPhone)

	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := s.repo.GetStaffSummary(ctx, tx, staffID); err != nil {
			return err
		}
		oldProf, _ := s.repo.GetStaffHRProfile(ctx, tx, staffID)
		if err := s.repo.UpsertStaffHRProfile(ctx, tx, req); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "staff_hr_profile", staffID, oldProf, req, "Pembaruan profil HR/GTK staf")
	})
	if err != nil {
		return StaffHRBundle{}, err
	}
	return s.GetStaffHRBundle(ctx, staffID)
}

func (s *Service) AddStaffDocument(ctx context.Context, actor iam.ActorContext, staffID int, req CreateStaffDocumentRequest) (StaffDocument, error) {
	if staffID <= 0 {
		return StaffDocument{}, errors.New("ID staf tidak valid")
	}
	req.DocType = strings.ToLower(strings.TrimSpace(req.DocType))
	req.Title = strings.TrimSpace(req.Title)
	req.DocNumber = strings.TrimSpace(req.DocNumber)
	req.FileURL = strings.TrimSpace(req.FileURL)
	req.FileKey = strings.TrimSpace(req.FileKey)

	if req.DocType == "" {
		req.DocType = "sk_pengangkatan"
	}
	if req.Title == "" {
		return StaffDocument{}, errors.New("judul dokumen wajib diisi")
	}
	var err error
	if req.IssueDate, err = validateOptionalDate(req.IssueDate, "tanggal terbit"); err != nil {
		return StaffDocument{}, err
	}
	if req.ExpiryDate, err = validateOptionalDate(req.ExpiryDate, "tanggal kadaluarsa"); err != nil {
		return StaffDocument{}, err
	}

	var docID int
	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := s.repo.GetStaffSummary(ctx, tx, staffID); err != nil {
			return err
		}
		id, err := s.repo.InsertStaffDocument(ctx, tx, staffID, req)
		if err != nil {
			return err
		}
		docID = id
		return s.recordAudit(ctx, tx, actor, "CREATE", "staff_document", docID, nil, req, "Penambahan dokumen HR staf")
	})
	if err != nil {
		return StaffDocument{}, err
	}
	return StaffDocument{
		ID:         docID,
		StaffID:    staffID,
		DocType:    req.DocType,
		Title:      req.Title,
		DocNumber:  req.DocNumber,
		IssueDate:  req.IssueDate,
		ExpiryDate: req.ExpiryDate,
		FileURL:    req.FileURL,
		FileKey:    req.FileKey,
	}, nil
}

func (s *Service) UpdateStaffDocument(ctx context.Context, actor iam.ActorContext, staffID, docID int, req CreateStaffDocumentRequest) (StaffDocument, error) {
	if staffID <= 0 || docID <= 0 {
		return StaffDocument{}, errors.New("ID staf atau dokumen tidak valid")
	}
	req.DocType = strings.ToLower(strings.TrimSpace(req.DocType))
	req.Title = strings.TrimSpace(req.Title)
	req.DocNumber = strings.TrimSpace(req.DocNumber)
	req.FileURL = strings.TrimSpace(req.FileURL)
	req.FileKey = strings.TrimSpace(req.FileKey)
	if req.DocType == "" {
		req.DocType = "sk_pengangkatan"
	}
	if req.Title == "" {
		return StaffDocument{}, errors.New("judul dokumen wajib diisi")
	}
	var err error
	if req.IssueDate, err = validateOptionalDate(req.IssueDate, "tanggal terbit"); err != nil {
		return StaffDocument{}, err
	}
	if req.ExpiryDate, err = validateOptionalDate(req.ExpiryDate, "tanggal kadaluarsa"); err != nil {
		return StaffDocument{}, err
	}
	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		aff, err := s.repo.UpdateStaffDocument(ctx, tx, staffID, docID, req)
		if err != nil {
			return err
		}
		if aff == 0 {
			return ErrNotFound
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "staff_document", docID, nil, req, "Pembaruan dokumen HR staf")
	})
	if err != nil {
		return StaffDocument{}, err
	}
	return StaffDocument{
		ID:         docID,
		StaffID:    staffID,
		DocType:    req.DocType,
		Title:      req.Title,
		DocNumber:  req.DocNumber,
		IssueDate:  req.IssueDate,
		ExpiryDate: req.ExpiryDate,
		FileURL:    req.FileURL,
		FileKey:    req.FileKey,
	}, nil
}

func (s *Service) DeleteStaffDocument(ctx context.Context, actor iam.ActorContext, staffID, docID int) error {
	if staffID <= 0 || docID <= 0 {
		return errors.New("ID staf atau dokumen tidak valid")
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		aff, err := s.repo.DeleteStaffDocument(ctx, tx, staffID, docID)
		if err != nil {
			return err
		}
		if aff == 0 {
			return ErrNotFound
		}
		return s.recordAudit(ctx, tx, actor, "DELETE", "staff_document", docID, map[string]int{"staff_id": staffID}, nil, "Penghapusan dokumen HR staf")
	})
}

func (s *Service) ListLeaveRequests(ctx context.Context, status string, staffID int, page shared.PageRequest) (shared.PageResponse[LeaveRequestDTO], error) {
	return s.repo.ListLeaveRequests(ctx, status, staffID, page)
}

func (s *Service) CreateLeaveRequest(ctx context.Context, actor iam.ActorContext, actorType string, req CreateLeaveRequest) (LeaveRequestDTO, error) {
	if req.StaffID <= 0 {
		return LeaveRequestDTO{}, errors.New("staf/guru wajib dipilih")
	}
	req.LeaveType = strings.ToLower(strings.TrimSpace(req.LeaveType))
	switch req.LeaveType {
	case "sakit", "izin", "dinas_luar", "cuti", "pelatihan":
	default:
		return LeaveRequestDTO{}, errors.New("jenis izin harus salah satu dari: sakit, izin, dinas_luar, cuti, pelatihan")
	}
	req.StartDate = strings.TrimSpace(req.StartDate)
	req.EndDate = strings.TrimSpace(req.EndDate)
	if req.EndDate == "" {
		req.EndDate = req.StartDate
	}
	sd, err1 := time.Parse("2006-01-02", req.StartDate)
	ed, err2 := time.Parse("2006-01-02", req.EndDate)
	if err1 != nil || err2 != nil {
		return LeaveRequestDTO{}, errors.New("tanggal mulai dan selesai harus berformat YYYY-MM-DD")
	}
	if ed.Before(sd) {
		return LeaveRequestDTO{}, errors.New("tanggal selesai tidak boleh lebih awal dari tanggal mulai")
	}
	if ed.Sub(sd).Hours()/24 > 60 {
		return LeaveRequestDTO{}, errors.New("rentang pengajuan izin maksimal 60 hari per pengajuan")
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		return LeaveRequestDTO{}, errors.New("alasan izin/cuti wajib diisi")
	}
	req.AttachmentURL = strings.TrimSpace(req.AttachmentURL)

	var created LeaveRequestDTO
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := s.repo.GetStaffSummary(ctx, tx, req.StaffID); err != nil {
			return err
		}
		leaveID, err := s.repo.InsertLeaveRequest(ctx, tx, req)
		if err != nil {
			return err
		}
		created, err = s.repo.GetLeaveRequestByID(ctx, tx, leaveID)
		if err != nil {
			return err
		}
		aType := actorType
		if aType == "" {
			aType = "user"
		}
		aName := strings.TrimSpace(actor.FullName)
		if aName == "" {
			aName = strings.TrimSpace(actor.Username)
		}
		return s.iamRepo.RecordAuditLog(ctx, tx, iam.AuditLogInput{
			ActorType:  aType,
			ActorID:    actor.UserID,
			ActorName:  aName,
			Action:     "CREATE",
			Module:     "hr",
			EntityType: "staff_leave_request",
			EntityID:   int(leaveID),
			NewValues:  created,
			Reason:     "Pengajuan cuti/izin staf",
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
	})
	return created, err
}

func (s *Service) DetectAffectedSlotsForRange(ctx context.Context, staffID int, startDate, endDate string) ([]AffectedSlotDTO, error) {
	sd, err1 := time.Parse("2006-01-02", strings.TrimSpace(startDate))
	ed, err2 := time.Parse("2006-01-02", strings.TrimSpace(endDate))
	if err1 != nil || err2 != nil || ed.Before(sd) {
		return nil, errors.New("rentang tanggal tidak valid")
	}
	if ed.Sub(sd).Hours()/24 > 60 {
		return nil, errors.New("rentang deteksi maksimal 60 hari")
	}

	daySet := make(map[int]struct{})
	days := make([]int, 0, 7)
	for cur := sd; !cur.After(ed); cur = cur.AddDate(0, 0, 1) {
		wd := IsoWeekday(cur)
		if _, ok := daySet[wd]; !ok {
			daySet[wd] = struct{}{}
			days = append(days, wd)
		}
	}

	weeklySlots, err := s.repo.ListTimetableSlotsByStaffAndDays(ctx, s.db, staffID, days)
	if err != nil {
		return nil, err
	}
	byDay := make(map[int][]AffectedSlotDTO)
	for _, sl := range weeklySlots {
		byDay[sl.DayOfWeek] = append(byDay[sl.DayOfWeek], sl)
	}

	existingCovers, err := s.repo.ListCoverAssignments(ctx, startDate, endDate, "", staffID)
	if err != nil {
		return nil, err
	}
	existingMap := make(map[string]AffectedSlotDTO, len(existingCovers))
	for _, c := range existingCovers {
		existingMap[fmt.Sprintf("%s#%d", c.CoverDate, c.TimetableID)] = c
	}

	result := make([]AffectedSlotDTO, 0)
	for cur := sd; !cur.After(ed); cur = cur.AddDate(0, 0, 1) {
		dStr := cur.Format("2006-01-02")
		wd := IsoWeekday(cur)
		for _, sl := range byDay[wd] {
			key := fmt.Sprintf("%s#%d", dStr, sl.TimetableID)
			if ex, ok := existingMap[key]; ok {
				result = append(result, ex)
				continue
			}
			sl.CoverDate = dStr
			result = append(result, sl)
		}
	}
	return result, nil
}

func leaveStatusLabel(leaveType string) string {
	switch strings.ToLower(strings.TrimSpace(leaveType)) {
	case "sakit":
		return "Sakit"
	case "dinas_luar", "pelatihan":
		return "Dinas Luar"
	default:
		return "Izin"
	}
}

// ApproveLeaveRequest approves a leave request atomically, generates needed cover slots, and syncs attendance_logs.
func (s *Service) ApproveLeaveRequest(ctx context.Context, actor iam.ActorContext, leaveID int64) (LeaveRequestDTO, []AffectedSlotDTO, error) {
	if leaveID <= 0 {
		return LeaveRequestDTO{}, nil, errors.New("ID pengajuan izin tidak valid")
	}

	var updated LeaveRequestDTO
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		cur, err := s.repo.GetLeaveRequestByID(ctx, tx, leaveID)
		if err != nil {
			return err
		}
		if cur.Status != "pending" {
			return fmt.Errorf("pengajuan izin sudah berstatus %s", cur.Status)
		}

		var appBy any
		if actor.UserID > 0 {
			appBy = actor.UserID
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE staff_leave_requests
			SET status = 'approved', approved_by_user_id = ?, approved_at = CURRENT_TIMESTAMP
			WHERE id = ?
		`, appBy, leaveID); err != nil {
			return err
		}

		sd, err1 := time.Parse("2006-01-02", cur.StartDate)
		ed, err2 := time.Parse("2006-01-02", cur.EndDate)
		if err1 != nil || err2 != nil {
			return errors.New("tanggal izin pada record tidak valid")
		}

		daySet := make(map[int]struct{})
		days := make([]int, 0, 7)
		for d := sd; !d.After(ed); d = d.AddDate(0, 0, 1) {
			wd := IsoWeekday(d)
			if _, ok := daySet[wd]; !ok {
				daySet[wd] = struct{}{}
				days = append(days, wd)
			}
		}

		weeklySlots, err := s.repo.ListTimetableSlotsByStaffAndDays(ctx, tx, cur.StaffID, days)
		if err != nil {
			return err
		}
		byDay := make(map[int][]AffectedSlotDTO)
		for _, sl := range weeklySlots {
			byDay[sl.DayOfWeek] = append(byDay[sl.DayOfWeek], sl)
		}

		var staffRFID, staffName string
		_ = tx.QueryRowContext(ctx, `SELECT COALESCE(rfid_uid, ''), COALESCE(name, '') FROM staff WHERE id = ?`, cur.StaffID).Scan(&staffRFID, &staffName)
		attStatus := leaveStatusLabel(cur.LeaveType)

		ins := s.dialect.InsertIgnoreVerb()
		for d := sd; !d.After(ed); d = d.AddDate(0, 0, 1) {
			dStr := d.Format("2006-01-02")
			wd := IsoWeekday(d)
			for _, sl := range byDay[wd] {
				if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
					%s INTO teacher_cover_assignments (
						cover_date, timetable_id, absent_staff_id, staff_leave_id, status, instruction_note
					) VALUES (?, ?, ?, ?, 'needed', ?)
				`, ins), dStr, sl.TimetableID, cur.StaffID, leaveID, cur.Reason); err != nil {
					return err
				}
			}

			// Sync into attendance_logs if no entry exists for this staff on dStr
			var attCount int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM attendance_logs WHERE staff_id = ? AND date = ?`, cur.StaffID, dStr).Scan(&attCount); err == nil && attCount == 0 {
				_, _ = tx.ExecContext(ctx, `
					INSERT INTO attendance_logs (staff_id, leave_request_id, rfid_uid, user_name, user_type, status, timestamp, date, method, note)
					VALUES (?, ?, ?, ?, 'Staff', ?, ?, ?, 'HR-LEAVE', ?)
				`, cur.StaffID, leaveID, staffRFID, staffName, attStatus, dStr+" 07:00:00", dStr, cur.Reason)
			}
		}

		updated, err = s.repo.GetLeaveRequestByID(ctx, tx, leaveID)
		if err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "staff_leave_request", int(leaveID), cur, updated, "Persetujuan izin staf & deteksi otomatis jadwal Cover Manager")
	})
	if err != nil {
		return LeaveRequestDTO{}, nil, err
	}

	covers, _ := s.repo.ListCoverAssignments(ctx, updated.StartDate, updated.EndDate, "", updated.StaffID)
	updated.AffectedSlots = len(covers)
	for _, c := range covers {
		if c.Status == "assigned" || c.Status == "completed" {
			updated.CoveredSlots++
		}
	}
	return updated, covers, nil
}

func (s *Service) RejectLeaveRequest(ctx context.Context, actor iam.ActorContext, leaveID int64) (LeaveRequestDTO, error) {
	if leaveID <= 0 {
		return LeaveRequestDTO{}, errors.New("ID pengajuan izin tidak valid")
	}
	var updated LeaveRequestDTO
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		cur, err := s.repo.GetLeaveRequestByID(ctx, tx, leaveID)
		if err != nil {
			return err
		}
		if cur.Status != "pending" {
			return fmt.Errorf("pengajuan izin sudah berstatus %s", cur.Status)
		}
		var appBy any
		if actor.UserID > 0 {
			appBy = actor.UserID
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE staff_leave_requests
			SET status = 'rejected', approved_by_user_id = ?, approved_at = CURRENT_TIMESTAMP
			WHERE id = ?
		`, appBy, leaveID); err != nil {
			return err
		}
		updated, err = s.repo.GetLeaveRequestByID(ctx, tx, leaveID)
		if err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "staff_leave_request", int(leaveID), cur, updated, "Penolakan pengajuan izin staf")
	})
	return updated, err
}

func (s *Service) ListCoverAssignments(ctx context.Context, startDate, endDate, status string, staffID int) ([]AffectedSlotDTO, error) {
	return s.repo.ListCoverAssignments(ctx, strings.TrimSpace(startDate), strings.TrimSpace(endDate), strings.TrimSpace(status), staffID)
}

func (s *Service) FindAvailableCoverCandidates(ctx context.Context, coverID int, coverDate string, timetableID int) ([]CoverCandidateDTO, error) {
	if coverID > 0 {
		castType := s.repo.charCastType()
		var d string
		var ttID int
		err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT COALESCE(CAST(cover_date AS %s), ''), timetable_id
			FROM teacher_cover_assignments WHERE id = ?
		`, castType), coverID).Scan(&d, &ttID)
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		coverDate = normalizeDateOut(d)
		timetableID = ttID
	}
	if coverDate == "" || timetableID <= 0 {
		return nil, errors.New("cover_date dan timetable_id wajib diisi")
	}
	return s.repo.FindAvailableCoverCandidates(ctx, coverDate, timetableID)
}

// AssignCoverTeacher validates candidate availability and assigns a substitute teacher atomically.
func (s *Service) AssignCoverTeacher(ctx context.Context, actor iam.ActorContext, req AssignCoverRequest) (AffectedSlotDTO, error) {
	if req.SubstituteStaffID <= 0 {
		return AffectedSlotDTO{}, errors.New("guru pengganti wajib dipilih")
	}
	req.CoverDate = strings.TrimSpace(req.CoverDate)
	req.InstructionNote = strings.TrimSpace(req.InstructionNote)

	var assignedID int
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		coverID := req.CoverID
		coverDate := req.CoverDate
		timetableID := req.TimetableID
		staffLeaveID := req.StaffLeaveID

		if coverID > 0 {
			castType := s.repo.charCastType()
			var existingLeave sql.NullInt64
			err := tx.QueryRowContext(ctx, fmt.Sprintf(`
				SELECT COALESCE(CAST(cover_date AS %s), ''), timetable_id, staff_leave_id
				FROM teacher_cover_assignments WHERE id = ?
			`, castType), coverID).Scan(&coverDate, &timetableID, &existingLeave)
			if err == sql.ErrNoRows {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			coverDate = normalizeDateOut(coverDate)
			if staffLeaveID == nil && existingLeave.Valid {
				v := int(existingLeave.Int64)
				staffLeaveID = &v
			}
		} else {
			if _, err := time.Parse("2006-01-02", coverDate); err != nil || timetableID <= 0 {
				return errors.New("cover_date (YYYY-MM-DD) dan timetable_id wajib diisi")
			}
		}

		meta, err := s.repo.GetTimetableTargetMeta(ctx, tx, timetableID)
		if err != nil {
			return err
		}

		if err := s.repo.CheckSubstituteAvailability(ctx, tx, req.SubstituteStaffID, coverDate, meta); err != nil {
			return fmt.Errorf("%w: %s", ErrConflict, err.Error())
		}

		var assignedBy any
		if actor.UserID > 0 {
			assignedBy = actor.UserID
		}

		if coverID == 0 {
			var existingID int
			err := tx.QueryRowContext(ctx, `SELECT id FROM teacher_cover_assignments WHERE cover_date = ? AND timetable_id = ?`, coverDate, timetableID).Scan(&existingID)
			if err == nil {
				coverID = existingID
			} else if err != sql.ErrNoRows {
				return err
			}
		}

		if coverID > 0 {
			if _, err := tx.ExecContext(ctx, `
				UPDATE teacher_cover_assignments
				SET substitute_staff_id = ?, status = 'assigned',
				    instruction_note = CASE WHEN ? != '' THEN ? ELSE instruction_note END,
				    assigned_by_user_id = ?, notified_at = CURRENT_TIMESTAMP
				WHERE id = ?
			`, req.SubstituteStaffID, req.InstructionNote, req.InstructionNote, assignedBy, coverID); err != nil {
				return err
			}
			assignedID = coverID
		} else {
			res, err := tx.ExecContext(ctx, `
				INSERT INTO teacher_cover_assignments (
					cover_date, timetable_id, absent_staff_id, substitute_staff_id, staff_leave_id,
					status, instruction_note, assigned_by_user_id, notified_at
				) VALUES (?, ?, ?, ?, ?, 'assigned', ?, ?, CURRENT_TIMESTAMP)
			`, coverDate, timetableID, meta.AbsentStaffID, req.SubstituteStaffID, nullableIntPtr(staffLeaveID), req.InstructionNote, assignedBy)
			if err != nil {
				return err
			}
			id64, _ := res.LastInsertId()
			assignedID = int(id64)
		}

		// Notify substitute teacher in Portal Guru if notifications table exists
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO notifications (recipient_type, recipient_id, title, message, notif_type, ref_id)
			VALUES ('teacher', ?, ?, ?, 'cover_assignment', ?)
		`,
			req.SubstituteStaffID,
			"Penugasan Guru Pengganti (Inval)",
			fmt.Sprintf("Anda ditugaskan menggantikan kelas %s (%s) pada %s pukul %s-%s.", meta.ClassName, meta.SubjectName, coverDate, meta.StartTime, meta.EndTime),
			meta.AssignmentID,
		)

		return s.recordAudit(ctx, tx, actor, "UPDATE", "teacher_cover_assignment", assignedID, nil, map[string]any{
			"cover_date":          coverDate,
			"timetable_id":        timetableID,
			"substitute_staff_id": req.SubstituteStaffID,
			"status":              "assigned",
		}, "Penugasan guru pengganti (Cover Manager)")
	})
	if err != nil {
		return AffectedSlotDTO{}, err
	}

	items, err := s.repo.ListCoverAssignments(ctx, "", "", "", req.SubstituteStaffID)
	if err == nil {
		for _, it := range items {
			if it.CoverID == assignedID {
				return it, nil
			}
		}
	}
	return AffectedSlotDTO{CoverID: assignedID, Status: "assigned"}, nil
}

func (s *Service) UpdateCoverStatus(ctx context.Context, actor iam.ActorContext, coverID int, req UpdateCoverStatusRequest) error {
	if coverID <= 0 {
		return errors.New("ID penugasan cover tidak valid")
	}
	req.Status = strings.ToLower(strings.TrimSpace(req.Status))
	switch req.Status {
	case "needed", "assigned", "completed", "cancelled":
	default:
		return errors.New("status cover tidak valid")
	}

	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM teacher_cover_assignments WHERE id = ?`, coverID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}

		if req.Status == "needed" || req.Status == "cancelled" {
			if _, err := tx.ExecContext(ctx, `
				UPDATE teacher_cover_assignments
				SET status = ?, substitute_staff_id = NULL,
				    instruction_note = CASE WHEN ? != '' THEN ? ELSE instruction_note END
				WHERE id = ?
			`, req.Status, strings.TrimSpace(req.InstructionNote), strings.TrimSpace(req.InstructionNote), coverID); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `
				UPDATE teacher_cover_assignments
				SET status = ?,
				    instruction_note = CASE WHEN ? != '' THEN ? ELSE instruction_note END
				WHERE id = ?
			`, req.Status, strings.TrimSpace(req.InstructionNote), strings.TrimSpace(req.InstructionNote), coverID); err != nil {
				return err
			}
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "teacher_cover_assignment", coverID, nil, req, "Pembaruan status penugasan cover")
	})
}

func (s *Service) ListDepartments(ctx context.Context) ([]SubjectDepartment, error) {
	return s.repo.ListDepartments(ctx)
}

func (s *Service) CreateDepartment(ctx context.Context, actor iam.ActorContext, req UpsertDepartmentRequest) (SubjectDepartment, error) {
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || req.Name == "" {
		return SubjectDepartment{}, errors.New("kode dan nama rumpun mata pelajaran wajib diisi")
	}
	var id int
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		newID, err := s.repo.CreateDepartment(ctx, tx, req)
		if err != nil {
			return err
		}
		id = newID
		return s.recordAudit(ctx, tx, actor, "CREATE", "subject_department", id, nil, req, "Penambahan rumpun mata pelajaran")
	})
	if err != nil {
		return SubjectDepartment{}, err
	}
	return SubjectDepartment{ID: id, Code: req.Code, Name: req.Name, HeadStaffID: req.HeadStaffID}, nil
}

func (s *Service) UpdateDepartment(ctx context.Context, actor iam.ActorContext, id int, req UpsertDepartmentRequest) error {
	if id <= 0 {
		return errors.New("ID rumpun tidak valid")
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || req.Name == "" {
		return errors.New("kode dan nama rumpun mata pelajaran wajib diisi")
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		aff, err := s.repo.UpdateDepartment(ctx, tx, id, req)
		if err != nil {
			return err
		}
		if aff == 0 {
			return ErrNotFound
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "subject_department", id, nil, req, "Pembaruan rumpun mata pelajaran")
	})
}

func (s *Service) ListRooms(ctx context.Context) ([]RoomDTO, error) {
	return s.repo.ListRooms(ctx)
}

func (s *Service) CreateRoom(ctx context.Context, actor iam.ActorContext, req UpsertRoomRequest) (RoomDTO, error) {
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	req.RoomType = strings.ToLower(strings.TrimSpace(req.RoomType))
	if req.RoomType == "" {
		req.RoomType = "classroom"
	}
	if req.Capacity <= 0 {
		req.Capacity = 36
	}
	if req.Code == "" || req.Name == "" {
		return RoomDTO{}, errors.New("kode dan nama ruangan wajib diisi")
	}

	var id int
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		newID, err := s.repo.CreateRoom(ctx, tx, req)
		if err != nil {
			return err
		}
		id = newID
		return s.recordAudit(ctx, tx, actor, "CREATE", "room", id, nil, req, "Penambahan master ruangan")
	})
	if err != nil {
		return RoomDTO{}, err
	}
	return RoomDTO{
		ID:              id,
		Code:            req.Code,
		Name:            req.Name,
		RoomType:        req.RoomType,
		Capacity:        req.Capacity,
		AssetLocationID: req.AssetLocationID,
		IsSchedulable:   req.IsSchedulable,
		IsActive:        req.IsActive,
	}, nil
}

func (s *Service) UpdateRoom(ctx context.Context, actor iam.ActorContext, id int, req UpsertRoomRequest) error {
	if id <= 0 {
		return errors.New("ID ruangan tidak valid")
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	req.RoomType = strings.ToLower(strings.TrimSpace(req.RoomType))
	if req.RoomType == "" {
		req.RoomType = "classroom"
	}
	if req.Capacity <= 0 {
		req.Capacity = 36
	}
	if req.Code == "" || req.Name == "" {
		return errors.New("kode dan nama ruangan wajib diisi")
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		aff, err := s.repo.UpdateRoom(ctx, tx, id, req)
		if err != nil {
			return err
		}
		if aff == 0 {
			return ErrNotFound
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "room", id, nil, req, "Pembaruan master ruangan")
	})
}

// RecordTeacherCoverActionAudit logs temporary substitute actions from Portal Guru to unified_audit_logs.
func RecordTeacherCoverActionAudit(ctx context.Context, db *sql.DB, staffID int, staffName, action, entityType string, entityID int, acc AssignmentAccess, ip, ua string) {
	if db == nil || !acc.IsCover {
		return
	}
	if staffName == "" {
		staffName = fmt.Sprintf("staff#%d", staffID)
	}
	reason := fmt.Sprintf("Aksi guru pengganti (inval cover#%d tanggal %s menggantikan %s)", acc.CoverID, acc.CoverDate, acc.AbsentStaffName)
	_ = iam.NewRepository(db).RecordAuditLog(ctx, db, iam.AuditLogInput{
		ActorType:  "teacher",
		ActorID:    staffID,
		ActorName:  staffName,
		Action:     action,
		Module:     "academic",
		EntityType: entityType,
		EntityID:   entityID,
		Reason:     reason,
		IPAddress:  ip,
		UserAgent:  ua,
	})
}
