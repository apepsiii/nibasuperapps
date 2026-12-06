package central

import (
	"context"
	"database/sql"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

// Service orchestrates NIBA Central BI analytics, snapshots, and RBAC-safe AI Q&A.
type Service struct {
	repo *Repository
}

// NewService constructs a central BI Service.
func NewService(db *sql.DB) *Service {
	return &Service{repo: NewRepository(db)}
}

// BuildScopeFromPermissions converts caller RBAC permission strings into domain visibility flags.
func BuildScopeFromPermissions(perms []string) PermScope {
	has := make(map[string]bool, len(perms))
	for _, p := range perms {
		has[p] = true
	}
	return PermScope{
		Academic:   has["academic.master.read"] || has["students.basic.read"] || has["students.buku_induk.read"],
		Attendance: has["attendance.logs.read"],
		Pastoral:   has["pastoral.points.read"],
		Finance:    has["finance.reports.read"] || has["finance.invoices.read"],
		Sarpras:    has["sarpras.assets.read"],
		PPDB:       has["ppdb.applicants.read"],
		Alumni:     has["academic.alumni.read"],
		Wellbeing:  has["wellbeing.general_note.read"] || has["wellbeing.counseling.read"] || has["wellbeing.safeguarding.read"],
		Medical:    has["medical.records.read"] || has["medical.emergency.read"],
	}
}

func (s *Service) RecomputeRiskSnapshots(ctx context.Context, actor iam.ActorContext, snapshotDate string) (int, string, error) {
	return s.repo.RecomputeRiskSnapshots(ctx, actor, snapshotDate)
}

func (s *Service) GetProjectedKPIs(ctx context.Context, perms []string) (CentralKPIReport, error) {
	scope := BuildScopeFromPermissions(perms)
	return s.repo.GetProjectedKPIs(ctx, scope)
}

func (s *Service) ListRiskSnapshots(ctx context.Context, perms []string, page shared.PageRequest, snapshotDate, riskLevel string) (shared.PageResponse[StudentRiskSnapshot], error) {
	scope := BuildScopeFromPermissions(perms)
	return s.repo.ListRiskSnapshots(ctx, scope, page, snapshotDate, riskLevel)
}
