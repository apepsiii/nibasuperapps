package central

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

// Handler exposes HTTP endpoints for NIBA Central BI, Early Warning Radar, and AI Q&A Analyst.
type Handler struct {
	svc     *Service
	iamRepo *iam.Repository
}

// NewHandler constructs a central BI Handler.
func NewHandler(db *sql.DB) *Handler {
	return &Handler{
		svc:     NewService(db),
		iamRepo: iam.NewRepository(db),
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

func (h *Handler) callerPermissions(c echo.Context) []string {
	if perms, ok := c.Get("user_permissions").([]string); ok && len(perms) > 0 {
		return perms
	}
	uid, _ := c.Get("user_id").(int)
	if uid > 0 {
		if perms, err := h.iamRepo.GetUserPermissions(c.Request().Context(), uid); err == nil {
			return perms
		}
	}
	return nil
}

func (h *Handler) Page(c echo.Context) error {
	return c.Render(http.StatusOK, "central_bi.html", map[string]any{
		"PageTitle": "NIBA Central BI & Early Warning Radar",
	})
}

func (h *Handler) GetKPIs(c echo.Context) error {
	res, err := h.svc.GetProjectedKPIs(c.Request().Context(), h.callerPermissions(c))
	if err != nil {
		return shared.InternalError(c, err.Error())
	}
	return shared.OK(c, res)
}

func (h *Handler) ListRiskRadar(c echo.Context) error {
	page := shared.ParsePageRequest(c, 25, true)
	snapshotDate := strings.TrimSpace(c.QueryParam("snapshot_date"))
	riskLevel := strings.TrimSpace(c.QueryParam("risk_level"))
	res, err := h.svc.ListRiskSnapshots(c.Request().Context(), h.callerPermissions(c), page, snapshotDate, riskLevel)
	if err != nil {
		return shared.InternalError(c, err.Error())
	}
	return shared.OKPaginated(c, res)
}

func (h *Handler) RecomputeRiskRadar(c echo.Context) error {
	var req struct {
		SnapshotDate string `json:"snapshot_date"`
	}
	_ = c.Bind(&req)
	cnt, snapDate, err := h.svc.RecomputeRiskSnapshots(c.Request().Context(), actorFromContext(c), req.SnapshotDate)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, map[string]any{
		"snapshot_date":   snapDate,
		"students_scored": cnt,
	}, "Snapshot Early Warning Radar berhasil dihitung ulang")
}

func (h *Handler) AskAIAnalyst(c echo.Context) error {
	var req AIAskRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload pertanyaan tidak valid")
	}
	res, err := h.svc.AskAnalyst(c.Request().Context(), actorFromContext(c), h.callerPermissions(c), req.Question)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, res)
}
