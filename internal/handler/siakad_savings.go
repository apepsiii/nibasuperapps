package handler

import (
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/models"
	"nibasuperapps/internal/modules/shared"
)

// AdminListSavingsAccounts lists active students with their current savings balance.
func AdminListSavingsAccounts(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		q := strings.TrimSpace(c.QueryParam("q"))
		query := `
			SELECT s.id, COALESCE(s.nis,''), COALESCE(s.name,''), COALESCE(cl.name,''),
				COALESCE(sa.balance, 0), COALESCE(sa.updated_at, '')
			FROM students s
			LEFT JOIN classes cl ON cl.id = s.class_id
			LEFT JOIN student_savings_accounts sa ON sa.student_id = s.id
			WHERE s.status = 'active'`
		var args []interface{}
		if q != "" {
			like := "%" + q + "%"
			query += " AND (s.name LIKE ? OR s.nis LIKE ?)"
			args = append(args, like, like)
		}
		query += " ORDER BY COALESCE(sa.balance, 0) DESC, s.name ASC"

		rows, err := db.Query(query, args...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat saldo tabungan"})
		}
		defer rows.Close()

		var list []models.StudentSavingsAccount
		for rows.Next() {
			var acc models.StudentSavingsAccount
			if rows.Scan(&acc.StudentID, &acc.StudentNIS, &acc.StudentName, &acc.ClassName, &acc.Balance, &acc.UpdatedAt) == nil {
				list = append(list, acc)
			}
		}
		if list == nil {
			list = []models.StudentSavingsAccount{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

// AdminGetStudentSavingsMutations returns savings balance and transaction history for one student.
func AdminGetStudentSavingsMutations(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		sid, _ := strconv.Atoi(c.Param("student_id"))
		if sid <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "student_id tidak valid"})
		}
		var bal int64
		_ = db.QueryRow(`SELECT COALESCE(balance, 0) FROM student_savings_accounts WHERE student_id = ?`, sid).Scan(&bal)

		rows, err := db.Query(`
			SELECT id, tx_no, student_id, tx_type, amount, balance_after, COALESCE(note,''), COALESCE(recorded_by,''), COALESCE(created_at,'')
			FROM student_savings_transactions WHERE student_id = ? ORDER BY id DESC LIMIT 50`, sid)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat mutasi tabungan"})
		}
		defer rows.Close()
		var muts []models.StudentSavingsTransaction
		for rows.Next() {
			var m models.StudentSavingsTransaction
			if rows.Scan(&m.ID, &m.TxNo, &m.StudentID, &m.TxType, &m.Amount, &m.BalanceAfter, &m.Note, &m.RecordedBy, &m.CreatedAt) == nil {
				muts = append(muts, m)
			}
		}
		if muts == nil {
			muts = []models.StudentSavingsTransaction{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":    "success",
			"balance":   bal,
			"mutations": muts,
		})
	}
}

// AdminSavingsTransaction records a deposit or withdrawal on a student's savings account atomically.
func AdminSavingsTransaction(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			StudentID  int    `json:"student_id"`
			TxType     string `json:"tx_type"` // deposit | withdraw
			Amount     int64  `json:"amount"`
			Note       string `json:"note"`
			RecordedBy string `json:"recorded_by"`
		}
		if err := c.Bind(&req); err != nil || req.StudentID <= 0 || req.Amount <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Siswa dan nominal transaksi wajib valid"})
		}
		if req.TxType != "deposit" && req.TxType != "withdraw" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Jenis transaksi harus deposit atau withdraw"})
		}
		if strings.TrimSpace(req.RecordedBy) == "" {
			req.RecordedBy = "Admin"
		}

		tx, err := db.Begin()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memulai transaksi"})
		}

		var curBal int64
		_ = tx.QueryRow(`SELECT COALESCE(balance, 0) FROM student_savings_accounts WHERE student_id = ?`, req.StudentID).Scan(&curBal)

		newBal := curBal + req.Amount
		if req.TxType == "withdraw" {
			if req.Amount > curBal {
				tx.Rollback()
				return c.JSON(http.StatusBadRequest, map[string]string{"message": fmt.Sprintf("Saldo tabungan tidak mencukupi (Saldo: Rp %d)", curBal)})
			}
			newBal = curBal - req.Amount
		}

		if config.IsMySQL() {
			_, err = tx.Exec(`INSERT INTO student_savings_accounts (student_id, balance, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
				ON DUPLICATE KEY UPDATE balance = VALUES(balance), updated_at = CURRENT_TIMESTAMP`, req.StudentID, newBal)
		} else {
			_, err = tx.Exec(`INSERT INTO student_savings_accounts (student_id, balance, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
				ON CONFLICT(student_id) DO UPDATE SET balance = excluded.balance, updated_at = CURRENT_TIMESTAMP`, req.StudentID, newBal)
		}
		if err != nil {
			tx.Rollback()
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memperbarui saldo tabungan"})
		}

		txNo := fmt.Sprintf("TAB-%s-%s", time.Now().Format("20060102"), randomHex(3))
		if _, err := tx.Exec(`INSERT INTO student_savings_transactions (tx_no, student_id, tx_type, amount, balance_after, note, recorded_by)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, txNo, req.StudentID, req.TxType, req.Amount, newBal, strings.TrimSpace(req.Note), req.RecordedBy); err != nil {
			tx.Rollback()
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mencatat mutasi tabungan"})
		}

		// Double-entry accounting journal for savings
		if req.TxType == "deposit" {
			desc := fmt.Sprintf("Setoran tabungan siswa (%s)", txNo)
			_ = recordJournalLineTx(tx, txNo, "1101", "Kas Tunai", req.Amount, 0, desc, req.RecordedBy)
			_ = recordJournalLineTx(tx, txNo, "2101", "Hutang Tabungan Siswa", 0, req.Amount, desc, req.RecordedBy)
		} else {
			desc := fmt.Sprintf("Penarikan tabungan siswa (%s)", txNo)
			_ = recordJournalLineTx(tx, txNo, "2101", "Hutang Tabungan Siswa", req.Amount, 0, desc, req.RecordedBy)
			_ = recordJournalLineTx(tx, txNo, "1101", "Kas Tunai", 0, req.Amount, desc, req.RecordedBy)
		}

		if err := tx.Commit(); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal commit tabungan"})
		}

		recordFinanceActivity(db, c, "SAVINGS_"+strings.ToUpper(req.TxType), "student_savings_transactions", req.StudentID,
			fmt.Sprintf("Tabungan %s %s siswa #%d sebesar Rp %d", req.TxType, txNo, req.StudentID, req.Amount), req)

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":  "success",
			"tx_no":   txNo,
			"balance": newBal,
			"message": "Transaksi tabungan berhasil dicatat",
		})
	}
}

// GetStudentSavings returns the authenticated student's savings balance and recent mutations.
func GetStudentSavings(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)
		var bal int64
		_ = db.QueryRow(`SELECT COALESCE(balance, 0) FROM student_savings_accounts WHERE student_id = ?`, studentID).Scan(&bal)

		rows, err := db.Query(`
			SELECT id, tx_no, student_id, tx_type, amount, balance_after, COALESCE(note,''), COALESCE(recorded_by,''), COALESCE(created_at,'')
			FROM student_savings_transactions WHERE student_id = ? ORDER BY id DESC LIMIT 20`, studentID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat tabungan"})
		}
		defer rows.Close()
		var muts []models.StudentSavingsTransaction
		for rows.Next() {
			var m models.StudentSavingsTransaction
			if rows.Scan(&m.ID, &m.TxNo, &m.StudentID, &m.TxType, &m.Amount, &m.BalanceAfter, &m.Note, &m.RecordedBy, &m.CreatedAt) == nil {
				muts = append(muts, m)
			}
		}
		if muts == nil {
			muts = []models.StudentSavingsTransaction{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":    "success",
			"balance":   bal,
			"mutations": muts,
		})
	}
}
