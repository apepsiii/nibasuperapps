package central

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

// Repository computes cross-module BI metrics and Early Warning Radar snapshots.
type Repository struct {
	db      *sql.DB
	dialect shared.Dialect
	iamRepo *iam.Repository
}

// NewRepository constructs a central BI repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{
		db:      db,
		dialect: shared.DetectDialect(db),
		iamRepo: iam.NewRepository(db),
	}
}

func (r *Repository) getActivePeriod(ctx context.Context) (id int, name string, sem int) {
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, semester FROM academic_years WHERE is_active = 1 ORDER BY id DESC LIMIT 1
	`).Scan(&id, &name, &sem)
	if err == nil {
		return id, name, sem
	}
	err = r.db.QueryRowContext(ctx, `
		SELECT id, name, semester FROM academic_years ORDER BY id DESC LIMIT 1
	`).Scan(&id, &name, &sem)
	if err == nil {
		return id, name, sem
	}
	return 1, "2026/2027", 1
}

// RecomputeRiskSnapshots calculates Early Warning risk scores for all active students in batched queries (zero N+1).
func (r *Repository) RecomputeRiskSnapshots(ctx context.Context, actor iam.ActorContext, snapshotDate string) (int, string, error) {
	if strings.TrimSpace(snapshotDate) == "" {
		snapshotDate = time.Now().Format("2006-01-02")
	}
	yearID, yearName, sem := r.getActivePeriod(ctx)
	endDT, err := time.Parse("2006-01-02", snapshotDate)
	if err != nil {
		return 0, snapshotDate, fmt.Errorf("tanggal snapshot tidak valid")
	}
	startStr, endExclStr := shared.HalfOpenDateRange(endDT.AddDate(0, 0, -29), endDT)

	// 1. Load all active students
	sRows, err := r.db.QueryContext(ctx, `SELECT id FROM students WHERE status = 'active' ORDER BY id ASC`)
	if err != nil {
		return 0, snapshotDate, err
	}
	var studentIDs []int
	for sRows.Next() {
		var sid int
		if sRows.Scan(&sid) == nil {
			studentIDs = append(studentIDs, sid)
		}
	}
	sRows.Close()
	if len(studentIDs) == 0 {
		return 0, snapshotDate, nil
	}

	// 2. Batch attendance counts in last 30 days (SARGable half-open range)
	presentMap := make(map[int]int)
	absentMap := make(map[int]int)
	if aRows, err := r.db.QueryContext(ctx, `
		SELECT student_id, COALESCE(status, ''), COUNT(*)
		FROM attendance_logs
		WHERE student_id IS NOT NULL AND student_id > 0
		  AND date >= ? AND date < ?
		GROUP BY student_id, status
	`, startStr, endExclStr); err == nil {
		for aRows.Next() {
			var sid, cnt int
			var st string
			if aRows.Scan(&sid, &st, &cnt) == nil {
				low := strings.ToLower(strings.TrimSpace(st))
				if strings.Contains(low, "alpa") || strings.Contains(low, "alpha") || low == "absent" {
					absentMap[sid] += cnt
				} else if strings.Contains(low, "hadir") || strings.Contains(low, "terlambat") || low == "present" || low == "late" {
					presentMap[sid] += cnt
				}
			}
		}
		aRows.Close()
	}

	// 3. Batch subject_grades below KKTP (default 75)
	belowKKTPMap := make(map[int]int)
	if hasSG, _ := shared.TableExists(ctx, r.db, r.dialect, "subject_grades"); hasSG {
		if gRows, err := r.db.QueryContext(ctx, `
			SELECT sg.student_id, COUNT(*)
			FROM subject_grades sg
			JOIN teacher_assignments ta ON ta.id = sg.assignment_id
			LEFT JOIN grading_schemes gs ON gs.subject_id = ta.subject_id AND gs.academic_year = ta.academic_year AND gs.semester = ta.semester
			WHERE ta.academic_year = ? AND ta.semester = ?
			  AND sg.final_score > 0
			  AND sg.final_score < COALESCE(gs.kktp, 75)
			GROUP BY sg.student_id
		`, yearName, sem); err == nil {
			for gRows.Next() {
				var sid, cnt int
				if gRows.Scan(&sid, &cnt) == nil {
					belowKKTPMap[sid] = cnt
				}
			}
			gRows.Close()
		}
	}

	// 4. Batch violation points in active semester
	violationPtsMap := make(map[int]int)
	if hasVP, _ := shared.TableExists(ctx, r.db, r.dialect, "student_violation_points"); hasVP {
		if vRows, err := r.db.QueryContext(ctx, `
			SELECT student_id, COALESCE(SUM(points), 0)
			FROM student_violation_points
			WHERE semester_id = ?
			GROUP BY student_id
		`, yearID); err == nil {
			for vRows.Next() {
				var sid, pts int
				if vRows.Scan(&sid, &pts) == nil {
					violationPtsMap[sid] = pts
				}
			}
			vRows.Close()
		}
	}

	// 5. Batch unpaid invoices (BIGINT)
	unpaidMap := make(map[int]int64)
	if hasInv, _ := shared.TableExists(ctx, r.db, r.dialect, "student_invoices"); hasInv {
		if iRows, err := r.db.QueryContext(ctx, `
			SELECT student_id, COALESCE(SUM(CASE WHEN amount > paid_amount THEN amount - paid_amount ELSE 0 END), 0)
			FROM student_invoices
			WHERE student_id IS NOT NULL AND status != 'paid' AND status != 'void'
			GROUP BY student_id
		`); err == nil {
			for iRows.Next() {
				var sid int
				var amt int64
				if iRows.Scan(&sid, &amt) == nil {
					unpaidMap[sid] = amt
				}
			}
			iRows.Close()
		}
	}

	// 6. Batch active wellbeing cases (internal risk weighting only; protected on read by RBAC projection)
	wbMap := make(map[int]bool)
	if hasWB, _ := shared.TableExists(ctx, r.db, r.dialect, "wellbeing_cases"); hasWB {
		if wRows, err := r.db.QueryContext(ctx, `
			SELECT DISTINCT student_id FROM wellbeing_cases WHERE status IN ('open', 'monitoring')
		`); err == nil {
			for wRows.Next() {
				var sid int
				if wRows.Scan(&sid) == nil {
					wbMap[sid] = true
				}
			}
			wRows.Close()
		}
	}

	upsertSQL := `
		INSERT INTO analytics_student_risk_snapshots (
			snapshot_date, academic_year_id, student_id,
			attendance_rate_30d, unexplained_absence_count, below_kktp_subject_count,
			missing_lms_task_count, violation_points_sem, has_active_wellbeing_case,
			unpaid_invoice_amount, risk_score, risk_level
		) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?)
		ON CONFLICT(snapshot_date, student_id) DO UPDATE SET
			academic_year_id = excluded.academic_year_id,
			attendance_rate_30d = excluded.attendance_rate_30d,
			unexplained_absence_count = excluded.unexplained_absence_count,
			below_kktp_subject_count = excluded.below_kktp_subject_count,
			violation_points_sem = excluded.violation_points_sem,
			has_active_wellbeing_case = excluded.has_active_wellbeing_case,
			unpaid_invoice_amount = excluded.unpaid_invoice_amount,
			risk_score = excluded.risk_score,
			risk_level = excluded.risk_level`
	if r.dialect.IsMySQL() {
		upsertSQL = `
		INSERT INTO analytics_student_risk_snapshots (
			snapshot_date, academic_year_id, student_id,
			attendance_rate_30d, unexplained_absence_count, below_kktp_subject_count,
			missing_lms_task_count, violation_points_sem, has_active_wellbeing_case,
			unpaid_invoice_amount, risk_score, risk_level
		) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			academic_year_id = VALUES(academic_year_id),
			attendance_rate_30d = VALUES(attendance_rate_30d),
			unexplained_absence_count = VALUES(unexplained_absence_count),
			below_kktp_subject_count = VALUES(below_kktp_subject_count),
			violation_points_sem = VALUES(violation_points_sem),
			has_active_wellbeing_case = VALUES(has_active_wellbeing_case),
			unpaid_invoice_amount = VALUES(unpaid_invoice_amount),
			risk_score = VALUES(risk_score),
			risk_level = VALUES(risk_level)`
	}

	processed := 0
	err = shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		for _, sid := range studentIDs {
			pres := presentMap[sid]
			abs := absentMap[sid]
			attRate := 100.0
			if total := pres + abs; total > 0 {
				attRate = math.Round((float64(pres)/float64(total))*10000) / 100
			}
			belowCnt := belowKKTPMap[sid]
			violPts := violationPtsMap[sid]
			unpaid := unpaidMap[sid]
			hasWB := 0
			if wbMap[sid] {
				hasWB = 1
			}

			// Weighted Risk Score (0..100)
			score := float64(abs)*12 + float64(belowCnt)*10 + float64(violPts)*0.5
			if hasWB == 1 {
				score += 20
			}
			if unpaid > 0 {
				score += 10
				if unpaid >= 1000000 {
					score += 10
				}
			}
			if score > 100 {
				score = 100
			}
			score = math.Round(score*100) / 100

			level := "low"
			switch {
			case score >= 75:
				level = "critical"
			case score >= 50:
				level = "high"
			case score >= 25:
				level = "medium"
			}

			if _, err := tx.ExecContext(txCtx, upsertSQL,
				snapshotDate, yearID, sid, attRate, abs, belowCnt,
				violPts, hasWB, unpaid, score, level,
			); err != nil {
				return err
			}
			processed++
		}

		if actor.UserID > 0 {
			_ = r.iamRepo.RecordAuditLog(txCtx, tx, iam.AuditLogInput{
				ActorType:  "user",
				ActorID:    actor.UserID,
				ActorName:  actor.DisplayName(),
				Action:     "RECOMPUTE_RISK",
				Module:     "central",
				EntityType: "analytics_student_risk_snapshots",
				NewValues:  map[string]any{"snapshot_date": snapshotDate, "students_scored": processed},
				IPAddress:  actor.IPAddress,
				UserAgent:  actor.UserAgent,
			})
		}
		return nil
	})
	return processed, snapshotDate, err
}

// GetProjectedKPIs queries ONLY domains authorized by PermScope (server-side RBAC projection).
func (r *Repository) GetProjectedKPIs(ctx context.Context, scope PermScope) (CentralKPIReport, error) {
	_, yearName, sem := r.getActivePeriod(ctx)
	today := time.Now()
	start30, endExcl30 := shared.HalfOpenDateRange(today.AddDate(0, 0, -29), today)

	report := CentralKPIReport{
		AcademicYearName: yearName,
		Semester:         sem,
		Scope:            scope,
	}

	// Risk summary (counts only — zero PII/wellbeing leak)
	var latestDate string
	_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(CAST(MAX(snapshot_date) AS CHAR), '') FROM analytics_student_risk_snapshots`).Scan(&latestDate)
	report.RiskSummary.LatestSnapshotDate = latestDate
	if latestDate != "" {
		rRows, err := r.db.QueryContext(ctx, `
			SELECT risk_level, COUNT(*)
			FROM analytics_student_risk_snapshots
			WHERE snapshot_date = ?
			GROUP BY risk_level
		`, latestDate)
		if err == nil {
			for rRows.Next() {
				var lvl string
				var cnt int
				if rRows.Scan(&lvl, &cnt) == nil {
					switch lvl {
					case "low":
						report.RiskSummary.LowCount = cnt
					case "medium":
						report.RiskSummary.MediumCount = cnt
					case "high":
						report.RiskSummary.HighCount = cnt
					case "critical":
						report.RiskSummary.CriticalCount = cnt
					}
				}
			}
			rRows.Close()
		}
	}

	if scope.Academic {
		k := &AcademicKPI{}
		_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM students WHERE status = 'active'`).Scan(&k.ActiveStudents)
		_ = r.db.QueryRowContext(ctx, `
			SELECT COALESCE(AVG(final_score), 0), COUNT(*)
			FROM subject_grades sg
			JOIN teacher_assignments ta ON ta.id = sg.assignment_id
			WHERE ta.academic_year = ? AND ta.semester = ? AND sg.final_score > 0
		`, yearName, sem).Scan(&k.AverageSubjectScore, &k.GradedEntries)
		k.AverageSubjectScore = math.Round(k.AverageSubjectScore*100) / 100
		_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pkl_placements WHERE academic_year = ?`, yearName).Scan(&k.ActivePKLStudents)
		report.Academic = k
	}

	if scope.Attendance {
		k := &AttendanceKPI{
			WindowStartDate: start30,
			WindowEndDate:   today.Format("2006-01-02"),
		}
		if aRows, err := r.db.QueryContext(ctx, `
			SELECT COALESCE(status, ''), COUNT(*)
			FROM attendance_logs
			WHERE student_id IS NOT NULL AND student_id > 0
			  AND date >= ? AND date < ?
			GROUP BY status
		`, start30, endExcl30); err == nil {
			for aRows.Next() {
				var st string
				var cnt int
				if aRows.Scan(&st, &cnt) == nil {
					k.TotalStudentLogs30d += cnt
					low := strings.ToLower(strings.TrimSpace(st))
					if strings.Contains(low, "alpa") || strings.Contains(low, "alpha") || low == "absent" {
						k.UnexplainedAbsent30d += cnt
					} else if strings.Contains(low, "hadir") || strings.Contains(low, "terlambat") || low == "present" || low == "late" {
						k.PresentOrLate30d += cnt
					}
				}
			}
			aRows.Close()
		}
		if k.TotalStudentLogs30d > 0 {
			k.AttendanceRate30d = math.Round((float64(k.PresentOrLate30d)/float64(k.TotalStudentLogs30d))*10000) / 100
		}
		report.Attendance = k
	}

	if scope.Pastoral {
		k := &PastoralKPI{}
		if hasAP, _ := shared.TableExists(ctx, r.db, r.dialect, "student_achievement_points"); hasAP {
			_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM student_achievement_points`).Scan(&k.AchievementEntries)
		}
		if hasVP, _ := shared.TableExists(ctx, r.db, r.dialect, "student_violation_points"); hasVP {
			_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(points), 0) FROM student_violation_points`).Scan(&k.ViolationEntries, &k.TotalViolationPts)
		}
		report.Pastoral = k
	}

	if scope.Finance {
		k := &FinanceKPI{}
		if hasInv, _ := shared.TableExists(ctx, r.db, r.dialect, "student_invoices"); hasInv {
			_ = r.db.QueryRowContext(ctx, `
				SELECT COUNT(*), COALESCE(SUM(CASE WHEN amount > paid_amount THEN amount - paid_amount ELSE 0 END), 0)
				FROM student_invoices WHERE status != 'paid' AND status != 'void'
			`).Scan(&k.UnpaidInvoiceCount, &k.UnpaidInvoicesAmount)
		}
		if hasPay, _ := shared.TableExists(ctx, r.db, r.dialect, "payment_transactions"); hasPay {
			_ = r.db.QueryRowContext(ctx, `
				SELECT COALESCE(SUM(total_amount), 0) FROM payment_transactions
				WHERE voided_at IS NULL AND paid_at >= ? AND paid_at < ?
			`, start30+" 00:00:00", endExcl30+" 00:00:00").Scan(&k.CollectedAmount30d)
		}
		if hasSav, _ := shared.TableExists(ctx, r.db, r.dialect, "student_savings_accounts"); hasSav {
			_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(balance), 0) FROM student_savings_accounts`).Scan(&k.TotalStudentSavings)
		}
		if hasExp, _ := shared.TableExists(ctx, r.db, r.dialect, "finance_expenses"); hasExp {
			_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM finance_expenses`).Scan(&k.TotalExpensesAmount)
		}
		if hasBud, _ := shared.TableExists(ctx, r.db, r.dialect, "department_budgets"); hasBud {
			_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(allocated_amount), 0) FROM department_budgets WHERE academic_year = ?`, yearName).Scan(&k.DepartmentBudgetLimit)
		}
		report.Finance = k
	}

	if scope.Sarpras {
		k := &SarprasKPI{}
		if hasA, _ := shared.TableExists(ctx, r.db, r.dialect, "assets"); hasA {
			_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(purchase_price), 0) FROM assets`).Scan(&k.TotalAssets, &k.TotalAssetValue)
		}
		if hasM, _ := shared.TableExists(ctx, r.db, r.dialect, "asset_maintenance_tickets"); hasM {
			_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM asset_maintenance_tickets WHERE status IN ('open', 'in_progress')`).Scan(&k.OpenMaintenanceCount)
		}
		report.Sarpras = k
	}

	if scope.PPDB {
		k := &PPDBKPI{}
		if hasP, _ := shared.TableExists(ctx, r.db, r.dialect, "ppdb_applicants"); hasP {
			_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ppdb_applicants`).Scan(&k.TotalApplicants)
			_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ppdb_applicants WHERE stage = 'accepted' OR status = 'accepted'`).Scan(&k.AcceptedCount)
			_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ppdb_applicants WHERE stage = 'paid_rereg'`).Scan(&k.PaidReregCount)
			_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ppdb_applicants WHERE stage = 'enrolled' OR status = 'converted'`).Scan(&k.EnrolledCount)
		}
		report.PPDB = k
	}

	if scope.Alumni {
		k := &AlumniKPI{}
		if rows, err := r.db.QueryContext(ctx, `SELECT current_activity, COUNT(*), COALESCE(SUM(is_relevant_to_major), 0) FROM alumni_profiles GROUP BY current_activity`); err == nil {
			relTotal := 0
			for rows.Next() {
				var act string
				var cnt, rel int
				if rows.Scan(&act, &cnt, &rel) == nil {
					k.TotalAlumni += cnt
					relTotal += rel
					switch act {
					case "working":
						k.WorkingCount = cnt
					case "studying":
						k.StudyingCount = cnt
					case "entrepreneur":
						k.EntrepreneurCnt = cnt
					}
				}
			}
			rows.Close()
			if k.TotalAlumni > 0 {
				k.RelevancePercent = math.Round((float64(relTotal)/float64(k.TotalAlumni))*10000) / 100
			}
		}
		report.Alumni = k
	}

	// STRICT PRIVACY WALL: only execute Wellbeing/Medical queries if explicitly permitted!
	if scope.Wellbeing {
		k := &WellbeingKPI{}
		if hasWB, _ := shared.TableExists(ctx, r.db, r.dialect, "wellbeing_cases"); hasWB {
			_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM wellbeing_cases WHERE status = 'open'`).Scan(&k.OpenCasesCount)
			_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM wellbeing_cases WHERE status = 'monitoring'`).Scan(&k.MonitoringCasesCount)
		}
		report.Wellbeing = k
	}

	if scope.Medical {
		k := &MedicalKPI{}
		if hasMed, _ := shared.TableExists(ctx, r.db, r.dialect, "uks_visit_logs"); hasMed {
			_ = r.db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM uks_visit_logs WHERE visited_at >= ? AND visited_at < ?
			`, start30+" 00:00:00", endExcl30+" 00:00:00").Scan(&k.UKSVisits30d)
		}
		report.Medical = k
	}

	return report, nil
}

// ListRiskSnapshots returns keyset-paginated student risk radar items strictly projected by PermScope.
func (r *Repository) ListRiskSnapshots(ctx context.Context, scope PermScope, page shared.PageRequest, snapshotDate, riskLevel string) (shared.PageResponse[StudentRiskSnapshot], error) {
	page = page.Normalize()
	if strings.TrimSpace(snapshotDate) == "" {
		_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(CAST(MAX(snapshot_date) AS CHAR), '') FROM analytics_student_risk_snapshots`).Scan(&snapshotDate)
	}
	cond, args, err := shared.CursorCondition("rs.id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[StudentRiskSnapshot]{}, err
	}
	if cond == "" {
		cond = "1=1"
	}
	if strings.TrimSpace(snapshotDate) != "" {
		cond += " AND rs.snapshot_date = ?"
		args = append(args, strings.TrimSpace(snapshotDate))
	}
	if strings.TrimSpace(riskLevel) != "" {
		cond += " AND rs.risk_level = ?"
		args = append(args, strings.TrimSpace(riskLevel))
	}

	args = append(args, page.FetchLimit())
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT rs.id, COALESCE(CAST(rs.snapshot_date AS CHAR), ''), rs.academic_year_id, rs.student_id,
		       COALESCE(s.nis, ''), COALESCE(s.name, ''), COALESCE(cl.name, ''),
		       rs.attendance_rate_30d, rs.unexplained_absence_count, rs.below_kktp_subject_count,
		       rs.missing_lms_task_count, rs.violation_points_sem,
		       rs.has_active_wellbeing_case, rs.unpaid_invoice_amount,
		       rs.risk_score, rs.risk_level
		FROM analytics_student_risk_snapshots rs
		JOIN students s ON s.id = rs.student_id
		LEFT JOIN classes cl ON cl.id = s.class_id
		WHERE %s
		ORDER BY rs.id DESC
		LIMIT ?
	`, cond), args...)
	if err != nil {
		return shared.PageResponse[StudentRiskSnapshot]{}, err
	}
	defer rows.Close()

	items := make([]StudentRiskSnapshot, 0)
	for rows.Next() {
		var row StudentRiskSnapshot
		var wbInt int
		var unpaid int64
		if err := rows.Scan(
			&row.ID, &row.SnapshotDate, &row.AcademicYearID, &row.StudentID,
			&row.StudentNIS, &row.StudentName, &row.ClassName,
			&row.AttendanceRate30d, &row.UnexplainedAbsenceCount, &row.BelowKKTPSubjectCount,
			&row.MissingLMSTaskCount, &row.ViolationPointsSem,
			&wbInt, &unpaid,
			&row.RiskScore, &row.RiskLevel,
		); err != nil {
			return shared.PageResponse[StudentRiskSnapshot]{}, err
		}
		if scope.Wellbeing {
			b := wbInt == 1
			row.HasActiveWellbeingCase = &b
		}
		if scope.Finance {
			u := unpaid
			row.UnpaidInvoiceAmount = &u
		}
		items = append(items, row)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[StudentRiskSnapshot]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(x StudentRiskSnapshot) int64 { return x.ID }), nil
}
