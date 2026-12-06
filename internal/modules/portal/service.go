package portal

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/internal/service"
)

type Service struct {
	db   *sql.DB
	repo *Repository
}

func NewService(db *sql.DB) *Service {
	return &Service{
		db:   db,
		repo: NewRepository(db),
	}
}

func generateSessionToken() (string, error) {
	b := make([]byte, 24) // 48 hex chars -> safely fits VARCHAR(64)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Service) recordAudit(ctx context.Context, exec shared.SQLExecutor, actor iam.ActorContext, action, entityType string, entityID int, oldVal, newVal any, reason string) error {
	var oldJSON, newJSON string
	if oldVal != nil {
		if b, err := json.Marshal(oldVal); err == nil {
			oldJSON = string(b)
		}
	}
	if newVal != nil {
		if b, err := json.Marshal(newVal); err == nil {
			newJSON = string(b)
		}
	}
	actorType := "user"
	actorName := strings.TrimSpace(actor.Username)
	if actorName == "" {
		actorName = "system"
		actorType = "system"
	}
	_, err := exec.ExecContext(ctx, `
		INSERT INTO unified_audit_logs (
			actor_type, actor_id, actor_name, action, module, entity_type, entity_id,
			old_values_json, new_values_json, reason, ip_address, user_agent
		) VALUES (?, ?, ?, ?, 'portal', ?, ?, ?, ?, ?, ?, ?)
	`, actorType, actor.UserID, actorName, action, entityType, entityID, oldJSON, newJSON, reason, actor.IPAddress, actor.UserAgent)
	return err
}

// --- PARENT AUTH & SESSION ---

func (s *Service) AuthenticateParent(ctx context.Context, req ParentLoginRequest, ip, ua string) (ParentSession, error) {
	phone := strings.TrimSpace(req.Phone)
	pin := strings.TrimSpace(req.PIN)
	if phone == "" || pin == "" {
		return ParentSession{}, fmt.Errorf("%w: nomor HP/WhatsApp dan PIN wajib diisi", ErrValidation)
	}
	variants := phoneVariants(phone)
	if len(variants) == 0 {
		return ParentSession{}, fmt.Errorf("%w: format nomor HP tidak valid", ErrValidation)
	}

	var out ParentSession
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		var (
			guardianID int
			gName      string
			gPhone     string
			pinHash    string
			activeFlag int
		)
		ph := shared.Placeholders(len(variants))
		gErr := tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT id, COALESCE(full_name, ''), COALESCE(phone, ''), COALESCE(portal_pin_hash, ''), is_portal_active
			FROM guardians
			WHERE phone IN (%s)
			ORDER BY is_portal_active DESC, id ASC
			LIMIT 1
		`, ph), stringSliceToAny(variants)...).Scan(&guardianID, &gName, &gPhone, &pinHash, &activeFlag)

		verified := false
		if gErr == nil && guardianID > 0 {
			if activeFlag == 0 {
				return fmt.Errorf("%w: akses portal wali murid sedang dinonaktifkan", ErrUnauthorized)
			}
			if pinHash != "" && bcrypt.CompareHashAndPassword([]byte(pinHash), []byte(pin)) == nil {
				verified = true
			}
		} else if gErr != nil && gErr != sql.ErrNoRows {
			return gErr
		}

		// Load linked active children
		children, err := s.repo.ListChildrenForGuardian(ctx, tx, guardianID, phone)
		if err != nil {
			return err
		}
		if len(children) == 0 {
			return fmt.Errorf("%w: nomor WhatsApp tidak terhubung dengan data siswa aktif", ErrUnauthorized)
		}

		// Fallback when portal_pin_hash is not yet configured: verify against any linked child's bcrypt password
		if !verified && pinHash == "" {
			stuIDs := make([]any, 0, len(children))
			for _, ch := range children {
				stuIDs = append(stuIDs, ch.ID)
			}
			rows, qErr := tx.QueryContext(ctx, fmt.Sprintf(`SELECT COALESCE(password, '') FROM students WHERE id IN (%s)`, shared.Placeholders(len(stuIDs))), stuIDs...)
			if qErr == nil {
				for rows.Next() {
					var stuHash string
					if rows.Scan(&stuHash) == nil && stuHash != "" {
						if bcrypt.CompareHashAndPassword([]byte(stuHash), []byte(pin)) == nil {
							verified = true
							break
						}
					}
				}
				rows.Close()
			}
		}

		if !verified {
			return fmt.Errorf("%w: nomor WhatsApp atau PIN salah", ErrUnauthorized)
		}

		// Ensure a guardians record exists so FK constraints in bookings & sessions always hold
		if guardianID == 0 {
			if gName == "" {
				var pName string
				_ = tx.QueryRowContext(ctx, `SELECT COALESCE(parent_name, '') FROM students WHERE id = ?`, children[0].ID).Scan(&pName)
				if strings.TrimSpace(pName) == "" {
					pName = "Wali " + children[0].Name
				}
				gName = pName
			}
			resG, insGErr := tx.ExecContext(ctx, `
				INSERT INTO guardians (full_name, gender, phone, life_status, is_portal_active)
				VALUES (?, 'L', ?, 'Masih Hidup', 1)
			`, gName, variants[0])
			if insGErr != nil {
				return insGErr
			}
			gid64, _ := resG.LastInsertId()
			guardianID = int(gid64)
			gPhone = variants[0]
			insVerb := s.repo.dialect.InsertIgnoreVerb()
			for _, ch := range children {
				_, _ = tx.ExecContext(ctx, insVerb+` INTO student_guardians (student_id, guardian_id, relationship, is_primary_contact, is_billing_contact) VALUES (?, ?, 'wali', 1, 1)`, ch.ID, guardianID)
			}
		}

		tok, tokErr := generateSessionToken()
		if tokErr != nil {
			return tokErr
		}
		if gPhone == "" {
			gPhone = phone
		}
		expiresAt := time.Now().Add(7 * 24 * time.Hour)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO parent_sessions (token, guardian_id, parent_phone, parent_name, student_id, expires_at)
			VALUES (?, ?, ?, ?, ?, ?)
		`, tok, guardianID, gPhone, gName, children[0].ID, expiresAt); err != nil {
			return err
		}

		out = ParentSession{
			Token:       tok,
			GuardianID:  guardianID,
			ParentPhone: gPhone,
			ParentName:  gName,
			StudentID:   children[0].ID,
		}
		return s.recordAudit(ctx, tx, iam.ActorContext{
			Username:  "parent:" + gPhone,
			IPAddress: ip,
			UserAgent: ua,
		}, "LOGIN_PARENT", "guardians", guardianID, nil, map[string]any{"guardian_id": guardianID, "student_id": children[0].ID}, "Login Portal Orang Tua")
	})
	return out, err
}

func (s *Service) ResolveSession(ctx context.Context, token string) (ParentSession, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return ParentSession{}, ErrUnauthorized
	}
	var (
		sess      ParentSession
		gidNull   sql.NullInt64
		expiresAt time.Time
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(guardian_id, 0), parent_phone, COALESCE(parent_name, ''), student_id, expires_at
		FROM parent_sessions
		WHERE token = ?
		LIMIT 1
	`, token).Scan(&gidNull, &sess.ParentPhone, &sess.ParentName, &sess.StudentID, &expiresAt)
	if err != nil || time.Now().After(expiresAt) {
		return ParentSession{}, ErrUnauthorized
	}
	sess.Token = token
	if gidNull.Valid && gidNull.Int64 > 0 {
		sess.GuardianID = int(gidNull.Int64)
	} else {
		// Resolve legacy magic-link parent session guardian lazily
		gid, gName, _ := s.repo.ResolveOrCreateGuardianByPhoneTx(ctx, s.db, sess.ParentPhone, sess.ParentName)
		if gid > 0 {
			sess.GuardianID = gid
			if sess.ParentName == "" {
				sess.ParentName = gName
			}
			_, _ = s.db.ExecContext(ctx, `UPDATE parent_sessions SET guardian_id = ? WHERE token = ?`, gid, token)
		}
	}
	return sess, nil
}

func (s *Service) LogoutSession(ctx context.Context, token string) {
	if strings.TrimSpace(token) != "" {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM parent_sessions WHERE token = ?`, strings.TrimSpace(token))
	}
}

func (s *Service) SwitchChild(ctx context.Context, sess ParentSession, targetStudentID int) (ChildSummary, error) {
	if targetStudentID <= 0 {
		return ChildSummary{}, fmt.Errorf("%w: student_id tidak valid", ErrValidation)
	}
	children, err := s.repo.ListChildrenForGuardian(ctx, s.db, sess.GuardianID, sess.ParentPhone)
	if err != nil {
		return ChildSummary{}, err
	}
	for _, ch := range children {
		if ch.ID == targetStudentID {
			_, _ = s.db.ExecContext(ctx, `UPDATE parent_sessions SET student_id = ? WHERE token = ?`, targetStudentID, sess.Token)
			return ch, nil
		}
	}
	return ChildSummary{}, fmt.Errorf("%w: anda tidak memiliki akses ke data siswa tersebut", ErrForbidden)
}

func (s *Service) ChangePIN(ctx context.Context, sess ParentSession, req ChangePINRequest) error {
	if sess.GuardianID <= 0 {
		return fmt.Errorf("%w: akun wali murid belum terdaftar", ErrValidation)
	}
	newPIN := strings.TrimSpace(req.NewPIN)
	if len(newPIN) < 4 || len(newPIN) > 20 {
		return fmt.Errorf("%w: PIN baru harus 4–20 karakter", ErrValidation)
	}
	var currentHash string
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(portal_pin_hash, '') FROM guardians WHERE id = ?`, sess.GuardianID).Scan(&currentHash); err != nil {
		return ErrNotFound
	}
	if currentHash != "" {
		if bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(strings.TrimSpace(req.CurrentPIN))) != nil {
			return fmt.Errorf("%w: PIN saat ini tidak sesuai", ErrUnauthorized)
		}
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(newPIN), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE guardians SET portal_pin_hash = ? WHERE id = ?`, string(hashed), sess.GuardianID)
	return err
}

// --- PARENT SAFE OVERVIEW (MULTI-CHILD, RBAC-PROJECTED) ---

func (s *Service) GetParentOverview(ctx context.Context, sess ParentSession, requestedStudentID int) (ParentOverviewDTO, error) {
	children, err := s.repo.ListChildrenForGuardian(ctx, s.db, sess.GuardianID, sess.ParentPhone)
	if err != nil {
		return ParentOverviewDTO{}, err
	}
	if len(children) == 0 {
		return ParentOverviewDTO{}, fmt.Errorf("%w: tidak ditemukan anak yang terhubung", ErrNotFound)
	}

	activeID := sess.StudentID
	if requestedStudentID > 0 {
		found := false
		for _, ch := range children {
			if ch.ID == requestedStudentID {
				found = true
				break
			}
		}
		if !found {
			return ParentOverviewDTO{}, fmt.Errorf("%w: siswa tidak berada di bawah perwalian akun ini", ErrForbidden)
		}
		activeID = requestedStudentID
	}

	var activeChild *ChildSummary
	for i := range children {
		if children[i].ID == activeID {
			activeChild = &children[i]
			break
		}
	}
	if activeChild == nil {
		activeChild = &children[0]
		activeID = activeChild.ID
	}

	out := ParentOverviewDTO{
		GuardianID:      sess.GuardianID,
		ParentName:      sess.ParentName,
		ParentPhone:     sess.ParentPhone,
		ActiveStudentID: activeID,
		ActiveChild:     activeChild,
		Children:        children,
		AttendanceLogs:  make([]ChildAttendanceLog, 0),
		Invoices:        make([]ChildInvoiceItem, 0),
		ReportCards:     make([]ChildReportCardItem, 0),
		TahfidzLogs:     make([]ChildTahfidzItem, 0),
		Inbox:           make([]ParentInboxItem, 0),
	}

	castType := s.repo.castType()
	sinceDate := time.Now().AddDate(0, 0, -30).Format("2006-01-02")

	// 1. Attendance (last 30d + recent 10 rows; SARGable date >= ?)
	attRows, attErr := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT COALESCE(CAST(date AS %s), ''), COALESCE(CAST(timestamp AS %s), ''), COALESCE(method, ''), COALESCE(status, '')
		FROM attendance_logs
		WHERE student_id = ? AND user_type = 'student' AND date >= ?
		ORDER BY date DESC, id DESC
		LIMIT 35
	`, castType, castType), activeID, sinceDate)
	if attErr == nil {
		defer attRows.Close()
		for attRows.Next() {
			var lg ChildAttendanceLog
			if attRows.Scan(&lg.Date, &lg.Timestamp, &lg.Method, &lg.Status) == nil {
				st := strings.ToLower(lg.Status)
				switch {
				case strings.Contains(st, "hadir") || st == "present" || st == "on_time":
					out.AttendanceStats.Present30d++
				case strings.Contains(st, "terlambat") || st == "late":
					out.AttendanceStats.Late30d++
				case strings.Contains(st, "izin") || strings.Contains(st, "sakit"):
					out.AttendanceStats.Permission30d++
				case strings.Contains(st, "alpa") || st == "absent":
					out.AttendanceStats.Alpha30d++
				}
				if len(out.AttendanceLogs) < 10 {
					out.AttendanceLogs = append(out.AttendanceLogs, lg)
				}
			}
		}
	}

	// 2. Invoices (BIGINT Rupiah)
	invRows, invErr := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT inv.id, COALESCE(inv.invoice_no, ''), COALESCE(ft.name, ''), inv.academic_year, inv.period,
		       COALESCE(CAST(inv.due_date AS %s), ''), inv.amount, inv.paid_amount, COALESCE(inv.discount_amount, 0), inv.status
		FROM student_invoices inv
		LEFT JOIN fee_types ft ON ft.id = inv.fee_type_id
		WHERE inv.student_id = ?
		ORDER BY CASE WHEN inv.status != 'paid' THEN 0 ELSE 1 END, inv.id DESC
		LIMIT 30
	`, castType), activeID)
	if invErr == nil {
		defer invRows.Close()
		for invRows.Next() {
			var it ChildInvoiceItem
			if invRows.Scan(&it.ID, &it.InvoiceNo, &it.FeeTypeName, &it.AcademicYear, &it.Period, &it.DueDate,
				&it.Amount, &it.PaidAmount, &it.DiscountAmount, &it.Status) == nil {
				it.Remaining = it.Amount - it.PaidAmount
				if it.Remaining < 0 {
					it.Remaining = 0
				}
				if it.Status != "paid" {
					out.UnpaidTotal += it.Remaining
				}
				out.Invoices = append(out.Invoices, it)
			}
		}
	}

	// 3. Published Report Cards ONLY
	rcRows, rcErr := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT rc.id, rc.academic_year, rc.semester, COALESCE(c.name, ''),
		       rc.att_sakit, rc.att_izin, rc.att_alpa, COALESCE(rc.homeroom_note, ''),
		       COALESCE(rc.promotion_status, ''), COALESCE(CAST(rc.published_at AS %s), '')
		FROM report_cards rc
		LEFT JOIN classes c ON c.id = rc.class_id
		WHERE rc.student_id = ? AND rc.status = 'published'
		ORDER BY rc.academic_year DESC, rc.semester DESC
	`, castType), activeID)
	if rcErr == nil {
		defer rcRows.Close()
		for rcRows.Next() {
			var rc ChildReportCardItem
			if rcRows.Scan(&rc.ID, &rc.AcademicYear, &rc.Semester, &rc.ClassName,
				&rc.AttSakit, &rc.AttIzin, &rc.AttAlpa, &rc.HomeroomNote, &rc.PromotionStatus, &rc.PublishedAt) == nil {
				out.ReportCards = append(out.ReportCards, rc)
			}
		}
	}

	// 4. Tahfidz logs (if table exists)
	if s.repo.tableExists(ctx, s.db, "student_tahfidz_logs") {
		tRows, tErr := s.db.QueryContext(ctx, fmt.Sprintf(`
			SELECT surah_name, ayah_start, ayah_end, log_type, COALESCE(quality_grade, ''), COALESCE(CAST(recorded_date AS %s), '')
			FROM student_tahfidz_logs
			WHERE student_id = ?
			ORDER BY recorded_date DESC, id DESC
			LIMIT 10
		`, castType), activeID)
		if tErr == nil {
			defer tRows.Close()
			for tRows.Next() {
				var tl ChildTahfidzItem
				if tRows.Scan(&tl.SurahName, &tl.AyahStart, &tl.AyahEnd, &tl.LogType, &tl.QualityGrade, &tl.RecordedDate) == nil {
					out.TahfidzLogs = append(out.TahfidzLogs, tl)
				}
			}
		}
	}

	// 5. Broadcast Inbox for guardian
	if sess.GuardianID > 0 {
		inRows, inErr := s.db.QueryContext(ctx, fmt.Sprintf(`
			SELECT bc.id, bc.title, bc.channel, br.status, COALESCE(CAST(COALESCE(br.sent_at, bc.created_at) AS %s), '')
			FROM broadcast_recipients br
			JOIN broadcast_campaigns bc ON bc.id = br.campaign_id
			WHERE br.recipient_type = 'guardian' AND br.recipient_id = ?
			ORDER BY br.id DESC
			LIMIT 20
		`, castType), sess.GuardianID)
		if inErr == nil {
			defer inRows.Close()
			for inRows.Next() {
				var ib ParentInboxItem
				if inRows.Scan(&ib.CampaignID, &ib.Title, &ib.Channel, &ib.Status, &ib.SentAt) == nil {
					out.Inbox = append(out.Inbox, ib)
				}
			}
		}
	}

	return out, nil
}

// --- PARENTS' EVENING BOOKING ---

func (s *Service) ListReferences(ctx context.Context) (PortalReferencesDTO, error) {
	out := PortalReferencesDTO{
		AcademicYears: make([]ReferenceOption, 0),
		Classes:       make([]ReferenceOption, 0),
		Majors:        make([]ReferenceOption, 0),
		Staff:         make([]ReferenceOption, 0),
		Cohorts:       make([]ReferenceOption, 0),
	}
	if rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM academic_years ORDER BY is_active DESC, id DESC`); err == nil {
		for rows.Next() {
			var o ReferenceOption
			if rows.Scan(&o.ID, &o.Name) == nil {
				out.AcademicYears = append(out.AcademicYears, o)
			}
		}
		rows.Close()
	}
	if rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM classes ORDER BY grade_level ASC, name ASC`); err == nil {
		for rows.Next() {
			var o ReferenceOption
			if rows.Scan(&o.ID, &o.Name) == nil {
				out.Classes = append(out.Classes, o)
			}
		}
		rows.Close()
	}
	if rows, err := s.db.QueryContext(ctx, `SELECT id, name, COALESCE(code, '') FROM majors ORDER BY name ASC`); err == nil {
		for rows.Next() {
			var o ReferenceOption
			if rows.Scan(&o.ID, &o.Name, &o.Code) == nil {
				out.Majors = append(out.Majors, o)
			}
		}
		rows.Close()
	}
	if rows, err := s.db.QueryContext(ctx, `SELECT id, name, COALESCE(role, '') FROM staff ORDER BY name ASC`); err == nil {
		for rows.Next() {
			var o ReferenceOption
			if rows.Scan(&o.ID, &o.Name, &o.Code) == nil {
				out.Staff = append(out.Staff, o)
			}
		}
		rows.Close()
	}
	if s.repo.tableExists(ctx, s.db, "custom_registers") {
		if rows, err := s.db.QueryContext(ctx, `SELECT id, name, code FROM custom_registers ORDER BY name ASC`); err == nil {
			for rows.Next() {
				var o ReferenceOption
				if rows.Scan(&o.ID, &o.Name, &o.Code) == nil {
					out.Cohorts = append(out.Cohorts, o)
				}
			}
			rows.Close()
		}
	}
	return out, nil
}

func (s *Service) ListBookingEvents(ctx context.Context, publishedOnly bool) ([]BookingEvent, error) {
	return s.repo.ListBookingEvents(ctx, s.db, publishedOnly)
}

func (s *Service) CreateBookingEvent(ctx context.Context, actor iam.ActorContext, req CreateBookingEventRequest) (int64, error) {
	req.Title = strings.TrimSpace(req.Title)
	req.EventDate = strings.TrimSpace(req.EventDate)
	if len(req.EventDate) >= 10 {
		req.EventDate = req.EventDate[:10]
	}
	if _, err := time.Parse("2006-01-02", req.EventDate); err != nil {
		return 0, fmt.Errorf("%w: format event_date harus YYYY-MM-DD", ErrValidation)
	}
	if req.Title == "" {
		return 0, fmt.Errorf("%w: judul jadwal konsultasi wajib diisi", ErrValidation)
	}
	if req.SlotDurationMinutes <= 0 {
		req.SlotDurationMinutes = 15
	}
	pub := 1
	if req.IsPublished != nil && !*req.IsPublished {
		pub = 0
	}

	var id int64
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if req.AcademicYearID <= 0 {
			_ = tx.QueryRowContext(ctx, `SELECT id FROM academic_years WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&req.AcademicYearID)
		}
		if req.AcademicYearID <= 0 {
			return fmt.Errorf("%w: tahun ajaran aktif tidak ditemukan", ErrValidation)
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO parent_booking_events (academic_year_id, title, event_date, slot_duration_minutes, is_published)
			VALUES (?, ?, ?, ?, ?)
		`, req.AcademicYearID, req.Title, req.EventDate, req.SlotDurationMinutes, pub)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		return s.recordAudit(ctx, tx, actor, "CREATE_BOOKING_EVENT", "parent_booking_events", int(id), nil, req, "Buat jadwal Parents' Evening: "+req.Title)
	})
	return id, err
}

func (s *Service) DeleteBookingEvent(ctx context.Context, actor iam.ActorContext, eventID int) error {
	if eventID <= 0 {
		return fmt.Errorf("%w: ID event tidak valid", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM parent_booking_events WHERE id = ?`, eventID)
		if err != nil {
			return err
		}
		if aff, _ := res.RowsAffected(); aff == 0 {
			return ErrNotFound
		}
		return s.recordAudit(ctx, tx, actor, "DELETE_BOOKING_EVENT", "parent_booking_events", eventID, nil, nil, "Hapus jadwal Parents' Evening")
	})
}

func (s *Service) ListEventSlots(ctx context.Context, eventID int) ([]BookingSlot, error) {
	return s.repo.ListBookingSlots(ctx, s.db, eventID, 0, nil, false)
}

func parseHHMM(raw string) (int, error) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("format waktu harus HH:MM")
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, fmt.Errorf("jam atau menit tidak valid")
	}
	return h*60 + m, nil
}

func formatHHMM(totalMin int) string {
	return fmt.Sprintf("%02d:%02d", totalMin/60, totalMin%60)
}

func (s *Service) GenerateEventSlots(ctx context.Context, actor iam.ActorContext, eventID int, req GenerateSlotsRequest) (int, error) {
	if eventID <= 0 || req.StaffID <= 0 {
		return 0, fmt.Errorf("%w: event_id dan staff_id wajib diisi", ErrValidation)
	}
	startMin, err := parseHHMM(req.StartTime)
	if err != nil {
		return 0, fmt.Errorf("%w: start_time %v", ErrValidation, err)
	}
	endMin, err := parseHHMM(req.EndTime)
	if err != nil {
		return 0, fmt.Errorf("%w: end_time %v", ErrValidation, err)
	}
	if endMin <= startMin {
		return 0, fmt.Errorf("%w: end_time harus lebih besar dari start_time", ErrValidation)
	}

	created := 0
	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		var dur int
		if err := tx.QueryRowContext(ctx, `SELECT slot_duration_minutes FROM parent_booking_events WHERE id = ?`, eventID).Scan(&dur); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("%w: event booking tidak ditemukan", ErrNotFound)
			}
			return err
		}
		if req.DurationMinutes > 0 {
			dur = req.DurationMinutes
		}
		if dur <= 0 {
			dur = 15
		}

		var staffExists int
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM staff WHERE id = ?`, req.StaffID).Scan(&staffExists)
		if staffExists == 0 {
			return fmt.Errorf("%w: staf/wali kelas tidak ditemukan", ErrNotFound)
		}

		var classArg any
		if req.ClassID != nil && *req.ClassID > 0 {
			classArg = *req.ClassID
		}

		for cur := startMin; cur+dur <= endMin; cur += dur {
			stStr := formatHHMM(cur)
			enStr := formatHHMM(cur + dur)
			var dup int
			_ = tx.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM parent_booking_slots
				WHERE event_id = ? AND staff_id = ? AND start_time = ?
			`, eventID, req.StaffID, stStr).Scan(&dup)
			if dup > 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO parent_booking_slots (event_id, staff_id, class_id, start_time, end_time, status)
				VALUES (?, ?, ?, ?, ?, 'available')
			`, eventID, req.StaffID, classArg, stStr, enStr); err != nil {
				return err
			}
			created++
		}
		return s.recordAudit(ctx, tx, actor, "GENERATE_BOOKING_SLOTS", "parent_booking_events", eventID, nil, map[string]any{
			"staff_id": req.StaffID, "class_id": req.ClassID, "created": created,
		}, fmt.Sprintf("Generate %d slot konsultasi", created))
	})
	return created, err
}

func (s *Service) ListParentBookings(ctx context.Context, sess ParentSession, eventID int) (map[string]any, error) {
	children, err := s.repo.ListChildrenForGuardian(ctx, s.db, sess.GuardianID, sess.ParentPhone)
	if err != nil {
		return nil, err
	}
	clsSet := make(map[int]bool)
	var clsIDs []int
	for _, ch := range children {
		if ch.ClassID > 0 && !clsSet[ch.ClassID] {
			clsSet[ch.ClassID] = true
			clsIDs = append(clsIDs, ch.ClassID)
		}
	}
	events, err := s.repo.ListBookingEvents(ctx, s.db, true)
	if err != nil {
		return nil, err
	}
	slots, err := s.repo.ListBookingSlots(ctx, s.db, eventID, sess.GuardianID, clsIDs, true)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"events": events,
		"slots":  slots,
	}, nil
}

// BookSlotAtomic performs concurrency-safe slot booking guarded against IDOR and double booking.
func (s *Service) BookSlotAtomic(ctx context.Context, sess ParentSession, slotID int, req BookSlotRequest, ip, ua string) (BookingSlot, error) {
	if slotID <= 0 || sess.GuardianID <= 0 {
		return BookingSlot{}, fmt.Errorf("%w: slot atau akun wali tidak valid", ErrValidation)
	}
	targetStudentID := req.StudentID
	if targetStudentID <= 0 {
		targetStudentID = sess.StudentID
	}

	children, err := s.repo.ListChildrenForGuardian(ctx, s.db, sess.GuardianID, sess.ParentPhone)
	if err != nil {
		return BookingSlot{}, err
	}
	var targetChild *ChildSummary
	for i := range children {
		if children[i].ID == targetStudentID {
			targetChild = &children[i]
			break
		}
	}
	if targetChild == nil {
		return BookingSlot{}, fmt.Errorf("%w: siswa tidak terhubung dengan akun orang tua ini", ErrForbidden)
	}

	var out BookingSlot
	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		var (
			eventID     int
			isPublished int
			slotClassID sql.NullInt64
			status      string
		)
		if err := tx.QueryRowContext(ctx, `
			SELECT s.event_id, e.is_published, s.class_id, s.status
			FROM parent_booking_slots s
			JOIN parent_booking_events e ON e.id = s.event_id
			WHERE s.id = ?
			LIMIT 1
		`, slotID).Scan(&eventID, &isPublished, &slotClassID, &status); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("%w: slot konsultasi tidak ditemukan", ErrNotFound)
			}
			return err
		}
		if isPublished == 0 {
			return fmt.Errorf("%w: acara konsultasi belum dipublikasikan", ErrForbidden)
		}
		if slotClassID.Valid && slotClassID.Int64 > 0 && int(slotClassID.Int64) != targetChild.ClassID {
			return fmt.Errorf("%w: slot ini khusus wali kelas tertentu", ErrForbidden)
		}
		if status != "available" {
			return fmt.Errorf("%w: slot konsultasi sudah dipesan orang tua lain", ErrConflict)
		}

		// Prevent one child from booking multiple active slots on the same event
		var existingChildBooking int
		_ = tx.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM parent_booking_slots
			WHERE event_id = ? AND student_id = ? AND status = 'booked'
		`, eventID, targetChild.ID).Scan(&existingChildBooking)
		if existingChildBooking > 0 {
			return fmt.Errorf("%w: ananda sudah memiliki slot aktif pada acara ini", ErrConflict)
		}

		res, err := tx.ExecContext(ctx, `
			UPDATE parent_booking_slots
			SET guardian_id = ?, student_id = ?, status = 'booked', notes = ?, booked_at = CURRENT_TIMESTAMP
			WHERE id = ? AND status = 'available'
		`, sess.GuardianID, targetChild.ID, strings.TrimSpace(req.Notes), slotID)
		if err != nil {
			return err
		}
		if aff, _ := res.RowsAffected(); aff == 0 {
			return fmt.Errorf("%w: slot konsultasi baru saja dipesan oleh pihak lain", ErrConflict)
		}

		slots, listErr := s.repo.ListBookingSlots(ctx, tx, eventID, sess.GuardianID, nil, false)
		if listErr != nil {
			return listErr
		}
		for _, sl := range slots {
			if sl.ID == slotID {
				out = sl
				out.IsMine = true
				break
			}
		}
		return s.recordAudit(ctx, tx, iam.ActorContext{
			Username:  "parent:" + sess.ParentPhone,
			IPAddress: ip,
			UserAgent: ua,
		}, "BOOK_PARENT_SLOT", "parent_booking_slots", slotID, nil, map[string]any{
			"guardian_id": sess.GuardianID, "student_id": targetChild.ID, "event_id": eventID,
		}, "Booking slot konsultasi "+out.StartTime)
	})
	return out, err
}

func (s *Service) CancelSlotBooking(ctx context.Context, sess ParentSession, slotID int, ip, ua string) error {
	if slotID <= 0 || sess.GuardianID <= 0 {
		return fmt.Errorf("%w: parameter pembatalan tidak valid", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE parent_booking_slots
			SET status = 'available', guardian_id = NULL, student_id = NULL, notes = '', booked_at = NULL
			WHERE id = ? AND guardian_id = ? AND status = 'booked'
		`, slotID, sess.GuardianID)
		if err != nil {
			return err
		}
		if aff, _ := res.RowsAffected(); aff == 0 {
			return fmt.Errorf("%w: slot tidak ditemukan atau bukan milik akun ini", ErrForbidden)
		}
		return s.recordAudit(ctx, tx, iam.ActorContext{
			Username:  "parent:" + sess.ParentPhone,
			IPAddress: ip,
			UserAgent: ua,
		}, "CANCEL_PARENT_SLOT", "parent_booking_slots", slotID, nil, nil, "Batal booking slot konsultasi")
	})
}

// --- BROADCAST WIZARD ---

func (s *Service) resolveAudienceTargets(ctx context.Context, exec shared.SQLExecutor, filter BroadcastAudienceFilter, channel string) ([]BroadcastTarget, error) {
	group := strings.ToLower(strings.TrimSpace(filter.TargetGroup))
	if group == "" {
		group = "guardians"
	}
	channel = strings.ToLower(strings.TrimSpace(channel))

	if group == "staff" {
		rows, err := exec.QueryContext(ctx, `
			SELECT id, COALESCE(name, ''), COALESCE(phone, '')
			FROM staff
			ORDER BY name ASC
		`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := make([]BroadcastTarget, 0)
		for rows.Next() {
			var t BroadcastTarget
			t.RecipientType = "staff"
			if rows.Scan(&t.RecipientID, &t.Name, &t.TargetAddress) == nil {
				if channel == "whatsapp" && strings.TrimSpace(t.TargetAddress) == "" {
					continue
				}
				if strings.TrimSpace(t.TargetAddress) == "" {
					t.TargetAddress = fmt.Sprintf("staff#%d", t.RecipientID)
				}
				out = append(out, t)
			}
		}
		return out, rows.Err()
	}

	if group == "students" {
		where := []string{"COALESCE(s.status, 'active') = 'active'"}
		var args []any
		if filter.ClassID > 0 {
			where = append(where, "s.class_id = ?")
			args = append(args, filter.ClassID)
		}
		if filter.MajorID > 0 {
			where = append(where, "s.major_id = ?")
			args = append(args, filter.MajorID)
		}
		if filter.ArrearsOnly {
			where = append(where, "COALESCE(arr.unpaid_total, 0) > 0")
		}
		if strings.TrimSpace(filter.CohortCode) != "" && s.repo.tableExists(ctx, exec, "custom_register_members") {
			where = append(where, `EXISTS (SELECT 1 FROM custom_register_members crm JOIN custom_registers cr ON cr.id = crm.register_id WHERE crm.student_id = s.id AND cr.code = ?)`)
			args = append(args, strings.TrimSpace(filter.CohortCode))
		}
		query := fmt.Sprintf(`
			SELECT s.id, COALESCE(s.name, ''), COALESCE(s.parent_phone, ''), COALESCE(c.name, ''), COALESCE(arr.unpaid_total, 0)
			FROM students s
			LEFT JOIN classes c ON c.id = s.class_id
			LEFT JOIN (
				SELECT student_id, COALESCE(SUM(amount - paid_amount), 0) AS unpaid_total
				FROM student_invoices
				WHERE status != 'paid' AND (amount - paid_amount) > 0 AND student_id IS NOT NULL
				GROUP BY student_id
			) arr ON arr.student_id = s.id
			WHERE %s
			ORDER BY s.name ASC
		`, strings.Join(where, " AND "))

		rows, err := exec.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := make([]BroadcastTarget, 0)
		for rows.Next() {
			var t BroadcastTarget
			t.RecipientType = "student"
			if rows.Scan(&t.RecipientID, &t.Name, &t.TargetAddress, &t.ClassName, &t.UnpaidTotal) == nil {
				t.StudentName = t.Name
				if channel == "whatsapp" && strings.TrimSpace(t.TargetAddress) == "" {
					continue
				}
				if strings.TrimSpace(t.TargetAddress) == "" {
					t.TargetAddress = fmt.Sprintf("student#%d", t.RecipientID)
				}
				out = append(out, t)
			}
		}
		return out, rows.Err()
	}

	// Default: guardians (deduplicated per guardian with aggregated unpaid arrears across their linked children)
	where := []string{"COALESCE(s.status, 'active') = 'active'", "g.is_portal_active = 1"}
	var args []any
	if filter.ClassID > 0 {
		where = append(where, "s.class_id = ?")
		args = append(args, filter.ClassID)
	}
	if filter.MajorID > 0 {
		where = append(where, "s.major_id = ?")
		args = append(args, filter.MajorID)
	}
	if filter.ArrearsOnly {
		where = append(where, "COALESCE(arr.unpaid_total, 0) > 0")
	}
	if strings.TrimSpace(filter.CohortCode) != "" && s.repo.tableExists(ctx, exec, "custom_register_members") {
		where = append(where, `EXISTS (SELECT 1 FROM custom_register_members crm JOIN custom_registers cr ON cr.id = crm.register_id WHERE crm.student_id = s.id AND cr.code = ?)`)
		args = append(args, strings.TrimSpace(filter.CohortCode))
	}

	query := fmt.Sprintf(`
		SELECT g.id, COALESCE(g.full_name, ''), COALESCE(g.phone, ''), COALESCE(g.email, ''),
		       COALESCE(MIN(s.name), ''), COALESCE(MIN(c.name), ''),
		       COALESCE(SUM(COALESCE(arr.unpaid_total, 0)), 0) AS total_unpaid
		FROM guardians g
		JOIN student_guardians sg ON sg.guardian_id = g.id
		JOIN students s ON s.id = sg.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN (
			SELECT student_id, COALESCE(SUM(amount - paid_amount), 0) AS unpaid_total
			FROM student_invoices
			WHERE status != 'paid' AND (amount - paid_amount) > 0 AND student_id IS NOT NULL
			GROUP BY student_id
		) arr ON arr.student_id = s.id
		WHERE %s
		GROUP BY g.id, g.full_name, g.phone, g.email
		ORDER BY g.full_name ASC
	`, strings.Join(where, " AND "))

	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]BroadcastTarget, 0)
	for rows.Next() {
		var gid int
		var gName, phone, email, stuName, clsName string
		var unpaid int64
		if rows.Scan(&gid, &gName, &phone, &email, &stuName, &clsName, &unpaid) == nil {
			addr := phone
			switch channel {
			case "email":
				addr = email
				if strings.TrimSpace(addr) == "" {
					continue
				}
			case "whatsapp":
				if strings.TrimSpace(addr) == "" {
					continue
				}
			case "portal":
				if strings.TrimSpace(addr) == "" {
					addr = fmt.Sprintf("guardian#%d", gid)
				}
			}
			out = append(out, BroadcastTarget{
				RecipientType: "guardian",
				RecipientID:   gid,
				Name:          gName,
				TargetAddress: addr,
				StudentName:   stuName,
				ClassName:     clsName,
				UnpaidTotal:   unpaid,
			})
		}
	}
	return out, rows.Err()
}

func renderBroadcastMessage(tpl string, t BroadcastTarget) string {
	r := strings.NewReplacer(
		"{{name}}", t.Name,
		"{{nama}}", t.Name,
		"{{student_name}}", t.StudentName,
		"{{siswa}}", t.StudentName,
		"{{class_name}}", t.ClassName,
		"{{kelas}}", t.ClassName,
		"{{unpaid_total}}", fmt.Sprintf("Rp %d", t.UnpaidTotal),
		"{{tunggakan}}", fmt.Sprintf("Rp %d", t.UnpaidTotal),
	)
	return r.Replace(tpl)
}

func (s *Service) PreviewBroadcast(ctx context.Context, filter BroadcastAudienceFilter, channel string) (BroadcastPreviewResponse, error) {
	targets, err := s.resolveAudienceTargets(ctx, s.db, filter, channel)
	if err != nil {
		return BroadcastPreviewResponse{}, err
	}
	samples := targets
	if len(samples) > 15 {
		samples = targets[:15]
	}
	return BroadcastPreviewResponse{
		TotalTargets: len(targets),
		Samples:      samples,
	}, nil
}

func (s *Service) ListBroadcastCampaigns(ctx context.Context, pageReq shared.PageRequest) (shared.PageResponse[BroadcastCampaign], error) {
	return s.repo.ListBroadcastCampaigns(ctx, s.db, pageReq)
}

func (s *Service) GetBroadcastDetail(ctx context.Context, campaignID int) (BroadcastDetailResponse, error) {
	castType := s.repo.castType()
	var camp BroadcastCampaign
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT c.id, c.title, c.channel, c.audience_filter_json, c.message_template,
		       c.total_targets, c.sent_count, c.status, c.created_by_user_id,
		       COALESCE(u.full_name, ''), COALESCE(CAST(c.created_at AS %s), '')
		FROM broadcast_campaigns c
		LEFT JOIN users u ON u.id = c.created_by_user_id
		WHERE c.id = ?
	`, castType), campaignID).Scan(
		&camp.ID, &camp.Title, &camp.Channel, &camp.AudienceFilter, &camp.MessageTemplate,
		&camp.TotalTargets, &camp.SentCount, &camp.Status, &camp.CreatedByUserID,
		&camp.CreatedByName, &camp.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return BroadcastDetailResponse{}, ErrNotFound
	}
	if err != nil {
		return BroadcastDetailResponse{}, err
	}

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, campaign_id, recipient_type, recipient_id, target_address,
		       status, COALESCE(error_message, ''), COALESCE(CAST(sent_at AS %s), '')
		FROM broadcast_recipients
		WHERE campaign_id = ?
		ORDER BY id DESC
		LIMIT 200
	`, castType), campaignID)
	if err != nil {
		return BroadcastDetailResponse{}, err
	}
	defer rows.Close()

	recs := make([]BroadcastRecipient, 0)
	for rows.Next() {
		var r BroadcastRecipient
		if rows.Scan(&r.ID, &r.CampaignID, &r.RecipientType, &r.RecipientID, &r.TargetAddress,
			&r.Status, &r.ErrorMessage, &r.SentAt) == nil {
			recs = append(recs, r)
		}
	}
	return BroadcastDetailResponse{
		Campaign:   camp,
		Recipients: recs,
	}, nil
}

func (s *Service) CreateAndSendBroadcast(ctx context.Context, actor iam.ActorContext, req CreateBroadcastRequest) (BroadcastDetailResponse, error) {
	req.Title = strings.TrimSpace(req.Title)
	req.Channel = strings.ToLower(strings.TrimSpace(req.Channel))
	if req.Channel == "" {
		req.Channel = "whatsapp"
	}
	req.MessageTemplate = strings.TrimSpace(req.MessageTemplate)
	if req.Title == "" || req.MessageTemplate == "" {
		return BroadcastDetailResponse{}, fmt.Errorf("%w: judul kampanye dan template pesan wajib diisi", ErrValidation)
	}
	if req.Channel != "whatsapp" && req.Channel != "email" && req.Channel != "portal" {
		return BroadcastDetailResponse{}, fmt.Errorf("%w: channel harus whatsapp, email, atau portal", ErrValidation)
	}
	if actor.UserID <= 0 {
		return BroadcastDetailResponse{}, fmt.Errorf("%w: user pembuat kampanye tidak valid", ErrValidation)
	}

	filterBytes, _ := json.Marshal(req.AudienceFilter)
	var campaignID int64
	type queuedTarget struct {
		recID  int64
		target BroadcastTarget
		body   string
	}
	var queue []queuedTarget

	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		targets, err := s.resolveAudienceTargets(ctx, tx, req.AudienceFilter, req.Channel)
		if err != nil {
			return err
		}
		if len(targets) == 0 {
			return fmt.Errorf("%w: tidak ada penerima yang cocok dengan filter tersebut", ErrValidation)
		}

		res, err := tx.ExecContext(ctx, `
			INSERT INTO broadcast_campaigns (title, channel, audience_filter_json, message_template, total_targets, sent_count, status, created_by_user_id)
			VALUES (?, ?, ?, ?, ?, 0, 'sending', ?)
		`, req.Title, req.Channel, string(filterBytes), req.MessageTemplate, len(targets), actor.UserID)
		if err != nil {
			return err
		}
		campaignID, _ = res.LastInsertId()

		for _, t := range targets {
			recRes, insErr := tx.ExecContext(ctx, `
				INSERT INTO broadcast_recipients (campaign_id, recipient_type, recipient_id, target_address, status)
				VALUES (?, ?, ?, ?, 'queued')
			`, campaignID, t.RecipientType, t.RecipientID, t.TargetAddress)
			if insErr != nil {
				return insErr
			}
			recID, _ := recRes.LastInsertId()
			queue = append(queue, queuedTarget{
				recID:  recID,
				target: t,
				body:   renderBroadcastMessage(req.MessageTemplate, t),
			})
		}

		return s.recordAudit(ctx, tx, actor, "BROADCAST_CREATE", "broadcast_campaigns", int(campaignID), nil, map[string]any{
			"title": req.Title, "channel": req.Channel, "targets": len(targets),
		}, fmt.Sprintf("Kirim broadcast %s (%s) ke %d target", req.Title, req.Channel, len(targets)))
	})
	if err != nil {
		return BroadcastDetailResponse{}, err
	}

	// Dispatch outside DB write tx so external WA requests do not hold SQLite locks
	waSvc := service.NewWhatsAppService(s.db)
	settings := waSvc.GetSettings()
	hasWA := strings.TrimSpace(settings["onesender_api_url"]) != "" && strings.TrimSpace(settings["onesender_api_token"]) != ""

	sentCnt := 0
	for _, item := range queue {
		switch req.Channel {
		case "portal":
			_, _ = s.db.ExecContext(ctx, `UPDATE broadcast_recipients SET status = 'sent', sent_at = CURRENT_TIMESTAMP WHERE id = ?`, item.recID)
			sentCnt++
		case "whatsapp":
			if !hasWA {
				_, _ = s.db.ExecContext(ctx, `UPDATE broadcast_recipients SET status = 'queued', error_message = ? WHERE id = ?`,
					"Gateway OneSender belum dikonfigurasi (tersimpan sebagai antrean)", item.recID)
				continue
			}
			if sendErr := waSvc.Send(item.target.TargetAddress, item.body, "parent"); sendErr != nil {
				_, _ = s.db.ExecContext(ctx, `UPDATE broadcast_recipients SET status = 'failed', error_message = ? WHERE id = ?`, sendErr.Error(), item.recID)
			} else {
				_, _ = s.db.ExecContext(ctx, `UPDATE broadcast_recipients SET status = 'sent', sent_at = CURRENT_TIMESTAMP WHERE id = ?`, item.recID)
				sentCnt++
			}
		case "email":
			_, _ = s.db.ExecContext(ctx, `UPDATE broadcast_recipients SET status = 'queued', error_message = ? WHERE id = ?`,
				"SMTP relay belum aktif (tersimpan di antrean email)", item.recID)
		}
	}

	finalStatus := "completed"
	_, _ = s.db.ExecContext(ctx, `UPDATE broadcast_campaigns SET sent_count = ?, status = ? WHERE id = ?`, sentCnt, finalStatus, campaignID)

	return s.GetBroadcastDetail(ctx, int(campaignID))
}
