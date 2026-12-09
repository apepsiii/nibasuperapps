package handler

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/shared"
)

// AdminResetSystemData resets selected module tables atomically after explicit "DELETE" verification.
func AdminResetSystemData(db *sql.DB) echo.HandlerFunc {
	resetTableGroups := map[string][]string{
		"points": {
			"student_achievement_points",
			"student_violation_points",
			"student_quest_claims",
			"point_logs",
			"student_points",
			"point_claims",
			"point_redemptions",
		},
		"attendance": {
			"attendance_logs",
			"attendances",
			"prayer_attendances",
			"staff_attendances",
			"leave_requests",
		},
		"teachers": {
			"staff_cover_assignments",
			"staff_leave_requests",
			"staff_documents",
			"staff_hr_profiles",
			"teacher_journals",
			"teaching_assignments",
			"teacher_sessions",
			"staff",
		},
		"students": {
			"student_tahfidz_logs",
			"student_disciplinary_actions",
			"student_extracurriculars",
			"student_custom_registers",
			"student_fee_discounts",
			"fee_payments",
			"payment_transactions",
			"student_invoices",
			"student_savings_transactions",
			"student_savings_accounts",
			"student_sessions",
			"students",
		},
		"finance": {
			"fee_payments",
			"payment_transactions",
			"cashier_shifts",
			"finance_journal_entries",
			"finance_expenses",
			"student_invoices",
			"student_savings_transactions",
			"student_savings_accounts",
			"finance_activity_logs",
		},
		"logs": {
			"wa_logs",
			"finance_activity_logs",
			"audit_logs",
		},
	}

	return func(c echo.Context) error {
		var req struct {
			Targets      []string `json:"targets"`
			Confirmation string   `json:"confirmation"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload reset data tidak valid"})
		}
		if strings.TrimSpace(req.Confirmation) != "DELETE" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Konfirmasi wajib mengetik kata DELETE dengan huruf kapital"})
		}
		if len(req.Targets) == 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Pilih minimal satu kategori data yang akan direset"})
		}

		var orderedTables []string
		seen := make(map[string]bool)
		var validTargets []string
		for _, t := range req.Targets {
			key := strings.ToLower(strings.TrimSpace(t))
			tbls, ok := resetTableGroups[key]
			if !ok {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": fmt.Sprintf("Target reset %q tidak dikenal", t)})
			}
			validTargets = append(validTargets, key)
			for _, tbl := range tbls {
				if !seen[tbl] {
					seen[tbl] = true
					orderedTables = append(orderedTables, tbl)
				}
			}
		}

		ctx := c.Request().Context()
		dialect := shared.DetectDialect(db)
		clearedCount := 0
		err := shared.WithTx(ctx, db, func(txCtx context.Context, tx *sql.Tx) error {
			for _, tbl := range orderedTables {
				exists, exErr := shared.TableExists(txCtx, tx, dialect, tbl)
				if exErr != nil || !exists {
					continue
				}
				if _, delErr := tx.ExecContext(txCtx, "DELETE FROM "+tbl); delErr != nil {
					return fmt.Errorf("gagal mereset tabel %s: %w", tbl, delErr)
				}
				clearedCount++
			}
			return nil
		})
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}

		LogAuditTrail(db, c, "SYSTEM_DATA_RESET", "system", 0, nil,
			map[string]interface{}{"targets": validTargets, "tables_cleared": clearedCount},
			fmt.Sprintf("Reset data sistem selektif (%d tabel dibersihkan)", clearedCount))

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":         "success",
			"targets":        validTargets,
			"tables_cleared": clearedCount,
			"message":        fmt.Sprintf("Reset data berhasil dijalankan (%d tabel dibersihkan)", clearedCount),
		})
	}
}
