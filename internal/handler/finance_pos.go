package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/models"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/pkg/qrcode"
)

const financeVoidPinSettingKey = "finance_void_pin_hash"

var ymRegex = regexp.MustCompile(`^(\d{4})-(0[1-9]|1[0-2])`)

var monthShortNamesID = map[int]string{
	1: "Jan", 2: "Feb", 3: "Mar", 4: "Apr", 5: "Mei", 6: "Jun",
	7: "Jul", 8: "Agu", 9: "Sep", 10: "Okt", 11: "Nov", 12: "Des",
}

func academicStartYear(academicYear string) int {
	parts := strings.Split(strings.TrimSpace(academicYear), "/")
	if len(parts) >= 1 {
		if y, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil && y >= 2000 && y <= 2100 {
			return y
		}
	}
	now := time.Now()
	if now.Month() >= time.July {
		return now.Year()
	}
	return now.Year() - 1
}

// academicYearMonths returns 12 YYYY-MM periods from July to June for an academic year (e.g. "2026/2027").
func academicYearMonths(academicYear string) []string {
	y1 := academicStartYear(academicYear)
	y2 := y1 + 1
	return []string{
		fmt.Sprintf("%d-07", y1), fmt.Sprintf("%d-08", y1), fmt.Sprintf("%d-09", y1),
		fmt.Sprintf("%d-10", y1), fmt.Sprintf("%d-11", y1), fmt.Sprintf("%d-12", y1),
		fmt.Sprintf("%d-01", y2), fmt.Sprintf("%d-02", y2), fmt.Sprintf("%d-03", y2),
		fmt.Sprintf("%d-04", y2), fmt.Sprintf("%d-05", y2), fmt.Sprintf("%d-06", y2),
	}
}

func formatPeriodLabelID(period string) string {
	if m := ymRegex.FindStringSubmatch(strings.TrimSpace(period)); len(m) == 3 {
		mon, _ := strconv.Atoi(m[2])
		if lbl, ok := monthShortNamesID[mon]; ok {
			return lbl + " " + m[1]
		}
	}
	return period
}

// academicPeriodSortKey computes a deterministic chronological integer for academic period comparison.
func academicPeriodSortKey(academicYear, period string) int {
	p := strings.TrimSpace(period)
	if m := ymRegex.FindStringSubmatch(p); len(m) == 3 {
		yr, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		return yr*12 + mo
	}
	lower := strings.ToLower(p)
	y1 := academicStartYear(academicYear)
	monthTokens := []struct {
		key string
		num int
	}{
		{"juli", 7}, {"jul", 7},
		{"agustus", 8}, {"agu", 8}, {"aug", 8},
		{"september", 9}, {"sep", 9},
		{"oktober", 10}, {"okt", 10}, {"oct", 10},
		{"november", 11}, {"nov", 11},
		{"desember", 12}, {"des", 12}, {"dec", 12},
		{"januari", 1}, {"jan", 1},
		{"februari", 2}, {"feb", 2},
		{"maret", 3}, {"mar", 3},
		{"april", 4}, {"apr", 4},
		{"mei", 5}, {"may", 5},
		{"juni", 6}, {"jun", 6},
	}
	for _, mt := range monthTokens {
		if strings.Contains(lower, mt.key) {
			yr := y1
			if mt.num <= 6 {
				yr = y1 + 1
			}
			return yr*12 + mt.num
		}
	}
	return (y1+1)*12 + 11
}

type financeActor struct {
	UserID   int
	Username string
	FullName string
	Role     string
	Roles    []string
}

func financeActorFromContext(c echo.Context) financeActor {
	act := financeActor{Username: "Admin", FullName: "Admin"}
	if c == nil {
		return act
	}
	if uid, ok := c.Get("user_id").(int); ok && uid > 0 {
		act.UserID = uid
	}
	if u, ok := c.Get("user").(string); ok && strings.TrimSpace(u) != "" {
		act.Username = strings.TrimSpace(u)
		act.FullName = act.Username
	} else if u, ok := c.Get("admin_user").(string); ok && strings.TrimSpace(u) != "" {
		act.Username = strings.TrimSpace(u)
		act.FullName = act.Username
	}
	if fn, ok := c.Get("full_name").(string); ok && strings.TrimSpace(fn) != "" {
		act.FullName = strings.TrimSpace(fn)
	}
	if r, ok := c.Get("role").(string); ok {
		act.Role = strings.ToLower(strings.TrimSpace(r))
	}
	if rs, ok := c.Get("roles").([]string); ok {
		for _, r := range rs {
			act.Roles = append(act.Roles, strings.ToLower(strings.TrimSpace(r)))
		}
	}
	return act
}

func (a financeActor) displayName() string {
	if strings.TrimSpace(a.FullName) != "" {
		return a.FullName
	}
	if strings.TrimSpace(a.Username) != "" {
		return a.Username
	}
	return "Admin"
}

func (a financeActor) canManageVoidPin() bool {
	if a.UserID == 0 && a.Role == "" && len(a.Roles) == 0 {
		return false
	}
	check := func(r string) bool {
		return r == "superadmin" || r == "admin" || r == "kepsek" || r == "kepala_sekolah" || r == "bendahara"
	}
	if check(a.Role) {
		return true
	}
	for _, r := range a.Roles {
		if check(r) {
			return true
		}
	}
	return false
}

// validateSequentialSPPPaymentTx rejects paying a later monthly SPP period when an earlier unpaid/partial period for the same fee type is not paid off in the same checkout.
func validateSequentialSPPPaymentTx(ctx context.Context, tx *sql.Tx, studentID int, items []checkoutItem, payFullInvIDs map[int]bool) error {
	if studentID <= 0 {
		return nil
	}
	type targetMeta struct {
		invID        int
		feeTypeID    int
		feeTypeName  string
		academicYear string
		period       string
		sortKey      int
	}
	var monthlyTargets []targetMeta
	seenFeeTypes := make(map[int]bool)
	for _, it := range items {
		var ftID, isMonthly int
		var ftName, cycle, ay, per string
		err := tx.QueryRowContext(ctx, `
			SELECT inv.fee_type_id, COALESCE(ft.name,''), COALESCE(ft.is_monthly,0), COALESCE(ft.billing_cycle,'event'),
				COALESCE(inv.academic_year,''), inv.period
			FROM student_invoices inv
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			WHERE inv.id = ? AND inv.student_id = ?`, it.InvoiceID, studentID).
			Scan(&ftID, &ftName, &isMonthly, &cycle, &ay, &per)
		if err != nil {
			continue
		}
		if isMonthly == 1 || strings.EqualFold(cycle, "monthly") {
			monthlyTargets = append(monthlyTargets, targetMeta{
				invID:        it.InvoiceID,
				feeTypeID:    ftID,
				feeTypeName:  ftName,
				academicYear: ay,
				period:       per,
				sortKey:      academicPeriodSortKey(ay, per),
			})
			seenFeeTypes[ftID] = true
		}
	}
	if len(monthlyTargets) == 0 {
		return nil
	}

	type unpaidRow struct {
		id           int
		academicYear string
		period       string
		sortKey      int
	}
	unpaidByFee := make(map[int][]unpaidRow)
	for ftID := range seenFeeTypes {
		rows, err := tx.QueryContext(ctx, `
			SELECT id, COALESCE(academic_year,''), period
			FROM student_invoices
			WHERE student_id = ? AND fee_type_id = ? AND status != 'paid'`, studentID, ftID)
		if err != nil {
			return fmt.Errorf("gagal memvalidasi urutan tagihan SPP")
		}
		var list []unpaidRow
		for rows.Next() {
			var r unpaidRow
			if rows.Scan(&r.id, &r.academicYear, &r.period) == nil {
				r.sortKey = academicPeriodSortKey(r.academicYear, r.period)
				list = append(list, r)
			}
		}
		rows.Close()
		sort.Slice(list, func(i, j int) bool {
			if list[i].sortKey != list[j].sortKey {
				return list[i].sortKey < list[j].sortKey
			}
			return list[i].id < list[j].id
		})
		unpaidByFee[ftID] = list
	}

	for _, t := range monthlyTargets {
		for _, prev := range unpaidByFee[t.feeTypeID] {
			if prev.id == t.invID {
				break
			}
			if prev.sortKey < t.sortKey && !payFullInvIDs[prev.id] {
				return fmt.Errorf("Pembayaran %s (%s) tidak dapat melompati tunggakan lama. Lunasi terlebih dahulu periode %s (TA %s)",
					t.feeTypeName, formatPeriodLabelID(t.period), formatPeriodLabelID(prev.period), prev.academicYear)
			}
		}
	}
	return nil
}

// === FINANCE VOID PIN MANAGEMENT ===

func getFinanceVoidPinHash(db *sql.DB) string {
	var val string
	_ = db.QueryRow(`SELECT setting_value FROM school_settings WHERE setting_key = ?`, financeVoidPinSettingKey).Scan(&val)
	return strings.TrimSpace(val)
}

func upsertSchoolSetting(ctx context.Context, db *sql.DB, key, val string) error {
	if shared.DetectDialect(db).IsMySQL() {
		_, err := db.ExecContext(ctx,
			`INSERT INTO school_settings (setting_key, setting_value) VALUES (?, ?) ON DUPLICATE KEY UPDATE setting_value = VALUES(setting_value)`,
			key, val)
		return err
	}
	_, err := db.ExecContext(ctx,
		`INSERT INTO school_settings (setting_key, setting_value) VALUES (?, ?) ON CONFLICT(setting_key) DO UPDATE SET setting_value = excluded.setting_value`,
		key, val)
	return err
}

// AdminGetVoidPinStatus reports whether the finance Void authorization PIN is configured and whether the current user may set it.
func AdminGetVoidPinStatus(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		act := financeActorFromContext(c)
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":     "success",
			"configured": getFinanceVoidPinHash(db) != "",
			"can_manage": act.canManageVoidPin(),
		})
	}
}

// AdminSetVoidPin sets or rotates the Kepala Keuangan / Admin PIN required before voiding receipts.
func AdminSetVoidPin(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			CurrentPassword string `json:"current_password"`
			Pin             string `json:"pin"`
			ConfirmPin      string `json:"confirm_pin"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tidak valid"})
		}
		pin := strings.TrimSpace(req.Pin)
		if len(pin) < 4 || len(pin) > 20 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "PIN otorisasi wajib 4 hingga 20 karakter"})
		}
		if req.ConfirmPin != "" && strings.TrimSpace(req.ConfirmPin) != pin {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Konfirmasi PIN tidak cocok"})
		}

		act := financeActorFromContext(c)
		if act.UserID > 0 {
			if !act.canManageVoidPin() {
				return c.JSON(http.StatusForbidden, map[string]string{"message": "Hanya Kepala Keuangan atau Admin yang dapat mengatur PIN Void"})
			}
			var pwdHash string
			if err := db.QueryRow(`SELECT COALESCE(password_hash,'') FROM users WHERE id = ? AND is_active = 1`, act.UserID).Scan(&pwdHash); err != nil || pwdHash == "" {
				return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Akun pengguna tidak valid"})
			}
			if bcrypt.CompareHashAndPassword([]byte(pwdHash), []byte(req.CurrentPassword)) != nil {
				return c.JSON(http.StatusForbidden, map[string]string{"message": "Password akun saat ini tidak sesuai"})
			}
		}

		hashBytes, err := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.DefaultCost)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mengenkripsi PIN"})
		}
		if err := upsertSchoolSetting(c.Request().Context(), db, financeVoidPinSettingKey, string(hashBytes)); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan PIN otorisasi"})
		}
		recordFinanceActivity(db, c, "SET_FINANCE_VOID_PIN", "school_settings", 0,
			fmt.Sprintf("PIN otorisasi Void keuangan diperbarui oleh %s", act.displayName()), map[string]interface{}{"updated_by": act.displayName()})
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":     "success",
			"configured": true,
			"message":    "PIN otorisasi Void berhasil disimpan",
		})
	}
}

func verifyFinanceVoidPin(db *sql.DB, pin string) error {
	hash := getFinanceVoidPinHash(db)
	if hash == "" {
		return fmt.Errorf("PIN otorisasi Kepala Keuangan/Admin belum diatur. Silakan atur PIN Void terlebih dahulu.")
	}
	if strings.TrimSpace(pin) == "" {
		return fmt.Errorf("PIN otorisasi Kepala Keuangan/Admin wajib diisi")
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(strings.TrimSpace(pin))) != nil {
		return fmt.Errorf("PIN otorisasi Kepala Keuangan/Admin salah")
	}
	return nil
}

// === CASHIER SHIFT / KUNCI TUTUP KAS ===

func parseUserIDArg(uid int) interface{} {
	if uid > 0 {
		return uid
	}
	return nil
}

func populateShiftMetrics(ctx context.Context, exec shared.SQLExecutor, s *models.CashierShift) error {
	var cashIn, transferIn, qrisIn, voidAmt int64
	var txCnt, voidCnt int
	rows, err := exec.QueryContext(ctx, `
		SELECT LOWER(COALESCE(method,'cash')), total_amount,
			CASE WHEN voided_at IS NOT NULL AND voided_at != '' THEN 1 ELSE 0 END
		FROM payment_transactions WHERE shift_id = ?`, s.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var m string
		var amt int64
		var isVoid int
		if rows.Scan(&m, &amt, &isVoid) == nil {
			if isVoid == 1 {
				voidCnt++
				voidAmt += amt
				continue
			}
			txCnt++
			switch m {
			case "transfer":
				transferIn += amt
			case "qris":
				qrisIn += amt
			default:
				cashIn += amt
			}
		}
	}
	rows.Close()

	var savIn, savOut, expCash int64
	if strings.TrimSpace(s.OpenedAt) != "" {
		if strings.TrimSpace(s.ClosedAt) != "" {
			_ = exec.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM student_savings_transactions WHERE tx_type = 'deposit' AND created_at >= ? AND created_at <= ?`,
				s.OpenedAt, s.ClosedAt).Scan(&savIn)
			_ = exec.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM student_savings_transactions WHERE tx_type = 'withdraw' AND created_at >= ? AND created_at <= ?`,
				s.OpenedAt, s.ClosedAt).Scan(&savOut)
			_ = exec.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM finance_expenses WHERE LOWER(COALESCE(method,'cash')) = 'cash' AND created_at >= ? AND created_at <= ?`,
				s.OpenedAt, s.ClosedAt).Scan(&expCash)
		} else {
			_ = exec.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM student_savings_transactions WHERE tx_type = 'deposit' AND created_at >= ?`,
				s.OpenedAt).Scan(&savIn)
			_ = exec.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM student_savings_transactions WHERE tx_type = 'withdraw' AND created_at >= ?`,
				s.OpenedAt).Scan(&savOut)
			_ = exec.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM finance_expenses WHERE LOWER(COALESCE(method,'cash')) = 'cash' AND created_at >= ?`,
				s.OpenedAt).Scan(&expCash)
		}
	}

	s.TotalCashIn = cashIn
	s.TotalTransferIn = transferIn
	s.TotalQRISIn = qrisIn
	s.TotalVoidAmount = voidAmt
	s.TxCount = txCnt
	s.VoidCount = voidCnt
	s.TotalSavingsIn = savIn
	s.TotalSavingsOut = savOut
	s.TotalExpenseCash = expCash
	s.ExpectedCash = s.OpeningCash + cashIn
	return nil
}

func findOpenCashierShift(ctx context.Context, exec shared.SQLExecutor, userID int) (*models.CashierShift, error) {
	castType := "TEXT"
	if db, ok := exec.(*sql.DB); ok && shared.DetectDialect(db).IsMySQL() {
		castType = "CHAR"
	}
	baseSelect := fmt.Sprintf(`
		SELECT id, shift_no, cashier_user_id, COALESCE(cashier_username,''), COALESCE(cashier_name,''),
			opening_cash, total_cash_in, total_transfer_in, total_qris_in, total_savings_in, total_savings_out, total_expense_cash,
			total_void_amount, tx_count, void_count, expected_cash, actual_cash, cash_variance, status,
			COALESCE(CAST(opened_at AS %s),''), COALESCE(CAST(closed_at AS %s),''), COALESCE(closed_by,''), COALESCE(notes,'')
		FROM cashier_shifts `, castType, castType)

	scanShift := func(row *sql.Row) (*models.CashierShift, error) {
		var s models.CashierShift
		var uid sql.NullInt64
		err := row.Scan(
			&s.ID, &s.ShiftNo, &uid, &s.CashierUsername, &s.CashierName,
			&s.OpeningCash, &s.TotalCashIn, &s.TotalTransferIn, &s.TotalQRISIn, &s.TotalSavingsIn, &s.TotalSavingsOut, &s.TotalExpenseCash,
			&s.TotalVoidAmount, &s.TxCount, &s.VoidCount, &s.ExpectedCash, &s.ActualCash, &s.CashVariance, &s.Status,
			&s.OpenedAt, &s.ClosedAt, &s.ClosedBy, &s.Notes,
		)
		if err != nil {
			return nil, err
		}
		if uid.Valid {
			v := int(uid.Int64)
			s.CashierUserID = &v
		}
		return &s, nil
	}

	if userID > 0 {
		s, err := scanShift(exec.QueryRowContext(ctx, baseSelect+`WHERE status = 'open' AND cashier_user_id = ? ORDER BY id DESC LIMIT 1`, userID))
		if err == nil {
			return s, nil
		}
	}
	s, err := scanShift(exec.QueryRowContext(ctx, baseSelect+`WHERE status = 'open' ORDER BY id DESC LIMIT 1`))
	if err != nil {
		return nil, err
	}
	return s, nil
}

// AdminGetCurrentCashierShift returns the active open cashier shift with live cash drawer figures, or the most recent closed shift.
func AdminGetCurrentCashierShift(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		ctx := c.Request().Context()
		act := financeActorFromContext(c)
		shift, err := findOpenCashierShift(ctx, db, act.UserID)
		if err == nil && shift != nil {
			_ = populateShiftMetrics(ctx, db, shift)
			return c.JSON(http.StatusOK, map[string]interface{}{
				"status":   "success",
				"has_open": true,
				"shift":    shift,
				"actor":    act.displayName(),
			})
		}

		// Also load latest closed shift for visibility on POS screen
		castType := "TEXT"
		if shared.DetectDialect(db).IsMySQL() {
			castType = "CHAR"
		}
		var last models.CashierShift
		var uid sql.NullInt64
		errLast := db.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT id, shift_no, cashier_user_id, COALESCE(cashier_username,''), COALESCE(cashier_name,''),
				opening_cash, total_cash_in, total_transfer_in, total_qris_in, total_savings_in, total_savings_out, total_expense_cash,
				total_void_amount, tx_count, void_count, expected_cash, actual_cash, cash_variance, status,
				COALESCE(CAST(opened_at AS %s),''), COALESCE(CAST(closed_at AS %s),''), COALESCE(closed_by,''), COALESCE(notes,'')
			FROM cashier_shifts ORDER BY id DESC LIMIT 1`, castType, castType)).Scan(
			&last.ID, &last.ShiftNo, &uid, &last.CashierUsername, &last.CashierName,
			&last.OpeningCash, &last.TotalCashIn, &last.TotalTransferIn, &last.TotalQRISIn, &last.TotalSavingsIn, &last.TotalSavingsOut, &last.TotalExpenseCash,
			&last.TotalVoidAmount, &last.TxCount, &last.VoidCount, &last.ExpectedCash, &last.ActualCash, &last.CashVariance, &last.Status,
			&last.OpenedAt, &last.ClosedAt, &last.ClosedBy, &last.Notes,
		)
		var lastPtr *models.CashierShift
		if errLast == nil {
			if uid.Valid {
				v := int(uid.Int64)
				last.CashierUserID = &v
			}
			lastPtr = &last
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":     "success",
			"has_open":   false,
			"shift":      nil,
			"last_shift": lastPtr,
			"actor":      act.displayName(),
		})
	}
}

// AdminOpenCashierShift starts a new cashier shift with an opening drawer float.
func AdminOpenCashierShift(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			OpeningCash int64  `json:"opening_cash"`
			Notes       string `json:"notes"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tidak valid"})
		}
		if req.OpeningCash < 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Modal awal kas tidak boleh negatif"})
		}

		ctx := c.Request().Context()
		act := financeActorFromContext(c)
		if existing, err := findOpenCashierShift(ctx, db, act.UserID); err == nil && existing != nil {
			return c.JSON(http.StatusConflict, map[string]interface{}{
				"status":  "conflict",
				"message": fmt.Sprintf("Masih ada shift kasir aktif (%s oleh %s). Tutup kas terlebih dahulu sebelum membuka shift baru.", existing.ShiftNo, existing.CashierName),
				"shift":   existing,
			})
		}

		shiftNo := fmt.Sprintf("SHF-%s-%s", time.Now().Format("20060102"), randomHex(3))
		res, err := db.ExecContext(ctx, `
			INSERT INTO cashier_shifts (shift_no, cashier_user_id, cashier_username, cashier_name, opening_cash, expected_cash, status, notes)
			VALUES (?, ?, ?, ?, ?, ?, 'open', ?)`,
			shiftNo, parseUserIDArg(act.UserID), act.Username, act.displayName(), req.OpeningCash, req.OpeningCash, strings.TrimSpace(req.Notes))
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membuka shift kasir"})
		}
		shiftID, _ := res.LastInsertId()
		shift, _ := findOpenCashierShift(ctx, db, act.UserID)
		recordFinanceActivity(db, c, "OPEN_CASHIER_SHIFT", "cashier_shifts", int(shiftID),
			fmt.Sprintf("Buka shift kasir %s oleh %s (Modal awal: Rp %s)", shiftNo, act.displayName(), formatIDR(req.OpeningCash)), req)
		return c.JSON(http.StatusCreated, map[string]interface{}{
			"status":  "success",
			"message": fmt.Sprintf("Shift kasir %s berhasil dibuka", shiftNo),
			"shift":   shift,
		})
	}
}

// AdminCloseCashierShift reconciles physical cash drawer against system totals and locks the active shift.
func AdminCloseCashierShift(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			ShiftID    int    `json:"shift_id"`
			ActualCash int64  `json:"actual_cash"`
			Notes      string `json:"notes"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tutup kas tidak valid"})
		}
		if req.ActualCash < 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Nominal uang fisik di laci tidak boleh negatif"})
		}

		ctx := c.Request().Context()
		act := financeActorFromContext(c)
		shift, err := findOpenCashierShift(ctx, db, act.UserID)
		if err != nil || shift == nil {
			return c.JSON(http.StatusConflict, map[string]string{"message": "Tidak ada shift kasir aktif yang terbuka"})
		}
		if req.ShiftID > 0 && req.ShiftID != shift.ID {
			return c.JSON(http.StatusConflict, map[string]string{"message": "Shift kasir aktif tidak cocok atau sudah ditutup"})
		}

		err = shared.WithTx(ctx, db, func(txCtx context.Context, tx *sql.Tx) error {
			if err := populateShiftMetrics(txCtx, tx, shift); err != nil {
				return err
			}
			shift.ActualCash = req.ActualCash
			shift.CashVariance = req.ActualCash - shift.ExpectedCash
			shift.Status = "closed"
			shift.ClosedBy = act.displayName()
			if strings.TrimSpace(req.Notes) != "" {
				shift.Notes = strings.TrimSpace(req.Notes)
			}

			res, execErr := tx.ExecContext(txCtx, `
				UPDATE cashier_shifts
				SET total_cash_in = ?, total_transfer_in = ?, total_qris_in = ?,
					total_savings_in = ?, total_savings_out = ?, total_expense_cash = ?,
					total_void_amount = ?, tx_count = ?, void_count = ?,
					expected_cash = ?, actual_cash = ?, cash_variance = ?,
					status = 'closed', closed_at = CURRENT_TIMESTAMP, closed_by = ?, notes = ?
				WHERE id = ? AND status = 'open'`,
				shift.TotalCashIn, shift.TotalTransferIn, shift.TotalQRISIn,
				shift.TotalSavingsIn, shift.TotalSavingsOut, shift.TotalExpenseCash,
				shift.TotalVoidAmount, shift.TxCount, shift.VoidCount,
				shift.ExpectedCash, shift.ActualCash, shift.CashVariance,
				shift.ClosedBy, shift.Notes, shift.ID,
			)
			if execErr != nil {
				return execErr
			}
			if aff, _ := res.RowsAffected(); aff == 0 {
				return fmt.Errorf("shift kasir sudah ditutup sebelumnya")
			}
			return nil
		})
		if err != nil {
			return c.JSON(http.StatusConflict, map[string]string{"message": err.Error()})
		}

		shift.ClosedAt = time.Now().Format("2006-01-02 15:04:05")
		recordFinanceActivity(db, c, "CLOSE_CASHIER_SHIFT", "cashier_shifts", shift.ID,
			fmt.Sprintf("Tutup kas shift %s (Sistem Tunai: Rp %s, Fisik: Rp %s, Selisih: Rp %s)",
				shift.ShiftNo, formatIDR(shift.ExpectedCash), formatIDR(shift.ActualCash), formatIDR(shift.CashVariance)),
			shift)
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":  "success",
			"message": fmt.Sprintf("Tutup kas %s berhasil dikunci", shift.ShiftNo),
			"shift":   shift,
		})
	}
}

// AdminListCashierShifts returns recent cashier shift history for audit and closing reconciliation review.
func AdminListCashierShifts(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		castType := "TEXT"
		if shared.DetectDialect(db).IsMySQL() {
			castType = "CHAR"
		}
		rows, err := db.Query(fmt.Sprintf(`
			SELECT id, shift_no, cashier_user_id, COALESCE(cashier_username,''), COALESCE(cashier_name,''),
				opening_cash, total_cash_in, total_transfer_in, total_qris_in, total_savings_in, total_savings_out, total_expense_cash,
				total_void_amount, tx_count, void_count, expected_cash, actual_cash, cash_variance, status,
				COALESCE(CAST(opened_at AS %s),''), COALESCE(CAST(closed_at AS %s),''), COALESCE(closed_by,''), COALESCE(notes,'')
			FROM cashier_shifts
			ORDER BY id DESC LIMIT 50`, castType, castType))
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat riwayat shift kasir"})
		}
		defer rows.Close()

		var list []models.CashierShift
		for rows.Next() {
			var s models.CashierShift
			var uid sql.NullInt64
			if rows.Scan(
				&s.ID, &s.ShiftNo, &uid, &s.CashierUsername, &s.CashierName,
				&s.OpeningCash, &s.TotalCashIn, &s.TotalTransferIn, &s.TotalQRISIn, &s.TotalSavingsIn, &s.TotalSavingsOut, &s.TotalExpenseCash,
				&s.TotalVoidAmount, &s.TxCount, &s.VoidCount, &s.ExpectedCash, &s.ActualCash, &s.CashVariance, &s.Status,
				&s.OpenedAt, &s.ClosedAt, &s.ClosedBy, &s.Notes,
			) == nil {
				if uid.Valid {
					v := int(uid.Int64)
					s.CashierUserID = &v
				}
				if s.Status == "open" {
					_ = populateShiftMetrics(c.Request().Context(), db, &s)
				}
				list = append(list, s)
			}
		}
		if list == nil {
			list = []models.CashierShift{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

// PrintCashierShiftReport renders a printable shift closing reconciliation report.
func PrintCashierShiftReport(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		if id <= 0 {
			return c.String(http.StatusBadRequest, "ID shift tidak valid")
		}
		castType := "TEXT"
		if shared.DetectDialect(db).IsMySQL() {
			castType = "CHAR"
		}
		var s models.CashierShift
		var uid sql.NullInt64
		err := db.QueryRow(fmt.Sprintf(`
			SELECT id, shift_no, cashier_user_id, COALESCE(cashier_username,''), COALESCE(cashier_name,''),
				opening_cash, total_cash_in, total_transfer_in, total_qris_in, total_savings_in, total_savings_out, total_expense_cash,
				total_void_amount, tx_count, void_count, expected_cash, actual_cash, cash_variance, status,
				COALESCE(CAST(opened_at AS %s),''), COALESCE(CAST(closed_at AS %s),''), COALESCE(closed_by,''), COALESCE(notes,'')
			FROM cashier_shifts WHERE id = ?`, castType, castType), id).Scan(
			&s.ID, &s.ShiftNo, &uid, &s.CashierUsername, &s.CashierName,
			&s.OpeningCash, &s.TotalCashIn, &s.TotalTransferIn, &s.TotalQRISIn, &s.TotalSavingsIn, &s.TotalSavingsOut, &s.TotalExpenseCash,
			&s.TotalVoidAmount, &s.TxCount, &s.VoidCount, &s.ExpectedCash, &s.ActualCash, &s.CashVariance, &s.Status,
			&s.OpenedAt, &s.ClosedAt, &s.ClosedBy, &s.Notes,
		)
		if err != nil {
			return c.String(http.StatusNotFound, "Data shift kasir tidak ditemukan")
		}
		if s.Status == "open" {
			_ = populateShiftMetrics(c.Request().Context(), db, &s)
		}

		schoolName := "SMK NIBA"
		_ = db.QueryRow(`SELECT setting_value FROM school_settings WHERE setting_key = 'school_name'`).Scan(&schoolName)

		var txs []models.PaymentTransaction
		tRows, err := db.Query(fmt.Sprintf(`
			SELECT pt.id, pt.receipt_no, COALESCE(s.nis, pa.reg_number, ''), COALESCE(s.name, pa.name, ''),
				pt.total_amount, pt.method, COALESCE(CAST(pt.paid_at AS %s),''),
				COALESCE(CAST(pt.voided_at AS %s),''), COALESCE(pt.void_reason,'')
			FROM payment_transactions pt
			LEFT JOIN students s ON s.id = pt.student_id
			LEFT JOIN ppdb_applicants pa ON pa.id = pt.ppdb_applicant_id
			WHERE pt.shift_id = ?
			ORDER BY pt.id ASC`, castType, castType), s.ID)
		if err == nil {
			defer tRows.Close()
			for tRows.Next() {
				var t models.PaymentTransaction
				if tRows.Scan(&t.ID, &t.ReceiptNo, &t.StudentNIS, &t.StudentName, &t.TotalAmount, &t.Method, &t.PaidAt, &t.VoidedAt, &t.VoidReason) == nil {
					txs = append(txs, t)
				}
			}
		}

		return c.Render(http.StatusOK, "shift_report.html", map[string]interface{}{
			"SchoolName":      schoolName,
			"Shift":           s,
			"OpeningStr":      formatIDR(s.OpeningCash),
			"CashInStr":       formatIDR(s.TotalCashIn),
			"TransferInStr":   formatIDR(s.TotalTransferIn),
			"QRISInStr":       formatIDR(s.TotalQRISIn),
			"VoidAmountStr":   formatIDR(s.TotalVoidAmount),
			"ExpectedCashStr": formatIDR(s.ExpectedCash),
			"ActualCashStr":   formatIDR(s.ActualCash),
			"VarianceStr":     formatIDR(s.CashVariance),
			"Txs":             txs,
		})
	}
}

// === POS STUDENT SEARCH (NAME / NIS / NISN / RFID / QR PAYLOAD) & PROFILE ===

func extractStudentSearchTokens(raw string) (plain string, parsedID int, parsedUID, parsedNIS string) {
	trimmed := strings.TrimSpace(raw)
	plain = trimmed
	if trimmed == "" {
		return
	}
	if strings.HasPrefix(strings.ToUpper(trimmed), "RFID:") {
		if uid, err := qrcode.ParseRFID(trimmed); err == nil {
			parsedUID = strings.TrimSpace(uid)
			plain = parsedUID
			return
		}
	}
	if strings.HasPrefix(trimmed, "{") {
		if qr, err := qrcode.ParseStudent(trimmed); err == nil {
			parsedID = qr.ID
			parsedUID = strings.TrimSpace(qr.UID)
			parsedNIS = strings.TrimSpace(qr.NIS)
			if parsedNIS != "" {
				plain = parsedNIS
			} else if parsedUID != "" {
				plain = parsedUID
			}
			return
		}
	}
	if idVal, err := strconv.Atoi(trimmed); err == nil && idVal > 0 && len(trimmed) <= 6 {
		parsedID = idVal
	}
	return
}

// AdminGetCashierStudentSummary returns a student's active profile, running arrears, and structured invoices for POS checkout.
func AdminGetCashierStudentSummary(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		sid, _ := strconv.Atoi(c.Param("student_id"))
		if sid <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "student_id tidak valid"})
		}

		var nis, nisn, rfidUID, name, className, stStatus string
		var classID int
		if err := db.QueryRow(`
			SELECT COALESCE(s.nis,''), COALESCE(s.nisn,''), COALESCE(s.rfid_uid,''), COALESCE(s.name,''),
				COALESCE(s.class_id,0), COALESCE(cl.name,''), COALESCE(s.status,'active')
			FROM students s
			LEFT JOIN classes cl ON cl.id = s.class_id
			WHERE s.id = ?`, sid).
			Scan(&nis, &nisn, &rfidUID, &name, &classID, &className, &stStatus); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Siswa tidak ditemukan"})
		}

		activeAY, _ := GetActiveAcademicPeriod(db)
		var savingsBal int64
		_ = db.QueryRow(`SELECT COALESCE(balance, 0) FROM student_savings_accounts WHERE student_id = ?`, sid).Scan(&savingsBal)

		castType := "TEXT"
		if shared.DetectDialect(db).IsMySQL() {
			castType = "CHAR"
		}
		rows, err := db.Query(fmt.Sprintf(`
			SELECT inv.id, COALESCE(inv.invoice_no,''), COALESCE(inv.class_id,0), COALESCE(cl.name,''),
				COALESCE(inv.academic_year,''), inv.fee_type_id, COALESCE(ft.name,''),
				COALESCE(ft.is_monthly,0), COALESCE(ft.billing_cycle,'event'),
				COALESCE(ft.allow_partial,0), COALESCE(ft.min_installment,0),
				inv.period, COALESCE(NULLIF(inv.gross_amount,0), inv.amount), COALESCE(inv.discount_amount,0), COALESCE(inv.discount_reason,''),
				inv.amount, inv.paid_amount, inv.status, COALESCE(CAST(inv.due_date AS %s),'')
			FROM student_invoices inv
			LEFT JOIN classes cl ON cl.id = inv.class_id
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			WHERE inv.student_id = ?
			ORDER BY inv.academic_year ASC, inv.id ASC`, castType), sid)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat tagihan siswa"})
		}
		defer rows.Close()

		todayStr := time.Now().Format("2006-01-02")
		curYM := time.Now().Format("2006-01")
		curMonthKey := academicPeriodSortKey(activeAY, curYM)

		type posInvoiceItem struct {
			models.StudentInvoice
			Remaining   int64 `json:"remaining"`
			PeriodLabel string `json:"period_label"`
			SortKey     int    `json:"sort_key"`
			IsOverdue   bool   `json:"is_overdue"`
		}
		var list []posInvoiceItem
		var totalUnpaid, totalArrears, totalPaid int64

		for rows.Next() {
			var it posInvoiceItem
			var isMonthly, allowPartial int
			it.StudentID = sid
			if rows.Scan(
				&it.ID, &it.InvoiceNo, &it.ClassID, &it.ClassName,
				&it.AcademicYear, &it.FeeTypeID, &it.FeeTypeName,
				&isMonthly, &it.BillingCycle,
				&allowPartial, &it.MinInstallment,
				&it.Period, &it.GrossAmount, &it.DiscountAmount, &it.DiscountReason,
				&it.Amount, &it.PaidAmount, &it.Status, &it.DueDate,
			) == nil {
				it.IsMonthly = isMonthly == 1 || strings.EqualFold(it.BillingCycle, "monthly")
				it.AllowPartial = allowPartial == 1
				if len(it.DueDate) >= 10 {
					it.DueDate = it.DueDate[:10]
				}
				rem := it.Amount - it.PaidAmount
				if rem < 0 {
					rem = 0
				}
				it.Remaining = rem
				it.PeriodLabel = formatPeriodLabelID(it.Period)
				it.SortKey = academicPeriodSortKey(it.AcademicYear, it.Period)

				if it.Status != "paid" && rem > 0 {
					if it.DueDate != "" {
						it.IsOverdue = it.DueDate <= todayStr
					} else if it.IsMonthly {
						it.IsOverdue = it.SortKey <= curMonthKey
					} else {
						it.IsOverdue = true
					}
					totalUnpaid += rem
					if it.IsOverdue || it.Status == "partial" {
						totalArrears += rem
					}
				}
				totalPaid += it.PaidAmount
				list = append(list, it)
			}
		}
		if list == nil {
			list = []posInvoiceItem{}
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status": "success",
			"student": map[string]interface{}{
				"id":              sid,
				"nis":             nis,
				"nisn":            nisn,
				"rfid_uid":        rfidUID,
				"name":            name,
				"class_id":        classID,
				"class_name":      className,
				"status":          stStatus,
				"academic_year":   activeAY,
				"savings_balance": savingsBal,
				"total_unpaid":    totalUnpaid,
				"total_arrears":   totalArrears,
				"total_paid":      totalPaid,
			},
			"invoices": list,
		})
	}
}

// === MULTI-CLASS / 12-MONTH PREVIEW & EXCEPTION-BASED INVOICE GENERATION ===

type generatePreviewRequest struct {
	AcademicYear string   `json:"academic_year"`
	GradeLevel   string   `json:"grade_level"`
	ClassID      int      `json:"class_id"`
	ClassIDs     []int    `json:"class_ids"`
	FeeTypeID    int      `json:"fee_type_id"`
	Period       string   `json:"period"`
	Periods      []string `json:"periods"`
	All12Months  bool     `json:"all_12_months"`
	Amount       int64    `json:"amount"`
	DueDate      string   `json:"due_date"`
	DueDay       int      `json:"due_day"`
}

func resolveGenerateTargetPeriods(req generatePreviewRequest, isMonthly bool) []string {
	var out []string
	seen := make(map[string]bool)
	addPeriod := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	if req.All12Months {
		for _, m := range academicYearMonths(req.AcademicYear) {
			addPeriod(m)
		}
	}
	for _, p := range req.Periods {
		addPeriod(p)
	}
	if len(out) == 0 && strings.TrimSpace(req.Period) != "" {
		addPeriod(req.Period)
	}
	if len(out) == 0 && isMonthly {
		for _, m := range academicYearMonths(req.AcademicYear) {
			addPeriod(m)
		}
	}
	return out
}

type targetClassMeta struct {
	ID         int
	Name       string
	MajorID    int
	GradeLevel string
}

func resolveGenerateTargetClasses(db *sql.DB, gradeLevel string, classID int, classIDs []int) ([]targetClassMeta, error) {
	idSet := make(map[int]bool)
	if classID > 0 {
		idSet[classID] = true
	}
	for _, cid := range classIDs {
		if cid > 0 {
			idSet[cid] = true
		}
	}

	rows, err := db.Query(`SELECT id, COALESCE(name,''), COALESCE(major_id,0) FROM classes ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	wantGrade := strings.ToUpper(strings.TrimSpace(gradeLevel))
	var out []targetClassMeta
	for rows.Next() {
		var cm targetClassMeta
		if rows.Scan(&cm.ID, &cm.Name, &cm.MajorID) == nil {
			cm.GradeLevel = extractGradeLevel(cm.Name)
			if len(idSet) > 0 {
				if !idSet[cm.ID] {
					continue
				}
			} else if wantGrade != "" && wantGrade != "ALL" && cm.GradeLevel != wantGrade {
				continue
			}
			out = append(out, cm)
		}
	}
	return out, nil
}

func computeDueDateForPeriod(period, explicitDueDate string, dueDay int) any {
	clean := strings.TrimSpace(explicitDueDate)
	if dueDay >= 1 && dueDay <= 28 && ymRegex.MatchString(strings.TrimSpace(period)) {
		return fmt.Sprintf("%s-%02d", strings.TrimSpace(period)[:7], dueDay)
	}
	if len(clean) >= 10 {
		return clean[:10]
	}
	return nil
}

// AdminPreviewGenerateInvoices builds a per-student preview list with tariff, discounts, existing period counts, and editable amounts before issuing invoices.
func AdminPreviewGenerateInvoices(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req generatePreviewRequest
		if err := c.Bind(&req); err != nil || req.FeeTypeID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Jenis tagihan wajib dipilih"})
		}
		if strings.TrimSpace(req.AcademicYear) == "" {
			req.AcademicYear, _ = GetActiveAcademicPeriod(db)
		}

		var ftName, billingCycle string
		var defaultAmt int64
		var isMonthlyInt, allowPartialInt int
		if err := db.QueryRow(`SELECT COALESCE(name,''), default_amount, COALESCE(is_monthly,0), COALESCE(billing_cycle,'event'), COALESCE(allow_partial,0) FROM fee_types WHERE id = ?`, req.FeeTypeID).
			Scan(&ftName, &defaultAmt, &isMonthlyInt, &billingCycle, &allowPartialInt); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Jenis tagihan tidak ditemukan"})
		}
		isMonthly := isMonthlyInt == 1 || strings.EqualFold(billingCycle, "monthly")

		periods := resolveGenerateTargetPeriods(req, isMonthly)
		if len(periods) == 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Periode tagihan wajib diisi"})
		}

		classes, err := resolveGenerateTargetClasses(db, req.GradeLevel, req.ClassID, req.ClassIDs)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat daftar kelas target"})
		}
		if len(classes) == 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Tidak ada kelas target sesuai filter"})
		}

		classByID := make(map[int]targetClassMeta, len(classes))
		classPlaceholders := make([]string, 0, len(classes))
		var classArgs []interface{}
		for _, cl := range classes {
			classByID[cl.ID] = cl
			classPlaceholders = append(classPlaceholders, "?")
			classArgs = append(classArgs, cl.ID)
		}

		sQuery := fmt.Sprintf(`
			SELECT s.id, COALESCE(s.nis,''), COALESCE(s.nisn,''), COALESCE(s.name,''), COALESCE(s.class_id,0)
			FROM students s
			JOIN classes cl ON cl.id = s.class_id
			WHERE s.status = 'active' AND s.class_id IN (%s)
			ORDER BY cl.name ASC, s.name ASC`, strings.Join(classPlaceholders, ","))
		sRows, err := db.Query(sQuery, classArgs...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat siswa target"})
		}
		type rawStud struct {
			id      int
			nis     string
			nisn    string
			name    string
			classID int
		}
		var rawStudents []rawStud
		var studentIDs []int
		for sRows.Next() {
			var st rawStud
			if sRows.Scan(&st.id, &st.nis, &st.nisn, &st.name, &st.classID) == nil {
				rawStudents = append(rawStudents, st)
				studentIDs = append(studentIDs, st.id)
			}
		}
		sRows.Close()

		ctx := c.Request().Context()
		discountsByStudent := resolveStudentDiscountsBatch(ctx, db, studentIDs, req.FeeTypeID, req.AcademicYear)

		// Batch check existing invoices for these students + fee_type + academic_year + periods
		existingMap := make(map[int]map[string]bool)
		if len(studentIDs) > 0 {
			sPh := make([]string, len(studentIDs))
			var exArgs []interface{}
			for i, sid := range studentIDs {
				sPh[i] = "?"
				exArgs = append(exArgs, sid)
			}
			exArgs = append(exArgs, req.FeeTypeID, req.AcademicYear)
			pPh := make([]string, len(periods))
			for i, p := range periods {
				pPh[i] = "?"
				exArgs = append(exArgs, p)
			}
			exSQL := fmt.Sprintf(`
				SELECT student_id, period FROM student_invoices
				WHERE student_id IN (%s) AND fee_type_id = ? AND academic_year = ? AND period IN (%s)`,
				strings.Join(sPh, ","), strings.Join(pPh, ","))
			if exRows, exErr := db.QueryContext(ctx, exSQL, exArgs...); exErr == nil {
				for exRows.Next() {
					var sid int
					var per string
					if exRows.Scan(&sid, &per) == nil {
						if existingMap[sid] == nil {
							existingMap[sid] = make(map[string]bool)
						}
						existingMap[sid][per] = true
					}
				}
				exRows.Close()
			}
		}

		// Cache tariff resolution by classID
		grossByClass := make(map[int]int64)
		for _, cl := range classes {
			g := req.Amount
			if g <= 0 {
				g = resolveEffectiveTariff(db, req.FeeTypeID, req.AcademicYear, cl.GradeLevel, cl.MajorID, defaultAmt)
			}
			grossByClass[cl.ID] = g
		}

		type previewStudent struct {
			StudentID            int      `json:"student_id"`
			NIS                  string   `json:"nis"`
			NISN                 string   `json:"nisn"`
			Name                 string   `json:"name"`
			ClassID              int      `json:"class_id"`
			ClassName            string   `json:"class_name"`
			GrossAmount          int64    `json:"gross_amount"`
			DiscountAmount       int64    `json:"discount_amount"`
			DiscountReason       string   `json:"discount_reason"`
			NetAmount            int64    `json:"net_amount"`
			ExistingPeriodsCount int      `json:"existing_periods_count"`
			NewPeriodsCount      int      `json:"new_periods_count"`
			ExistingPeriods      []string `json:"existing_periods"`
			Include              bool     `json:"include"`
		}
		var previewList []previewStudent
		for _, st := range rawStudents {
			cl := classByID[st.classID]
			grossAmt := grossByClass[st.classID]
			discAmt, discReason := computeDiscountAmount(discountsByStudent[st.id], grossAmt)
			netAmt := grossAmt - discAmt
			if netAmt < 0 {
				netAmt = 0
			}
			var existingPers []string
			for _, p := range periods {
				if existingMap[st.id][p] {
					existingPers = append(existingPers, p)
				}
			}
			newCnt := len(periods) - len(existingPers)
			previewList = append(previewList, previewStudent{
				StudentID:            st.id,
				NIS:                  st.nis,
				NISN:                 st.nisn,
				Name:                 st.name,
				ClassID:              st.classID,
				ClassName:            cl.Name,
				GrossAmount:          grossAmt,
				DiscountAmount:       discAmt,
				DiscountReason:       discReason,
				NetAmount:            netAmt,
				ExistingPeriodsCount: len(existingPers),
				NewPeriodsCount:      newCnt,
				ExistingPeriods:      existingPers,
				Include:              newCnt > 0,
			})
		}
		if previewList == nil {
			previewList = []previewStudent{}
		}

		type periodMeta struct {
			Period string `json:"period"`
			Label  string `json:"label"`
		}
		var periodMetas []periodMeta
		for _, p := range periods {
			periodMetas = append(periodMetas, periodMeta{Period: p, Label: formatPeriodLabelID(p)})
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":        "success",
			"academic_year": req.AcademicYear,
			"fee_type": map[string]interface{}{
				"id":            req.FeeTypeID,
				"name":          ftName,
				"default_amount": defaultAmt,
				"is_monthly":    isMonthly,
				"billing_cycle": billingCycle,
				"allow_partial": allowPartialInt == 1,
			},
			"periods":  periodMetas,
			"students": previewList,
		})
	}
}

// marshalStudentQRHint helps document supported QR inputs.
var _ = json.Marshal
