package academic

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

// Handler exposes HTTP endpoints for Epic 7 academic e-Rapor SMK, P5 Sub-Elements, PKL/DUDI, Rollover, and Alumni.
type Handler struct {
	svc *Service
	db  *sql.DB
}

// NewHandler constructs an academic Handler.
func NewHandler(db *sql.DB) *Handler {
	return &Handler{
		svc: NewService(db),
		db:  db,
	}
}

func actorFromContext(c echo.Context) iam.ActorContext {
	uid, _ := c.Get("user_id").(int)
	uname, _ := c.Get("user").(string)
	fullName, _ := c.Get("full_name").(string)
	return iam.ActorContext{
		UserID:    uid,
		Username:  uname,
		FullName:  fullName,
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}
}

func teacherStaffIDFromContext(c echo.Context) int {
	if tid, ok := c.Get("teacher_id").(int); ok && tid > 0 {
		return tid
	}
	if tid, ok := c.Get("teacher_staff_id").(int); ok && tid > 0 {
		return tid
	}
	return 0
}

func mapServiceError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, ErrForbiddenAssignment):
		return shared.Forbidden(c, err.Error())
	case errors.Is(err, ErrInvalidInput):
		return shared.BadRequest(c, err.Error())
	case errors.Is(err, sql.ErrNoRows):
		return shared.NotFound(c, "Data tidak ditemukan atau bukan kewenangan Anda")
	default:
		return shared.InternalError(c, err.Error())
	}
}

// --- TP / Learning Objectives ---

func (h *Handler) ListLearningObjectives(c echo.Context) error {
	subjectID, _ := strconv.Atoi(c.QueryParam("subject_id"))
	yearID, _ := strconv.Atoi(c.QueryParam("academic_year_id"))
	gradeLevel := strings.TrimSpace(c.QueryParam("grade_level"))
	items, err := h.svc.ListLearningObjectives(c.Request().Context(), subjectID, yearID, gradeLevel)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, items)
}

func (h *Handler) CreateLearningObjective(isTeacher bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req LearningObjective
		if err := c.Bind(&req); err != nil {
			return shared.BadRequest(c, "Payload TP tidak valid")
		}
		if isTeacher {
			tid := teacherStaffIDFromContext(c)
			if tid > 0 {
				req.CreatedByStaffID = &tid
			}
		}
		id, err := h.svc.CreateLearningObjective(c.Request().Context(), actorFromContext(c), req)
		if err != nil {
			return mapServiceError(c, err)
		}
		return shared.Created(c, map[string]int{"id": id}, "Tujuan Pembelajaran berhasil ditambahkan")
	}
}

// --- Assessment Plans & TP Scores ---

func (h *Handler) ListAssessmentPlans(isTeacher bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, _ := strconv.Atoi(c.QueryParam("assignment_id"))
		if assignmentID <= 0 {
			assignmentID, _ = strconv.Atoi(c.Param("assignment_id"))
		}
		if assignmentID <= 0 {
			return shared.BadRequest(c, "assignment_id wajib diisi")
		}
		items, err := h.svc.ListAssessmentPlans(c.Request().Context(), teacherStaffIDFromContext(c), isTeacher, assignmentID)
		if err != nil {
			return mapServiceError(c, err)
		}
		return shared.OK(c, items)
	}
}

func (h *Handler) CreateAssessmentPlan(isTeacher bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req AssessmentPlan
		if err := c.Bind(&req); err != nil {
			return shared.BadRequest(c, "Payload rencana penilaian tidak valid")
		}
		id, err := h.svc.CreateAssessmentPlan(c.Request().Context(), teacherStaffIDFromContext(c), isTeacher, req)
		if err != nil {
			return mapServiceError(c, err)
		}
		return shared.Created(c, map[string]int{"id": id}, "Rencana penilaian berhasil dibuat")
	}
}

func (h *Handler) GetTPMatrix(isTeacher bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, _ := strconv.Atoi(c.Param("assignment_id"))
		if assignmentID <= 0 {
			return shared.BadRequest(c, "assignment_id tidak valid")
		}
		info, rows, err := h.svc.GetTPMatrix(c.Request().Context(), teacherStaffIDFromContext(c), isTeacher, assignmentID)
		if err != nil {
			return mapServiceError(c, err)
		}
		return shared.OKWithMeta(c, rows, map[string]any{"assignment": info})
	}
}

func (h *Handler) SaveTPScores(isTeacher bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, _ := strconv.Atoi(c.Param("assignment_id"))
		if assignmentID <= 0 {
			return shared.BadRequest(c, "assignment_id tidak valid")
		}
		var req struct {
			AutoDescribe bool             `json:"auto_describe"`
			Items        []StudentTPScore `json:"items"`
		}
		if err := c.Bind(&req); err != nil {
			return shared.BadRequest(c, "Payload nilai TP tidak valid")
		}
		cnt, err := h.svc.SaveTPScoresAndGenerateDescriptions(
			c.Request().Context(),
			teacherStaffIDFromContext(c),
			isTeacher,
			assignmentID,
			req.Items,
			req.AutoDescribe,
		)
		if err != nil {
			return mapServiceError(c, err)
		}
		return shared.OK(c, map[string]int{"saved_count": cnt}, "Nilai TP berhasil disimpan")
	}
}

func (h *Handler) GenerateDescriptions(isTeacher bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, _ := strconv.Atoi(c.Param("assignment_id"))
		if assignmentID <= 0 {
			return shared.BadRequest(c, "assignment_id tidak valid")
		}
		cnt, err := h.svc.GenerateEraporDescriptions(c.Request().Context(), teacherStaffIDFromContext(c), isTeacher, assignmentID)
		if err != nil {
			return mapServiceError(c, err)
		}
		return shared.OK(c, map[string]int{"updated_count": cnt}, "Auto-deskripsi e-Rapor berhasil disusun")
	}
}

// --- Excel Template Export & Leger Import ---

func (h *Handler) ExportEraporTemplateExcel(isTeacher bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, _ := strconv.Atoi(c.Param("assignment_id"))
		if assignmentID <= 0 {
			return shared.BadRequest(c, "assignment_id tidak valid")
		}
		data, filename, err := h.svc.GenerateEraporTemplateExcel(
			c.Request().Context(),
			actorFromContext(c),
			assignmentID,
			teacherStaffIDFromContext(c),
			isTeacher,
		)
		if err != nil {
			return mapServiceError(c, err)
		}
		c.Response().Header().Set(echo.HeaderContentDisposition, `attachment; filename="`+filename+`"`)
		return c.Blob(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
	}
}

func (h *Handler) ImportEraporLegerExcel(isTeacher bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, _ := strconv.Atoi(c.Param("assignment_id"))
		if assignmentID <= 0 {
			return shared.BadRequest(c, "assignment_id tidak valid")
		}
		fileHeader, err := c.FormFile("file")
		if err != nil || fileHeader == nil {
			return shared.BadRequest(c, "Berkas Excel leger (.xlsx) wajib diunggah")
		}
		f, err := fileHeader.Open()
		if err != nil {
			return shared.BadRequest(c, "Gagal membaca berkas unggahan")
		}
		defer f.Close()

		cnt, err := h.svc.ImportEraporLegerExcel(
			c.Request().Context(),
			actorFromContext(c),
			assignmentID,
			teacherStaffIDFromContext(c),
			isTeacher,
			f,
		)
		if err != nil {
			return mapServiceError(c, err)
		}
		return shared.OK(c, map[string]int{"imported_rows": cnt}, "Leger e-Rapor berhasil diimpor")
	}
}

// --- P5 Sub-Elements ---

func (h *Handler) ListP5SubElements(c echo.Context) error {
	projectID, _ := strconv.Atoi(c.QueryParam("project_id"))
	if projectID <= 0 {
		projectID, _ = strconv.Atoi(c.Param("project_id"))
	}
	if projectID <= 0 {
		return shared.BadRequest(c, "project_id wajib diisi")
	}
	items, err := h.svc.ListP5SubElements(c.Request().Context(), projectID)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, items)
}

func (h *Handler) CreateP5SubElement(c echo.Context) error {
	var req P5SubElement
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload sub-elemen P5 tidak valid")
	}
	id, err := h.svc.CreateP5SubElement(c.Request().Context(), req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.Created(c, map[string]int{"id": id}, "Sub-elemen P5 ditambahkan")
}

func (h *Handler) SaveP5SubElementScores(c echo.Context) error {
	var req struct {
		Items []P5StudentSubElementScore `json:"items"`
	}
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload nilai sub-elemen P5 tidak valid")
	}
	cnt, err := h.svc.SaveP5SubElementScores(c.Request().Context(), req.Items)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, map[string]int{"saved_count": cnt}, "Nilai sub-elemen P5 berhasil disimpan")
}

// --- PKL / DUDI V2 ---

func (h *Handler) ListPKLIndustries(c echo.Context) error {
	items, err := h.svc.ListPKLIndustries(c.Request().Context())
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, items)
}

func (h *Handler) CreatePKLIndustry(c echo.Context) error {
	var req PKLIndustryV2
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload DUDI tidak valid")
	}
	id, err := h.svc.CreatePKLIndustry(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.Created(c, map[string]int{"id": id}, "Mitra DUDI berhasil ditambahkan")
}

func (h *Handler) ListPKLPlacements(forTeacher bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		year := strings.TrimSpace(c.QueryParam("academic_year"))
		mentorID := 0
		if forTeacher {
			mentorID = teacherStaffIDFromContext(c)
		}
		items, err := h.svc.ListPKLPlacements(c.Request().Context(), year, mentorID)
		if err != nil {
			return mapServiceError(c, err)
		}
		return shared.OK(c, items)
	}
}

func (h *Handler) GradePKLPlacementDual(enforceMentor bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		var req PKLPlacementV2
		if err := c.Bind(&req); err != nil {
			return shared.BadRequest(c, "Payload penilaian PKL tidak valid")
		}
		updated, err := h.svc.GradePKLPlacementDual(c.Request().Context(), id, teacherStaffIDFromContext(c), enforceMentor, req)
		if err != nil {
			return mapServiceError(c, err)
		}
		return shared.OK(c, updated, "Nilai PKL DUDI & Sekolah berhasil disimpan")
	}
}

// --- Grade Targets, External Assessments, Mapping & Sync Logs ---

func (h *Handler) UpsertGradeTarget(c echo.Context) error {
	var req StudentGradeTarget
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload target nilai tidak valid")
	}
	if err := h.svc.UpsertGradeTarget(c.Request().Context(), req); err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, map[string]string{"status": "saved"}, "Target nilai siswa disimpan")
}

func (h *Handler) CreateExternalAssessment(c echo.Context) error {
	var req ExternalAssessment
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload asesmen eksternal tidak valid")
	}
	id, err := h.svc.CreateExternalAssessment(c.Request().Context(), req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.Created(c, map[string]int{"id": id}, "Asesmen eksternal disimpan")
}

func (h *Handler) ListExternalAssessments(c echo.Context) error {
	sid, _ := strconv.Atoi(c.QueryParam("student_id"))
	yid, _ := strconv.Atoi(c.QueryParam("academic_year_id"))
	items, err := h.svc.ListExternalAssessments(c.Request().Context(), sid, yid)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, items)
}

func (h *Handler) UpsertSyncMapping(c echo.Context) error {
	var req EraporSyncMapping
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload mapping e-Rapor tidak valid")
	}
	if err := h.svc.UpsertMapping(c.Request().Context(), actorFromContext(c), req); err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, map[string]string{"status": "mapped"}, "Mapping e-Rapor tersimpan")
}

func (h *Handler) ListSyncLogs(c echo.Context) error {
	page := shared.ParsePageRequest(c, 25, true)
	res, err := h.svc.ListSyncLogs(c.Request().Context(), page)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OKPaginated(c, res)
}

// --- Local Operator Agent Bridge (V2-028) ---

func (h *Handler) authorizeAgentRequest(c echo.Context) bool {
	token := strings.TrimSpace(c.Request().Header.Get("X-Agent-Token"))
	if token == "" {
		auth := strings.TrimSpace(c.Request().Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			token = strings.TrimSpace(auth[7:])
		}
	}
	if token == "" {
		return false
	}
	var expected string
	if err := h.db.QueryRowContext(c.Request().Context(),
		`SELECT setting_value FROM attendance_settings WHERE setting_key IN ('erapor_agent_token', 'device_token') ORDER BY CASE WHEN setting_key = 'erapor_agent_token' THEN 0 ELSE 1 END LIMIT 1`,
	).Scan(&expected); err != nil || strings.TrimSpace(expected) == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(strings.TrimSpace(expected))) == 1
}

func (h *Handler) AgentGetBundle(c echo.Context) error {
	if !h.authorizeAgentRequest(c) {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Token agent e-Rapor tidak valid")
	}
	bundle, err := h.svc.LoadAgentSyncBundle(c.Request().Context())
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, bundle)
}

func (h *Handler) AgentAckSync(c echo.Context) error {
	if !h.authorizeAgentRequest(c) {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Token agent e-Rapor tidak valid")
	}
	var req struct {
		AssignmentIDs []int  `json:"assignment_ids"`
		Status        string `json:"status"`
		Notes         string `json:"notes"`
		Method        string `json:"method"`
	}
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload ACK agent tidak valid")
	}
	if err := h.svc.AcknowledgeAgentSync(c.Request().Context(), nil, req.AssignmentIDs, req.Status, req.Notes, req.Method); err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, map[string]string{"status": "recorded"}, "Log sinkronisasi agent tercatat")
}
