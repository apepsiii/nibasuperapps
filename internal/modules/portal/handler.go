package portal

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/finance"
	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

type Handler struct {
	svc        *Service
	financeSvc *finance.Service
}

func NewHandler(svc *Service, finSvc *finance.Service) *Handler {
	return &Handler{
		svc:        svc,
		financeSvc: finSvc,
	}
}

func NewHandlerFromDB(db interface{ Ping() error }) *Handler { return nil }

func actorFromContext(c echo.Context) iam.ActorContext {
	uid, _ := c.Get("user_id").(int)
	uname, _ := c.Get("user").(string)
	if uname == "" {
		uname, _ = c.Get("admin_user").(string)
	}
	fullName, _ := c.Get("full_name").(string)
	return iam.ActorContext{
		UserID:    uid,
		Username:  uname,
		FullName:  fullName,
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}
}

func mapError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, ErrValidation), errors.Is(err, finance.ErrValidation):
		return shared.Fail(c, http.StatusBadRequest, "validation_error", err.Error())
	case errors.Is(err, ErrUnauthorized):
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", err.Error())
	case errors.Is(err, ErrForbidden), errors.Is(err, finance.ErrForbidden):
		return shared.Fail(c, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, ErrNotFound), errors.Is(err, finance.ErrNotFound):
		return shared.Fail(c, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ErrConflict), errors.Is(err, finance.ErrConflict):
		return shared.Fail(c, http.StatusConflict, "conflict", err.Error())
	default:
		return shared.Fail(c, http.StatusInternalServerError, "internal_error", err.Error())
	}
}

func (h *Handler) Service() *Service {
	return h.svc
}

// --- MIDDLEWARE ---

func (h *Handler) RequireParentAuth(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		ck, err := c.Cookie(ParentSessionCookie)
		if err != nil || strings.TrimSpace(ck.Value) == "" {
			if strings.HasPrefix(c.Path(), "/api/") {
				return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Silakan masuk ke Portal Orang Tua terlebih dahulu")
			}
			return c.Redirect(http.StatusSeeOther, "/parent/login")
		}
		sess, err := h.svc.ResolveSession(c.Request().Context(), ck.Value)
		if err != nil {
			if strings.HasPrefix(c.Path(), "/api/") {
				return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi Portal Orang Tua telah berakhir")
			}
			return c.Redirect(http.StatusSeeOther, "/parent/login")
		}
		c.Set("parent_session", sess)
		return next(c)
	}
}

func parentSessionFromContext(c echo.Context) (ParentSession, bool) {
	sess, ok := c.Get("parent_session").(ParentSession)
	return sess, ok
}

// --- PARENT PORTAL PUBLIC & AUTHENTICATED HANDLERS ---

func (h *Handler) Login(c echo.Context) error {
	var req ParentLoginRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Format login tidak valid")
	}
	sess, err := h.svc.AuthenticateParent(c.Request().Context(), req, c.RealIP(), c.Request().UserAgent())
	if err != nil {
		return mapError(c, err)
	}
	isSecure := c.Request().TLS != nil || c.Request().Header.Get("X-Forwarded-Proto") == "https"
	c.SetCookie(&http.Cookie{
		Name:     ParentSessionCookie,
		Value:    sess.Token,
		Path:     "/",
		Expires:  time.Now().Add(7 * 24 * time.Hour),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecure,
	})
	return c.JSON(http.StatusOK, map[string]any{
		"status":      "success",
		"guardian_id": sess.GuardianID,
		"parent_name": sess.ParentName,
		"student_id":  sess.StudentID,
	})
}

func (h *Handler) Logout(c echo.Context) error {
	if ck, err := c.Cookie(ParentSessionCookie); err == nil {
		h.svc.LogoutSession(c.Request().Context(), ck.Value)
	}
	c.SetCookie(&http.Cookie{
		Name:     ParentSessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	return c.JSON(http.StatusOK, map[string]any{"status": "success"})
}

// GetParentInfo preserves compatibility with views/student/app.html while leveraging guardians + student_guardians.
func (h *Handler) GetParentInfo(c echo.Context) error {
	ck, err := c.Cookie(ParentSessionCookie)
	if err != nil || strings.TrimSpace(ck.Value) == "" {
		return c.JSON(http.StatusOK, map[string]any{"is_parent": false})
	}
	sess, err := h.svc.ResolveSession(c.Request().Context(), ck.Value)
	if err != nil {
		return c.JSON(http.StatusOK, map[string]any{"is_parent": false})
	}
	children, _ := h.svc.repo.ListChildrenForGuardian(c.Request().Context(), h.svc.db, sess.GuardianID, sess.ParentPhone)
	return c.JSON(http.StatusOK, map[string]any{
		"is_parent":         true,
		"guardian_id":       sess.GuardianID,
		"parent_name":       sess.ParentName,
		"parent_phone":      sess.ParentPhone,
		"active_student_id": sess.StudentID,
		"children":          children,
	})
}

func (h *Handler) SwitchActiveChild(c echo.Context) error {
	sess, ok := parentSessionFromContext(c)
	if !ok {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi orang tua tidak ditemukan")
	}
	var req struct {
		StudentID int `json:"student_id"`
	}
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "ID siswa tidak valid")
	}
	child, err := h.svc.SwitchChild(c.Request().Context(), sess, req.StudentID)
	if err != nil {
		return mapError(c, err)
	}
	if sCookie, sErr := c.Cookie("student_session"); sErr == nil && sCookie.Value != "" {
		_, _ = h.svc.db.Exec("UPDATE student_sessions SET student_id = ? WHERE token = ?", child.ID, sCookie.Value)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"status":            "success",
		"active_student_id": child.ID,
		"student_name":      child.Name,
		"message":           "Berhasil beralih ke data " + child.Name,
	})
}

func (h *Handler) GetOverview(c echo.Context) error {
	sess, ok := parentSessionFromContext(c)
	if !ok {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi orang tua tidak ditemukan")
	}
	reqSID, _ := strconv.Atoi(c.QueryParam("student_id"))
	data, err := h.svc.GetParentOverview(c.Request().Context(), sess, reqSID)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": data})
}

func (h *Handler) ChangePIN(c echo.Context) error {
	sess, ok := parentSessionFromContext(c)
	if !ok {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi orang tua tidak ditemukan")
	}
	var req ChangePINRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload PIN tidak valid")
	}
	if err := h.svc.ChangePIN(c.Request().Context(), sess, req); err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "message": "PIN Portal Orang Tua diperbarui"})
}

func (h *Handler) CreateGatewayOrder(c echo.Context) error {
	sess, ok := parentSessionFromContext(c)
	if !ok {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi orang tua tidak ditemukan")
	}
	var req finance.CreateGatewayOrderRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload pembayaran tidak valid")
	}
	targetStudentID := req.PayerID
	if targetStudentID <= 0 {
		targetStudentID = sess.StudentID
	}
	// Ownership check: verify target student belongs strictly to this guardian
	children, err := h.svc.repo.ListChildrenForGuardian(c.Request().Context(), h.svc.db, sess.GuardianID, sess.ParentPhone)
	if err != nil {
		return mapError(c, err)
	}
	allowed := false
	for _, ch := range children {
		if ch.ID == targetStudentID {
			allowed = true
			break
		}
	}
	if !allowed {
		return shared.Fail(c, http.StatusForbidden, "forbidden", "Anda tidak memiliki akses pembayaran untuk siswa ini")
	}
	req.PayerType = "student"
	req.PayerID = targetStudentID

	order, err := h.financeSvc.CreateGatewayOrder(c.Request().Context(), iam.ActorContext{
		Username:  "parent:" + sess.ParentPhone,
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}, req)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "data": order})
}

func (h *Handler) ParentListBookings(c echo.Context) error {
	sess, ok := parentSessionFromContext(c)
	if !ok {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi orang tua tidak ditemukan")
	}
	eventID, _ := strconv.Atoi(c.QueryParam("event_id"))
	data, err := h.svc.ListParentBookings(c.Request().Context(), sess, eventID)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": data})
}

func (h *Handler) ParentBookSlot(c echo.Context) error {
	sess, ok := parentSessionFromContext(c)
	if !ok {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi orang tua tidak ditemukan")
	}
	slotID, _ := strconv.Atoi(c.Param("slot_id"))
	var req BookSlotRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload booking tidak valid")
	}
	slot, err := h.svc.BookSlotAtomic(c.Request().Context(), sess, slotID, req, c.RealIP(), c.Request().UserAgent())
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": slot})
}

func (h *Handler) ParentCancelSlot(c echo.Context) error {
	sess, ok := parentSessionFromContext(c)
	if !ok {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi orang tua tidak ditemukan")
	}
	slotID, _ := strconv.Atoi(c.Param("slot_id"))
	if err := h.svc.CancelSlotBooking(c.Request().Context(), sess, slotID, c.RealIP(), c.Request().UserAgent()); err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success"})
}

// --- ADMIN BOOKING & BROADCAST HANDLERS ---

func (h *Handler) AdminListReferences(c echo.Context) error {
	refs, err := h.svc.ListReferences(c.Request().Context())
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": refs})
}

func (h *Handler) AdminListBookingEvents(c echo.Context) error {
	events, err := h.svc.ListBookingEvents(c.Request().Context(), false)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": events})
}

func (h *Handler) AdminCreateBookingEvent(c echo.Context) error {
	var req CreateBookingEventRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload acara booking tidak valid")
	}
	id, err := h.svc.CreateBookingEvent(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "id": id})
}

func (h *Handler) AdminDeleteBookingEvent(c echo.Context) error {
	id, _ := strconv.Atoi(c.Param("id"))
	if err := h.svc.DeleteBookingEvent(c.Request().Context(), actorFromContext(c), id); err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success"})
}

func (h *Handler) AdminListEventSlots(c echo.Context) error {
	eventID, _ := strconv.Atoi(c.Param("id"))
	slots, err := h.svc.ListEventSlots(c.Request().Context(), eventID)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": slots})
}

func (h *Handler) AdminGenerateEventSlots(c echo.Context) error {
	eventID, _ := strconv.Atoi(c.Param("id"))
	var req GenerateSlotsRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload generate slot tidak valid")
	}
	cnt, err := h.svc.GenerateEventSlots(c.Request().Context(), actorFromContext(c), eventID, req)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "created": cnt})
}

func (h *Handler) AdminPreviewBroadcast(c echo.Context) error {
	var req CreateBroadcastRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload preview broadcast tidak valid")
	}
	res, err := h.svc.PreviewBroadcast(c.Request().Context(), req.AudienceFilter, req.Channel)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": res})
}

func (h *Handler) AdminListBroadcasts(c echo.Context) error {
	pageReq := shared.ParsePageRequest(c, 20, true)
	page, err := h.svc.ListBroadcastCampaigns(c.Request().Context(), pageReq)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": page})
}

func (h *Handler) AdminGetBroadcastDetail(c echo.Context) error {
	id, _ := strconv.Atoi(c.Param("id"))
	detail, err := h.svc.GetBroadcastDetail(c.Request().Context(), id)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": detail})
}

func (h *Handler) AdminCreateBroadcast(c echo.Context) error {
	var req CreateBroadcastRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload broadcast tidak valid")
	}
	detail, err := h.svc.CreateAndSendBroadcast(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "data": detail})
}
