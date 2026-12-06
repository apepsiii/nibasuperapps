package finance

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/internal/service"
	"nibasuperapps/pkg/utils"
)

var validPGProviders = map[string]bool{
	"local_sandbox": true,
	"midtrans":      true,
	"xendit":        true,
	"tripay":        true,
}

var validPGChannels = map[string]bool{
	"qris":       true,
	"va_bri":     true,
	"va_bca":     true,
	"va_mandiri": true,
	"va_bni":     true,
	"ewallet":    true,
}

func channelAdminFee(channel string) int64 {
	switch channel {
	case "qris":
		return 0
	case "ewallet":
		return 2500
	case "va_bri", "va_bca", "va_mandiri", "va_bni":
		return 4000
	default:
		return 0
	}
}

func channelBankPrefix(channel string) string {
	switch channel {
	case "va_bri":
		return "88108"
	case "va_bca":
		return "39010"
	case "va_mandiri":
		return "89508"
	case "va_bni":
		return "98808"
	default:
		return ""
	}
}

func channelLedgerMethod(channel string) (method, coaCode, coaName string) {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "va_bri", "va_bca", "va_mandiri", "va_bni":
		return "transfer", "1102", "Kas Bank / Transfer"
	default:
		return "qris", "1103", "Kas QRIS / Payment Gateway"
	}
}

// ComputeWebhookHMAC produces the canonical HMAC-SHA256 hex digest for webhook verification.
func ComputeWebhookHMAC(secret, orderRef, status string, amount int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fmt.Sprintf("%s|%s|%d", strings.TrimSpace(orderRef), strings.ToLower(strings.TrimSpace(status)), amount)))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Service) resolvePGWebhookSecret(ctx context.Context) string {
	var sec string
	if err := s.db.QueryRowContext(ctx, `SELECT setting_value FROM attendance_settings WHERE setting_key = 'payment_gateway_webhook_secret' LIMIT 1`).Scan(&sec); err == nil && strings.TrimSpace(sec) != "" {
		return strings.TrimSpace(sec)
	}
	if envSec := strings.TrimSpace(os.Getenv("PAYMENT_GATEWAY_WEBHOOK_SECRET")); envSec != "" {
		return envSec
	}
	return strings.TrimSpace(config.GetWebhookSecret())
}

// VerifyWebhookSignature performs fail-closed constant-time signature/token validation.
func (s *Service) VerifyWebhookSignature(ctx context.Context, sigHeader, tokenHeader string, rawBody []byte, req WebhookSettlementRequest) error {
	secret := s.resolvePGWebhookSecret(ctx)
	if secret == "" {
		return fmt.Errorf("%w: webhook secret belum dikonfigurasi", ErrUnauthorized)
	}

	if tok := strings.TrimSpace(tokenHeader); tok != "" {
		if subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) == 1 {
			return nil
		}
		return fmt.Errorf("%w: callback token tidak valid", ErrUnauthorized)
	}

	sig := strings.TrimSpace(sigHeader)
	sig = strings.TrimPrefix(strings.ToLower(sig), "sha256=")
	if sig == "" {
		return fmt.Errorf("%w: tanda tangan webhook wajib disertakan", ErrUnauthorized)
	}

	// Support HMAC-SHA256 over raw body or canonical fields (order_ref|status|amount)
	bodyMAC := hmac.New(sha256.New, []byte(secret))
	bodyMAC.Write(rawBody)
	expectedRaw := hex.EncodeToString(bodyMAC.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expectedRaw)) == 1 {
		return nil
	}

	expectedCanonical := ComputeWebhookHMAC(secret, req.OrderRef, req.Status, req.PaidAmount)
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expectedCanonical)) == 1 {
		return nil
	}

	if req.PaidAmount == 0 {
		if order, err := s.repo.GetGatewayOrderByRef(ctx, s.db, strings.TrimSpace(req.OrderRef)); err == nil {
			expectedWithTotal := ComputeWebhookHMAC(secret, req.OrderRef, req.Status, order.TotalAmount)
			if subtle.ConstantTimeCompare([]byte(sig), []byte(expectedWithTotal)) == 1 {
				return nil
			}
			expectedWithGross := ComputeWebhookHMAC(secret, req.OrderRef, req.Status, order.GrossAmount)
			if subtle.ConstantTimeCompare([]byte(sig), []byte(expectedWithGross)) == 1 {
				return nil
			}
		}
	}

	return fmt.Errorf("%w: tanda tangan webhook tidak valid", ErrUnauthorized)
}

func (s *Service) CreateGatewayOrder(ctx context.Context, actor iam.ActorContext, req CreateGatewayOrderRequest) (GatewayOrder, error) {
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	if req.Provider == "" {
		req.Provider = "local_sandbox"
	}
	req.Channel = strings.ToLower(strings.TrimSpace(req.Channel))
	if req.Channel == "" {
		req.Channel = "qris"
	}
	req.PayerType = strings.ToLower(strings.TrimSpace(req.PayerType))

	if !validPGProviders[req.Provider] {
		return GatewayOrder{}, fmt.Errorf("%w: provider harus local_sandbox, midtrans, xendit, atau tripay", ErrValidation)
	}
	if !validPGChannels[req.Channel] {
		return GatewayOrder{}, fmt.Errorf("%w: channel pembayaran tidak dikenali (%s)", ErrValidation, req.Channel)
	}
	if req.PayerType != "student" && req.PayerType != "ppdb_applicant" {
		return GatewayOrder{}, fmt.Errorf("%w: payer_type harus student atau ppdb_applicant", ErrValidation)
	}
	if req.PayerID <= 0 || len(req.Items) == 0 {
		return GatewayOrder{}, fmt.Errorf("%w: payer_id dan minimal satu tagihan wajib diisi", ErrValidation)
	}

	var out GatewayOrder
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		// Validate payer exists
		var payerExists int
		if req.PayerType == "student" {
			_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM students WHERE id = ?`, req.PayerID).Scan(&payerExists)
		} else {
			_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ppdb_applicants WHERE id = ?`, req.PayerID).Scan(&payerExists)
		}
		if payerExists == 0 {
			return fmt.Errorf("%w: pembayar tidak ditemukan", ErrNotFound)
		}

		// Deduplicate invoice items and resolve live unpaid balances inside transaction
		seen := make(map[int]bool, len(req.Items))
		invIDs := make([]int, 0, len(req.Items))
		requestedAmts := make(map[int]int64, len(req.Items))
		for _, it := range req.Items {
			if it.InvoiceID <= 0 {
				return fmt.Errorf("%w: invoice_id tidak valid", ErrValidation)
			}
			if seen[it.InvoiceID] {
				return fmt.Errorf("%w: duplikasi invoice_id #%d dalam satu order", ErrValidation, it.InvoiceID)
			}
			seen[it.InvoiceID] = true
			invIDs = append(invIDs, it.InvoiceID)
			requestedAmts[it.InvoiceID] = it.Amount
		}

		args := make([]any, 0, len(invIDs))
		for _, id := range invIDs {
			args = append(args, id)
		}
		invQuery := fmt.Sprintf(`
			SELECT inv.id, COALESCE(inv.student_id, 0), COALESCE(inv.ppdb_applicant_id, 0),
			       inv.amount, inv.paid_amount, inv.status,
			       COALESCE(ft.allow_partial, 0), COALESCE(ft.min_installment, 0)
			FROM student_invoices inv
			JOIN fee_types ft ON ft.id = inv.fee_type_id
			WHERE inv.id IN (%s)
		`, shared.Placeholders(len(invIDs)))
		rows, err := tx.QueryContext(ctx, invQuery, args...)
		if err != nil {
			return err
		}
		type invInfo struct {
			studentID, ppdbID, allowPartial int
			amount, paidAmount, minInst   int64
			status                        string
		}
		invMap := make(map[int]invInfo, len(invIDs))
		for rows.Next() {
			var id int
			var inf invInfo
			if scanErr := rows.Scan(&id, &inf.studentID, &inf.ppdbID, &inf.amount, &inf.paidAmount, &inf.status, &inf.allowPartial, &inf.minInst); scanErr != nil {
				rows.Close()
				return scanErr
			}
			invMap[id] = inf
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		var gross int64
		orderItems := make([]GatewayOrderItem, 0, len(invIDs))
		for _, invID := range invIDs {
			inf, ok := invMap[invID]
			if !ok {
				return fmt.Errorf("%w: tagihan #%d tidak ditemukan", ErrNotFound, invID)
			}
			if req.PayerType == "student" && inf.studentID != req.PayerID {
				return fmt.Errorf("%w: tagihan #%d bukan milik siswa #%d", ErrForbidden, invID, req.PayerID)
			}
			if req.PayerType == "ppdb_applicant" && inf.ppdbID != req.PayerID {
				return fmt.Errorf("%w: tagihan #%d bukan milik pendaftar #%d", ErrForbidden, invID, req.PayerID)
			}
			remaining := inf.amount - inf.paidAmount
			if inf.status == "paid" || remaining <= 0 {
				return fmt.Errorf("%w: tagihan #%d sudah lunas", ErrConflict, invID)
			}

			alloc := requestedAmts[invID]
			if alloc <= 0 {
				alloc = remaining
			}
			if alloc > remaining {
				alloc = remaining
			}
			if alloc < remaining {
				if inf.allowPartial == 0 {
					return fmt.Errorf("%w: tagihan #%d harus dibayar penuh (Rp %d)", ErrValidation, invID, remaining)
				}
				if inf.minInst > 0 && alloc < inf.minInst {
					return fmt.Errorf("%w: minimal cicilan tagihan #%d adalah Rp %d", ErrValidation, invID, inf.minInst)
				}
			}

			gross += alloc
			orderItems = append(orderItems, GatewayOrderItem{
				InvoiceID:       invID,
				AllocatedAmount: alloc,
			})
		}

		adminFee := channelAdminFee(req.Channel)
		total := gross + adminFee
		orderRef := fmt.Sprintf("PG-%s-%s", time.Now().Format("20060102"), randomRefHex(4))
		vaNum := ""
		if prefix := channelBankPrefix(req.Channel); prefix != "" {
			vaNum = fmt.Sprintf("%s%05d%s", prefix, req.PayerID%100000, randomRefHex(2))
		}
		payURL := fmt.Sprintf("/payment/checkout/%s", orderRef)
		expiresAt := time.Now().Add(24 * time.Hour)

		order := &GatewayOrder{
			OrderRef:    orderRef,
			Provider:    req.Provider,
			PayerType:   req.PayerType,
			PayerID:     req.PayerID,
			GrossAmount: gross,
			AdminFee:    adminFee,
			TotalAmount: total,
			Channel:     req.Channel,
			PaymentURL:  payURL,
			VANumber:    vaNum,
			Status:      "pending",
		}
		if _, err := s.repo.InsertGatewayOrderTx(ctx, tx, order, orderItems, expiresAt); err != nil {
			return err
		}

		out, err = s.repo.GetGatewayOrderByRef(ctx, tx, orderRef)
		if err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "PG_CREATE_ORDER", "payment_gateway_orders", out.ID, nil, out,
			fmt.Sprintf("Buat checkout %s (%s/%s) Rp %d", orderRef, req.Provider, req.Channel, total))
	})
	return out, err
}

func (s *Service) verifyPublicPPDBIdentity(ctx context.Context, regNumber, phone string) (int, error) {
	regNumber = strings.ToUpper(strings.TrimSpace(regNumber))
	phone = strings.TrimSpace(phone)
	if regNumber == "" || phone == "" {
		return 0, fmt.Errorf("%w: nomor registrasi dan nomor WhatsApp/HP wajib diisi", ErrValidation)
	}
	var id int
	var p1, p2 string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, COALESCE(phone, ''), COALESCE(guardian_phone, '')
		FROM ppdb_applicants
		WHERE reg_number = ?
		LIMIT 1
	`, regNumber).Scan(&id, &p1, &p2)
	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("%w: nomor pendaftaran %s tidak ditemukan", ErrNotFound, regNumber)
	}
	if err != nil {
		return 0, err
	}
	normIn := utils.FormatPhone(phone)
	if normIn == "" || (normIn != utils.FormatPhone(p1) && normIn != utils.FormatPhone(p2)) {
		return 0, fmt.Errorf("%w: nomor WhatsApp/HP tidak cocok dengan data pendaftar %s", ErrForbidden, regNumber)
	}
	return id, nil
}

func (s *Service) CreatePublicPPDBGatewayOrder(ctx context.Context, actor iam.ActorContext, req PublicPPDBGatewayOrderRequest) (GatewayOrder, error) {
	appID, err := s.verifyPublicPPDBIdentity(ctx, req.RegNumber, req.Phone)
	if err != nil {
		return GatewayOrder{}, err
	}

	items := make([]GatewayOrderItemInput, 0)
	if req.InvoiceID > 0 {
		items = append(items, GatewayOrderItemInput{InvoiceID: req.InvoiceID})
	} else {
		rows, err := s.db.QueryContext(ctx, `
			SELECT id, amount - paid_amount
			FROM student_invoices
			WHERE ppdb_applicant_id = ? AND status != 'paid' AND (amount - paid_amount) > 0
			ORDER BY id ASC
		`, appID)
		if err != nil {
			return GatewayOrder{}, err
		}
		for rows.Next() {
			var invID int
			var rem int64
			if rows.Scan(&invID, &rem) == nil && invID > 0 && rem > 0 {
				items = append(items, GatewayOrderItemInput{InvoiceID: invID, Amount: rem})
			}
		}
		rows.Close()
	}
	if len(items) == 0 {
		return GatewayOrder{}, fmt.Errorf("%w: tidak ada tagihan PPDB yang belum dibayar", ErrConflict)
	}

	return s.CreateGatewayOrder(ctx, actor, CreateGatewayOrderRequest{
		Provider:  req.Provider,
		Channel:   req.Channel,
		PayerType: "ppdb_applicant",
		PayerID:   appID,
		Items:     items,
	})
}

func (s *Service) ListPublicPPDBGatewayOrders(ctx context.Context, regNumber, phone string) ([]GatewayOrder, error) {
	appID, err := s.verifyPublicPPDBIdentity(ctx, regNumber, phone)
	if err != nil {
		return nil, err
	}
	page, err := s.ListGatewayOrders(ctx, ListGatewayOrdersFilter{
		PayerType: "ppdb_applicant",
		PayerID:   appID,
		Limit:     20,
	})
	return page.Items, err
}

func (s *Service) ListGatewayOrders(ctx context.Context, filter ListGatewayOrdersFilter) (shared.PageResponse[GatewayOrder], error) {
	return s.repo.ListGatewayOrders(ctx, s.db, filter)
}

func (s *Service) GetGatewayOrderByRef(ctx context.Context, orderRef string) (GatewayOrder, error) {
	orderRef = strings.TrimSpace(orderRef)
	if orderRef == "" {
		return GatewayOrder{}, fmt.Errorf("%w: order_ref wajib diisi", ErrValidation)
	}
	return s.repo.GetGatewayOrderByRef(ctx, s.db, orderRef)
}

// ProcessWebhookSettlement reconciles a payment gateway callback idempotently and atomically:
// updating order status -> recording payment_transactions + fee_payments -> updating student_invoices ->
// advancing accepted PPDB applicants to paid_rereg -> writing balanced double-entry ledger lines -> audit log.
func (s *Service) ProcessWebhookSettlement(ctx context.Context, actor iam.ActorContext, req WebhookSettlementRequest) (WebhookSettlementResult, error) {
	req.OrderRef = strings.TrimSpace(req.OrderRef)
	req.Status = strings.ToLower(strings.TrimSpace(req.Status))
	if req.OrderRef == "" {
		return WebhookSettlementResult{}, fmt.Errorf("%w: order_ref wajib diisi", ErrValidation)
	}

	isPaidEvent := req.Status == "paid" || req.Status == "settlement" || req.Status == "capture"
	isFailEvent := req.Status == "expired" || req.Status == "failed" || req.Status == "cancel" || req.Status == "deny"
	if !isPaidEvent && !isFailEvent {
		return WebhookSettlementResult{}, fmt.Errorf("%w: status webhook tidak didukung (%s)", ErrValidation, req.Status)
	}

	var result WebhookSettlementResult
	var notifyPhone, notifyText string

	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		order, err := s.repo.GetGatewayOrderByRef(ctx, tx, req.OrderRef)
		if err != nil {
			return err
		}

		// Idempotency guard: if already paid, return success without duplicating ledger or invoices.
		if order.Status == "paid" {
			result = WebhookSettlementResult{
				OrderRef:    order.OrderRef,
				Status:      "paid",
				AlreadyPaid: true,
			}
			if order.TransactionID != nil {
				result.TransactionID = int64(*order.TransactionID)
				_ = tx.QueryRowContext(ctx, `SELECT COALESCE(receipt_no, '') FROM payment_transactions WHERE id = ?`, *order.TransactionID).Scan(&result.ReceiptNo)
			}
			return nil
		}

		if isFailEvent {
			targetSt := "failed"
			if req.Status == "expired" {
				targetSt = "expired"
			}
			res, err := tx.ExecContext(ctx, `
				UPDATE payment_gateway_orders
				SET status = ?, raw_webhook_json = ?
				WHERE id = ? AND status = 'pending'
			`, targetSt, req.RawPayloadStr, order.ID)
			if err != nil {
				return err
			}
			if aff, _ := res.RowsAffected(); aff == 0 {
				return fmt.Errorf("%w: status order %s sudah berubah", ErrConflict, order.OrderRef)
			}
			result = WebhookSettlementResult{OrderRef: order.OrderRef, Status: targetSt}
			return s.recordAudit(ctx, tx, actor, "PG_"+strings.ToUpper(targetSt), "payment_gateway_orders", order.ID, order, result, "Webhook status "+targetSt+" "+order.OrderRef)
		}

		if order.Status != "pending" {
			return fmt.Errorf("%w: order %s berstatus %s, tidak dapat dilunasi", ErrConflict, order.OrderRef, order.Status)
		}

		// Verify amount matches order total_amount (or gross_amount if merchant absorbed gateway fee)
		if req.PaidAmount > 0 && req.PaidAmount < order.GrossAmount {
			return fmt.Errorf("%w: nominal bayar (Rp %d) kurang dari pokok tagihan (Rp %d)", ErrValidation, req.PaidAmount, order.GrossAmount)
		}

		// Atomically claim the pending order inside Tx so duplicate callbacks cannot double-settle
		claimRes, err := tx.ExecContext(ctx, `
			UPDATE payment_gateway_orders
			SET status = 'paid', paid_at = CURRENT_TIMESTAMP, raw_webhook_json = ?
			WHERE id = ? AND status = 'pending'
		`, req.RawPayloadStr, order.ID)
		if err != nil {
			return err
		}
		if aff, _ := claimRes.RowsAffected(); aff == 0 {
			// Concurrent transaction won the claim -> return idempotent result
			result = WebhookSettlementResult{OrderRef: order.OrderRef, Status: "paid", AlreadyPaid: true}
			return nil
		}

		if len(order.Items) == 0 {
			return fmt.Errorf("%w: item tagihan pada order %s kosong", ErrConflict, order.OrderRef)
		}

		// Batch check target invoices are still unpaid enough for allocated amounts
		invIDs := make([]int, 0, len(order.Items))
		invArgs := make([]any, 0, len(order.Items))
		for _, it := range order.Items {
			invIDs = append(invIDs, it.InvoiceID)
			invArgs = append(invArgs, it.InvoiceID)
		}
		type liveInv struct {
			studentID, ppdbID int
			amount, paid      int64
			status            string
		}
		liveMap := make(map[int]liveInv, len(invIDs))
		invRows, err := tx.QueryContext(ctx, fmt.Sprintf(`
			SELECT id, COALESCE(student_id, 0), COALESCE(ppdb_applicant_id, 0), amount, paid_amount, status
			FROM student_invoices
			WHERE id IN (%s)
		`, shared.Placeholders(len(invIDs))), invArgs...)
		if err != nil {
			return err
		}
		for invRows.Next() {
			var id int
			var li liveInv
			if scanErr := invRows.Scan(&id, &li.studentID, &li.ppdbID, &li.amount, &li.paid, &li.status); scanErr != nil {
				invRows.Close()
				return scanErr
			}
			liveMap[id] = li
		}
		invRows.Close()

		var studentArg, ppdbArg any
		if order.PayerType == "student" {
			studentArg = order.PayerID
		} else {
			ppdbArg = order.PayerID
		}

		channel := order.Channel
		if strings.TrimSpace(req.Channel) != "" {
			channel = strings.ToLower(strings.TrimSpace(req.Channel))
		}
		payMethod, debitCode, debitName := channelLedgerMethod(channel)
		recordedBy := strings.TrimSpace(actor.Username)
		if recordedBy == "" {
			recordedBy = "PG:" + order.Provider
		}
		receiptNo := fmt.Sprintf("KWT-PG-%s-%s", time.Now().Format("20060102"), randomRefHex(3))
		note := fmt.Sprintf("Pembayaran online %s/%s (%s)", order.Provider, order.Channel, order.OrderRef)

		resTx, err := tx.ExecContext(ctx, `
			INSERT INTO payment_transactions (receipt_no, student_id, ppdb_applicant_id, total_amount, method, note, recorded_by)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, receiptNo, studentArg, ppdbArg, order.GrossAmount, payMethod, note, recordedBy)
		if err != nil {
			return err
		}
		txID, err := resTx.LastInsertId()
		if err != nil {
			return err
		}

		// Batch fetch existing payment counts to compute installment_no without N+1
		instCounts := make(map[int]int, len(invIDs))
		cntRows, cntErr := tx.QueryContext(ctx, fmt.Sprintf(`
			SELECT invoice_id, COUNT(*)
			FROM fee_payments
			WHERE invoice_id IN (%s) AND is_voided = 0
			GROUP BY invoice_id
		`, shared.Placeholders(len(invIDs))), invArgs...)
		if cntErr == nil {
			for cntRows.Next() {
				var iid, cnt int
				if cntRows.Scan(&iid, &cnt) == nil {
					instCounts[iid] = cnt
				}
			}
			cntRows.Close()
		}

		ppdbIDsToCheck := make(map[int]bool)
		for _, it := range order.Items {
			li, ok := liveMap[it.InvoiceID]
			if !ok {
				return fmt.Errorf("%w: tagihan #%d tidak ditemukan saat settlement", ErrNotFound, it.InvoiceID)
			}
			rem := li.amount - li.paid
			if rem < it.AllocatedAmount {
				return fmt.Errorf("%w: sisa tagihan #%d (Rp %d) lebih kecil dari alokasi order (Rp %d)", ErrConflict, it.InvoiceID, rem, it.AllocatedAmount)
			}
			newPaid := li.paid + it.AllocatedAmount
			newSt := "partial"
			if newPaid >= li.amount {
				newSt = "paid"
				if li.ppdbID > 0 {
					ppdbIDsToCheck[li.ppdbID] = true
				}
			}
			instNo := instCounts[it.InvoiceID] + 1
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO fee_payments (transaction_id, invoice_id, installment_no, amount, method, recorded_by, receipt_no, is_voided)
				VALUES (?, ?, ?, ?, ?, ?, ?, 0)
			`, txID, it.InvoiceID, instNo, it.AllocatedAmount, payMethod, recordedBy, receiptNo); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE student_invoices SET paid_amount = ?, status = ? WHERE id = ?
			`, newPaid, newSt, it.InvoiceID); err != nil {
				return err
			}
		}

		// Auto-advance accepted PPDB applicants whose PPDB invoices are now fully paid
		var finalPPDBStage string
		for pid := range ppdbIDsToCheck {
			var unpaidCnt int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM student_invoices WHERE ppdb_applicant_id = ? AND status != 'paid'`, pid).Scan(&unpaidCnt); err == nil && unpaidCnt == 0 {
				_, _ = tx.ExecContext(ctx, `UPDATE ppdb_applicants SET stage = 'paid_rereg' WHERE id = ? AND stage = 'accepted'`, pid)
			}
			_ = tx.QueryRowContext(ctx, `SELECT COALESCE(stage, '') FROM ppdb_applicants WHERE id = ?`, pid).Scan(&finalPPDBStage)
		}

		// Link order -> payment_transactions
		if _, err := tx.ExecContext(ctx, `UPDATE payment_gateway_orders SET transaction_id = ? WHERE id = ?`, txID, order.ID); err != nil {
			return err
		}

		// Balanced double-entry accounting journal
		entryDate := time.Now().Format("2006-01-02")
		jDesc := fmt.Sprintf("Settlement Payment Gateway %s (%s)", order.OrderRef, receiptNo)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO finance_journal_entries (tx_ref, entry_date, account_code, account_name, debit, credit, description, created_by)
			VALUES (?, ?, ?, ?, ?, 0, ?, ?)
		`, receiptNo, entryDate, debitCode, debitName, order.GrossAmount, jDesc, recordedBy); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO finance_journal_entries (tx_ref, entry_date, account_code, account_name, debit, credit, description, created_by)
			VALUES (?, ?, '1201', 'Piutang Tagihan Siswa', 0, ?, ?, ?)
		`, receiptNo, entryDate, order.GrossAmount, jDesc, recordedBy); err != nil {
			return err
		}

		result = WebhookSettlementResult{
			OrderRef:      order.OrderRef,
			Status:        "paid",
			AlreadyPaid:   false,
			TransactionID: txID,
			ReceiptNo:     receiptNo,
			PPDBStage:     finalPPDBStage,
		}

		if err := s.recordAudit(ctx, tx, actor, "PG_SETTLED", "payment_gateway_orders", order.ID, order, result, jDesc); err != nil {
			return err
		}

		// Prepare WA notification phone & message (sent asynchronously post-commit)
		if order.PayerType == "student" {
			var pName, pPhone string
			_ = tx.QueryRowContext(ctx, `SELECT COALESCE(name, ''), COALESCE(parent_phone, '') FROM students WHERE id = ?`, order.PayerID).Scan(&pName, &pPhone)
			if strings.TrimSpace(pPhone) != "" {
				notifyPhone = pPhone
				notifyText = fmt.Sprintf("Pembayaran online %s berhasil diterima.\nSiswa: *%s*\nNo. Kwitansi: *%s*\nNominal Pokok: *Rp %d*\nTerima kasih.",
					order.OrderRef, pName, receiptNo, order.GrossAmount)
			}
		} else {
			var aName, aPhone, gPhone string
			_ = tx.QueryRowContext(ctx, `SELECT COALESCE(name, ''), COALESCE(phone, ''), COALESCE(guardian_phone, '') FROM ppdb_applicants WHERE id = ?`, order.PayerID).Scan(&aName, &aPhone, &gPhone)
			target := gPhone
			if strings.TrimSpace(target) == "" {
				target = aPhone
			}
			if strings.TrimSpace(target) != "" {
				notifyPhone = target
				notifyText = fmt.Sprintf("Pembayaran PPDB online %s telah kami terima.\nCalon Siswa: *%s*\nNo. Kwitansi: *%s*\nNominal: *Rp %d*\nTerima kasih.",
					order.OrderRef, aName, receiptNo, order.GrossAmount)
			}
		}

		return nil
	})

	if err == nil && strings.TrimSpace(notifyPhone) != "" && strings.TrimSpace(notifyText) != "" {
		go func(phone, msg string) {
			_ = service.NewWhatsAppService(s.db).Send(phone, msg, "parent")
		}(notifyPhone, notifyText)
	}

	return result, err
}

// SimulateSandboxPay settles a local_sandbox payment order directly through ProcessWebhookSettlement.
func (s *Service) SimulateSandboxPay(ctx context.Context, actor iam.ActorContext, orderRef string) (WebhookSettlementResult, error) {
	order, err := s.GetGatewayOrderByRef(ctx, orderRef)
	if err != nil {
		return WebhookSettlementResult{}, err
	}
	if order.Provider != "local_sandbox" {
		return WebhookSettlementResult{}, fmt.Errorf("%w: simulasi langsung hanya diizinkan untuk provider local_sandbox", ErrValidation)
	}
	return s.ProcessWebhookSettlement(ctx, actor, WebhookSettlementRequest{
		OrderRef:      order.OrderRef,
		Status:        "paid",
		PaidAmount:    order.TotalAmount,
		ProviderRef:   "SANDBOX-" + order.OrderRef,
		RawPayloadStr: fmt.Sprintf(`{"order_ref":%q,"status":"paid","simulated":true}`, order.OrderRef),
	})
}
