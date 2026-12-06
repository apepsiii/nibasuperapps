package finance

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

var validAccountTypes = map[string]bool{
	"asset":     true,
	"liability": true,
	"equity":    true,
	"revenue":   true,
	"expense":   true,
}

type Service struct {
	db   *sql.DB
	repo *Repository
}

func NewService(db *sql.DB) *Service {
	return &Service{
		db:   db,
		repo: NewRepository(db),
	}
}

func randomRefHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

func (s *Service) recordAudit(ctx context.Context, exec shared.SQLExecutor, actor iam.ActorContext, action, entityType string, entityID int, oldVal, newVal any, reason string) error {
	var oldJSON, newJSON string
	if oldVal != nil {
		if b, err := json.Marshal(oldVal); err == nil {
			oldJSON = string(b)
		}
	}
	if newVal != nil {
		if b, err := json.Marshal(newVal); err == nil {
			newJSON = string(b)
		}
	}
	actorType := "user"
	actorName := strings.TrimSpace(actor.Username)
	if actorName == "" {
		actorName = "system"
		actorType = "system"
	}
	_, err := exec.ExecContext(ctx, `
		INSERT INTO unified_audit_logs (
			actor_type, actor_id, actor_name, action, module, entity_type, entity_id,
			old_values_json, new_values_json, reason, ip_address, user_agent
		) VALUES (?, ?, ?, ?, 'finance', ?, ?, ?, ?, ?, ?, ?)
	`, actorType, actor.UserID, actorName, action, entityType, entityID, oldJSON, newJSON, reason, actor.IPAddress, actor.UserAgent)
	return err
}

func (s *Service) ListCOA(ctx context.Context, activeOnly bool) ([]COAAccount, error) {
	return s.repo.ListCOA(ctx, s.db, activeOnly)
}

func (s *Service) UpsertCOA(ctx context.Context, actor iam.ActorContext, req UpsertCOARequest) (COAAccount, error) {
	req.Code = strings.TrimSpace(req.Code)
	req.Name = strings.TrimSpace(req.Name)
	req.Type = strings.ToLower(strings.TrimSpace(req.Type))
	if req.Code == "" || len(req.Code) > 20 || req.Name == "" {
		return COAAccount{}, fmt.Errorf("%w: kode (maks 20 karakter) dan nama akun COA wajib diisi", ErrValidation)
	}
	if !validAccountTypes[req.Type] {
		return COAAccount{}, fmt.Errorf("%w: tipe akun harus asset, liability, equity, revenue, atau expense", ErrValidation)
	}

	var out COAAccount
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		oldAcc, oldErr := s.repo.GetCOA(ctx, tx, req.Code)
		if err := s.repo.UpsertCOA(ctx, tx, req); err != nil {
			return err
		}
		var err error
		out, err = s.repo.GetCOA(ctx, tx, req.Code)
		if err != nil {
			return err
		}
		action := "CREATE"
		var oldPtr any
		if oldErr == nil {
			action = "UPDATE"
			oldPtr = oldAcc
		}
		return s.recordAudit(ctx, tx, actor, action, "coa_accounts", 0, oldPtr, out, "Kelola Bagan Akun COA "+req.Code)
	})
	return out, err
}

func (s *Service) DeleteCOA(ctx context.Context, actor iam.ActorContext, code string) error {
	code = strings.TrimSpace(code)
	if code == "" {
		return fmt.Errorf("%w: kode COA wajib diisi", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		oldAcc, err := s.repo.GetCOA(ctx, tx, code)
		if err != nil {
			return err
		}
		if err := s.repo.DeleteCOA(ctx, tx, code); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "DELETE", "coa_accounts", 0, oldAcc, nil, "Hapus Bagan Akun COA "+code)
	})
}

func (s *Service) ListBudgets(ctx context.Context, academicYearID int, department string) ([]DepartmentBudget, error) {
	return s.repo.ListBudgets(ctx, s.db, academicYearID, department)
}

func (s *Service) validateBudgetReq(ctx context.Context, exec shared.SQLExecutor, req *SaveBudgetRequest) error {
	req.Department = strings.TrimSpace(req.Department)
	req.AccountCode = strings.TrimSpace(req.AccountCode)
	req.Title = strings.TrimSpace(req.Title)
	if req.AcademicYearID <= 0 {
		_ = exec.QueryRowContext(ctx, `SELECT id FROM academic_years WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&req.AcademicYearID)
	}
	if req.AcademicYearID <= 0 || req.Department == "" || req.AccountCode == "" || req.Title == "" {
		return fmt.Errorf("%w: tahun ajaran, departemen, kode akun COA, dan judul RAB wajib diisi", ErrValidation)
	}
	if req.PlannedAmount < 0 {
		return fmt.Errorf("%w: nominal anggaran tidak boleh negatif", ErrValidation)
	}
	if _, err := s.repo.GetCOA(ctx, exec, req.AccountCode); err != nil {
		if err == ErrNotFound {
			return fmt.Errorf("%w: kode akun COA %s tidak ditemukan", ErrValidation, req.AccountCode)
		}
		return err
	}
	return nil
}

func (s *Service) CreateBudget(ctx context.Context, actor iam.ActorContext, req SaveBudgetRequest) (int64, error) {
	var id int64
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.validateBudgetReq(ctx, tx, &req); err != nil {
			return err
		}
		var err error
		id, err = s.repo.CreateBudget(ctx, tx, req)
		if err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "CREATE", "department_budgets", int(id), nil, req, "Buat RAB "+req.Department+": "+req.Title)
	})
	return id, err
}

func (s *Service) UpdateBudget(ctx context.Context, actor iam.ActorContext, id int, req SaveBudgetRequest) error {
	if id <= 0 {
		return fmt.Errorf("%w: ID RAB tidak valid", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.validateBudgetReq(ctx, tx, &req); err != nil {
			return err
		}
		if err := s.repo.UpdateBudget(ctx, tx, id, req); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "UPDATE", "department_budgets", id, nil, req, "Perbarui RAB #"+fmt.Sprintf("%d", id))
	})
}

func (s *Service) ApproveBudget(ctx context.Context, actor iam.ActorContext, id int) error {
	if id <= 0 || actor.UserID <= 0 {
		return fmt.Errorf("%w: ID RAB atau user tidak valid", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.repo.ApproveBudget(ctx, tx, id, actor.UserID); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "APPROVE", "department_budgets", id, nil, map[string]any{"approved_by": actor.UserID}, "Setujui RAB Departemen")
	})
}

func (s *Service) DeleteBudget(ctx context.Context, actor iam.ActorContext, id int) error {
	if id <= 0 {
		return fmt.Errorf("%w: ID RAB tidak valid", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.repo.DeleteBudget(ctx, tx, id); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, actor, "DELETE", "department_budgets", id, nil, nil, "Hapus RAB Departemen")
	})
}

// RecordSarprasExpenseTx inserts a finance_expenses row + balanced double-entry
// finance_journal_entries inside an existing transaction and returns the new finance_expense_id.
func RecordSarprasExpenseTx(
	ctx context.Context,
	tx *sql.Tx,
	category string,
	accountCode string,
	accountName string,
	amount int64,
	method string,
	expenseDate string,
	description string,
	recordedBy string,
) (int64, string, error) {
	if amount <= 0 {
		return 0, "", nil
	}
	if strings.TrimSpace(accountCode) == "" {
		accountCode = "5101"
	}
	if strings.TrimSpace(accountName) == "" {
		accountName = "Beban Operasional Sekolah"
	}
	method = strings.ToLower(strings.TrimSpace(method))
	if method == "" {
		method = "cash"
	}
	cashCode, cashName := "1101", "Kas Tunai"
	if method == "transfer" {
		cashCode, cashName = "1102", "Kas Bank / Transfer"
	} else if method == "qris" {
		cashCode, cashName = "1103", "Kas QRIS / Payment Gateway"
	}
	expenseDate = strings.TrimSpace(expenseDate)
	if len(expenseDate) >= 10 {
		expenseDate = expenseDate[:10]
	} else {
		expenseDate = time.Now().Format("2006-01-02")
	}
	if strings.TrimSpace(recordedBy) == "" {
		recordedBy = "Sarpras"
	}

	expNo := fmt.Sprintf("EXP-SRP-%s-%s", time.Now().Format("20060102"), randomRefHex(3))
	res, err := tx.ExecContext(ctx, `
		INSERT INTO finance_expenses (expense_no, category, account_code, department, amount, method, description, expense_date, recorded_by)
		VALUES (?, ?, ?, 'Sarpras', ?, ?, ?, ?, ?)
	`, expNo, category, accountCode, amount, method, description, expenseDate, recordedBy)
	if err != nil {
		return 0, "", err
	}
	expID, err := res.LastInsertId()
	if err != nil {
		return 0, "", err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO finance_journal_entries (tx_ref, entry_date, account_code, account_name, debit, credit, description, created_by)
		VALUES (?, ?, ?, ?, ?, 0, ?, ?)
	`, expNo, expenseDate, accountCode, accountName, amount, description, recordedBy); err != nil {
		return 0, "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO finance_journal_entries (tx_ref, entry_date, account_code, account_name, debit, credit, description, created_by)
		VALUES (?, ?, ?, ?, 0, ?, ?, ?)
	`, expNo, expenseDate, cashCode, cashName, amount, description, recordedBy); err != nil {
		return 0, "", err
	}

	return expID, expNo, nil
}
