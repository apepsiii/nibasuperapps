package finance

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

type Repository struct {
	db      *sql.DB
	dialect shared.Dialect
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{
		db:      db,
		dialect: shared.DetectDialect(db),
	}
}

func (r *Repository) castType() string {
	if r.dialect.IsMySQL() {
		return "CHAR"
	}
	return "TEXT"
}

func (r *Repository) ListCOA(ctx context.Context, exec shared.SQLExecutor, activeOnly bool) ([]COAAccount, error) {
	query := `SELECT code, name, account_type, parent_code, is_active FROM coa_accounts WHERE 1=1`
	if activeOnly {
		query += ` AND is_active = 1`
	}
	query += ` ORDER BY code ASC`

	rows, err := exec.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]COAAccount, 0)
	for rows.Next() {
		var item COAAccount
		var parent sql.NullString
		var active int
		if err := rows.Scan(&item.Code, &item.Name, &item.Type, &parent, &active); err != nil {
			return nil, err
		}
		if parent.Valid && parent.String != "" {
			p := parent.String
			item.ParentCode = &p
		}
		item.IsActive = active == 1
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) GetCOA(ctx context.Context, exec shared.SQLExecutor, code string) (COAAccount, error) {
	var item COAAccount
	var parent sql.NullString
	var active int
	err := exec.QueryRowContext(ctx,
		`SELECT code, name, account_type, parent_code, is_active FROM coa_accounts WHERE code = ?`,
		code,
	).Scan(&item.Code, &item.Name, &item.Type, &parent, &active)
	if err == sql.ErrNoRows {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	if parent.Valid && parent.String != "" {
		p := parent.String
		item.ParentCode = &p
	}
	item.IsActive = active == 1
	return item, nil
}

func (r *Repository) UpsertCOA(ctx context.Context, exec shared.SQLExecutor, req UpsertCOARequest) error {
	active := 1
	if req.IsActive != nil && !*req.IsActive {
		active = 0
	}
	var parent sql.NullString
	if req.ParentCode != nil && strings.TrimSpace(*req.ParentCode) != "" {
		parent = sql.NullString{String: strings.TrimSpace(*req.ParentCode), Valid: true}
	}

	if r.dialect.IsMySQL() {
		_, err := exec.ExecContext(ctx, `
			INSERT INTO coa_accounts (code, name, account_type, parent_code, is_active)
			VALUES (?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE name = VALUES(name), account_type = VALUES(account_type), parent_code = VALUES(parent_code), is_active = VALUES(is_active)
		`, req.Code, req.Name, req.Type, parent, active)
		return err
	}
	_, err := exec.ExecContext(ctx, `
		INSERT INTO coa_accounts (code, name, account_type, parent_code, is_active)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(code) DO UPDATE SET name = excluded.name, account_type = excluded.account_type, parent_code = excluded.parent_code, is_active = excluded.is_active
	`, req.Code, req.Name, req.Type, parent, active)
	return err
}

func (r *Repository) DeleteCOA(ctx context.Context, exec shared.SQLExecutor, code string) error {
	var usedBudgets, usedExpenses, usedJournal int
	_ = exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM department_budgets WHERE account_code = ?`, code).Scan(&usedBudgets)
	_ = exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM finance_expenses WHERE account_code = ?`, code).Scan(&usedExpenses)
	_ = exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM finance_journal_entries WHERE account_code = ?`, code).Scan(&usedJournal)
	if usedBudgets > 0 || usedExpenses > 0 || usedJournal > 0 {
		return fmt.Errorf("%w: akun COA %s sudah dipakai pada anggaran/jurnal/pengeluaran", ErrConflict, code)
	}
	res, err := exec.ExecContext(ctx, `DELETE FROM coa_accounts WHERE code = ?`, code)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) ListBudgets(ctx context.Context, exec shared.SQLExecutor, academicYearID int, department string) ([]DepartmentBudget, error) {
	query := `
		SELECT b.id, b.academic_year_id, COALESCE(ay.name, ''), b.department, b.account_code, COALESCE(ca.name, ''),
		       b.title, b.planned_amount, b.approved_by_user_id, COALESCE(u.full_name, '')
		FROM department_budgets b
		LEFT JOIN academic_years ay ON ay.id = b.academic_year_id
		LEFT JOIN coa_accounts ca ON ca.code = b.account_code
		LEFT JOIN users u ON u.id = b.approved_by_user_id
		WHERE 1=1`
	var args []any
	if academicYearID > 0 {
		query += ` AND b.academic_year_id = ?`
		args = append(args, academicYearID)
	}
	if strings.TrimSpace(department) != "" {
		query += ` AND b.department = ?`
		args = append(args, strings.TrimSpace(department))
	}
	query += ` ORDER BY b.academic_year_id DESC, b.department ASC, b.id DESC`

	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]DepartmentBudget, 0)
	for rows.Next() {
		var b DepartmentBudget
		var appID sql.NullInt64
		if err := rows.Scan(
			&b.ID, &b.AcademicYearID, &b.AcademicYearName, &b.Department, &b.AccountCode, &b.AccountName,
			&b.Title, &b.PlannedAmount, &appID, &b.ApprovedByName,
		); err != nil {
			return nil, err
		}
		if appID.Valid {
			v := int(appID.Int64)
			b.ApprovedByUserID = &v
		}
		list = append(list, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return list, nil
	}

	// Batch compute realization from finance_expenses (zero N+1) grouped by (account_code, department)
	expRows, err := exec.QueryContext(ctx, `
		SELECT account_code, COALESCE(department, ''), COALESCE(SUM(amount), 0)
		FROM finance_expenses
		GROUP BY account_code, COALESCE(department, '')
	`)
	if err == nil {
		defer expRows.Close()
		byAccDept := make(map[string]int64)
		byAccOnly := make(map[string]int64)
		for expRows.Next() {
			var acc, dept string
			var total int64
			if expRows.Scan(&acc, &dept, &total) == nil {
				byAccDept[acc+"|"+dept] += total
				byAccOnly[acc] += total
			}
		}
		for i := range list {
			key := list[i].AccountCode + "|" + list[i].Department
			if val, ok := byAccDept[key]; ok {
				list[i].RealizedAmount = val
			} else if val, ok := byAccOnly[list[i].AccountCode]; ok && list[i].Department == "" {
				list[i].RealizedAmount = val
			}
			list[i].RemainingAmount = list[i].PlannedAmount - list[i].RealizedAmount
		}
	}

	return list, nil
}

func (r *Repository) CreateBudget(ctx context.Context, exec shared.SQLExecutor, req SaveBudgetRequest) (int64, error) {
	res, err := exec.ExecContext(ctx, `
		INSERT INTO department_budgets (academic_year_id, department, account_code, title, planned_amount)
		VALUES (?, ?, ?, ?, ?)
	`, req.AcademicYearID, req.Department, req.AccountCode, req.Title, req.PlannedAmount)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) UpdateBudget(ctx context.Context, exec shared.SQLExecutor, id int, req SaveBudgetRequest) error {
	res, err := exec.ExecContext(ctx, `
		UPDATE department_budgets
		SET academic_year_id = ?, department = ?, account_code = ?, title = ?, planned_amount = ?
		WHERE id = ?
	`, req.AcademicYearID, req.Department, req.AccountCode, req.Title, req.PlannedAmount, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) ApproveBudget(ctx context.Context, exec shared.SQLExecutor, id, userID int) error {
	res, err := exec.ExecContext(ctx, `UPDATE department_budgets SET approved_by_user_id = ? WHERE id = ?`, userID, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteBudget(ctx context.Context, exec shared.SQLExecutor, id int) error {
	res, err := exec.ExecContext(ctx, `DELETE FROM department_budgets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	return nil
}
