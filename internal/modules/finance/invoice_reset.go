package finance

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/labstack/echo/v4"
	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

type invoiceResetRequest struct {
	InvoiceIDs   []int    `json:"invoice_ids"`
	AcademicYear string   `json:"academic_year"`
	FeeTypeID    int      `json:"fee_type_id"`
	ClassID      int      `json:"class_id"`
	Periods      []string `json:"periods"`
	Revision     string   `json:"revision"`
	Reason       string   `json:"reason"`
}

type invoiceResetPreview struct {
	Eligible  int    `json:"eligible"`
	Protected int    `json:"protected"`
	Amount    int64  `json:"amount"`
	Revision  string `json:"revision"`
}

func (req *invoiceResetRequest) validate() error {
	if len(req.InvoiceIDs) > 0 {
		if len(req.InvoiceIDs) > 20000 {
			return fmt.Errorf("%w: pilih maksimal 20.000 tagihan per reset", ErrValidation)
		}
		for _, id := range req.InvoiceIDs {
			if id <= 0 {
				return fmt.Errorf("%w: ID tagihan tidak valid", ErrValidation)
			}
		}
		slices.Sort(req.InvoiceIDs)
		req.InvoiceIDs = slices.Compact(req.InvoiceIDs)
		return nil
	}
	req.AcademicYear = strings.TrimSpace(req.AcademicYear)
	if req.AcademicYear == "" || req.FeeTypeID <= 0 || req.ClassID < 0 || len(req.Periods) == 0 || len(req.Periods) > 24 {
		return fmt.Errorf("%w: pilih tahun ajaran, jenis tagihan, dan periode", ErrValidation)
	}
	for i, period := range req.Periods {
		req.Periods[i] = strings.TrimSpace(period)
		if req.Periods[i] == "" || len(req.Periods[i]) > 100 {
			return fmt.Errorf("%w: periode tidak valid", ErrValidation)
		}
	}
	slices.Sort(req.Periods)
	req.Periods = slices.Compact(req.Periods)
	return nil
}

const canResetInvoice = `status='unpaid' AND paid_amount=0
 AND NOT EXISTS (SELECT 1 FROM fee_payments fp WHERE fp.invoice_id=student_invoices.id)
 AND NOT EXISTS (SELECT 1 FROM payment_gateway_order_items gi WHERE gi.invoice_id=student_invoices.id)`

func (r *Repository) invoiceResetSelection(ctx context.Context, exec shared.SQLExecutor, req invoiceResetRequest, lock bool) (invoiceResetPreview, []int, error) {
	var preview invoiceResetPreview
	var ids []int
	var args []any
	where := "student_id IS NOT NULL AND ppdb_applicant_id IS NULL"
	if len(req.InvoiceIDs) > 0 {
		where += " AND id IN (" + shared.Placeholders(len(req.InvoiceIDs)) + ")"
		for _, id := range req.InvoiceIDs {
			args = append(args, id)
		}
	} else {
		where += " AND academic_year=? AND fee_type_id=? AND period IN (" + shared.Placeholders(len(req.Periods)) + ")"
		args = append(args, req.AcademicYear, req.FeeTypeID)
		for _, period := range req.Periods {
			args = append(args, period)
		}
		if req.ClassID > 0 {
			where += " AND class_id=?"
			args = append(args, req.ClassID)
		}
	}
	query := "SELECT id,invoice_no,amount,CASE WHEN " + canResetInvoice + " THEN 1 ELSE 0 END FROM student_invoices WHERE " + where + " ORDER BY id"
	if lock && r.dialect.IsMySQL() {
		query += " FOR UPDATE"
	}
	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return preview, nil, err
	}
	defer rows.Close()
	version := sha256.New()
	for rows.Next() {
		var id int
		var ref string
		var amount int64
		var allowed bool
		if err := rows.Scan(&id, &ref, &amount, &allowed); err != nil {
			return preview, nil, err
		}
		fmt.Fprintf(version, "%d:%q:%d:%t\n", id, ref, amount, allowed)
		if !allowed {
			preview.Protected++
			continue
		}
		ids = append(ids, id)
		preview.Eligible++
		preview.Amount += amount
	}
	preview.Revision = hex.EncodeToString(version.Sum(nil))
	return preview, ids, rows.Err()
}

func (r *Repository) deleteResetInvoices(ctx context.Context, tx *sql.Tx, ids []int) error {
	for chunk := range slices.Chunk(ids, 500) {
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		result, err := tx.ExecContext(ctx, "DELETE FROM student_invoices WHERE id IN ("+shared.Placeholders(len(chunk))+") AND student_id IS NOT NULL AND ppdb_applicant_id IS NULL AND "+canResetInvoice, args...)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if int(count) != len(chunk) {
			return fmt.Errorf("%w: tagihan berubah. Buat pratinjau ulang", ErrConflict)
		}
	}
	return nil
}

func (s *Service) resetStudentInvoices(ctx context.Context, actor iam.ActorContext, req invoiceResetRequest) (invoiceResetPreview, error) {
	var preview invoiceResetPreview
	if err := req.validate(); err != nil {
		return preview, err
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Revision == "" || req.Reason == "" || len(req.Reason) > 250 {
		return preview, fmt.Errorf("%w: pratinjau dan alasan maksimal 250 karakter wajib diisi", ErrValidation)
	}
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		current, ids, err := s.repo.invoiceResetSelection(ctx, tx, req, true)
		if err != nil {
			return err
		}
		if current.Revision != req.Revision || len(ids) == 0 {
			return fmt.Errorf("%w: tagihan berubah. Buat pratinjau ulang", ErrConflict)
		}
		if err := s.repo.deleteResetInvoices(ctx, tx, ids); err != nil {
			return err
		}
		preview = current
		return s.recordAudit(ctx, tx, actor, "RESET_STUDENT_INVOICES", "student_invoices", 0,
			map[string]any{"invoice_ids": ids, "preview": current}, nil, req.Reason)
	})
	return preview, err
}

func (h *Handler) PreviewInvoiceReset(c echo.Context) error {
	var req invoiceResetRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Filter reset tidak valid")
	}
	if err := req.validate(); err != nil {
		return mapServiceError(c, err)
	}
	preview, _, err := h.svc.repo.invoiceResetSelection(c.Request().Context(), h.svc.db, req, false)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, preview)
}

func (h *Handler) ResetInvoices(c echo.Context) error {
	var req invoiceResetRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Permintaan reset tidak valid")
	}
	result, err := h.svc.resetStudentInvoices(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": result, "message": fmt.Sprintf("%d tagihan siswa dihapus", result.Eligible)})
}
