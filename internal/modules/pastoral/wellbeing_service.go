package pastoral

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

var (
	validWellbeingCategories = map[string]bool{
		"academic_stress": true,
		"attendance":      true,
		"family":          true,
		"bullying":        true,
		"safeguarding":    true,
		"career":          true,
		"conduct":         true,
	}
	validWellbeingStatuses = map[string]bool{
		"open":       true,
		"monitoring": true,
		"referred":   true,
		"closed":     true,
	}
	validWellbeingNoteTypes = map[string]bool{
		"counseling":  true,
		"home_visit":  true,
		"parent_call": true,
		"observation": true,
	}
)

// Service orchestrates Domain D business rules, Tier 3 AES-256-GCM encryption, RBAC/ACL guards, and audit logging.
type Service struct {
	db      *sql.DB
	repo    *Repository
	iamRepo *iam.Repository
	dialect shared.Dialect
	cipher  *Tier3Cipher
}

// NewService constructs a pastoral Service with the default AES-256-GCM Tier 3 cipher.
func NewService(db *sql.DB) *Service {
	return NewServiceWithCipher(db, NewTier3Cipher())
}

// NewServiceWithCipher constructs a pastoral Service with a custom Tier3Cipher (useful for unit tests).
func NewServiceWithCipher(db *sql.DB, cipher *Tier3Cipher) *Service {
	if cipher == nil {
		cipher = NewTier3Cipher()
	}
	return &Service{
		db:      db,
		repo:    NewRepository(db),
		iamRepo: iam.NewRepository(db),
		dialect: shared.DetectDialect(db),
		cipher:  cipher,
	}
}

func (s *Service) resolveActorName(actor iam.ActorContext) string {
	if name := strings.TrimSpace(actor.FullName); name != "" {
		return name
	}
	if uname := strings.TrimSpace(actor.Username); uname != "" {
		return uname
	}
	return "system"
}

func (s *Service) recordAudit(ctx context.Context, exec shared.SQLExecutor, actor iam.ActorContext, action, module, entityType string, entityID int, studentID *int, oldVal, newVal any, reason string) error {
	return s.iamRepo.RecordAuditLog(ctx, exec, iam.AuditLogInput{
		ActorType:  "user",
		ActorID:    actor.UserID,
		ActorName:  s.resolveActorName(actor),
		Action:     action,
		Module:     module,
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

func (s *Service) resolvePermissionSet(ctx context.Context, userID int) (map[string]bool, error) {
	permSet := make(map[string]bool)
	if userID <= 0 {
		return permSet, nil
	}
	active, err := s.repo.UserExistsActive(ctx, s.db, userID)
	if err != nil {
		return nil, err
	}
	if !active {
		return permSet, nil
	}
	perms, err := s.iamRepo.GetUserPermissions(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, p := range perms {
		permSet[p] = true
	}
	return permSet, nil
}

func (s *Service) ListStudentOptions(ctx context.Context, search string, limit int) ([]StudentOptionDTO, error) {
	return s.repo.ListStudentOptions(ctx, search, limit)
}

func (s *Service) ListWellbeingUserOptions(ctx context.Context) ([]UserOptionDTO, error) {
	return s.repo.ListWellbeingUserOptions(ctx)
}

// CheckWellbeingCaseAccess enforces Lapis 2 sensitivity tier & case-level ACL isolation.
// Non-ACL Waka/Teachers cannot access Tier 2/3, and Superadmin/Bendahara always receive ErrForbidden.
func (s *Service) CheckWellbeingCaseAccess(ctx context.Context, actor iam.ActorContext, caseID int, needWrite bool) (WellbeingCaseDTO, map[string]bool, error) {
	if caseID <= 0 {
		return WellbeingCaseDTO{}, nil, fmt.Errorf("%w: ID kasus tidak valid", ErrValidation)
	}
	permSet, err := s.resolvePermissionSet(ctx, actor.UserID)
	if err != nil {
		return WellbeingCaseDTO{}, nil, err
	}

	c, err := s.repo.GetWellbeingCaseByID(ctx, s.db, caseID)
	if err != nil {
		return WellbeingCaseDTO{}, nil, err
	}

	denied := func(reason string) (WellbeingCaseDTO, map[string]bool, error) {
		sid := c.StudentID
		_ = s.recordAudit(ctx, s.db, actor, "ACCESS_DENIED", "wellbeing", "wellbeing_case", c.ID, &sid, nil, nil, reason)
		return WellbeingCaseDTO{}, nil, ErrForbidden
	}

	switch c.SensitivityTier {
	case 1:
		if needWrite && !permSet["wellbeing.general_note.write"] {
			return denied(fmt.Sprintf("Akses tulis kasus Wellbeing Tier 1 (%s) ditolak", c.CaseCode))
		}
		if !needWrite && !permSet["wellbeing.general_note.read"] {
			return denied(fmt.Sprintf("Akses baca kasus Wellbeing Tier 1 (%s) ditolak", c.CaseCode))
		}
	case 2:
		if needWrite && !permSet["wellbeing.counseling.write"] {
			return denied(fmt.Sprintf("Akses tulis kasus Wellbeing Tier 2 (%s) ditolak", c.CaseCode))
		}
		if !needWrite && !permSet["wellbeing.counseling.read"] {
			return denied(fmt.Sprintf("Akses baca kasus Wellbeing Tier 2 (%s) ditolak", c.CaseCode))
		}
	case 3:
		// Zero-access defense for roles without counseling/safeguarding permissions (e.g. Superadmin, Bendahara, Waka).
		if needWrite && !permSet["wellbeing.safeguarding.write"] {
			return denied(fmt.Sprintf("Akses tulis kasus Safeguarding Tier 3 (%s) ditolak: izin safeguarding.write tidak dimiliki", c.CaseCode))
		}
		if !needWrite && !permSet["wellbeing.safeguarding.read"] && !permSet["wellbeing.counseling.read"] {
			return denied(fmt.Sprintf("Akses baca kasus Safeguarding Tier 3 (%s) ditolak: izin tidak dimiliki", c.CaseCode))
		}

		isOpener := c.OpenedByUserID == actor.UserID
		isLead := c.LeadCounselorUserID != nil && *c.LeadCounselorUserID == actor.UserID
		aclLevel, inACL, aclErr := s.repo.GetWellbeingCaseACLAccess(ctx, s.db, c.ID, actor.UserID)
		if aclErr != nil {
			return WellbeingCaseDTO{}, nil, aclErr
		}
		if needWrite {
			if !isOpener && !isLead && (!inACL || aclLevel != "write") {
				return denied(fmt.Sprintf("Akses tulis kasus Safeguarding Tier 3 (%s) ditolak: user tidak berada pada ACL tulis", c.CaseCode))
			}
		} else {
			if !isOpener && !isLead && !inACL {
				return denied(fmt.Sprintf("Akses baca kasus Safeguarding Tier 3 (%s) ditolak: user tidak terdaftar pada Case ACL", c.CaseCode))
			}
		}
	default:
		return denied("Tier sensitivitas kasus tidak valid")
	}

	return c, permSet, nil
}

func (s *Service) ListWellbeingCases(ctx context.Context, actor iam.ActorContext, studentID, tierFilter int, statusFilter string, page shared.PageRequest) (shared.PageResponse[WellbeingCaseDTO], error) {
	permSet, err := s.resolvePermissionSet(ctx, actor.UserID)
	if err != nil {
		return shared.PageResponse[WellbeingCaseDTO]{}, err
	}
	canT1 := permSet["wellbeing.general_note.read"]
	canT2 := permSet["wellbeing.counseling.read"]
	canT3 := permSet["wellbeing.safeguarding.read"] || permSet["wellbeing.counseling.read"]
	if !canT1 && !canT2 && !canT3 {
		_ = s.recordAudit(ctx, s.db, actor, "ACCESS_DENIED", "wellbeing", "wellbeing_case", 0, nil, nil, nil, "Percobaan melihat daftar kasus Wellbeing tanpa izin")
		return shared.PageResponse[WellbeingCaseDTO]{}, ErrForbidden
	}

	if tierFilter != 0 && (tierFilter < 1 || tierFilter > 3) {
		return shared.PageResponse[WellbeingCaseDTO]{}, fmt.Errorf("%w: sensitivity_tier harus 1, 2, atau 3", ErrValidation)
	}
	if statusFilter != "" && !validWellbeingStatuses[statusFilter] {
		return shared.PageResponse[WellbeingCaseDTO]{}, fmt.Errorf("%w: status kasus tidak valid", ErrValidation)
	}

	return s.repo.ListWellbeingCases(ctx, actor.UserID, canT1, canT2, canT3, studentID, tierFilter, statusFilter, page)
}

func (s *Service) GetWellbeingCaseDetail(ctx context.Context, actor iam.ActorContext, caseID int) (WellbeingCaseDetailDTO, error) {
	c, _, err := s.CheckWellbeingCaseAccess(ctx, actor, caseID, false)
	if err != nil {
		return WellbeingCaseDetailDTO{}, err
	}

	notes, err := s.repo.ListWellbeingNotes(ctx, s.db, caseID)
	if err != nil {
		return WellbeingCaseDetailDTO{}, err
	}

	// Decrypt encrypted notes strictly fail-closed.
	for i := range notes {
		if notes[i].IsEncrypted || strings.HasPrefix(notes[i].NoteBody, cipherPrefixV1) {
			plainBody, decErr := s.cipher.Decrypt(notes[i].NoteBody)
			if decErr != nil {
				return WellbeingCaseDetailDTO{}, decErr
			}
			notes[i].NoteBody = plainBody
			if strings.HasPrefix(notes[i].FollowUpAction, cipherPrefixV1) {
				plainFU, fuErr := s.cipher.Decrypt(notes[i].FollowUpAction)
				if fuErr != nil {
					return WellbeingCaseDetailDTO{}, fuErr
				}
				notes[i].FollowUpAction = plainFU
			}
		}
	}

	acl, err := s.repo.ListWellbeingCaseACL(ctx, s.db, caseID)
	if err != nil {
		return WellbeingCaseDetailDTO{}, err
	}

	c.NoteCount = len(notes)

	// Lapis 4: Mandatory Read-Access Audit Log for Wellbeing case detail access.
	sid := c.StudentID
	_ = s.recordAudit(
		ctx, s.db, actor,
		"VIEW_SENSITIVE", "wellbeing", "wellbeing_case", c.ID, &sid,
		nil, map[string]any{"case_code": c.CaseCode, "sensitivity_tier": c.SensitivityTier, "notes_count": len(notes)},
		fmt.Sprintf("Membuka detail kasus Wellbeing %s (Tier %d)", c.CaseCode, c.SensitivityTier),
	)

	return WellbeingCaseDetailDTO{
		Case:  c,
		Notes: notes,
		ACL:   acl,
	}, nil
}

func generateCaseCode() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("WB-%s-%s", time.Now().Format("20060102"), strings.ToUpper(hex.EncodeToString(b[:])))
}

func (s *Service) CreateWellbeingCase(ctx context.Context, actor iam.ActorContext, req CreateWellbeingCaseRequest) (WellbeingCaseDetailDTO, error) {
	if req.StudentID <= 0 {
		return WellbeingCaseDetailDTO{}, fmt.Errorf("%w: siswa wajib dipilih", ErrValidation)
	}
	if req.SensitivityTier < 1 || req.SensitivityTier > 3 {
		return WellbeingCaseDetailDTO{}, fmt.Errorf("%w: sensitivity_tier harus 1, 2, atau 3", ErrValidation)
	}

	permSet, err := s.resolvePermissionSet(ctx, actor.UserID)
	if err != nil {
		return WellbeingCaseDetailDTO{}, err
	}

	requiredWrite := map[int]string{
		1: "wellbeing.general_note.write",
		2: "wellbeing.counseling.write",
		3: "wellbeing.safeguarding.write",
	}[req.SensitivityTier]
	if !permSet[requiredWrite] {
		sid := req.StudentID
		_ = s.recordAudit(ctx, s.db, actor, "ACCESS_DENIED", "wellbeing", "wellbeing_case", 0, &sid, nil, nil,
			fmt.Sprintf("Percobaan membuat kasus Wellbeing Tier %d tanpa izin %s", req.SensitivityTier, requiredWrite))
		return WellbeingCaseDetailDTO{}, ErrForbidden
	}

	category := strings.ToLower(strings.TrimSpace(req.Category))
	if !validWellbeingCategories[category] {
		return WellbeingCaseDetailDTO{}, fmt.Errorf("%w: kategori kasus tidak valid", ErrValidation)
	}
	summary := strings.TrimSpace(req.SummaryNeutral)
	if len(summary) > 255 {
		return WellbeingCaseDetailDTO{}, fmt.Errorf("%w: ringkasan netral maksimal 255 karakter", ErrValidation)
	}

	noteBody := strings.TrimSpace(req.InitialNoteBody)
	noteType := strings.ToLower(strings.TrimSpace(req.InitialNoteType))
	if noteType == "" {
		noteType = "counseling"
	}
	if noteBody != "" && !validWellbeingNoteTypes[noteType] {
		return WellbeingCaseDetailDTO{}, fmt.Errorf("%w: tipe catatan tidak valid", ErrValidation)
	}
	followUp := strings.TrimSpace(req.InitialFollowUp)

	// Fail-closed encryption check BEFORE opening transaction on Tier 3 notes.
	var encryptedNote, encryptedFollowUp string
	isEncrypted := req.SensitivityTier == 3
	if noteBody != "" && isEncrypted {
		encryptedNote, err = s.cipher.Encrypt(noteBody)
		if err != nil {
			return WellbeingCaseDetailDTO{}, err
		}
		if followUp != "" {
			encryptedFollowUp, err = s.cipher.Encrypt(followUp)
			if err != nil {
				return WellbeingCaseDetailDTO{}, err
			}
		}
	} else {
		encryptedNote = noteBody
		encryptedFollowUp = followUp
	}

	caseCode := generateCaseCode()
	var createdCaseID int
	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		stuOK, err := s.repo.StudentExists(ctx, tx, req.StudentID)
		if err != nil {
			return err
		}
		if !stuOK {
			return ErrNotFound
		}

		if req.LeadCounselorUserID != nil && *req.LeadCounselorUserID > 0 {
			uOK, err := s.repo.UserExistsActive(ctx, tx, *req.LeadCounselorUserID)
			if err != nil {
				return err
			}
			if !uOK {
				return fmt.Errorf("%w: konselor penanggung jawab tidak ditemukan atau nonaktif", ErrValidation)
			}
		} else {
			uid := actor.UserID
			req.LeadCounselorUserID = &uid
		}

		caseID, err := s.repo.InsertWellbeingCase(ctx, tx, caseCode, req.StudentID, category, req.SensitivityTier, actor.UserID, req.LeadCounselorUserID, summary)
		if err != nil {
			return err
		}
		createdCaseID = caseID

		// Explicitly seed ACL entries on Tier 3 for opener & lead counselor.
		if req.SensitivityTier == 3 {
			if err := s.repo.UpsertWellbeingCaseACL(ctx, tx, caseID, actor.UserID, "write", actor.UserID); err != nil {
				return err
			}
			if req.LeadCounselorUserID != nil && *req.LeadCounselorUserID != actor.UserID {
				if err := s.repo.UpsertWellbeingCaseACL(ctx, tx, caseID, *req.LeadCounselorUserID, "write", actor.UserID); err != nil {
					return err
				}
			}
		}

		if noteBody != "" {
			if _, err := s.repo.InsertWellbeingNote(ctx, tx, caseID, actor.UserID, noteType, encryptedNote, encryptedFollowUp, isEncrypted); err != nil {
				return err
			}
		}

		sid := req.StudentID
		return s.recordAudit(ctx, tx, actor, "CREATE", "wellbeing", "wellbeing_case", caseID, &sid, nil, map[string]any{
			"case_code":        caseCode,
			"category":         category,
			"sensitivity_tier": req.SensitivityTier,
		}, fmt.Sprintf("Membuka kasus Wellbeing %s (Tier %d)", caseCode, req.SensitivityTier))
	})
	if err != nil {
		return WellbeingCaseDetailDTO{}, err
	}

	return s.GetWellbeingCaseDetail(ctx, actor, createdCaseID)
}

func (s *Service) UpdateWellbeingCase(ctx context.Context, actor iam.ActorContext, caseID int, req UpdateWellbeingCaseRequest) (WellbeingCaseDTO, error) {
	existing, _, err := s.CheckWellbeingCaseAccess(ctx, actor, caseID, true)
	if err != nil {
		return WellbeingCaseDTO{}, err
	}

	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status == "" {
		status = existing.Status
	}
	if !validWellbeingStatuses[status] {
		return WellbeingCaseDTO{}, fmt.Errorf("%w: status kasus tidak valid", ErrValidation)
	}

	category := strings.ToLower(strings.TrimSpace(req.Category))
	if category == "" {
		category = existing.Category
	}
	if !validWellbeingCategories[category] {
		return WellbeingCaseDTO{}, fmt.Errorf("%w: kategori kasus tidak valid", ErrValidation)
	}

	summary := strings.TrimSpace(req.SummaryNeutral)
	if len(summary) > 255 {
		return WellbeingCaseDTO{}, fmt.Errorf("%w: ringkasan netral maksimal 255 karakter", ErrValidation)
	}

	leadID := req.LeadCounselorUserID
	if leadID == nil {
		leadID = existing.LeadCounselorUserID
	}

	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if leadID != nil && *leadID > 0 {
			uOK, err := s.repo.UserExistsActive(ctx, tx, *leadID)
			if err != nil {
				return err
			}
			if !uOK {
				return fmt.Errorf("%w: konselor penanggung jawab tidak ditemukan atau nonaktif", ErrValidation)
			}
		}
		if err := s.repo.UpdateWellbeingCase(ctx, tx, caseID, status, category, leadID, summary); err != nil {
			return err
		}
		sid := existing.StudentID
		return s.recordAudit(ctx, tx, actor, "UPDATE", "wellbeing", "wellbeing_case", caseID, &sid, existing, map[string]any{
			"status": status, "category": category, "summary_neutral": summary,
		}, fmt.Sprintf("Memperbarui kasus Wellbeing %s", existing.CaseCode))
	})
	if err != nil {
		return WellbeingCaseDTO{}, err
	}
	return s.repo.GetWellbeingCaseByID(ctx, s.db, caseID)
}

func (s *Service) AddWellbeingNote(ctx context.Context, actor iam.ActorContext, caseID int, req AddWellbeingNoteRequest) (WellbeingNoteDTO, error) {
	c, _, err := s.CheckWellbeingCaseAccess(ctx, actor, caseID, true)
	if err != nil {
		return WellbeingNoteDTO{}, err
	}

	noteBody := strings.TrimSpace(req.NoteBody)
	if noteBody == "" {
		return WellbeingNoteDTO{}, fmt.Errorf("%w: isi catatan konseling wajib diisi", ErrValidation)
	}
	noteType := strings.ToLower(strings.TrimSpace(req.NoteType))
	if noteType == "" {
		noteType = "counseling"
	}
	if !validWellbeingNoteTypes[noteType] {
		return WellbeingNoteDTO{}, fmt.Errorf("%w: tipe catatan tidak valid", ErrValidation)
	}
	followUp := strings.TrimSpace(req.FollowUpAction)

	isEncrypted := c.SensitivityTier == 3
	storedBody := noteBody
	storedFollowUp := followUp
	if isEncrypted {
		storedBody, err = s.cipher.Encrypt(noteBody)
		if err != nil {
			return WellbeingNoteDTO{}, err
		}
		if followUp != "" {
			storedFollowUp, err = s.cipher.Encrypt(followUp)
			if err != nil {
				return WellbeingNoteDTO{}, err
			}
		}
	}

	var noteID int
	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		id, err := s.repo.InsertWellbeingNote(ctx, tx, caseID, actor.UserID, noteType, storedBody, storedFollowUp, isEncrypted)
		if err != nil {
			return err
		}
		noteID = id
		if err := s.repo.TouchWellbeingCaseUpdated(ctx, tx, caseID); err != nil {
			return err
		}
		sid := c.StudentID
		return s.recordAudit(ctx, tx, actor, "CREATE", "wellbeing", "wellbeing_note", id, &sid, nil, map[string]any{
			"case_id":      caseID,
			"case_code":    c.CaseCode,
			"note_type":    noteType,
			"is_encrypted": isEncrypted,
		}, fmt.Sprintf("Menambah catatan %s pada kasus %s (Tier %d)", noteType, c.CaseCode, c.SensitivityTier))
	})
	if err != nil {
		return WellbeingNoteDTO{}, err
	}

	return WellbeingNoteDTO{
		ID:             noteID,
		CaseID:         caseID,
		AuthorUserID:   actor.UserID,
		AuthorName:     s.resolveActorName(actor),
		NoteType:       noteType,
		NoteBody:       noteBody,
		FollowUpAction: followUp,
		IsEncrypted:    isEncrypted,
		RecordedAt:     time.Now().Format("2006-01-02 15:04:05"),
	}, nil
}

func (s *Service) GrantWellbeingCaseACL(ctx context.Context, actor iam.ActorContext, caseID int, req GrantWellbeingACLRequest) ([]WellbeingCaseACLDTO, error) {
	c, _, err := s.CheckWellbeingCaseAccess(ctx, actor, caseID, true)
	if err != nil {
		return nil, err
	}
	if req.UserID <= 0 {
		return nil, fmt.Errorf("%w: user target ACL wajib dipilih", ErrValidation)
	}
	level := strings.ToLower(strings.TrimSpace(req.AccessLevel))
	if level == "" {
		level = "read"
	}
	if level != "read" && level != "write" {
		return nil, fmt.Errorf("%w: access_level harus 'read' atau 'write'", ErrValidation)
	}

	// Defense-in-depth: target user must be active and possess at least counseling/safeguarding read permission
	// so Superadmin IT, Bendahara, or non-wellbeing roles can never be granted Safeguarding ACL.
	targetPerms, err := s.resolvePermissionSet(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	if len(targetPerms) == 0 {
		return nil, fmt.Errorf("%w: pengguna target tidak ditemukan atau nonaktif", ErrValidation)
	}
	if !targetPerms["wellbeing.safeguarding.read"] && !targetPerms["wellbeing.counseling.read"] {
		return nil, fmt.Errorf("%w: pengguna target tidak memiliki peran Wellbeing/BK/Kepsek yang sah", ErrForbidden)
	}
	if level == "write" && !targetPerms["wellbeing.safeguarding.write"] && !targetPerms["wellbeing.counseling.write"] {
		return nil, fmt.Errorf("%w: pengguna target tidak memiliki izin tulis Wellbeing", ErrForbidden)
	}

	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.repo.UpsertWellbeingCaseACL(ctx, tx, caseID, req.UserID, level, actor.UserID); err != nil {
			return err
		}
		sid := c.StudentID
		return s.recordAudit(ctx, tx, actor, "GRANT_ACL", "wellbeing", "wellbeing_case_acl", caseID, &sid, nil, map[string]any{
			"case_code":    c.CaseCode,
			"target_user":  req.UserID,
			"access_level": level,
		}, fmt.Sprintf("Memberikan akses ACL (%s) kasus %s ke user #%d", level, c.CaseCode, req.UserID))
	})
	if err != nil {
		return nil, err
	}
	return s.repo.ListWellbeingCaseACL(ctx, s.db, caseID)
}

func (s *Service) RevokeWellbeingCaseACL(ctx context.Context, actor iam.ActorContext, caseID, targetUserID int) ([]WellbeingCaseACLDTO, error) {
	c, _, err := s.CheckWellbeingCaseAccess(ctx, actor, caseID, true)
	if err != nil {
		return nil, err
	}
	if targetUserID <= 0 {
		return nil, fmt.Errorf("%w: user target ACL tidak valid", ErrValidation)
	}
	if targetUserID == c.OpenedByUserID {
		return nil, fmt.Errorf("%w: pembuka kasus tidak dapat dicabut dari akses kasus", ErrValidation)
	}

	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.repo.DeleteWellbeingCaseACL(ctx, tx, caseID, targetUserID); err != nil {
			return err
		}
		sid := c.StudentID
		return s.recordAudit(ctx, tx, actor, "REVOKE_ACL", "wellbeing", "wellbeing_case_acl", caseID, &sid, map[string]any{
			"target_user": targetUserID,
		}, nil, fmt.Sprintf("Mencabut akses ACL kasus %s dari user #%d", c.CaseCode, targetUserID))
	})
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	return s.repo.ListWellbeingCaseACL(ctx, s.db, caseID)
}
