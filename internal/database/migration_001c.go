package database

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"nibasuperapps/internal/modules/shared"
)

func migration001cPeriodAndPointsConsolidation() Migration {
	return Migration{
		Version: "001c_v2_period_and_points_consolidation",
		Name:    "consolidate_semesters_academic_years_and_migrate_legacy_points",
		SQLite:  []string{"SELECT 1"},
		MySQL:   []string{"SELECT 1"},
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			return ConsolidatePeriodsAndLegacyPoints(ctx, exec, dialect)
		},
	}
}

// ConsolidatePeriodsAndLegacyPoints ensures dual-engine schema alignment for
// academic_years <-> semesters, backfills academic_year_id on V2 score/point
// tables, and idempotently migrates remaining student_points balances.
func ConsolidatePeriodsAndLegacyPoints(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	intT := "INTEGER"
	if dialect.IsMySQL() {
		intT = "INT"
	}

	semDDL := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS semesters (
		id %s,
		name VARCHAR(120) NOT NULL,
		academic_year VARCHAR(30) NOT NULL,
		start_date DATE NOT NULL,
		end_date DATE NOT NULL,
		is_active %s NOT NULL DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)%s`, dialect.AutoIncrementPK(), dialect.BooleanType(), dialect.TableOptions())
	if _, err := exec.ExecContext(ctx, semDDL); err != nil {
		return fmt.Errorf("ensure semesters table: %w", err)
	}

	periodTables := []string{
		"semesters",
		"semester_scores",
		"attendance_streaks",
		"violation_redemptions",
		"student_achievement_points",
		"student_violation_points",
	}
	for _, tbl := range periodTables {
		exists, err := tableExists(ctx, exec, dialect, tbl)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		if err := AddColumnIfNotExists(ctx, exec, dialect, tbl, "academic_year_id", intT+" NULL"); err != nil {
			return err
		}
	}

	if err := CreateIndexIfNotExists(ctx, exec, dialect, "semesters", "idx_semesters_academic_year_id", "academic_year_id", false); err != nil {
		return err
	}
	for _, ptbl := range []struct {
		table string
		index string
	}{
		{"student_achievement_points", "idx_ach_points_student_ay"},
		{"student_violation_points", "idx_viol_points_student_ay"},
	} {
		exists, err := tableExists(ctx, exec, dialect, ptbl.table)
		if err != nil {
			return err
		}
		if exists {
			if err := CreateIndexIfNotExists(ctx, exec, dialect, ptbl.table, ptbl.index, "student_id, academic_year_id", false); err != nil {
				return err
			}
		}
	}

	if err := SyncPeriods(ctx, exec, dialect); err != nil {
		return fmt.Errorf("sync semesters and academic_years: %w", err)
	}
	if err := MigrateLegacyStudentPoints(ctx, exec, dialect); err != nil {
		return fmt.Errorf("migrate legacy student_points: %w", err)
	}
	return nil
}

func normalizeDateVal(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return ""
}

func defaultPeriodDates(academicYear string, semester int) (string, string) {
	startYear := time.Now().Year()
	parts := strings.Split(strings.TrimSpace(academicYear), "/")
	if len(parts) > 0 {
		if y, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil && y >= 2000 && y <= 2100 {
			startYear = y
		}
	}
	if semester == 2 {
		return fmt.Sprintf("%04d-01-01", startYear+1), fmt.Sprintf("%04d-06-30", startYear+1)
	}
	return fmt.Sprintf("%04d-07-01", startYear), fmt.Sprintf("%04d-12-31", startYear)
}

func semesterLabel(semester int) string {
	if semester == 2 {
		return "Semester Genap"
	}
	return "Semester Ganjil"
}

func inferSemesterNumber(name string) int {
	lower := strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(lower, "genap") || strings.Contains(lower, "2") {
		return 2
	}
	return 1
}

type syncAcademicYearRow struct {
	ID        int
	Name      string
	Semester  int
	IsActive  int
	StartDate string
	EndDate   string
}

type syncSemesterRow struct {
	ID             int
	Name           string
	AcademicYear   string
	StartDate      string
	EndDate        string
	IsActive       int
	AcademicYearID int
}

// SyncPeriods synchronizes academic_years (canonical source) with semesters and
// backfills academic_year_id across legacy semester-scoped tables.
func SyncPeriods(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	hasAY, err := tableExists(ctx, exec, dialect, "academic_years")
	if err != nil || !hasAY {
		return err
	}
	hasSem, err := tableExists(ctx, exec, dialect, "semesters")
	if err != nil || !hasSem {
		return err
	}

	ayRows, err := exec.QueryContext(ctx, `SELECT id, name, semester, is_active, COALESCE(start_date,''), COALESCE(end_date,'') FROM academic_years ORDER BY id ASC`)
	if err != nil {
		return err
	}
	var ayList []syncAcademicYearRow
	hasActiveAY := false
	for ayRows.Next() {
		var r syncAcademicYearRow
		if ayRows.Scan(&r.ID, &r.Name, &r.Semester, &r.IsActive, &r.StartDate, &r.EndDate) == nil {
			r.Name = strings.TrimSpace(r.Name)
			r.StartDate = normalizeDateVal(r.StartDate)
			r.EndDate = normalizeDateVal(r.EndDate)
			if r.IsActive == 1 {
				hasActiveAY = true
			}
			ayList = append(ayList, r)
		}
	}
	ayRows.Close()

	castType := "TEXT"
	if dialect.IsMySQL() {
		castType = "CHAR"
	}
	semRows, err := exec.QueryContext(ctx, fmt.Sprintf(`SELECT id, name, academic_year, COALESCE(CAST(start_date AS %s),''), COALESCE(CAST(end_date AS %s),''), is_active, COALESCE(academic_year_id, 0) FROM semesters ORDER BY id ASC`, castType, castType))
	if err != nil {
		return err
	}
	var semList []syncSemesterRow
	for semRows.Next() {
		var r syncSemesterRow
		if semRows.Scan(&r.ID, &r.Name, &r.AcademicYear, &r.StartDate, &r.EndDate, &r.IsActive, &r.AcademicYearID) == nil {
			r.Name = strings.TrimSpace(r.Name)
			r.AcademicYear = strings.TrimSpace(r.AcademicYear)
			r.StartDate = normalizeDateVal(r.StartDate)
			r.EndDate = normalizeDateVal(r.EndDate)
			semList = append(semList, r)
		}
	}
	semRows.Close()

	// Ensure any pre-existing semesters row has a corresponding academic_years entry.
	ayLookup := make(map[string]syncAcademicYearRow, len(ayList))
	for _, ay := range ayList {
		ayLookup[fmt.Sprintf("%s#%d", ay.Name, ay.Semester)] = ay
	}
	insertedAY := false
	insertVerb := dialect.InsertIgnoreVerb()
	for _, sem := range semList {
		if sem.AcademicYear == "" {
			continue
		}
		semNum := inferSemesterNumber(sem.Name)
		key := fmt.Sprintf("%s#%d", sem.AcademicYear, semNum)
		if _, exists := ayLookup[key]; !exists {
			act := 0
			if !hasActiveAY && sem.IsActive == 1 {
				act = 1
				hasActiveAY = true
			}
			if _, execErr := exec.ExecContext(ctx,
				insertVerb+` INTO academic_years (name, semester, is_active, start_date, end_date, grading_locked) VALUES (?, ?, ?, ?, ?, 0)`,
				sem.AcademicYear, semNum, act, sem.StartDate, sem.EndDate,
			); execErr != nil {
				return execErr
			}
			insertedAY = true
		}
	}

	if insertedAY {
		ayRows2, err := exec.QueryContext(ctx, `SELECT id, name, semester, is_active, COALESCE(start_date,''), COALESCE(end_date,'') FROM academic_years ORDER BY id ASC`)
		if err != nil {
			return err
		}
		ayList = ayList[:0]
		for ayRows2.Next() {
			var r syncAcademicYearRow
			if ayRows2.Scan(&r.ID, &r.Name, &r.Semester, &r.IsActive, &r.StartDate, &r.EndDate) == nil {
				r.Name = strings.TrimSpace(r.Name)
				r.StartDate = normalizeDateVal(r.StartDate)
				r.EndDate = normalizeDateVal(r.EndDate)
				ayList = append(ayList, r)
			}
		}
		ayRows2.Close()
	}

	// Synchronize each academic_years row into semesters.
	for _, ay := range ayList {
		defStart, defEnd := defaultPeriodDates(ay.Name, ay.Semester)
		targetStart := ay.StartDate
		targetEnd := ay.EndDate

		matchedIdx := -1
		for idx, sem := range semList {
			if sem.AcademicYearID == ay.ID || (sem.AcademicYear == ay.Name && inferSemesterNumber(sem.Name) == ay.Semester) {
				matchedIdx = idx
				break
			}
		}

		if matchedIdx >= 0 {
			sem := semList[matchedIdx]
			if targetStart == "" {
				if sem.StartDate != "" {
					targetStart = sem.StartDate
				} else {
					targetStart = defStart
				}
			}
			if targetEnd == "" {
				if sem.EndDate != "" {
					targetEnd = sem.EndDate
				} else {
					targetEnd = defEnd
				}
			}
			if _, err := exec.ExecContext(ctx,
				`UPDATE semesters SET name = ?, academic_year = ?, start_date = ?, end_date = ?, is_active = ?, academic_year_id = ? WHERE id = ?`,
				semesterLabel(ay.Semester), ay.Name, targetStart, targetEnd, ay.IsActive, ay.ID, sem.ID,
			); err != nil {
				return err
			}
			if ay.StartDate == "" || ay.EndDate == "" {
				_, _ = exec.ExecContext(ctx,
					`UPDATE academic_years SET start_date = ?, end_date = ? WHERE id = ?`,
					targetStart, targetEnd, ay.ID,
				)
			}
		} else {
			if targetStart == "" {
				targetStart = defStart
			}
			if targetEnd == "" {
				targetEnd = defEnd
			}
			if _, err := exec.ExecContext(ctx,
				`INSERT INTO semesters (name, academic_year, start_date, end_date, is_active, academic_year_id) VALUES (?, ?, ?, ?, ?, ?)`,
				semesterLabel(ay.Semester), ay.Name, targetStart, targetEnd, ay.IsActive, ay.ID,
			); err != nil {
				return err
			}
		}
	}

	// Backfill academic_year_id on legacy semester-scoped tables via semesters.
	semTables := []string{
		"semester_scores",
		"attendance_streaks",
		"violation_redemptions",
		"student_achievement_points",
		"student_violation_points",
	}
	for _, tbl := range semTables {
		exists, err := tableExists(ctx, exec, dialect, tbl)
		if err != nil || !exists {
			continue
		}
		if _, err := exec.ExecContext(ctx, fmt.Sprintf(`
			UPDATE %s
			SET academic_year_id = (
				SELECT s.academic_year_id FROM semesters s WHERE s.id = %s.semester_id
			)
			WHERE academic_year_id IS NULL AND semester_id IS NOT NULL`, tbl, tbl),
		); err != nil {
			return err
		}
	}
	return nil
}

// MigrateLegacyStudentPoints safely and idempotently migrates net positive or
// negative remaining balances from student_points into Dual-Track V2 tables
// (student_achievement_points / student_violation_points) without deleting
// legacy rows so v1 portals remain backward-compatible.
func MigrateLegacyStudentPoints(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	hasSP, err := tableExists(ctx, exec, dialect, "student_points")
	if err != nil || !hasSP {
		return err
	}
	hasAch, err := tableExists(ctx, exec, dialect, "student_achievement_points")
	if err != nil || !hasAch {
		return err
	}
	hasViol, err := tableExists(ctx, exec, dialect, "student_violation_points")
	if err != nil || !hasViol {
		return err
	}

	const legacyMigrationMarker = "legacy-migration-v2"

	activeYear := "2026/2027"
	activeSemID := 1
	var activeAYID sql.NullInt64

	if hasAY, _ := tableExists(ctx, exec, dialect, "academic_years"); hasAY {
		var ayID int64
		var ayName string
		if exec.QueryRowContext(ctx, `SELECT id, name FROM academic_years WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&ayID, &ayName) == nil {
			activeAYID = sql.NullInt64{Int64: ayID, Valid: true}
			if strings.TrimSpace(ayName) != "" {
				activeYear = strings.TrimSpace(ayName)
			}
		}
	}
	if hasSem, _ := tableExists(ctx, exec, dialect, "semesters"); hasSem {
		var sid int
		if activeAYID.Valid {
			if exec.QueryRowContext(ctx, `SELECT id FROM semesters WHERE academic_year_id = ? ORDER BY id DESC LIMIT 1`, activeAYID.Int64).Scan(&sid) == nil && sid > 0 {
				activeSemID = sid
			}
		}
		if sid == 0 {
			if exec.QueryRowContext(ctx, `SELECT id FROM semesters WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&sid) == nil && sid > 0 {
				activeSemID = sid
			}
		}
	}

	type legacyBalance struct {
		StudentID int
		Balance   int
	}
	rows, err := exec.QueryContext(ctx, `
		SELECT sp.student_id, COALESCE(SUM(sp.points_change), 0)
		FROM student_points sp
		JOIN students s ON s.id = sp.student_id
		GROUP BY sp.student_id
		HAVING COALESCE(SUM(sp.points_change), 0) != 0`)
	if err != nil {
		return err
	}
	var balances []legacyBalance
	for rows.Next() {
		var b legacyBalance
		if rows.Scan(&b.StudentID, &b.Balance) == nil && b.StudentID > 0 && b.Balance != 0 {
			balances = append(balances, b)
		}
	}
	rows.Close()

	if len(balances) == 0 {
		return nil
	}

	migratedAch := make(map[int]bool)
	achRows, err := exec.QueryContext(ctx, `SELECT DISTINCT student_id FROM student_achievement_points WHERE recorded_by = ? AND deleted_at IS NULL`, legacyMigrationMarker)
	if err == nil {
		for achRows.Next() {
			var sid int
			if achRows.Scan(&sid) == nil {
				migratedAch[sid] = true
			}
		}
		achRows.Close()
	}

	migratedViol := make(map[int]bool)
	violRows, err := exec.QueryContext(ctx, `SELECT DISTINCT student_id FROM student_violation_points WHERE recorded_by = ? AND deleted_at IS NULL`, legacyMigrationMarker)
	if err == nil {
		for violRows.Next() {
			var sid int
			if violRows.Scan(&sid) == nil {
				migratedViol[sid] = true
			}
		}
		violRows.Close()
	}

	for _, b := range balances {
		if b.Balance > 0 && !migratedAch[b.StudentID] {
			if _, err := exec.ExecContext(ctx, `
				INSERT INTO student_achievement_points
				(student_id, rule_id, points, description, recorded_by, academic_year, semester_id, academic_year_id)
				VALUES (?, NULL, ?, '[MIGRATED-V1] Sisa saldo poin karakter legacy', ?, ?, ?, ?)`,
				b.StudentID, b.Balance, legacyMigrationMarker, activeYear, activeSemID, activeAYID,
			); err != nil {
				return err
			}
			migratedAch[b.StudentID] = true
		} else if b.Balance < 0 && !migratedViol[b.StudentID] {
			if _, err := exec.ExecContext(ctx, `
				INSERT INTO student_violation_points
				(student_id, rule_id, occurrence, points, escalation_level, description, recorded_by, academic_year, semester_id, academic_year_id)
				VALUES (?, NULL, 1, ?, 1, '[MIGRATED-V1] Sisa saldo poin pelanggaran legacy', ?, ?, ?, ?)`,
				b.StudentID, -b.Balance, legacyMigrationMarker, activeYear, activeSemID, activeAYID,
			); err != nil {
				return err
			}
			migratedViol[b.StudentID] = true
		}
	}
	return nil
}
