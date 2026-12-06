package finance

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"nibasuperapps/internal/modules/shared"
)

func (r *Repository) InsertGatewayOrderTx(ctx context.Context, exec shared.SQLExecutor, o *GatewayOrder, items []GatewayOrderItem, expiresAt time.Time) (int64, error) {
	res, err := exec.ExecContext(ctx, `
		INSERT INTO payment_gateway_orders (
			order_ref, provider, payer_type, payer_id,
			gross_amount, admin_fee, total_amount,
			channel, payment_url, va_number, status, expires_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		o.OrderRef, o.Provider, o.PayerType, o.PayerID,
		o.GrossAmount, o.AdminFee, o.TotalAmount,
		o.Channel, o.PaymentURL, o.VANumber, o.Status, expiresAt.Format("2006-01-02 15:04:05"),
	)
	if err != nil {
		return 0, err
	}
	orderID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, it := range items {
		if _, err := exec.ExecContext(ctx, `
			INSERT INTO payment_gateway_order_items (order_id, invoice_id, allocated_amount)
			VALUES (?, ?, ?)
		`, orderID, it.InvoiceID, it.AllocatedAmount); err != nil {
			return 0, err
		}
	}
	return orderID, nil
}

func (r *Repository) GetGatewayOrderByRef(ctx context.Context, exec shared.SQLExecutor, orderRef string) (GatewayOrder, error) {
	castType := r.castType()
	query := fmt.Sprintf(`
		SELECT o.id, o.order_ref, o.provider, o.payer_type, o.payer_id,
		       CASE
		           WHEN o.payer_type = 'student' THEN COALESCE(s.name, '')
		           ELSE COALESCE(pa.name, '')
		       END AS payer_name,
		       o.gross_amount, o.admin_fee, o.total_amount,
		       COALESCE(o.channel, ''), COALESCE(o.payment_url, ''), COALESCE(o.va_number, ''),
		       o.status, COALESCE(CAST(o.paid_at AS %s), ''), o.transaction_id,
		       COALESCE(CAST(o.created_at AS %s), ''), COALESCE(CAST(o.expires_at AS %s), '')
		FROM payment_gateway_orders o
		LEFT JOIN students s ON o.payer_type = 'student' AND s.id = o.payer_id
		LEFT JOIN ppdb_applicants pa ON o.payer_type = 'ppdb_applicant' AND pa.id = o.payer_id
		WHERE o.order_ref = ?
		LIMIT 1
	`, castType, castType, castType)

	var o GatewayOrder
	var txID sql.NullInt64
	err := exec.QueryRowContext(ctx, query, orderRef).Scan(
		&o.ID, &o.OrderRef, &o.Provider, &o.PayerType, &o.PayerID, &o.PayerName,
		&o.GrossAmount, &o.AdminFee, &o.TotalAmount,
		&o.Channel, &o.PaymentURL, &o.VANumber,
		&o.Status, &o.PaidAt, &txID,
		&o.CreatedAt, &o.ExpiresAt,
	)
	if err == sql.ErrNoRows {
		return o, ErrNotFound
	}
	if err != nil {
		return o, err
	}
	if txID.Valid && txID.Int64 > 0 {
		v := int(txID.Int64)
		o.TransactionID = &v
	}

	itemsByOrder, err := r.listOrderItemsBatch(ctx, exec, []int{o.ID})
	if err != nil {
		return o, err
	}
	o.Items = itemsByOrder[o.ID]
	return o, nil
}

func (r *Repository) ListGatewayOrders(ctx context.Context, exec shared.SQLExecutor, filter ListGatewayOrdersFilter) (shared.PageResponse[GatewayOrder], error) {
	req := shared.PageRequest{Cursor: int64(filter.Cursor), Limit: filter.Limit, Desc: true}.Normalize()
	where := []string{"1=1"}
	var args []any

	if strings.TrimSpace(filter.PayerType) != "" {
		where = append(where, "o.payer_type = ?")
		args = append(args, strings.TrimSpace(filter.PayerType))
	}
	if filter.PayerID > 0 {
		where = append(where, "o.payer_id = ?")
		args = append(args, filter.PayerID)
	}
	if strings.TrimSpace(filter.Status) != "" {
		where = append(where, "o.status = ?")
		args = append(args, strings.TrimSpace(filter.Status))
	}
	if req.Cursor > 0 {
		where = append(where, "o.id < ?")
		args = append(args, req.Cursor)
	}

	castType := r.castType()
	query := fmt.Sprintf(`
		SELECT o.id, o.order_ref, o.provider, o.payer_type, o.payer_id,
		       CASE
		           WHEN o.payer_type = 'student' THEN COALESCE(s.name, '')
		           ELSE COALESCE(pa.name, '')
		       END AS payer_name,
		       o.gross_amount, o.admin_fee, o.total_amount,
		       COALESCE(o.channel, ''), COALESCE(o.payment_url, ''), COALESCE(o.va_number, ''),
		       o.status, COALESCE(CAST(o.paid_at AS %s), ''), o.transaction_id,
		       COALESCE(CAST(o.created_at AS %s), ''), COALESCE(CAST(o.expires_at AS %s), '')
		FROM payment_gateway_orders o
		LEFT JOIN students s ON o.payer_type = 'student' AND s.id = o.payer_id
		LEFT JOIN ppdb_applicants pa ON o.payer_type = 'ppdb_applicant' AND pa.id = o.payer_id
		WHERE %s
		ORDER BY o.id DESC
		LIMIT ?
	`, castType, castType, castType, strings.Join(where, " AND "))

	args = append(args, req.FetchLimit())
	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[GatewayOrder]{}, err
	}
	defer rows.Close()

	list := make([]GatewayOrder, 0)
	orderIDs := make([]int, 0)
	for rows.Next() {
		var o GatewayOrder
		var txID sql.NullInt64
		if err := rows.Scan(
			&o.ID, &o.OrderRef, &o.Provider, &o.PayerType, &o.PayerID, &o.PayerName,
			&o.GrossAmount, &o.AdminFee, &o.TotalAmount,
			&o.Channel, &o.PaymentURL, &o.VANumber,
			&o.Status, &o.PaidAt, &txID,
			&o.CreatedAt, &o.ExpiresAt,
		); err != nil {
			return shared.PageResponse[GatewayOrder]{}, err
		}
		if txID.Valid && txID.Int64 > 0 {
			v := int(txID.Int64)
			o.TransactionID = &v
		}
		list = append(list, o)
		orderIDs = append(orderIDs, o.ID)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[GatewayOrder]{}, err
	}

	if len(orderIDs) > 0 {
		itemsByOrder, err := r.listOrderItemsBatch(ctx, exec, orderIDs)
		if err != nil {
			return shared.PageResponse[GatewayOrder]{}, err
		}
		for i := range list {
			list[i].Items = itemsByOrder[list[i].ID]
		}
	}

	return shared.BuildKeysetPage(list, req.Limit, func(o GatewayOrder) int64 { return int64(o.ID) }), nil
}

func (r *Repository) listOrderItemsBatch(ctx context.Context, exec shared.SQLExecutor, orderIDs []int) (map[int][]GatewayOrderItem, error) {
	out := make(map[int][]GatewayOrderItem, len(orderIDs))
	if len(orderIDs) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(orderIDs))
	for _, id := range orderIDs {
		args = append(args, id)
	}
	query := fmt.Sprintf(`
		SELECT oi.order_id, oi.invoice_id, COALESCE(inv.invoice_no, ''), COALESCE(ft.name, ''), COALESCE(inv.period, ''), oi.allocated_amount
		FROM payment_gateway_order_items oi
		LEFT JOIN student_invoices inv ON inv.id = oi.invoice_id
		LEFT JOIN fee_types ft ON ft.id = inv.fee_type_id
		WHERE oi.order_id IN (%s)
		ORDER BY oi.order_id ASC, oi.invoice_id ASC
	`, shared.Placeholders(len(orderIDs)))

	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var it GatewayOrderItem
		if err := rows.Scan(&it.OrderID, &it.InvoiceID, &it.InvoiceNo, &it.FeeTypeName, &it.Period, &it.AllocatedAmount); err != nil {
			return nil, err
		}
		out[it.OrderID] = append(out[it.OrderID], it)
	}
	return out, rows.Err()
}
