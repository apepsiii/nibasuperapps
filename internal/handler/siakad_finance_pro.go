package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/xuri/excelize/v2"

	"nibasuperapps/internal/models"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/internal/service"
)

func extractGradeLevel(className string) string {
	upper := strings.ToUpper(strings.TrimSpace(className))
	switch {
	case strings.HasPrefix(upper, "XII"):
		return "XII"
	case strings.HasPrefix(upper, "XI"):
		return "XI"
	case strings.HasPrefix(upper, "X"):
		return "X"
	default:
		return "ALL"
	}
}

func resolveEffectiveTariff(db *sql.DB, feeTypeID int, academicYear, gradeLevel string, majorID int, fallback int64) int64 {
	var amt int64
	// 1. Exact grade + major
	if majorID > 0 {
		if db.QueryRow(`SELECT amount FROM fee_tariffs WHERE fee_type_id=? AND academic_year=? AND grade_level=? AND major_id=? LIMIT 1`,
			feeTypeID, academicYear, gradeLevel, majorID).Scan(&amt) == nil {
			return amt
		}
	}
	// 2. Grade level (any major)
	if db.QueryRow(`SELECT amount FROM fee_tariffs WHERE fee_type_id=? AND academic_year=? AND grade_level=? AND major_id IS NULL LIMIT 1`,
		feeTypeID, academicYear, gradeLevel).Scan(&amt) == nil {
		return amt
	}
	// 3. ALL grades in academic_year
	if db.QueryRow(`SELECT amount FROM fee_tariffs WHERE fee_type_id=? AND academic_year=? AND grade_level='ALL' LIMIT 1`,
		feeTypeID, academicYear).Scan(&amt) == nil {
		return amt
	}
	return fallback
}

type studentDiscountRule struct {
	DiscountType  string
	DiscountValue float64
	Reason        string
}

func computeDiscountAmount(rule studentDiscountRule, gross int64) (int64, string) {
	if rule.DiscountValue <= 0 || gross <= 0 {
		return 0, ""
	}
	var disc int64
	if rule.DiscountType == "percent" {
		disc = int64(math.Round(float64(gross) * rule.DiscountValue / 100.0))
	} else {
		disc = int64(math.Round(rule.DiscountValue))
	}
	if disc > gross {
		disc = gross
	}
	if disc < 0 {
		disc = 0
	}
	return disc, rule.Reason
}

func resolveStudentDiscountsBatch(ctx context.Context, exec shared.SQLExecutor, studentIDs []int, feeTypeID int, academicYear string) map[int]studentDiscountRule {
	out := make(map[int]studentDiscountRule, len(studentIDs))
	if len(studentIDs) == 0 {
		return out
	}
	query := `
		SELECT student_id, discount_type, discount_value, COALESCE(reason,'')
		FROM student_fee_discounts
		WHERE student_id IN (` + shared.Placeholders(len(studentIDs)) + `)
			AND fee_type_id = ? AND is_active = 1
			AND (academic_year = '' OR academic_year = ?)
		ORDER BY CASE WHEN academic_year = ? THEN 0 ELSE 1 END, id DESC`
	args := make([]any, 0, len(studentIDs)+3)
	for _, sid := range studentIDs {
		args = append(args, sid)
	}
	args = append(args, feeTypeID, academicYear, academicYear)

	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var sid int
		var rule studentDiscountRule
		if rows.Scan(&sid, &rule.DiscountType, &rule.DiscountValue, &rule.Reason) == nil {
			if _, exists := out[sid]; !exists {
				out[sid] = rule
			}
		}
	}
	return out
}

func resolveStudentDiscount(db *sql.DB, studentID, feeTypeID int, academicYear string, gross int64) (int64, string) {
	rules := resolveStudentDiscountsBatch(context.Background(), db, []int{studentID}, feeTypeID, academicYear)
	rule, ok := rules[studentID]
	if !ok {
		return 0, ""
	}
	return computeDiscountAmount(rule, gross)
}

// === FEE TYPES, TARIFFS & DISCOUNTS ===

func normalizeFeeTypeCode(rawCode, fallbackName string) string {
	c := strings.ToUpper(strings.TrimSpace(rawCode))
	if c == "" {
		var b strings.Builder
		for _, r := range strings.ToUpper(strings.TrimSpace(fallbackName)) {
			if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
				if b.Len() >= 8 {
					break
				}
			}
		}
		prefix := b.String()
		if prefix == "" {
			prefix = "FEE"
		}
		c = prefix + "-" + strings.ToUpper(randomHex(2))
	}
	return c
}

func AdminListFeeTypes(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rows, err := db.Query(`SELECT id, COALESCE(code,''), name, default_amount, is_monthly, COALESCE(billing_cycle,'monthly'), COALESCE(allow_partial,0), COALESCE(min_installment,0)
			FROM fee_types ORDER BY name ASC`)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat jenis tagihan"})
		}
		defer rows.Close()
		var list []models.FeeType
		for rows.Next() {
			var ft models.FeeType
			var m, ap int
			if rows.Scan(&ft.ID, &ft.Code, &ft.Name, &ft.DefaultAmount, &m, &ft.BillingCycle, &ap, &ft.MinInstallment) == nil {
				ft.IsMonthly = m == 1
				ft.AllowPartial = ap == 1
				list = append(list, ft)
			}
		}
		if list == nil {
			list = []models.FeeType{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

func AdminCreateFeeType(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.FeeType
		if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Name) == "" || req.DefaultAmount < 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Nama dan nominal tagihan wajib valid"})
		}
		req.Code = normalizeFeeTypeCode(req.Code, req.Name)
		if strings.TrimSpace(req.BillingCycle) == "" {
			if req.IsMonthly {
				req.BillingCycle = "monthly"
			} else {
				req.BillingCycle = "event"
			}
		}
		m, ap := 0, 0
		if req.IsMonthly || req.BillingCycle == "monthly" {
			m = 1
		}
		if req.AllowPartial {
			ap = 1
		}
		res, err := db.Exec(`INSERT INTO fee_types (code, name, default_amount, is_monthly, billing_cycle, allow_partial, min_installment) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			req.Code, strings.TrimSpace(req.Name), req.DefaultAmount, m, req.BillingCycle, ap, req.MinInstallment)
		if err != nil {
			return c.JSON(http.StatusConflict, map[string]string{"message": "Kode atau nama jenis tagihan sudah ada"})
		}
		id, _ := res.LastInsertId()
		recordFinanceActivity(db, c, "CREATE_FEE_TYPE", "fee_types", int(id), fmt.Sprintf("Tambah master tagihan [%s] %s (Rp %d)", req.Code, req.Name, req.DefaultAmount), req)
		return c.JSON(http.StatusCreated, map[string]interface{}{"status": "success", "id": id, "code": req.Code})
	}
}

func AdminUpdateFeeType(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		var req models.FeeType
		if err := c.Bind(&req); err != nil || id <= 0 || strings.TrimSpace(req.Name) == "" || req.DefaultAmount < 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID, nama, dan nominal tagihan wajib valid"})
		}
		req.Code = normalizeFeeTypeCode(req.Code, req.Name)
		if strings.TrimSpace(req.BillingCycle) == "" {
			req.BillingCycle = "monthly"
		}
		m, ap := 0, 0
		if req.IsMonthly || req.BillingCycle == "monthly" {
			m = 1
		}
		if req.AllowPartial {
			ap = 1
		}
		if _, err := db.Exec(`UPDATE fee_types SET code=?, name=?, default_amount=?, is_monthly=?, billing_cycle=?, allow_partial=?, min_installment=? WHERE id=?`,
			req.Code, strings.TrimSpace(req.Name), req.DefaultAmount, m, req.BillingCycle, ap, req.MinInstallment, id); err != nil {
			return c.JSON(http.StatusConflict, map[string]string{"message": "Gagal memperbarui jenis tagihan (kode/nama mungkin sudah digunakan)"})
		}
		recordFinanceActivity(db, c, "UPDATE_FEE_TYPE", "fee_types", id, fmt.Sprintf("Ubah master tagihan [%s] %s", req.Code, req.Name), req)
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Jenis tagihan diperbarui"})
	}
}

func AdminDeleteFeeType(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		if id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID tidak valid"})
		}
		var used int
		_ = db.QueryRow(`SELECT COUNT(*) FROM student_invoices WHERE fee_type_id = ?`, id).Scan(&used)
		if used > 0 {
			return c.JSON(http.StatusConflict, map[string]string{"message": "Jenis tagihan sudah dipakai di tagihan siswa dan tidak dapat dihapus"})
		}
		_, _ = db.Exec(`DELETE FROM fee_types WHERE id = ?`, id)
		recordFinanceActivity(db, c, "DELETE_FEE_TYPE", "fee_types", id, fmt.Sprintf("Hapus master tagihan #%d", id), nil)
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Jenis tagihan dihapus"})
	}
}

func AdminListFeeTariffs(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rows, err := db.Query(`
			SELECT t.id, t.fee_type_id, COALESCE(ft.name,''), t.academic_year, t.grade_level, t.major_id, COALESCE(m.name,''), t.amount
			FROM fee_tariffs t
			JOIN fee_types ft ON ft.id = t.fee_type_id
			LEFT JOIN majors m ON m.id = t.major_id
			ORDER BY t.academic_year DESC, ft.name ASC, t.grade_level ASC`)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat tarif"})
		}
		defer rows.Close()
		var list []models.FeeTariff
		for rows.Next() {
			var ft models.FeeTariff
			var mid sql.NullInt64
			if rows.Scan(&ft.ID, &ft.FeeTypeID, &ft.FeeTypeName, &ft.AcademicYear, &ft.GradeLevel, &mid, &ft.MajorName, &ft.Amount) == nil {
				if mid.Valid {
					v := int(mid.Int64)
					ft.MajorID = &v
				}
				list = append(list, ft)
			}
		}
		if list == nil {
			list = []models.FeeTariff{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

func AdminUpsertFeeTariff(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.FeeTariff
		if err := c.Bind(&req); err != nil || req.FeeTypeID <= 0 || req.Amount < 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Jenis tagihan dan nominal wajib valid"})
		}
		if strings.TrimSpace(req.AcademicYear) == "" {
			req.AcademicYear, _ = GetActiveAcademicPeriod(db)
		}
		if strings.TrimSpace(req.GradeLevel) == "" {
			req.GradeLevel = "ALL"
		}
		res, err := db.Exec(`INSERT INTO fee_tariffs (fee_type_id, academic_year, grade_level, major_id, amount) VALUES (?, ?, ?, ?, ?)`,
			req.FeeTypeID, req.AcademicYear, strings.ToUpper(req.GradeLevel), req.MajorID, req.Amount)
		if err != nil {
			// Update existing if unique conflict
			_, err = db.Exec(`UPDATE fee_tariffs SET amount = ? WHERE fee_type_id = ? AND academic_year = ? AND grade_level = ? AND COALESCE(major_id,0) = COALESCE(?,0)`,
				req.Amount, req.FeeTypeID, req.AcademicYear, strings.ToUpper(req.GradeLevel), req.MajorID)
			if err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan tarif"})
			}
			return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Tarif diperbarui"})
		}
		id, _ := res.LastInsertId()
		return c.JSON(http.StatusCreated, map[string]interface{}{"status": "success", "id": id, "message": "Tarif disimpan"})
	}
}

func AdminListStudentDiscounts(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rows, err := db.Query(`
			SELECT d.id, d.student_id, COALESCE(s.name,''), d.fee_type_id, COALESCE(ft.name,''), d.academic_year, d.discount_type, d.discount_value, COALESCE(d.reason,''), d.is_active
			FROM student_fee_discounts d
			JOIN students s ON s.id = d.student_id
			JOIN fee_types ft ON ft.id = d.fee_type_id
			ORDER BY d.id DESC`)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat keringanan siswa"})
		}
		defer rows.Close()
		var list []models.StudentFeeDiscount
		for rows.Next() {
			var d models.StudentFeeDiscount
			var act int
			if rows.Scan(&d.ID, &d.StudentID, &d.StudentName, &d.FeeTypeID, &d.FeeTypeName, &d.AcademicYear, &d.DiscountType, &d.DiscountValue, &d.Reason, &act) == nil {
				d.IsActive = act == 1
				list = append(list, d)
			}
		}
		if list == nil {
			list = []models.StudentFeeDiscount{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

func AdminCreateStudentDiscount(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.StudentFeeDiscount
		if err := c.Bind(&req); err != nil || req.StudentID <= 0 || req.FeeTypeID <= 0 || req.DiscountValue <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Siswa, jenis tagihan, dan nilai potongan wajib valid"})
		}
		if req.DiscountType != "fixed" {
			req.DiscountType = "percent"
		}
		res, err := db.Exec(`INSERT INTO student_fee_discounts (student_id, fee_type_id, academic_year, discount_type, discount_value, reason, is_active) VALUES (?, ?, ?, ?, ?, ?, 1)`,
			req.StudentID, req.FeeTypeID, strings.TrimSpace(req.AcademicYear), req.DiscountType, req.DiscountValue, strings.TrimSpace(req.Reason))
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan keringanan"})
		}
		id, _ := res.LastInsertId()
		recordFinanceActivity(db, c, "CREATE_DISCOUNT", "student_fee_discounts", int(id), fmt.Sprintf("Tambah keringanan siswa #%d (%s)", req.StudentID, req.Reason), req)
		return c.JSON(http.StatusCreated, map[string]interface{}{"status": "success", "id": id})
	}
}

func AdminDeleteStudentDiscount(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		_, _ = db.Exec("DELETE FROM student_fee_discounts WHERE id = ?", id)
		return c.JSON(http.StatusOK, map[string]string{"status": "success"})
	}
}

// === INVOICE GENERATION (BOUND TO ACADEMIC YEAR & SNAPSHOT CLASS) ===

func AdminGenerateClassInvoices(db *sql.DB) echo.HandlerFunc {
	type studentOverrideReq struct {
		StudentID int    `json:"student_id"`
		Include   *bool  `json:"include"`
		NetAmount *int64 `json:"net_amount"`
		Reason    string `json:"reason"`
	}
	return func(c echo.Context) error {
		var req struct {
			ClassID          int                  `json:"class_id"`
			ClassIDs         []int                `json:"class_ids"`
			GradeLevel       string               `json:"grade_level"`
			FeeTypeID        int                  `json:"fee_type_id"`
			AcademicYear     string               `json:"academic_year"`
			Period           string               `json:"period"`
			Periods          []string             `json:"periods"`
			All12Months      bool                 `json:"all_12_months"`
			Amount           int64                `json:"amount"`
			DueDate          string               `json:"due_date"`
			DueDay           int                  `json:"due_day"`
			StudentOverrides []studentOverrideReq `json:"student_overrides"`
		}
		if err := c.Bind(&req); err != nil || req.FeeTypeID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Jenis tagihan dan target wajib valid"})
		}
		if strings.TrimSpace(req.AcademicYear) == "" {
			req.AcademicYear, _ = GetActiveAcademicPeriod(db)
		}

		var defaultAmt int64
		var isMonthlyInt int
		var billingCycle string
		if err := db.QueryRow("SELECT default_amount, COALESCE(is_monthly,0), COALESCE(billing_cycle,'event') FROM fee_types WHERE id = ?", req.FeeTypeID).
			Scan(&defaultAmt, &isMonthlyInt, &billingCycle); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Jenis tagihan tidak ditemukan"})
		}
		isMonthly := isMonthlyInt == 1 || strings.EqualFold(billingCycle, "monthly")

		periods := resolveGenerateTargetPeriods(generatePreviewRequest{
			AcademicYear: req.AcademicYear,
			FeeTypeID:    req.FeeTypeID,
			Period:       req.Period,
			Periods:      req.Periods,
			All12Months:  req.All12Months,
		}, isMonthly)
		if len(periods) == 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Kelas, jenis tagihan, dan periode wajib diisi"})
		}

		if req.ClassID <= 0 && len(req.ClassIDs) == 0 && strings.TrimSpace(req.GradeLevel) == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Pilih target kelas atau jenjang tingkat"})
		}

		classes, err := resolveGenerateTargetClasses(db, req.GradeLevel, req.ClassID, req.ClassIDs)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat kelas target"})
		}
		if len(classes) == 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Tidak ada kelas yang cocok dengan filter"})
		}

		overrideMap := make(map[int]studentOverrideReq, len(req.StudentOverrides))
		for _, ov := range req.StudentOverrides {
			if ov.StudentID > 0 {
				overrideMap[ov.StudentID] = ov
			}
		}

		classByID := make(map[int]targetClassMeta, len(classes))
		ph := make([]string, 0, len(classes))
		var sArgs []interface{}
		for _, cl := range classes {
			classByID[cl.ID] = cl
			ph = append(ph, "?")
			sArgs = append(sArgs, cl.ID)
		}

		rows, err := db.Query(fmt.Sprintf(`SELECT id, COALESCE(class_id,0) FROM students WHERE class_id IN (%s) AND status = 'active'`, strings.Join(ph, ",")), sArgs...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat siswa kelas"})
		}
		type stuTarget struct {
			id      int
			classID int
		}
		var targets []stuTarget
		var sids []int
		for rows.Next() {
			var st stuTarget
			if rows.Scan(&st.id, &st.classID) == nil {
				if ov, hasOv := overrideMap[st.id]; hasOv && ov.Include != nil && !*ov.Include {
					continue
				}
				targets = append(targets, st)
				sids = append(sids, st.id)
			}
		}
		rows.Close()

		grossByClass := make(map[int]int64, len(classes))
		for _, cl := range classes {
			g := req.Amount
			if g <= 0 {
				g = resolveEffectiveTariff(db, req.FeeTypeID, req.AcademicYear, cl.GradeLevel, cl.MajorID, defaultAmt)
			}
			grossByClass[cl.ID] = g
		}

		created := 0
		insertVerb := shared.DetectDialect(db).InsertIgnoreVerb()
		insertSQL := insertVerb + ` INTO student_invoices
			(invoice_no, student_id, class_id, academic_year, fee_type_id, period, gross_amount, discount_amount, discount_reason, amount, paid_amount, status, due_date)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 'unpaid', ?)`
		monthPrefix := time.Now().Format("200601")

		err = shared.WithTx(c.Request().Context(), db, func(ctx context.Context, tx *sql.Tx) error {
			discountsByStudent := resolveStudentDiscountsBatch(ctx, tx, sids, req.FeeTypeID, req.AcademicYear)
			for _, st := range targets {
				baseGross := grossByClass[st.classID]
				discAmt, discReason := computeDiscountAmount(discountsByStudent[st.id], baseGross)
				grossAmt := baseGross
				netAmt := baseGross - discAmt

				if ov, hasOv := overrideMap[st.id]; hasOv && ov.NetAmount != nil {
					customNet := *ov.NetAmount
					if customNet < 0 {
						customNet = 0
					}
					if customNet < baseGross {
						netAmt = customNet
						discAmt = baseGross - customNet
						if strings.TrimSpace(ov.Reason) != "" {
							discReason = strings.TrimSpace(ov.Reason)
						} else if strings.TrimSpace(discReason) == "" {
							discReason = "Penyesuaian khusus"
						}
					} else {
						grossAmt = customNet
						netAmt = customNet
						discAmt = 0
						discReason = strings.TrimSpace(ov.Reason)
					}
				}
				if netAmt < 0 {
					netAmt = 0
				}

				for _, per := range periods {
					dueDateParam := computeDueDateForPeriod(per, req.DueDate, req.DueDay)
					invNo := fmt.Sprintf("TAG-%s-%s", monthPrefix, randomHex(3))
					res, execErr := tx.ExecContext(ctx, insertSQL,
						invNo, st.id, st.classID, req.AcademicYear, req.FeeTypeID, per, grossAmt, discAmt, discReason, netAmt, dueDateParam)
					if execErr != nil {
						return execErr
					}
					if aff, _ := res.RowsAffected(); aff > 0 {
						created++
					}
				}
			}
			return nil
		})
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membuat tagihan massal: " + err.Error()})
		}
		recordFinanceActivity(db, c, "GENERATE_INVOICES", "student_invoices", req.ClassID,
			fmt.Sprintf("Terbitkan %d tagihan (%d kelas, %d periode) TA %s", created, len(classes), len(periods), req.AcademicYear), req)
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":  "success",
			"created": created,
			"message": fmt.Sprintf("%d tagihan baru berhasil diterbitkan (TA %s)", created, req.AcademicYear),
		})
	}
}

func AdminListInvoices(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		statusFilter := strings.TrimSpace(c.QueryParam("status"))
		classIDStr := strings.TrimSpace(c.QueryParam("class_id"))
		yearFilter := strings.TrimSpace(c.QueryParam("academic_year"))
		studentIDStr := strings.TrimSpace(c.QueryParam("student_id"))
		q := strings.TrimSpace(c.QueryParam("q"))

		castType := "TEXT"
		if shared.DetectDialect(db).IsMySQL() {
			castType = "CHAR"
		}
		query := fmt.Sprintf(`
			SELECT inv.id, COALESCE(inv.invoice_no,''), COALESCE(inv.student_id, 0), inv.ppdb_applicant_id,
				COALESCE(s.nis, pa.reg_number, ''), COALESCE(s.name, pa.name, ''),
				COALESCE(NULLIF(inv.class_id,0), s.class_id, 0),
				COALESCE(clInv.name, clCur.name, ''),
				COALESCE(inv.academic_year,'2026/2027'),
				inv.fee_type_id, COALESCE(ft.name,''), COALESCE(ft.is_monthly,0), COALESCE(ft.billing_cycle,'event'), COALESCE(ft.allow_partial,0), COALESCE(ft.min_installment,0),
				inv.period, COALESCE(NULLIF(inv.gross_amount,0), inv.amount), COALESCE(inv.discount_amount,0), COALESCE(inv.discount_reason,''),
				inv.amount, inv.paid_amount, inv.status, COALESCE(CAST(inv.due_date AS %s),'')
			FROM student_invoices inv
			LEFT JOIN students s ON s.id = inv.student_id
			LEFT JOIN ppdb_applicants pa ON pa.id = inv.ppdb_applicant_id
			LEFT JOIN classes clInv ON clInv.id = inv.class_id
			LEFT JOIN classes clCur ON clCur.id = s.class_id
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			WHERE 1=1`, castType)
		var args []interface{}
		if statusFilter != "" {
			query += " AND inv.status = ?"
			args = append(args, statusFilter)
		}
		if yearFilter != "" {
			query += " AND inv.academic_year = ?"
			args = append(args, yearFilter)
		}
		if cid, err := strconv.Atoi(classIDStr); err == nil && cid > 0 {
			query += " AND (inv.class_id = ? OR (inv.class_id = 0 AND s.class_id = ?))"
			args = append(args, cid, cid)
		}
		if sid, err := strconv.Atoi(studentIDStr); err == nil && sid > 0 {
			query += " AND inv.student_id = ?"
			args = append(args, sid)
		}
		if paidStr := strings.TrimSpace(c.QueryParam("ppdb_applicant_id")); paidStr != "" {
			if ppdbID, err := strconv.Atoi(paidStr); err == nil && ppdbID > 0 {
				query += " AND inv.ppdb_applicant_id = ?"
				args = append(args, ppdbID)
			}
		}
		if q != "" {
			like := "%" + q + "%"
			query += " AND (inv.invoice_no LIKE ? OR s.name LIKE ? OR s.nis LIKE ? OR pa.name LIKE ? OR pa.reg_number LIKE ?)"
			args = append(args, like, like, like, like, like)
		}
		query += " ORDER BY inv.academic_year DESC, inv.id DESC"

		rows, err := db.Query(query, args...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat tagihan"})
		}
		defer rows.Close()

		var list []models.StudentInvoice
		for rows.Next() {
			var inv models.StudentInvoice
			var im, ap int
			var ppdbID sql.NullInt64
			if rows.Scan(&inv.ID, &inv.InvoiceNo, &inv.StudentID, &ppdbID, &inv.StudentNIS, &inv.StudentName,
				&inv.ClassID, &inv.ClassName, &inv.AcademicYear,
				&inv.FeeTypeID, &inv.FeeTypeName, &im, &inv.BillingCycle, &ap, &inv.MinInstallment,
				&inv.Period, &inv.GrossAmount, &inv.DiscountAmount, &inv.DiscountReason,
				&inv.Amount, &inv.PaidAmount, &inv.Status, &inv.DueDate) == nil {
				inv.IsMonthly = im == 1 || strings.EqualFold(inv.BillingCycle, "monthly")
				inv.AllowPartial = ap == 1
				if ppdbID.Valid {
					v := int(ppdbID.Int64)
					inv.PPDBApplicantID = &v
				}
				if len(inv.DueDate) >= 10 {
					inv.DueDate = inv.DueDate[:10]
				}
				list = append(list, inv)
			}
		}
		if list == nil {
			list = []models.StudentInvoice{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

// === CHECKOUT (PARTIAL + MULTI-INVOICE) & VOID ===

type checkoutItem struct {
	InvoiceID int   `json:"invoice_id"`
	Amount    int64 `json:"amount"`
}

func cashAccountForMethod(method string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "transfer":
		return "1102", "Kas Bank / Transfer"
	case "qris":
		return "1103", "Kas QRIS"
	default:
		return "1101", "Kas Tunai"
	}
}

func recordJournalLineTx(tx *sql.Tx, txRef, accountCode, accountName string, debit, credit int64, desc, createdBy string) error {
	_, err := tx.Exec(`INSERT INTO finance_journal_entries (tx_ref, entry_date, account_code, account_name, debit, credit, description, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		txRef, time.Now().Format("2006-01-02"), accountCode, accountName, debit, credit, desc, createdBy)
	return err
}

func recordFinanceActivity(db *sql.DB, c echo.Context, action, entityType string, entityID int, summary string, details interface{}) {
	actor := "Admin"
	var ip, ua string
	if c != nil {
		if u, ok := c.Get("admin_user").(string); ok && u != "" {
			actor = u
		} else if u, ok := c.Get("user").(string); ok && u != "" {
			actor = u
		}
		ip = c.RealIP()
		if c.Request() != nil {
			ua = c.Request().UserAgent()
		}
	}
	detailsJSON := "{}"
	if details != nil {
		if b, err := json.Marshal(details); err == nil {
			detailsJSON = string(b)
		}
	}
	_, _ = db.Exec(`INSERT INTO finance_activity_logs (actor, action, entity_type, entity_id, summary, details_json, ip_address, user_agent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, actor, action, entityType, entityID, summary, detailsJSON, ip, ua)
}

type checkoutOptions struct {
	StudentID       int
	PPDBApplicantID int
	ShiftID         int
	CashierUserID   int
	CashReceived    int64
	Method          string
	Note            string
	RecordedBy      string
	Items           []checkoutItem
}

func executeCheckoutTx(db *sql.DB, studentID int, method, note, recordedBy string, items []checkoutItem) (string, int64, string, error) {
	return executeCheckoutForPayerTx(db, studentID, 0, method, note, recordedBy, items)
}

func executeCheckoutForPayerTx(db *sql.DB, studentID, ppdbApplicantID int, method, note, recordedBy string, items []checkoutItem) (string, int64, string, error) {
	receiptNo, txID, lastStatus, _, _, err := executeCheckoutWithOptionsTx(context.Background(), db, checkoutOptions{
		StudentID:       studentID,
		PPDBApplicantID: ppdbApplicantID,
		Method:          method,
		Note:            note,
		RecordedBy:      recordedBy,
		Items:           items,
	})
	return receiptNo, txID, lastStatus, err
}

func executeCheckoutWithOptionsTx(ctx context.Context, db *sql.DB, opts checkoutOptions) (string, int64, string, int64, int64, error) {
	if len(opts.Items) == 0 {
		return "", 0, "", 0, 0, fmt.Errorf("pilih minimal satu tagihan")
	}
	method := strings.ToLower(strings.TrimSpace(opts.Method))
	if method == "" {
		method = "cash"
	}
	recordedBy := strings.TrimSpace(opts.RecordedBy)
	if recordedBy == "" {
		recordedBy = "Admin"
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, "", 0, 0, fmt.Errorf("gagal memulai transaksi")
	}

	for _, it := range opts.Items {
		if it.InvoiceID <= 0 || it.Amount <= 0 {
			tx.Rollback()
			return "", 0, "", 0, 0, fmt.Errorf("nominal pembayaran harus lebih dari 0")
		}
	}

	type resolvedItem struct {
		it         checkoutItem
		payAmt     int64
		totalAmt   int64
		paidAmt    int64
		invPPDBID  int
		newStatus  string
		instNo     int
	}
	var resolved []resolvedItem
	var totalPay int64
	payFullInvIDs := make(map[int]bool)

	for _, it := range opts.Items {
		var invStudentID, invPPDBID, allowPartial int
		var totalAmt, paidAmt, minInst int64
		err := tx.QueryRowContext(ctx, `
			SELECT COALESCE(inv.student_id, 0), COALESCE(inv.ppdb_applicant_id, 0), inv.amount, inv.paid_amount, COALESCE(ft.allow_partial,0), COALESCE(ft.min_installment,0)
			FROM student_invoices inv
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			WHERE inv.id = ?`, it.InvoiceID).Scan(&invStudentID, &invPPDBID, &totalAmt, &paidAmt, &allowPartial, &minInst)
		if err != nil {
			tx.Rollback()
			return "", 0, "", 0, 0, fmt.Errorf("tagihan #%d tidak ditemukan", it.InvoiceID)
		}
		if opts.StudentID > 0 && invStudentID != opts.StudentID {
			tx.Rollback()
			return "", 0, "", 0, 0, fmt.Errorf("tagihan #%d bukan milik siswa tersebut", it.InvoiceID)
		}
		if opts.StudentID == 0 && opts.PPDBApplicantID > 0 && invPPDBID != opts.PPDBApplicantID {
			tx.Rollback()
			return "", 0, "", 0, 0, fmt.Errorf("tagihan #%d bukan milik pendaftar PPDB tersebut", it.InvoiceID)
		}
		remaining := totalAmt - paidAmt
		if remaining <= 0 {
			tx.Rollback()
			return "", 0, "", 0, 0, fmt.Errorf("tagihan #%d sudah lunas", it.InvoiceID)
		}
		payAmt := it.Amount
		if payAmt > remaining {
			payAmt = remaining
		}
		if payAmt < remaining {
			if allowPartial == 0 {
				tx.Rollback()
				return "", 0, "", 0, 0, fmt.Errorf("tagihan #%d tidak mengizinkan pembayaran parsial (harus lunas)", it.InvoiceID)
			}
			if minInst > 0 && payAmt < minInst {
				tx.Rollback()
				return "", 0, "", 0, 0, fmt.Errorf("minimal cicilan untuk tagihan #%d adalah Rp %d", it.InvoiceID, minInst)
			}
		}

		var prevCount int
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM fee_payments WHERE invoice_id = ? AND is_voided = 0`, it.InvoiceID).Scan(&prevCount)
		newPaid := paidAmt + payAmt
		newStatus := "partial"
		if newPaid >= totalAmt {
			newStatus = "paid"
			payFullInvIDs[it.InvoiceID] = true
		}

		totalPay += payAmt
		resolved = append(resolved, resolvedItem{
			it:        it,
			payAmt:    payAmt,
			totalAmt:  totalAmt,
			paidAmt:   paidAmt,
			invPPDBID: invPPDBID,
			newStatus: newStatus,
			instNo:    prevCount + 1,
		})
	}

	if err := validateSequentialSPPPaymentTx(ctx, tx, opts.StudentID, opts.Items, payFullInvIDs); err != nil {
		tx.Rollback()
		return "", 0, "", 0, 0, err
	}

	var cashReceived, changeAmount int64
	if method == "cash" && opts.CashReceived > 0 {
		if opts.CashReceived < totalPay {
			tx.Rollback()
			return "", 0, "", 0, 0, fmt.Errorf("uang diterima (Rp %s) kurang dari total tagihan (Rp %s)", formatIDR(opts.CashReceived), formatIDR(totalPay))
		}
		cashReceived = opts.CashReceived
		changeAmount = cashReceived - totalPay
	} else if method == "cash" {
		cashReceived = totalPay
		changeAmount = 0
	}

	var studentIDArg, ppdbIDArg, shiftIDArg, cashierIDArg interface{}
	if opts.StudentID > 0 {
		studentIDArg = opts.StudentID
	}
	if opts.PPDBApplicantID > 0 {
		ppdbIDArg = opts.PPDBApplicantID
	}
	if opts.ShiftID > 0 {
		shiftIDArg = opts.ShiftID
	}
	if opts.CashierUserID > 0 {
		cashierIDArg = opts.CashierUserID
	}

	receiptNo := fmt.Sprintf("KWT-%s-%s", time.Now().Format("20060102"), randomHex(3))
	resTx, err := tx.ExecContext(ctx, `
		INSERT INTO payment_transactions (receipt_no, student_id, ppdb_applicant_id, shift_id, cashier_user_id, total_amount, cash_received, change_amount, method, note, recorded_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		receiptNo, studentIDArg, ppdbIDArg, shiftIDArg, cashierIDArg, totalPay, cashReceived, changeAmount, method, strings.TrimSpace(opts.Note), recordedBy)
	if err != nil {
		tx.Rollback()
		return "", 0, "", 0, 0, fmt.Errorf("gagal membuat header transaksi")
	}
	txID, _ := resTx.LastInsertId()

	lastStatus := "partial"
	paidPPDBIDs := make(map[int]bool)
	for _, r := range resolved {
		newPaid := r.paidAmt + r.payAmt
		lastStatus = r.newStatus
		if r.newStatus == "paid" && r.invPPDBID > 0 {
			paidPPDBIDs[r.invPPDBID] = true
		}

		if _, err := tx.ExecContext(ctx, `INSERT INTO fee_payments (transaction_id, invoice_id, installment_no, amount, method, recorded_by, receipt_no, is_voided) VALUES (?, ?, ?, ?, ?, ?, ?, 0)`,
			txID, r.it.InvoiceID, r.instNo, r.payAmt, method, recordedBy, receiptNo); err != nil {
			tx.Rollback()
			return "", 0, "", 0, 0, fmt.Errorf("gagal mencatat alokasi pembayaran: %v", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE student_invoices SET paid_amount = ?, status = ? WHERE id = ?`, newPaid, r.newStatus, r.it.InvoiceID); err != nil {
			tx.Rollback()
			return "", 0, "", 0, 0, fmt.Errorf("gagal memperbarui saldo tagihan")
		}
	}

	// If all PPDB invoices for an accepted applicant are now paid, transition stage to paid_rereg.
	for pid := range paidPPDBIDs {
		var unpaidCnt int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM student_invoices WHERE ppdb_applicant_id = ? AND status != 'paid'`, pid).Scan(&unpaidCnt); err == nil && unpaidCnt == 0 {
			_, _ = tx.ExecContext(ctx, `UPDATE ppdb_applicants SET stage = 'paid_rereg' WHERE id = ? AND stage = 'accepted'`, pid)
		}
	}

	// Double-entry accounting journal: Debit Kas/Bank, Credit Piutang Tagihan Siswa
	accCode, accName := cashAccountForMethod(method)
	desc := fmt.Sprintf("Penerimaan pembayaran tagihan (%s)", receiptNo)
	if err := recordJournalLineTx(tx, receiptNo, accCode, accName, totalPay, 0, desc, recordedBy); err != nil {
		tx.Rollback()
		return "", 0, "", 0, 0, fmt.Errorf("gagal mencatat jurnal debit kas")
	}
	if err := recordJournalLineTx(tx, receiptNo, "1201", "Piutang Tagihan Siswa", 0, totalPay, desc, recordedBy); err != nil {
		tx.Rollback()
		return "", 0, "", 0, 0, fmt.Errorf("gagal mencatat jurnal kredit piutang")
	}

	if err := tx.Commit(); err != nil {
		return "", 0, "", 0, 0, fmt.Errorf("gagal commit transaksi")
	}
	return receiptNo, txID, lastStatus, totalPay, changeAmount, nil
}

func AdminCheckoutPayments(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			StudentID    int            `json:"student_id"`
			Method       string         `json:"method"`
			Note         string         `json:"note"`
			RecordedBy   string         `json:"recorded_by"`
			CashReceived int64          `json:"cash_received"`
			SendWA       *bool          `json:"send_wa"`
			Items        []checkoutItem `json:"items"`
		}
		if err := c.Bind(&req); err != nil || req.StudentID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Siswa dan item pembayaran wajib diisi"})
		}

		ctx := c.Request().Context()
		act := financeActorFromContext(c)
		shift, sErr := findOpenCashierShift(ctx, db, act.UserID)
		if sErr != nil || shift == nil {
			return c.JSON(http.StatusConflict, map[string]string{
				"message": "Shift kasir belum dibuka atau sudah dikunci (Tutup Kas). Silakan Buka Kasir terlebih dahulu.",
			})
		}

		recordedBy := strings.TrimSpace(req.RecordedBy)
		if recordedBy == "" {
			recordedBy = act.displayName()
		}

		receiptNo, txID, lastStatus, totalPay, changeAmt, err := executeCheckoutWithOptionsTx(ctx, db, checkoutOptions{
			StudentID:     req.StudentID,
			ShiftID:       shift.ID,
			CashierUserID: act.UserID,
			CashReceived:  req.CashReceived,
			Method:        req.Method,
			Note:          req.Note,
			RecordedBy:    recordedBy,
			Items:         req.Items,
		})
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": err.Error()})
		}

		shouldSendWA := true
		if req.SendWA != nil {
			shouldSendWA = *req.SendWA
		}

		waDispatched := false
		if shouldSendWA {
			var sName, pPhone string
			var totalAmt int64
			_ = db.QueryRow(`SELECT COALESCE(s.name,''), COALESCE(s.parent_phone,''), pt.total_amount
				FROM payment_transactions pt JOIN students s ON s.id = pt.student_id WHERE pt.id = ?`, txID).Scan(&sName, &pPhone, &totalAmt)
			if strings.TrimSpace(pPhone) != "" {
				var itemLines []string
				if pRows, qErr := db.Query(`
					SELECT COALESCE(ft.name,''), inv.period, fp.amount, inv.status, fp.installment_no
					FROM fee_payments fp
					JOIN student_invoices inv ON inv.id = fp.invoice_id
					JOIN fee_types ft ON ft.id = inv.fee_type_id
					WHERE fp.transaction_id = ?`, txID); qErr == nil {
					for pRows.Next() {
						var fName, per, st string
						var amt int64
						var inst int
						if pRows.Scan(&fName, &per, &amt, &st, &inst) == nil {
							ket := fmt.Sprintf("Cicilan ke-%d", inst)
							if st == "paid" {
								ket = "Lunas"
							}
							itemLines = append(itemLines, fmt.Sprintf("• %s (%s): Rp %d [%s]", fName, per, amt, ket))
						}
					}
					pRows.Close()
				}
				detailStr := strings.Join(itemLines, "\n")
				msg := fmt.Sprintf("Assalamu'alaikum Wr. Wb. / Salam Sejahtera,\n\nYth. Bapak/Ibu Orang Tua/Wali dari *%s*,\n\nTerima kasih yang sebesar-besarnya atas kepercayaan dan dukungan Bapak/Ibu terhadap pendidikan di sekolah kami. Pembayaran administrasi telah kami terima dengan baik:\n\nNo. Kwitansi: *%s*\n%s\n*Total Dibayar: Rp %d*\n\nSemoga Ananda *%s* senantiasa diberikan kesehatan, semangat belajar, serta kesuksesan dalam meraih cita-citanya, dan keluarga Bapak/Ibu selalu dilimpahi keberkahan dan kelancaran rezeki.\n\nHormat kami,\nBendahara Sekolah",
					sName, receiptNo, detailStr, totalAmt, sName)
				waDispatched = true
				go func(phone, text string) {
					_ = service.NewWhatsAppService(db).Send(phone, text, "parent")
				}(pPhone, msg)
			}
		}

		recordFinanceActivity(db, c, "CHECKOUT_PAYMENT", "payment_transactions", int(txID),
			fmt.Sprintf("Pembayaran kwitansi %s (%s) untuk siswa #%d oleh %s (Shift %s)", receiptNo, req.Method, req.StudentID, recordedBy, shift.ShiftNo),
			map[string]interface{}{"receipt_no": receiptNo, "shift_id": shift.ID, "total_amount": totalPay, "change_amount": changeAmt, "method": req.Method})

		cashRec := req.CashReceived
		if strings.ToLower(strings.TrimSpace(req.Method)) == "cash" && cashRec <= 0 {
			cashRec = totalPay
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":         "success",
			"transaction_id": txID,
			"receipt_no":     receiptNo,
			"inv_status":     lastStatus,
			"total_paid":     totalPay,
			"cash_received":  cashRec,
			"change_amount":  changeAmt,
			"shift_id":       shift.ID,
			"shift_no":       shift.ShiftNo,
			"cashier_name":   recordedBy,
			"wa_dispatched":  waDispatched,
		})
	}
}

// AdminRecordPayment remains compatible for single-invoice payments (enforcing allow_partial when applicable).
func AdminRecordPayment(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			InvoiceID  int    `json:"invoice_id"`
			Amount     int64  `json:"amount"`
			Method     string `json:"method"`
			RecordedBy string `json:"recorded_by"`
		}
		if err := c.Bind(&req); err != nil || req.InvoiceID <= 0 || req.Amount <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID tagihan dan nominal pembayaran harus valid"})
		}
		var studentID, ppdbApplicantID int
		if err := db.QueryRow(`SELECT COALESCE(student_id, 0), COALESCE(ppdb_applicant_id, 0) FROM student_invoices WHERE id = ?`, req.InvoiceID).Scan(&studentID, &ppdbApplicantID); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Tagihan tidak ditemukan"})
		}
		receiptNo, txID, invStatus, err := executeCheckoutForPayerTx(db, studentID, ppdbApplicantID, req.Method, "", req.RecordedBy, []checkoutItem{{InvoiceID: req.InvoiceID, Amount: req.Amount}})
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": err.Error()})
		}
		var paid int64
		_ = db.QueryRow(`SELECT paid_amount FROM student_invoices WHERE id = ?`, req.InvoiceID).Scan(&paid)
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":         "success",
			"transaction_id": txID,
			"receipt_no":     receiptNo,
			"inv_status":     invStatus,
			"paid":           paid,
		})
	}
}

func AdminListTransactions(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		q := strings.TrimSpace(c.QueryParam("q"))
		method := strings.ToLower(strings.TrimSpace(c.QueryParam("method")))
		status := strings.TrimSpace(c.QueryParam("status"))
		startDate := strings.TrimSpace(c.QueryParam("start_date"))
		endDate := strings.TrimSpace(c.QueryParam("end_date"))
		page := shared.ParsePageRequest(c, shared.DefaultPageLimit, true)

		query := `
			SELECT pt.id, pt.receipt_no, COALESCE(pt.student_id, 0), pt.ppdb_applicant_id,
				COALESCE(s.nis, pa.reg_number, ''), COALESCE(s.name, pa.name, ''), COALESCE(cl.name,''),
				pt.total_amount, pt.method, COALESCE(pt.note,''), COALESCE(pt.recorded_by,''), COALESCE(pt.paid_at,''),
				COALESCE(pt.voided_at,''), COALESCE(pt.void_reason,''), COALESCE(pt.voided_by,'')
			FROM payment_transactions pt
			LEFT JOIN students s ON s.id = pt.student_id
			LEFT JOIN ppdb_applicants pa ON pa.id = pt.ppdb_applicant_id
			LEFT JOIN classes cl ON cl.id = s.class_id
			WHERE 1=1`
		var args []interface{}
		if q != "" {
			like := "%" + q + "%"
			query += " AND (pt.receipt_no LIKE ? OR s.name LIKE ? OR s.nis LIKE ? OR pa.name LIKE ? OR pa.reg_number LIKE ?)"
			args = append(args, like, like, like, like, like)
		}
		if method != "" {
			query += " AND pt.method = ?"
			args = append(args, method)
		}
		if status == "valid" {
			query += " AND (pt.voided_at IS NULL OR pt.voided_at = '')"
		} else if status == "voided" {
			query += " AND pt.voided_at IS NOT NULL AND pt.voided_at != ''"
		}
		if startDate != "" {
			if sParsed, err := time.Parse("2006-01-02", startDate); err == nil {
				sBound, _ := shared.HalfOpenDateRange(sParsed, sParsed)
				query += " AND pt.paid_at >= ?"
				args = append(args, sBound)
			}
		}
		if endDate != "" {
			if eParsed, err := time.Parse("2006-01-02", endDate); err == nil {
				_, eBound := shared.HalfOpenDateRange(eParsed, eParsed)
				query += " AND pt.paid_at < ?"
				args = append(args, eBound)
			}
		}
		if curClause, curArgs, err := shared.CursorCondition("pt.id", page.Cursor, page.Desc); err == nil && curClause != "" {
			query += " AND " + curClause
			args = append(args, curArgs...)
		}
		dir := "DESC"
		if !page.Desc {
			dir = "ASC"
		}
		query += fmt.Sprintf(" ORDER BY pt.id %s LIMIT ?", dir)
		args = append(args, page.FetchLimit())

		rows, err := db.Query(query, args...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat riwayat transaksi"})
		}
		defer rows.Close()
		var list []models.PaymentTransaction
		for rows.Next() {
			var t models.PaymentTransaction
			var ppdbID sql.NullInt64
			if rows.Scan(&t.ID, &t.ReceiptNo, &t.StudentID, &ppdbID, &t.StudentNIS, &t.StudentName, &t.ClassName,
				&t.TotalAmount, &t.Method, &t.Note, &t.RecordedBy, &t.PaidAt, &t.VoidedAt, &t.VoidReason, &t.VoidedBy) == nil {
				if ppdbID.Valid {
					v := int(ppdbID.Int64)
					t.PPDBApplicantID = &v
				}
				list = append(list, t)
			}
		}
		pageRes := shared.BuildKeysetPage(list, page.Limit, func(t models.PaymentTransaction) int64 { return int64(t.ID) })
		var totalValid, totalVoided int64
		for _, t := range pageRes.Items {
			if t.VoidedAt != "" {
				totalVoided += t.TotalAmount
			} else {
				totalValid += t.TotalAmount
			}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":       "success",
			"data":         pageRes.Items,
			"meta":         shared.PageMeta{NextCursor: pageRes.NextCursor, HasMore: pageRes.HasMore, Limit: pageRes.Limit},
			"next_cursor":  pageRes.NextCursor,
			"has_more":     pageRes.HasMore,
			"total_valid":  totalValid,
			"total_voided": totalVoided,
		})
	}
}

// AdminVoidTransaction voids a receipt after verifying Kepala Keuangan / Admin authorization PIN and restores affected invoice balances cleanly.
func AdminVoidTransaction(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		txID, _ := strconv.Atoi(c.Param("id"))
		var req struct {
			Reason   string `json:"reason"`
			VoidedBy string `json:"voided_by"`
			Pin      string `json:"pin"`
		}
		_ = c.Bind(&req)
		if txID <= 0 || strings.TrimSpace(req.Reason) == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Alasan pembatalan wajib diisi"})
		}
		if err := verifyFinanceVoidPin(db, req.Pin); err != nil {
			recordFinanceActivity(db, c, "VOID_DENIED_INVALID_PIN", "payment_transactions", txID,
				fmt.Sprintf("Penolakan Void transaksi #%d: %s", txID, err.Error()), map[string]interface{}{"reason": req.Reason})
			return c.JSON(http.StatusForbidden, map[string]string{"message": err.Error()})
		}
		if strings.TrimSpace(req.VoidedBy) == "" {
			req.VoidedBy = financeActorFromContext(c).displayName()
		}

		tx, err := db.Begin()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memulai transaksi"})
		}

		var alreadyVoided sql.NullString
		var receiptNo, method string
		var txTotal int64
		if err := tx.QueryRow(`SELECT receipt_no, method, total_amount, voided_at FROM payment_transactions WHERE id = ?`, txID).Scan(&receiptNo, &method, &txTotal, &alreadyVoided); err != nil {
			tx.Rollback()
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Transaksi tidak ditemukan"})
		}
		if alreadyVoided.Valid && alreadyVoided.String != "" {
			tx.Rollback()
			return c.JSON(http.StatusConflict, map[string]string{"message": "Transaksi sudah dibatalkan sebelumnya"})
		}

		pRows, err := tx.Query(`SELECT invoice_id, amount FROM fee_payments WHERE transaction_id = ? AND is_voided = 0`, txID)
		if err != nil {
			tx.Rollback()
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membaca detail pembayaran"})
		}
		type invAdj struct {
			invID int
			amt   int64
		}
		var adjs []invAdj
		for pRows.Next() {
			var a invAdj
			if pRows.Scan(&a.invID, &a.amt) == nil {
				adjs = append(adjs, a)
			}
		}
		pRows.Close()

		_, _ = tx.Exec(`UPDATE payment_transactions SET voided_at = CURRENT_TIMESTAMP, void_reason = ?, voided_by = ? WHERE id = ?`,
			strings.TrimSpace(req.Reason), req.VoidedBy, txID)
		_, _ = tx.Exec(`UPDATE fee_payments SET is_voided = 1 WHERE transaction_id = ?`, txID)

		for _, a := range adjs {
			var totalAmt, paidAmt int64
			if tx.QueryRow(`SELECT amount, paid_amount FROM student_invoices WHERE id = ?`, a.invID).Scan(&totalAmt, &paidAmt) == nil {
				newPaid := paidAmt - a.amt
				if newPaid < 0 {
					newPaid = 0
				}
				newStatus := "unpaid"
				if newPaid >= totalAmt {
					newStatus = "paid"
				} else if newPaid > 0 {
					newStatus = "partial"
				}
				_, _ = tx.Exec(`UPDATE student_invoices SET paid_amount = ?, status = ? WHERE id = ?`, newPaid, newStatus, a.invID)
			}
		}

		// Reversal double-entry accounting journal
		accCode, accName := cashAccountForMethod(method)
		revRef := "VOID-" + receiptNo
		revDesc := fmt.Sprintf("Jurnal balik pembatalan %s (%s)", receiptNo, strings.TrimSpace(req.Reason))
		_ = recordJournalLineTx(tx, revRef, "1201", "Piutang Tagihan Siswa", txTotal, 0, revDesc, req.VoidedBy)
		_ = recordJournalLineTx(tx, revRef, accCode, accName, 0, txTotal, revDesc, req.VoidedBy)

		if err := tx.Commit(); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal commit pembatalan"})
		}
		recordFinanceActivity(db, c, "VOID_TRANSACTION", "payment_transactions", txID,
			fmt.Sprintf("Pembatalan (VOID) kwitansi %s: %s", receiptNo, req.Reason), map[string]interface{}{"receipt_no": receiptNo, "reason": req.Reason, "amount": txTotal})
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Transaksi berhasil dibatalkan (void) dan saldo tagihan dipulihkan"})
	}
}

// === RECEIPT PRINT (A4 HALF-PAGE / DIBAGI 2) ===

func formatIDR(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatInt(v, 10)
	n := len(s)
	if n <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var out []byte
	rem := n % 3
	if rem > 0 {
		out = append(out, s[:rem]...)
		if n > rem {
			out = append(out, '.')
		}
	}
	for i := rem; i < n; i += 3 {
		out = append(out, s[i:i+3]...)
		if i+3 < n {
			out = append(out, '.')
		}
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

func PrintPaymentReceipt(db *sql.DB, studentSelfOnly bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		receiptNo := strings.TrimSpace(c.Param("receipt_no"))
		var pt models.PaymentTransaction
		err := db.QueryRow(`
			SELECT pt.id, pt.receipt_no, COALESCE(pt.student_id, 0), COALESCE(s.nis, pa.reg_number, ''), COALESCE(s.name, pa.name, ''), COALESCE(cl.name,''),
				pt.total_amount, COALESCE(pt.cash_received,0), COALESCE(pt.change_amount,0), pt.method, COALESCE(pt.note,''), COALESCE(pt.recorded_by,''), COALESCE(pt.paid_at,''),
				COALESCE(pt.voided_at,''), COALESCE(pt.void_reason,'')
			FROM payment_transactions pt
			LEFT JOIN students s ON s.id = pt.student_id
			LEFT JOIN ppdb_applicants pa ON pa.id = pt.ppdb_applicant_id
			LEFT JOIN classes cl ON cl.id = s.class_id
			WHERE pt.receipt_no = ?`, receiptNo).Scan(
			&pt.ID, &pt.ReceiptNo, &pt.StudentID, &pt.StudentNIS, &pt.StudentName, &pt.ClassName,
			&pt.TotalAmount, &pt.CashReceived, &pt.ChangeAmount, &pt.Method, &pt.Note, &pt.RecordedBy, &pt.PaidAt, &pt.VoidedAt, &pt.VoidReason)
		if err != nil {
			return c.String(http.StatusNotFound, "Kwitansi tidak ditemukan")
		}
		if studentSelfOnly {
			sid := shared.StudentIDFromContext(c)
			if sid != pt.StudentID {
				return c.String(http.StatusForbidden, "Akses kwitansi ditolak")
			}
		}

		rows, err := db.Query(`
			SELECT COALESCE(inv.invoice_no,''), COALESCE(ft.name,''), inv.period, fp.installment_no, fp.amount, inv.amount, inv.paid_amount, inv.status
			FROM fee_payments fp
			JOIN student_invoices inv ON inv.id = fp.invoice_id
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			WHERE fp.transaction_id = ?
			ORDER BY fp.id ASC`, pt.ID)
		type receiptLine struct {
			InvoiceNo     string
			FeeTypeName   string
			Period        string
			InstallmentNo int
			Amount        int64
			AmountStr     string
			Remaining     int64
			RemainingStr  string
			InvStatus     string
		}
		var lines []receiptLine
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var ln receiptLine
				var net, paid int64
				if rows.Scan(&ln.InvoiceNo, &ln.FeeTypeName, &ln.Period, &ln.InstallmentNo, &ln.Amount, &net, &paid, &ln.InvStatus) == nil {
					ln.Remaining = net - paid
					if ln.Remaining < 0 {
						ln.Remaining = 0
					}
					ln.AmountStr = formatIDR(ln.Amount)
					ln.RemainingStr = formatIDR(ln.Remaining)
					lines = append(lines, ln)
				}
			}
		}

		methodLabel := "Tunai"
		switch strings.ToLower(pt.Method) {
		case "transfer":
			methodLabel = "Transfer Bank"
		case "qris":
			methodLabel = "QRIS"
		}

		schoolName := "SMK NIBA"
		_ = db.QueryRow("SELECT setting_value FROM school_settings WHERE setting_key = 'school_name'").Scan(&schoolName)

		format := strings.ToLower(strings.TrimSpace(c.QueryParam("format")))
		if format != "58mm" && format != "80mm" {
			format = "a5"
		}

		return c.Render(http.StatusOK, "receipt.html", map[string]interface{}{
			"SchoolName":      schoolName,
			"Tx":              pt,
			"TotalStr":        formatIDR(pt.TotalAmount),
			"CashReceivedStr": formatIDR(pt.CashReceived),
			"ChangeAmountStr": formatIDR(pt.ChangeAmount),
			"HasCashDetails":  strings.EqualFold(pt.Method, "cash") && pt.CashReceived > 0,
			"MethodLabel":     methodLabel,
			"Lines":           lines,
			"Format":          format,
		})
	}
}

// === SPP 12-MONTH CONTROL CARD & EXCEL IMPORT/EXPORT ===

func AdminGetSPPControlCard(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		classID, _ := strconv.Atoi(c.QueryParam("class_id"))
		year := strings.TrimSpace(c.QueryParam("academic_year"))
		if year == "" {
			year, _ = GetActiveAcademicPeriod(db)
		}
		if classID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "class_id wajib dipilih"})
		}

		// Determine calendar years from e.g. "2026/2027" -> 2026-07..12 and 2027-01..06
		parts := strings.Split(year, "/")
		y1 := time.Now().Year()
		if len(parts) >= 1 {
			if p, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil {
				y1 = p
			}
		}
		y2 := y1 + 1
		months := []string{
			fmt.Sprintf("%d-07", y1), fmt.Sprintf("%d-08", y1), fmt.Sprintf("%d-09", y1),
			fmt.Sprintf("%d-10", y1), fmt.Sprintf("%d-11", y1), fmt.Sprintf("%d-12", y1),
			fmt.Sprintf("%d-01", y2), fmt.Sprintf("%d-02", y2), fmt.Sprintf("%d-03", y2),
			fmt.Sprintf("%d-04", y2), fmt.Sprintf("%d-05", y2), fmt.Sprintf("%d-06", y2),
		}

		type stuRow struct {
			id        int
			nis, name string
		}
		var students []stuRow
		sRows, err := db.Query(`SELECT id, COALESCE(nis,''), COALESCE(name,'') FROM students WHERE class_id = ? AND status = 'active' ORDER BY name ASC`, classID)
		if err == nil {
			for sRows.Next() {
				var st stuRow
				if sRows.Scan(&st.id, &st.nis, &st.name) == nil {
					students = append(students, st)
				}
			}
			sRows.Close()
		}

		type cellStatus struct {
			Status    string `json:"status"`
			InvoiceNo string `json:"invoice_no"`
			Remaining int64  `json:"remaining"`
		}
		var result []map[string]interface{}
		for _, st := range students {
			cells := make(map[string]cellStatus)
			iRows, err := db.Query(`
				SELECT inv.period, inv.status, COALESCE(inv.invoice_no,''), (inv.amount - inv.paid_amount)
				FROM student_invoices inv
				JOIN fee_types ft ON ft.id = inv.fee_type_id
				WHERE inv.student_id = ? AND inv.academic_year = ? AND (ft.is_monthly = 1 OR ft.billing_cycle = 'monthly')`,
				st.id, year)
			if err == nil {
				for iRows.Next() {
					var p, stStr, invNo string
					var rem int64
					if iRows.Scan(&p, &stStr, &invNo, &rem) == nil {
						cells[p] = cellStatus{Status: stStr, InvoiceNo: invNo, Remaining: rem}
					}
				}
				iRows.Close()
			}
			result = append(result, map[string]interface{}{
				"student_id": st.id,
				"nis":        st.nis,
				"name":       st.name,
				"cells":      cells,
			})
		}
		if result == nil {
			result = []map[string]interface{}{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":        "success",
			"academic_year": year,
			"months":        months,
			"students":      result,
		})
	}
}

func AdminExportFinanceExcel(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		f := excelize.NewFile()
		s1 := "Tagihan & Tunggakan"
		f.SetSheetName("Sheet1", s1)
		headers := []string{"No Referensi", "NIS", "Nama Siswa", "Kelas", "Tahun Ajaran", "Jenis Tagihan", "Periode", "Gross", "Diskon", "Net", "Terbayar", "Sisa", "Status"}
		for i, h := range headers {
			col, _ := excelize.ColumnNumberToName(i + 1)
			f.SetCellValue(s1, col+"1", h)
		}

		rows, err := db.Query(`
			SELECT COALESCE(inv.invoice_no,''), COALESCE(s.nis,''), COALESCE(s.name,''), COALESCE(clInv.name, clCur.name, ''),
				COALESCE(inv.academic_year,''), COALESCE(ft.name,''), inv.period,
				COALESCE(NULLIF(inv.gross_amount,0), inv.amount), COALESCE(inv.discount_amount,0), inv.amount, inv.paid_amount, inv.status
			FROM student_invoices inv
			JOIN students s ON s.id = inv.student_id
			LEFT JOIN classes clInv ON clInv.id = inv.class_id
			LEFT JOIN classes clCur ON clCur.id = s.class_id
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			ORDER BY inv.academic_year DESC, inv.id DESC`)
		if err == nil {
			defer rows.Close()
			r := 2
			for rows.Next() {
				var invNo, nis, sName, cName, ay, ftName, per, st string
				var gross, disc, net, paid int64
				if rows.Scan(&invNo, &nis, &sName, &cName, &ay, &ftName, &per, &gross, &disc, &net, &paid, &st) == nil {
					vals := []interface{}{invNo, nis, sName, cName, ay, ftName, per, gross, disc, net, paid, net - paid, st}
					for i, v := range vals {
						col, _ := excelize.ColumnNumberToName(i + 1)
						f.SetCellValue(s1, fmt.Sprintf("%s%d", col, r), v)
					}
					r++
				}
			}
		}

		c.Response().Header().Set(echo.HeaderContentType, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		c.Response().Header().Set(echo.HeaderContentDisposition, `attachment; filename="rekap_keuangan_siakad.xlsx"`)
		return f.Write(c.Response().Writer)
	}
}

// AdminImportPaymentsExcel records payments in bulk from an uploaded Excel using invoice_no (No Referensi Tagihan).
func AdminImportPaymentsExcel(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		file, err := c.FormFile("file")
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "File Excel wajib diunggah"})
		}
		src, err := file.Open()
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Gagal membaca file"})
		}
		defer src.Close()

		xl, err := excelize.OpenReader(src)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Format Excel tidak valid"})
		}
		defer xl.Close()

		sheets := xl.GetSheetList()
		if len(sheets) == 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Sheet Excel kosong"})
		}
		rows, err := xl.GetRows(sheets[0])
		if err != nil || len(rows) < 2 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Tidak ada baris data pada Excel"})
		}

		processed := 0
		failed := 0
		for idx, row := range rows {
			if idx == 0 || len(row) < 2 {
				continue
			}
			invNo := strings.TrimSpace(row[0])
			amtFloat, err := strconv.ParseFloat(strings.TrimSpace(row[1]), 64)
			amt := int64(math.Round(amtFloat))
			if invNo == "" || err != nil || amt <= 0 {
				failed++
				continue
			}
			method := "transfer"
			if len(row) >= 3 && strings.TrimSpace(row[2]) != "" {
				method = strings.ToLower(strings.TrimSpace(row[2]))
			}
			var invID, stuID int
			if db.QueryRow(`SELECT id, COALESCE(student_id, 0) FROM student_invoices WHERE invoice_no = ?`, invNo).Scan(&invID, &stuID) != nil {
				failed++
				continue
			}
			if _, _, _, err := executeCheckoutTx(db, stuID, method, "Import Excel ("+invNo+")", "Admin", []checkoutItem{{InvoiceID: invID, Amount: amt}}); err != nil {
				failed++
				continue
			}
			processed++
		}

		recordFinanceActivity(db, c, "IMPORT_PAYMENTS_EXCEL", "payment_transactions", 0,
			fmt.Sprintf("Import Excel pembayaran: %d berhasil, %d dilewati", processed, failed), map[string]int{"processed": processed, "failed": failed})
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":    "success",
			"processed": processed,
			"failed":    failed,
			"message":   fmt.Sprintf("Import selesai: %d berhasil, %d dilewati", processed, failed),
		})
	}
}

func AdminSendInvoiceWAReminder(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		invID, _ := strconv.Atoi(c.Param("id"))
		var invNo, studentName, parentPhone, feeName, period, ay string
		var amount, paid int64
		err := db.QueryRow(`
			SELECT COALESCE(inv.invoice_no,''), COALESCE(s.name,''), COALESCE(s.parent_phone,''), COALESCE(ft.name,''), inv.period, COALESCE(inv.academic_year,''), inv.amount, inv.paid_amount
			FROM student_invoices inv
			JOIN students s ON s.id = inv.student_id
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			WHERE inv.id = ?`, invID).Scan(&invNo, &studentName, &parentPhone, &feeName, &period, &ay, &amount, &paid)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Tagihan tidak ditemukan"})
		}
		remaining := amount - paid
		if remaining <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Tagihan ini sudah lunas"})
		}
		if strings.TrimSpace(parentPhone) == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Nomor WhatsApp orang tua belum diisi"})
		}
		msg := fmt.Sprintf("Yth. Orang Tua/Wali dari %s,\n\nMengingatkan tagihan %s (%s • TA %s)\nNo. Ref: %s\nTotal: Rp %d | Sisa: Rp %d.\nMohon segera diselesaikan. Terima kasih.",
			studentName, feeName, period, ay, invNo, amount, remaining)
		_ = service.NewWhatsAppService(db).Send(parentPhone, msg, "parent")
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Pengingat WhatsApp diproses"})
	}
}

func GetStudentInvoices(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)
		rows, err := db.Query(`
			SELECT inv.id, COALESCE(inv.invoice_no,''), inv.class_id, COALESCE(cl.name,''), COALESCE(inv.academic_year,''),
				inv.fee_type_id, COALESCE(ft.name,''), COALESCE(ft.allow_partial,0), inv.period,
				COALESCE(NULLIF(inv.gross_amount,0), inv.amount), COALESCE(inv.discount_amount,0), COALESCE(inv.discount_reason,''),
				inv.amount, inv.paid_amount, inv.status, COALESCE(inv.due_date,'')
			FROM student_invoices inv
			LEFT JOIN classes cl ON cl.id = inv.class_id
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			WHERE inv.student_id = ?
			ORDER BY inv.academic_year DESC, inv.id DESC`, studentID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat tagihan siswa"})
		}
		defer rows.Close()
		var list []models.StudentInvoice
		for rows.Next() {
			var inv models.StudentInvoice
			var ap int
			inv.StudentID = studentID
			if rows.Scan(&inv.ID, &inv.InvoiceNo, &inv.ClassID, &inv.ClassName, &inv.AcademicYear,
				&inv.FeeTypeID, &inv.FeeTypeName, &ap, &inv.Period,
				&inv.GrossAmount, &inv.DiscountAmount, &inv.DiscountReason,
				&inv.Amount, &inv.PaidAmount, &inv.Status, &inv.DueDate) == nil {
				inv.AllowPartial = ap == 1
				list = append(list, inv)
			}
		}
		if list == nil {
			list = []models.StudentInvoice{}
		}

		// Also include student's recent receipts
		var txs []models.PaymentTransaction
		tRows, err := db.Query(`SELECT id, receipt_no, total_amount, method, COALESCE(paid_at,''), COALESCE(voided_at,'')
			FROM payment_transactions WHERE student_id = ? ORDER BY id DESC LIMIT 20`, studentID)
		if err == nil {
			defer tRows.Close()
			for tRows.Next() {
				var pt models.PaymentTransaction
				if tRows.Scan(&pt.ID, &pt.ReceiptNo, &pt.TotalAmount, &pt.Method, &pt.PaidAt, &pt.VoidedAt) == nil {
					txs = append(txs, pt)
				}
			}
		}
		if txs == nil {
			txs = []models.PaymentTransaction{}
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":       "success",
			"data":         list,
			"transactions": txs,
		})
	}
}

// AdminStudentFinanceDetailPage renders the per-student finance detail page.
func AdminStudentFinanceDetailPage(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		sid, _ := strconv.Atoi(c.Param("student_id"))
		if sid <= 0 {
			return c.String(http.StatusBadRequest, "ID siswa tidak valid")
		}
		var name string
		if err := db.QueryRow(`SELECT COALESCE(name,'') FROM students WHERE id = ?`, sid).Scan(&name); err != nil {
			return c.String(http.StatusNotFound, "Siswa tidak ditemukan")
		}
		return c.Render(http.StatusOK, "finance_student_detail.html", map[string]interface{}{
			"PageTitle":   "Detail Tagihan - " + name,
			"Username":    "Admin",
			"StudentID":   sid,
			"StudentName": name,
		})
	}
}

// AdminGetStudentFinanceDetail returns complete cross-year billing, installment history, and savings for one student.
func AdminGetStudentFinanceDetail(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		sid, _ := strconv.Atoi(c.Param("student_id"))
		if sid <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "student_id tidak valid"})
		}

		var nis, name, className, parentPhone, stStatus string
		if err := db.QueryRow(`
			SELECT COALESCE(s.nis,''), COALESCE(s.name,''), COALESCE(cl.name,''), COALESCE(s.parent_phone,''), COALESCE(s.status,'active')
			FROM students s LEFT JOIN classes cl ON cl.id = s.class_id WHERE s.id = ?`, sid).
			Scan(&nis, &name, &className, &parentPhone, &stStatus); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Siswa tidak ditemukan"})
		}

		var savingsBal int64
		_ = db.QueryRow(`SELECT COALESCE(balance, 0) FROM student_savings_accounts WHERE student_id = ?`, sid).Scan(&savingsBal)

		// Invoices across all academic years
		iRows, err := db.Query(`
			SELECT inv.id, COALESCE(inv.invoice_no,''), inv.class_id, COALESCE(cl.name,''), COALESCE(inv.academic_year,''),
				inv.fee_type_id, COALESCE(ft.name,''), COALESCE(ft.is_monthly,0), COALESCE(ft.billing_cycle,'event'), COALESCE(ft.allow_partial,0), COALESCE(ft.min_installment,0),
				inv.period, COALESCE(NULLIF(inv.gross_amount,0), inv.amount), COALESCE(inv.discount_amount,0), COALESCE(inv.discount_reason,''),
				inv.amount, inv.paid_amount, inv.status, COALESCE(inv.due_date,'')
			FROM student_invoices inv
			LEFT JOIN classes cl ON cl.id = inv.class_id
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			WHERE inv.student_id = ?
			ORDER BY inv.academic_year DESC, inv.id DESC`, sid)
		var invoices []models.StudentInvoice
		var totalNet, totalPaid int64
		if err == nil {
			for iRows.Next() {
				var inv models.StudentInvoice
				var im, ap int
				inv.StudentID = sid
				if iRows.Scan(&inv.ID, &inv.InvoiceNo, &inv.ClassID, &inv.ClassName, &inv.AcademicYear,
					&inv.FeeTypeID, &inv.FeeTypeName, &im, &inv.BillingCycle, &ap, &inv.MinInstallment, &inv.Period,
					&inv.GrossAmount, &inv.DiscountAmount, &inv.DiscountReason,
					&inv.Amount, &inv.PaidAmount, &inv.Status, &inv.DueDate) == nil {
					inv.IsMonthly = im == 1 || strings.EqualFold(inv.BillingCycle, "monthly")
					inv.AllowPartial = ap == 1
					totalNet += inv.Amount
					totalPaid += inv.PaidAmount
					invoices = append(invoices, inv)
				}
			}
			iRows.Close()
		}
		if invoices == nil {
			invoices = []models.StudentInvoice{}
		}

		// Installment / payment history
		pRows, err := db.Query(`
			SELECT fp.id, fp.transaction_id, fp.invoice_id, COALESCE(inv.invoice_no,''), COALESCE(ft.name,''), inv.period,
				fp.installment_no, fp.amount, fp.method, COALESCE(fp.paid_at,''), COALESCE(fp.recorded_by,''), fp.receipt_no, COALESCE(fp.is_voided,0)
			FROM fee_payments fp
			JOIN student_invoices inv ON inv.id = fp.invoice_id
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			WHERE inv.student_id = ?
			ORDER BY fp.id DESC LIMIT 100`, sid)
		var payments []models.FeePayment
		if err == nil {
			for pRows.Next() {
				var p models.FeePayment
				var vd int
				if pRows.Scan(&p.ID, &p.TransactionID, &p.InvoiceID, &p.InvoiceNo, &p.FeeTypeName, &p.Period,
					&p.InstallmentNo, &p.Amount, &p.Method, &p.PaidAt, &p.RecordedBy, &p.ReceiptNo, &vd) == nil {
					p.IsVoided = vd == 1
					payments = append(payments, p)
				}
			}
			pRows.Close()
		}
		if payments == nil {
			payments = []models.FeePayment{}
		}

		// Savings mutations
		mRows, err := db.Query(`
			SELECT id, tx_no, student_id, tx_type, amount, balance_after, COALESCE(note,''), COALESCE(recorded_by,''), COALESCE(created_at,'')
			FROM student_savings_transactions WHERE student_id = ? ORDER BY id DESC LIMIT 30`, sid)
		var muts []models.StudentSavingsTransaction
		if err == nil {
			for mRows.Next() {
				var m models.StudentSavingsTransaction
				if mRows.Scan(&m.ID, &m.TxNo, &m.StudentID, &m.TxType, &m.Amount, &m.BalanceAfter, &m.Note, &m.RecordedBy, &m.CreatedAt) == nil {
					muts = append(muts, m)
				}
			}
			mRows.Close()
		}
		if muts == nil {
			muts = []models.StudentSavingsTransaction{}
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status": "success",
			"student": map[string]interface{}{
				"id":           sid,
				"nis":          nis,
				"name":         name,
				"class_name":   className,
				"parent_phone": parentPhone,
				"status":       stStatus,
			},
			"summary": map[string]interface{}{
				"total_net":       totalNet,
				"total_paid":      totalPaid,
				"total_remaining": totalNet - totalPaid,
				"savings_balance": savingsBal,
			},
			"invoices":          invoices,
			"payments":          payments,
			"savings_mutations": muts,
		})
	}
}

// AdminGetAccountingLedger returns immutable double-entry journal lines with keyset pagination and balance verification.
func AdminGetAccountingLedger(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		startDate := strings.TrimSpace(c.QueryParam("start_date"))
		endDate := strings.TrimSpace(c.QueryParam("end_date"))
		accCode := strings.TrimSpace(c.QueryParam("account_code"))
		page := shared.ParsePageRequest(c, shared.DefaultPageLimit, true)

		baseWhere := " WHERE 1=1"
		var baseArgs []interface{}
		if startDate != "" {
			baseWhere += " AND entry_date >= ?"
			baseArgs = append(baseArgs, startDate)
		}
		if endDate != "" {
			baseWhere += " AND entry_date <= ?"
			baseArgs = append(baseArgs, endDate)
		}
		if accCode != "" {
			baseWhere += " AND account_code = ?"
			baseArgs = append(baseArgs, accCode)
		}

		var totalDebit, totalCredit int64
		_ = db.QueryRow("SELECT COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0) FROM finance_journal_entries"+baseWhere, baseArgs...).Scan(&totalDebit, &totalCredit)

		query := `SELECT id, tx_ref, entry_date, account_code, account_name, debit, credit, COALESCE(description,''), COALESCE(created_by,''), COALESCE(created_at,'')
			FROM finance_journal_entries` + baseWhere
		args := append([]interface{}{}, baseArgs...)
		if curClause, curArgs, err := shared.CursorCondition("id", page.Cursor, page.Desc); err == nil && curClause != "" {
			query += " AND " + curClause
			args = append(args, curArgs...)
		}
		dir := "DESC"
		if !page.Desc {
			dir = "ASC"
		}
		query += fmt.Sprintf(" ORDER BY id %s LIMIT ?", dir)
		args = append(args, page.FetchLimit())

		rows, err := db.Query(query, args...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat buku besar akuntansi"})
		}
		defer rows.Close()

		var list []models.FinanceJournalEntry
		for rows.Next() {
			var j models.FinanceJournalEntry
			if rows.Scan(&j.ID, &j.TxRef, &j.EntryDate, &j.AccountCode, &j.AccountName, &j.Debit, &j.Credit, &j.Description, &j.CreatedBy, &j.CreatedAt) == nil {
				list = append(list, j)
			}
		}
		pageRes := shared.BuildKeysetPage(list, page.Limit, func(j models.FinanceJournalEntry) int64 { return int64(j.ID) })
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":       "success",
			"data":         pageRes.Items,
			"meta":         shared.PageMeta{NextCursor: pageRes.NextCursor, HasMore: pageRes.HasMore, Limit: pageRes.Limit},
			"next_cursor":  pageRes.NextCursor,
			"has_more":     pageRes.HasMore,
			"total_debit":  totalDebit,
			"total_credit": totalCredit,
			"is_balanced":  totalDebit == totalCredit,
		})
	}
}

// AdminListFinanceActivityLogs returns cursor-paginated user activity audit logs for all Finance & Savings actions.
func AdminListFinanceActivityLogs(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		q := strings.TrimSpace(c.QueryParam("q"))
		action := strings.TrimSpace(c.QueryParam("action"))
		page := shared.ParsePageRequest(c, shared.DefaultPageLimit, true)

		query := `SELECT id, actor, action, entity_type, entity_id, summary, COALESCE(details_json,'{}'), COALESCE(ip_address,''), COALESCE(created_at,'')
			FROM finance_activity_logs WHERE 1=1`
		var args []interface{}
		if action != "" {
			query += " AND action = ?"
			args = append(args, action)
		}
		if q != "" {
			like := "%" + q + "%"
			query += " AND (actor LIKE ? OR summary LIKE ? OR action LIKE ?)"
			args = append(args, like, like, like)
		}
		if curClause, curArgs, err := shared.CursorCondition("id", page.Cursor, page.Desc); err == nil && curClause != "" {
			query += " AND " + curClause
			args = append(args, curArgs...)
		}
		dir := "DESC"
		if !page.Desc {
			dir = "ASC"
		}
		query += fmt.Sprintf(" ORDER BY id %s LIMIT ?", dir)
		args = append(args, page.FetchLimit())

		rows, err := db.Query(query, args...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat log aktivitas"})
		}
		defer rows.Close()

		type actRow struct {
			ID         int    `json:"id"`
			Actor      string `json:"actor"`
			Action     string `json:"action"`
			EntityType string `json:"entity_type"`
			EntityID   int    `json:"entity_id"`
			Summary    string `json:"summary"`
			Details    string `json:"details_json"`
			IPAddress  string `json:"ip_address"`
			CreatedAt  string `json:"created_at"`
		}
		var list []actRow
		for rows.Next() {
			var r actRow
			if rows.Scan(&r.ID, &r.Actor, &r.Action, &r.EntityType, &r.EntityID, &r.Summary, &r.Details, &r.IPAddress, &r.CreatedAt) == nil {
				list = append(list, r)
			}
		}
		pageRes := shared.BuildKeysetPage(list, page.Limit, func(r actRow) int64 { return int64(r.ID) })
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":      "success",
			"data":        pageRes.Items,
			"meta":        shared.PageMeta{NextCursor: pageRes.NextCursor, HasMore: pageRes.HasMore, Limit: pageRes.Limit},
			"next_cursor": pageRes.NextCursor,
			"has_more":    pageRes.HasMore,
		})
	}
}

// AdminSearchFinanceStudents returns active students supporting Name, NIS, NISN, RFID/Barcode, or QR JSON payload.
func AdminSearchFinanceStudents(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rawQ := strings.TrimSpace(c.QueryParam("q"))
		plain, parsedID, parsedUID, parsedNIS := extractStudentSearchTokens(rawQ)

		query := `
			SELECT s.id, COALESCE(s.nis,''), COALESCE(s.nisn,''), COALESCE(s.rfid_uid,''), COALESCE(s.name,''), COALESCE(s.class_id,0), COALESCE(cl.name,'')
			FROM students s
			LEFT JOIN classes cl ON cl.id = s.class_id
			WHERE s.status = 'active'`
		var args []interface{}
		if rawQ != "" {
			var conds []string
			if parsedID > 0 {
				conds = append(conds, "s.id = ?")
				args = append(args, parsedID)
			}
			if parsedUID != "" {
				conds = append(conds, "s.rfid_uid = ?")
				args = append(args, parsedUID)
			}
			if parsedNIS != "" {
				conds = append(conds, "s.nis = ? OR s.nisn = ?")
				args = append(args, parsedNIS, parsedNIS)
			}
			if plain != "" {
				like := "%" + plain + "%"
				conds = append(conds, "s.name LIKE ? OR s.nis LIKE ? OR s.nisn LIKE ? OR s.rfid_uid LIKE ? OR cl.name LIKE ?")
				args = append(args, like, like, like, like, like)
			}
			if len(conds) > 0 {
				query += " AND (" + strings.Join(conds, " OR ") + ")"
			}
		}
		query += " ORDER BY s.name ASC LIMIT 500"

		rows, err := db.Query(query, args...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat daftar siswa"})
		}
		defer rows.Close()

		type finStudent struct {
			ID        int    `json:"id"`
			NIS       string `json:"nis"`
			NISN      string `json:"nisn"`
			RFIDUID   string `json:"rfid_uid"`
			Name      string `json:"name"`
			ClassID   int    `json:"class_id"`
			ClassName string `json:"class_name"`
		}
		var list []finStudent
		for rows.Next() {
			var s finStudent
			if rows.Scan(&s.ID, &s.NIS, &s.NISN, &s.RFIDUID, &s.Name, &s.ClassID, &s.ClassName) == nil {
				list = append(list, s)
			}
		}
		if list == nil {
			list = []finStudent{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

func resolveDashboardDateRange(preset, customStart, customEnd string) (string, string) {
	now := time.Now()
	today := now.Format("2006-01-02")
	switch preset {
	case "today":
		return today, today
	case "this_week":
		weekday := int(now.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		monday := now.AddDate(0, 0, -(weekday - 1))
		sunday := monday.AddDate(0, 0, 6)
		return monday.Format("2006-01-02"), sunday.Format("2006-01-02")
	case "last_month":
		firstThis := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		firstLast := firstThis.AddDate(0, -1, 0)
		endLast := firstThis.AddDate(0, 0, -1)
		return firstLast.Format("2006-01-02"), endLast.Format("2006-01-02")
	case "this_year":
		return fmt.Sprintf("%d-01-01", now.Year()), fmt.Sprintf("%d-12-31", now.Year())
	case "custom":
		if customStart != "" && customEnd != "" {
			return customStart, customEnd
		}
		if customStart != "" {
			return customStart, today
		}
		return today, today
	default: // this_month
		first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		last := first.AddDate(0, 1, -1)
		return first.Format("2006-01-02"), last.Format("2006-01-02")
	}
}

// AdminGetFinanceDashboard returns income, expenses, savings deposit/withdraw, net cashflow, and cashflow items for a period.
func AdminGetFinanceDashboard(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		preset := strings.TrimSpace(c.QueryParam("preset"))
		if preset == "" {
			preset = "this_month"
		}
		startDate, endDate := resolveDashboardDateRange(preset, strings.TrimSpace(c.QueryParam("start_date")), strings.TrimSpace(c.QueryParam("end_date")))
		rangeStart, rangeEndExcl, rangeErr := shared.DateRangeStrings(startDate, endDate)
		if rangeErr != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": rangeErr.Error()})
		}

		var incInvoices, savDeposit, savWithdraw, totalExpenses, totalReceivables int64
		_ = db.QueryRow(`SELECT COALESCE(SUM(total_amount), 0) FROM payment_transactions
			WHERE (voided_at IS NULL OR voided_at = '') AND paid_at >= ? AND paid_at < ?`, rangeStart, rangeEndExcl).Scan(&incInvoices)
		_ = db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM student_savings_transactions
			WHERE tx_type = 'deposit' AND created_at >= ? AND created_at < ?`, rangeStart, rangeEndExcl).Scan(&savDeposit)
		_ = db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM student_savings_transactions
			WHERE tx_type = 'withdraw' AND created_at >= ? AND created_at < ?`, rangeStart, rangeEndExcl).Scan(&savWithdraw)
		_ = db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM finance_expenses
			WHERE expense_date >= ? AND expense_date <= ?`, startDate, endDate).Scan(&totalExpenses)
		_ = db.QueryRow(`SELECT COALESCE(SUM(amount - paid_amount), 0) FROM student_invoices
			WHERE status IN ('unpaid','partial')`).Scan(&totalReceivables)

		// Breakdown income by payment method (SARGable GROUP BY without LOWER())
		byMethod := map[string]int64{"cash": 0, "transfer": 0, "qris": 0}
		if mRows, err := db.Query(`SELECT method, COALESCE(SUM(total_amount), 0) FROM payment_transactions
			WHERE (voided_at IS NULL OR voided_at = '') AND paid_at >= ? AND paid_at < ? GROUP BY method`, rangeStart, rangeEndExcl); err == nil {
			for mRows.Next() {
				var m string
				var amt int64
				if mRows.Scan(&m, &amt) == nil {
					byMethod[strings.ToLower(strings.TrimSpace(m))] += amt
				}
			}
			mRows.Close()
		}

		// Expenses list
		var expenses []models.FinanceExpense
		if eRows, err := db.Query(`SELECT id, expense_no, category, COALESCE(account_code,'5101'), COALESCE(department,''), amount, method, COALESCE(description,''), expense_date, COALESCE(recorded_by,''), COALESCE(created_at,'')
			FROM finance_expenses WHERE expense_date >= ? AND expense_date <= ? ORDER BY expense_date DESC, id DESC LIMIT 100`, startDate, endDate); err == nil {
			for eRows.Next() {
				var ex models.FinanceExpense
				if eRows.Scan(&ex.ID, &ex.ExpenseNo, &ex.Category, &ex.AccountCode, &ex.Department, &ex.Amount, &ex.Method, &ex.Description, &ex.ExpenseDate, &ex.RecordedBy, &ex.CreatedAt) == nil {
					expenses = append(expenses, ex)
				}
			}
			eRows.Close()
		}
		if expenses == nil {
			expenses = []models.FinanceExpense{}
		}

		// Unified cashflow feed (payments + savings + expenses)
		type cashflowItem struct {
			Date      string `json:"date"`
			Ref       string `json:"ref"`
			Direction string `json:"direction"` // in | out
			Category  string `json:"category"`
			Label     string `json:"label"`
			Method    string `json:"method"`
			Amount    int64  `json:"amount"`
		}
		var cashflow []cashflowItem
		if pRows, err := db.Query(`SELECT COALESCE(pt.paid_at, ''), pt.receipt_no, COALESCE(s.name, pa.name, ''), pt.method, pt.total_amount
			FROM payment_transactions pt
			LEFT JOIN students s ON s.id = pt.student_id
			LEFT JOIN ppdb_applicants pa ON pa.id = pt.ppdb_applicant_id
			WHERE (pt.voided_at IS NULL OR pt.voided_at = '') AND pt.paid_at >= ? AND pt.paid_at < ?
			ORDER BY pt.id DESC LIMIT 50`, rangeStart, rangeEndExcl); err == nil {
			for pRows.Next() {
				var it cashflowItem
				var paidAt, sName string
				if pRows.Scan(&paidAt, &it.Ref, &sName, &it.Method, &it.Amount) == nil {
					if len(paidAt) >= 10 {
						it.Date = paidAt[:10]
					} else {
						it.Date = paidAt
					}
					it.Direction = "in"
					it.Category = "Pembayaran Tagihan"
					it.Label = sName
					cashflow = append(cashflow, it)
				}
			}
			pRows.Close()
		}
		if sRows, err := db.Query(`SELECT COALESCE(st.created_at, ''), st.tx_no, st.tx_type, COALESCE(s.name,''), st.amount
			FROM student_savings_transactions st JOIN students s ON s.id = st.student_id
			WHERE st.created_at >= ? AND st.created_at < ?
			ORDER BY st.id DESC LIMIT 50`, rangeStart, rangeEndExcl); err == nil {
			for sRows.Next() {
				var it cashflowItem
				var createdAt, txType, sName string
				if sRows.Scan(&createdAt, &it.Ref, &txType, &sName, &it.Amount) == nil {
					if len(createdAt) >= 10 {
						it.Date = createdAt[:10]
					} else {
						it.Date = createdAt
					}
					it.Method = "cash"
					it.Label = sName
					if txType == "deposit" {
						it.Direction = "in"
						it.Category = "Setoran Tabungan"
					} else {
						it.Direction = "out"
						it.Category = "Penarikan Tabungan"
					}
					cashflow = append(cashflow, it)
				}
			}
			sRows.Close()
		}
		for _, ex := range expenses {
			cashflow = append(cashflow, cashflowItem{
				Date:      ex.ExpenseDate,
				Ref:       ex.ExpenseNo,
				Direction: "out",
				Category:  "Pengeluaran: " + ex.Category,
				Label:     ex.Description,
				Method:    ex.Method,
				Amount:    ex.Amount,
			})
		}
		if cashflow == nil {
			cashflow = []cashflowItem{}
		}

		netCashflow := (incInvoices + savDeposit) - (savWithdraw + totalExpenses)
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":     "success",
			"preset":     preset,
			"start_date": startDate,
			"end_date":   endDate,
			"summary": map[string]interface{}{
				"income_invoices":   incInvoices,
				"savings_deposit":   savDeposit,
				"savings_withdraw":  savWithdraw,
				"expenses":          totalExpenses,
				"net_cashflow":      netCashflow,
				"total_receivables": totalReceivables,
			},
			"by_method": byMethod,
			"expenses":  expenses,
			"cashflow":  cashflow,
		})
	}
}

// AdminCreateExpense records a school expense, writes double-entry accounting journal, and logs activity.
func AdminCreateExpense(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.FinanceExpense
		if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Category) == "" || req.Amount <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Kategori dan nominal pengeluaran wajib valid"})
		}
		if strings.TrimSpace(req.ExpenseDate) == "" {
			req.ExpenseDate = time.Now().Format("2006-01-02")
		}
		if strings.TrimSpace(req.Method) == "" {
			req.Method = "cash"
		}
		if strings.TrimSpace(req.RecordedBy) == "" {
			req.RecordedBy = "Admin"
		}

		if strings.TrimSpace(req.AccountCode) == "" {
			req.AccountCode = "5101"
		}
		tx, err := db.Begin()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memulai transaksi"})
		}
		expNo := fmt.Sprintf("EXP-%s-%s", time.Now().Format("20060102"), randomHex(3))
		res, err := tx.Exec(`INSERT INTO finance_expenses (expense_no, category, account_code, department, amount, method, description, expense_date, recorded_by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			expNo, strings.TrimSpace(req.Category), strings.TrimSpace(req.AccountCode), strings.TrimSpace(req.Department), req.Amount, req.Method, strings.TrimSpace(req.Description), req.ExpenseDate, req.RecordedBy)
		if err != nil {
			tx.Rollback()
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mencatat pengeluaran"})
		}
		expID, _ := res.LastInsertId()

		accCode, accName := cashAccountForMethod(req.Method)
		desc := fmt.Sprintf("Pengeluaran %s: %s (%s)", req.Category, req.Description, expNo)
		if err := recordJournalLineTx(tx, expNo, strings.TrimSpace(req.AccountCode), "Beban & Pengeluaran Sekolah", req.Amount, 0, desc, req.RecordedBy); err != nil {
			tx.Rollback()
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mencatat jurnal debit beban"})
		}
		if err := recordJournalLineTx(tx, expNo, accCode, accName, 0, req.Amount, desc, req.RecordedBy); err != nil {
			tx.Rollback()
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mencatat jurnal kredit kas"})
		}
		if err := tx.Commit(); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal commit pengeluaran"})
		}

		recordFinanceActivity(db, c, "CREATE_EXPENSE", "finance_expenses", int(expID),
			fmt.Sprintf("Catat pengeluaran %s (%s) Rp %d", expNo, req.Category, req.Amount), req)

		return c.JSON(http.StatusCreated, map[string]interface{}{
			"status":     "success",
			"id":         expID,
			"expense_no": expNo,
			"message":    "Pengeluaran berhasil dicatat",
		})
	}
}
