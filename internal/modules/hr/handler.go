package hr

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/internal/service"
	"nibasuperapps/pkg/utils"
)

// Handler exposes HTTP endpoints for HR Staff Profiles, Leave Requests, Cover Manager, Rooms, and Subject Departments.
type Handler struct {
	svc *Service
}

// NewHandler constructs an HR HTTP handler.
func NewHandler(db *sql.DB) *Handler {
	return &Handler{svc: NewService(db)}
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

func teacherActorFromContext(c echo.Context) iam.ActorContext {
	tid, _ := c.Get("teacher_id").(int)
	tname, _ := c.Get("teacher_name").(string)
	tnip, _ := c.Get("teacher_nip").(string)
	return iam.ActorContext{
		UserID:    tid,
		Username:  tnip,
		FullName:  tname,
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}
}

func parsePositiveID(c echo.Context, param string) (int, error) {
	v, err := strconv.Atoi(c.Param(param))
	if err != nil || v <= 0 {
		return 0, errors.New("ID tidak valid")
	}
	return v, nil
}

// Page renders the Admin HR & Cover Manager page.
func (h *Handler) Page(c echo.Context) error {
	return c.Render(http.StatusOK, "hr_cover.html", map[string]any{
		"PageTitle": "HR Staf, Cuti & Cover Manager",
	})
}

func (h *Handler) ListStaffDirectory(c echo.Context) error {
	items, err := h.svc.ListStaffHRDirectory(c.Request().Context())
	if err != nil {
		return shared.InternalError(c, "Gagal memuat direktori HR staf")
	}
	return shared.OK(c, items)
}

func (h *Handler) GetStaffHRProfile(c echo.Context) error {
	staffID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	bundle, err := h.svc.GetStaffHRBundle(c.Request().Context(), staffID)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Staf tidak ditemukan")
	}
	if err != nil {
		return shared.InternalError(c, "Gagal memuat profil HR staf")
	}
	return shared.OK(c, bundle)
}

func (h *Handler) UpsertStaffHRProfile(c echo.Context) error {
	staffID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req StaffHRProfile
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format profil HR tidak valid")
	}
	bundle, err := h.svc.UpsertStaffHRProfile(c.Request().Context(), actorFromContext(c), staffID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Staf tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, bundle, "Profil HR/GTK staf berhasil disimpan")
}

func (h *Handler) AddStaffDocument(c echo.Context) error {
	staffID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req CreateStaffDocumentRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format dokumen tidak valid")
	}
	doc, err := h.svc.AddStaffDocument(c.Request().Context(), actorFromContext(c), staffID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Staf tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.Created(c, doc, "Dokumen kepegawaian berhasil ditambahkan")
}

func (h *Handler) UpdateStaffDocument(c echo.Context) error {
	staffID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	docID, err := parsePositiveID(c, "doc_id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req CreateStaffDocumentRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format dokumen tidak valid")
	}
	doc, err := h.svc.UpdateStaffDocument(c.Request().Context(), actorFromContext(c), staffID, docID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Dokumen tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, doc, "Dokumen kepegawaian diperbarui")
}

func (h *Handler) UploadStaffDocumentFile(c echo.Context) error {
	staffID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	fh, err := c.FormFile("file")
	if err != nil {
		return shared.BadRequest(c, "File wajib dipilih")
	}
	if fh.Size > 10*1024*1024 {
		return shared.BadRequest(c, "Ukuran file maksimal 10MB")
	}
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	switch ext {
	case ".pdf", ".jpg", ".jpeg", ".png", ".webp", ".doc", ".docx":
	default:
		return shared.BadRequest(c, "Format file harus PDF, JPG, PNG, WEBP, atau DOC/DOCX")
	}
	src, err := fh.Open()
	if err != nil {
		return shared.BadRequest(c, "Gagal membaca file upload")
	}
	defer src.Close()
	validated, contentType, err := utils.ValidateDocumentFile(src, fh.Filename, fh.Size, 10*1024*1024)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	key := fmt.Sprintf("hr/staff_%d_%d%s", staffID, time.Now().UnixNano(), ext)
	url, err := service.NewStorageService(h.svc.db).UploadFile(c.Request().Context(), key, validated, contentType)
	if err != nil {
		return shared.BadRequest(c, "Gagal mengunggah file: "+err.Error())
	}
	return shared.OK(c, map[string]string{"url": url, "key": key}, "File berhasil diunggah")
}

func (h *Handler) DeleteStaffDocument(c echo.Context) error {
	staffID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	docID, err := parsePositiveID(c, "doc_id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	err = h.svc.DeleteStaffDocument(c.Request().Context(), actorFromContext(c), staffID, docID)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Dokumen tidak ditemukan")
	}
	if err != nil {
		return shared.InternalError(c, "Gagal menghapus dokumen")
	}
	return shared.OK(c, map[string]int{"id": docID}, "Dokumen dihapus")
}

func (h *Handler) ListLeaveRequests(c echo.Context) error {
	status := strings.TrimSpace(c.QueryParam("status"))
	staffID, _ := strconv.Atoi(c.QueryParam("staff_id"))
	pageReq := shared.ParsePageRequest(c, 50, true)
	page, err := h.svc.ListLeaveRequests(c.Request().Context(), status, staffID, pageReq)
	if err != nil {
		return shared.InternalError(c, "Gagal memuat daftar izin/cuti staf")
	}
	return shared.OKPaginated(c, page)
}

func (h *Handler) CreateLeaveRequest(c echo.Context) error {
	var req CreateLeaveRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format pengajuan izin/cuti tidak valid")
	}
	created, err := h.svc.CreateLeaveRequest(c.Request().Context(), actorFromContext(c), "user", req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Staf tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.Created(c, created, "Pengajuan izin/cuti staf berhasil dicatat")
}

func (h *Handler) ApproveLeaveRequest(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return shared.BadRequest(c, "ID izin tidak valid")
	}
	updated, covers, err := h.svc.ApproveLeaveRequest(c.Request().Context(), actorFromContext(c), id)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Pengajuan izin tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, map[string]any{
		"leave":          updated,
		"affected_slots": covers,
	}, "Izin staf disetujui dan slot jadwal terdampak telah terdeteksi")
}

func (h *Handler) RejectLeaveRequest(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return shared.BadRequest(c, "ID izin tidak valid")
	}
	updated, err := h.svc.RejectLeaveRequest(c.Request().Context(), actorFromContext(c), id)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Pengajuan izin tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, updated, "Pengajuan izin ditolak")
}

func (h *Handler) DetectAffectedSlots(c echo.Context) error {
	staffID, err := strconv.Atoi(strings.TrimSpace(c.QueryParam("staff_id")))
	if err != nil || staffID <= 0 {
		return shared.BadRequest(c, "staff_id wajib diisi")
	}
	startDate := strings.TrimSpace(c.QueryParam("start_date"))
	endDate := strings.TrimSpace(c.QueryParam("end_date"))
	if startDate == "" {
		startDate = time.Now().Format("2006-01-02")
	}
	if endDate == "" {
		endDate = startDate
	}
	slots, err := h.svc.DetectAffectedSlotsForRange(c.Request().Context(), staffID, startDate, endDate)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, slots)
}

func (h *Handler) ListCoverSlots(c echo.Context) error {
	startDate := strings.TrimSpace(c.QueryParam("start_date"))
	endDate := strings.TrimSpace(c.QueryParam("end_date"))
	status := strings.TrimSpace(c.QueryParam("status"))
	staffID, _ := strconv.Atoi(c.QueryParam("staff_id"))
	items, err := h.svc.ListCoverAssignments(c.Request().Context(), startDate, endDate, status, staffID)
	if err != nil {
		return shared.InternalError(c, "Gagal memuat daftar Cover Manager")
	}
	return shared.OK(c, items)
}

func (h *Handler) FindCoverCandidates(c echo.Context) error {
	coverID, _ := strconv.Atoi(c.QueryParam("cover_id"))
	coverDate := strings.TrimSpace(c.QueryParam("cover_date"))
	timetableID, _ := strconv.Atoi(c.QueryParam("timetable_id"))
	items, err := h.svc.FindAvailableCoverCandidates(c.Request().Context(), coverID, coverDate, timetableID)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Slot jadwal atau cover tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, items)
}

func (h *Handler) AssignCoverTeacher(c echo.Context) error {
	var req AssignCoverRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format penugasan cover tidak valid")
	}
	assigned, err := h.svc.AssignCoverTeacher(c.Request().Context(), actorFromContext(c), req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Slot jadwal atau cover tidak ditemukan")
	}
	if errors.Is(err, ErrConflict) {
		return shared.Conflict(c, err.Error())
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, assigned, "Guru pengganti berhasil ditugaskan")
}

func (h *Handler) UpdateCoverStatus(c echo.Context) error {
	coverID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req UpdateCoverStatusRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format status tidak valid")
	}
	err = h.svc.UpdateCoverStatus(c.Request().Context(), actorFromContext(c), coverID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Penugasan cover tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, map[string]any{"id": coverID, "status": req.Status}, "Status penugasan cover diperbarui")
}

func (h *Handler) ListDepartments(c echo.Context) error {
	items, err := h.svc.ListDepartments(c.Request().Context())
	if err != nil {
		return shared.InternalError(c, "Gagal memuat rumpun mata pelajaran")
	}
	return shared.OK(c, items)
}

func (h *Handler) CreateDepartment(c echo.Context) error {
	var req UpsertDepartmentRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format rumpun tidak valid")
	}
	created, err := h.svc.CreateDepartment(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.Created(c, created, "Rumpun mata pelajaran berhasil dibuat")
}

func (h *Handler) UpdateDepartment(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req UpsertDepartmentRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format rumpun tidak valid")
	}
	err = h.svc.UpdateDepartment(c.Request().Context(), actorFromContext(c), id, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Rumpun tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, map[string]int{"id": id}, "Rumpun mata pelajaran diperbarui")
}

func (h *Handler) ListRooms(c echo.Context) error {
	items, err := h.svc.ListRooms(c.Request().Context())
	if err != nil {
		return shared.InternalError(c, "Gagal memuat master ruangan")
	}
	return shared.OK(c, items)
}

func (h *Handler) CreateRoom(c echo.Context) error {
	var req UpsertRoomRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format ruangan tidak valid")
	}
	created, err := h.svc.CreateRoom(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.Created(c, created, "Ruangan berhasil dibuat")
}

func (h *Handler) UpdateRoom(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req UpsertRoomRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format ruangan tidak valid")
	}
	err = h.svc.UpdateRoom(c.Request().Context(), actorFromContext(c), id, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Ruangan tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, map[string]int{"id": id}, "Ruangan berhasil diperbarui")
}

// --- TEACHER PORTAL HANDLERS ---

func (h *Handler) TeacherListLeaveRequests(c echo.Context) error {
	tid, _ := c.Get("teacher_id").(int)
	if tid <= 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi guru tidak valid"})
	}
	pageReq := shared.ParsePageRequest(c, 30, true)
	page, err := h.svc.ListLeaveRequests(c.Request().Context(), "", tid, pageReq)
	if err != nil {
		return shared.InternalError(c, "Gagal memuat riwayat izin Anda")
	}
	return shared.OKPaginated(c, page)
}

func (h *Handler) TeacherCreateLeaveRequest(c echo.Context) error {
	tid, _ := c.Get("teacher_id").(int)
	if tid <= 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi guru tidak valid"})
	}
	var req CreateLeaveRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format pengajuan izin tidak valid")
	}
	req.StaffID = tid
	created, err := h.svc.CreateLeaveRequest(c.Request().Context(), teacherActorFromContext(c), "teacher", req)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.Created(c, created, "Pengajuan izin berhasil dikirim ke Kurikulum/HR")
}

func (h *Handler) TeacherListCoverAssignments(c echo.Context) error {
	tid, _ := c.Get("teacher_id").(int)
	if tid <= 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi guru tidak valid"})
	}
	items, err := ListTeacherCoverAssignments(c.Request().Context(), h.svc.db, tid)
	if err != nil {
		return shared.InternalError(c, "Gagal memuat daftar penugasan guru pengganti")
	}
	return shared.OK(c, items)
}
