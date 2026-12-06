package finance

import "errors"

var (
	ErrValidation   = errors.New("validasi keuangan gagal")
	ErrNotFound     = errors.New("data keuangan tidak ditemukan")
	ErrConflict     = errors.New("konflik data keuangan")
	ErrForbidden    = errors.New("akses transaksi ditolak")
	ErrUnauthorized = errors.New("otorisasi webhook tidak valid")
)

type COAAccount struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Type       string  `json:"account_type"` // asset | liability | equity | revenue | expense
	ParentCode *string `json:"parent_code,omitempty"`
	IsActive   bool    `json:"is_active"`
}

type UpsertCOARequest struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Type       string  `json:"account_type"`
	ParentCode *string `json:"parent_code"`
	IsActive   *bool   `json:"is_active"`
}

type DepartmentBudget struct {
	ID               int    `json:"id"`
	AcademicYearID   int    `json:"academic_year_id"`
	AcademicYearName string `json:"academic_year_name,omitempty"`
	Department       string `json:"department"`
	AccountCode      string `json:"account_code"`
	AccountName      string `json:"account_name,omitempty"`
	Title            string `json:"title"`
	PlannedAmount    int64  `json:"planned_amount"`
	RealizedAmount   int64  `json:"realized_amount"`
	RemainingAmount  int64  `json:"remaining_amount"`
	ApprovedByUserID *int   `json:"approved_by_user_id,omitempty"`
	ApprovedByName   string `json:"approved_by_name,omitempty"`
}

type SaveBudgetRequest struct {
	AcademicYearID int    `json:"academic_year_id"`
	Department     string `json:"department"`
	AccountCode    string `json:"account_code"`
	Title          string `json:"title"`
	PlannedAmount  int64  `json:"planned_amount"`
}

type GatewayOrderItemInput struct {
	InvoiceID int   `json:"invoice_id"`
	Amount    int64 `json:"amount"`
}

type CreateGatewayOrderRequest struct {
	Provider  string                  `json:"provider"`   // local_sandbox | midtrans | xendit | tripay
	Channel   string                  `json:"channel"`    // qris | va_bri | va_bca | va_mandiri | ewallet
	PayerType string                  `json:"payer_type"` // student | ppdb_applicant
	PayerID   int                     `json:"payer_id"`
	Items     []GatewayOrderItemInput `json:"items"`
}

type GatewayOrderItem struct {
	OrderID         int    `json:"order_id"`
	InvoiceID       int    `json:"invoice_id"`
	InvoiceNo       string `json:"invoice_no,omitempty"`
	FeeTypeName     string `json:"fee_type_name,omitempty"`
	Period          string `json:"period,omitempty"`
	AllocatedAmount int64  `json:"allocated_amount"`
}

type GatewayOrder struct {
	ID            int                `json:"id"`
	OrderRef      string             `json:"order_ref"`
	Provider      string             `json:"provider"`
	PayerType     string             `json:"payer_type"`
	PayerID       int                `json:"payer_id"`
	PayerName     string             `json:"payer_name,omitempty"`
	GrossAmount   int64              `json:"gross_amount"`
	AdminFee      int64              `json:"admin_fee"`
	TotalAmount   int64              `json:"total_amount"`
	Channel       string             `json:"channel"`
	PaymentURL    string             `json:"payment_url"`
	VANumber      string             `json:"va_number"`
	Status        string             `json:"status"` // pending | paid | expired | failed
	PaidAt        string             `json:"paid_at,omitempty"`
	TransactionID *int               `json:"transaction_id,omitempty"`
	CreatedAt     string             `json:"created_at"`
	ExpiresAt     string             `json:"expires_at,omitempty"`
	Items         []GatewayOrderItem `json:"items,omitempty"`
}

type WebhookSettlementRequest struct {
	OrderRef      string `json:"order_ref"`
	Status        string `json:"status"` // paid | settlement | failed | expired
	PaidAmount    int64  `json:"paid_amount,omitempty"`
	ProviderRef   string `json:"provider_ref,omitempty"`
	Channel       string `json:"channel,omitempty"`
	RawPayloadStr string `json:"-"`
}

type WebhookSettlementResult struct {
	OrderRef      string `json:"order_ref"`
	Status        string `json:"status"`
	AlreadyPaid   bool   `json:"already_paid"`
	TransactionID int64  `json:"transaction_id,omitempty"`
	ReceiptNo     string `json:"receipt_no,omitempty"`
	PPDBStage     string `json:"ppdb_stage,omitempty"`
}

// ListGatewayOrdersFilter filters payment gateway orders with keyset pagination.
type ListGatewayOrdersFilter struct {
	PayerType string
	PayerID   int
	Status    string
	Cursor    int
	Limit     int
}

// PublicPPDBGatewayOrderRequest creates a VA/QRIS checkout for unpaid PPDB applicant invoices.
type PublicPPDBGatewayOrderRequest struct {
	RegNumber string `json:"reg_number"`
	Phone     string `json:"phone"`
	Provider  string `json:"provider"`
	Channel   string `json:"channel"`
	InvoiceID int    `json:"invoice_id,omitempty"`
}
