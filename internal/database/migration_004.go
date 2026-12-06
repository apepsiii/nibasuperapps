package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

func bigIntCastExpr(d shared.Dialect, expr string) string {
	if d.IsMySQL() {
		return fmt.Sprintf("CAST(ROUND(COALESCE(%s, 0)) AS SIGNED)", expr)
	}
	return fmt.Sprintf("CAST(ROUND(COALESCE(%s, 0)) AS INTEGER)", expr)
}

func sqliteTableCols(ctx context.Context, exec shared.SQLExecutor, table string) (bool, map[string]bool, error) {
	exists, err := shared.TableExists(ctx, exec, shared.DialectSQLite, table)
	if err != nil || !exists {
		return false, nil, err
	}
	rows, err := exec.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return true, nil, err
	}
	defer rows.Close()
	cols := make(map[string]bool)
	for rows.Next() {
		var (
			cid     int
			name    string
			colType string
			notNull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return true, nil, err
		}
		cols[name] = true
	}
	return true, cols, rows.Err()
}

func colExprOrDefault(cols map[string]bool, col, fallbackExpr string) string {
	if cols[col] {
		return col
	}
	return fallbackExpr
}

func sqliteRebuildTable(
	ctx context.Context,
	exec shared.SQLExecutor,
	table string,
	createTargetDDL string,
	selectCols []string,
	insertCols []string,
	postIndexes []string,
) error {
	exists, _, err := sqliteTableCols(ctx, exec, table)
	if err != nil {
		return err
	}
	if !exists {
		if _, err := exec.ExecContext(ctx, createTargetDDL); err != nil {
			return fmt.Errorf("create %s: %w", table, err)
		}
		for _, idx := range postIndexes {
			if _, err := exec.ExecContext(ctx, idx); err != nil {
				return fmt.Errorf("index on %s: %w", table, err)
			}
		}
		return nil
	}

	tmpName := table + "_v2_mig004_tmp"
	if _, err := exec.ExecContext(ctx, "DROP TABLE IF EXISTS "+tmpName); err != nil {
		return err
	}
	var tmpDDL string
	if strings.Contains(createTargetDDL, "CREATE TABLE IF NOT EXISTS "+table) {
		tmpDDL = strings.Replace(createTargetDDL, "CREATE TABLE IF NOT EXISTS "+table, "CREATE TABLE "+tmpName, 1)
	} else {
		tmpDDL = strings.Replace(createTargetDDL, "CREATE TABLE "+table, "CREATE TABLE "+tmpName, 1)
	}
	if _, err := exec.ExecContext(ctx, tmpDDL); err != nil {
		return fmt.Errorf("create tmp %s: %w", tmpName, err)
	}

	copySQL := fmt.Sprintf(
		"INSERT INTO %s (%s) SELECT %s FROM %s",
		tmpName,
		strings.Join(insertCols, ", "),
		strings.Join(selectCols, ", "),
		table,
	)
	if _, err := exec.ExecContext(ctx, copySQL); err != nil {
		return fmt.Errorf("copy %s -> %s: %w", table, tmpName, err)
	}
	if _, err := exec.ExecContext(ctx, "DROP TABLE "+table); err != nil {
		return fmt.Errorf("drop old %s: %w", table, err)
	}
	if _, err := exec.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s RENAME TO %s", tmpName, table)); err != nil {
		return fmt.Errorf("rename %s -> %s: %w", tmpName, table, err)
	}
	for _, idx := range postIndexes {
		if _, err := exec.ExecContext(ctx, idx); err != nil {
			return fmt.Errorf("recreate index on %s: %w", table, err)
		}
	}
	return nil
}

func mysqlAddFKIfNotExists(ctx context.Context, exec shared.SQLExecutor, table, constraintName, fkClause string) error {
	var count int
	err := exec.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM INFORMATION_SCHEMA.TABLE_CONSTRAINTS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND CONSTRAINT_NAME = ?`,
		table, constraintName,
	).Scan(&count)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err = exec.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s %s", table, constraintName, fkClause))
	return err
}

func buildMigration004PrereqDDL(d shared.Dialect) []string {
	pk := d.AutoIncrementPK()
	intT := intColType(d)
	boolT := d.BooleanType()
	opts := d.TableOptions()

	return []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS asset_categories (
			id %s,
			code VARCHAR(40) NOT NULL UNIQUE,
			name VARCHAR(120) NOT NULL,
			description TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)%s`, pk, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS asset_funding_sources (
			id %s,
			code VARCHAR(40) NOT NULL UNIQUE,
			name VARCHAR(120) NOT NULL,
			description TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)%s`, pk, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS asset_locations (
			id %s,
			code VARCHAR(40) NOT NULL UNIQUE,
			name VARCHAR(120) NOT NULL,
			type VARCHAR(60) DEFAULT '',
			capacity %s DEFAULT 0,
			pic_staff_id %s NULL,
			status VARCHAR(30) DEFAULT 'active',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NULL
		)%s`, pk, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS ppdb_periods (
			id %s,
			academic_year VARCHAR(30) NOT NULL,
			title VARCHAR(150) NOT NULL,
			is_active %s NOT NULL DEFAULT 1,
			start_date VARCHAR(20) DEFAULT '',
			end_date VARCHAR(20) DEFAULT ''
		)%s`, pk, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS ppdb_applicants (
			id %s,
			period_id %s NOT NULL,
			reg_number VARCHAR(40) NOT NULL UNIQUE,
			name VARCHAR(150) NOT NULL,
			nisn VARCHAR(30) DEFAULT '',
			phone VARCHAR(30) DEFAULT '',
			origin_school VARCHAR(150) DEFAULT '',
			major_id %s NOT NULL,
			attachment_url VARCHAR(500) DEFAULT '',
			status VARCHAR(20) NOT NULL DEFAULT 'pending',
			converted_student_id %s NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (period_id) REFERENCES ppdb_periods(id) ON DELETE CASCADE,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE CASCADE
		)%s`, pk, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS parent_sessions (
			token VARCHAR(128) PRIMARY KEY,
			parent_phone VARCHAR(30) NOT NULL,
			parent_name VARCHAR(150) DEFAULT '',
			student_id %s NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)%s`, intT, opts),
	}
}

func convertFinanceAndSarprasToBigInt(ctx context.Context, exec shared.SQLExecutor, d shared.Dialect) error {
	if d.IsMySQL() {
		return convertFinanceAndSarprasMySQL(ctx, exec, d)
	}
	return convertFinanceAndSarprasSQLite(ctx, exec, d)
}

func convertFinanceAndSarprasSQLite(ctx context.Context, exec shared.SQLExecutor, d shared.Dialect) error {
	castBig := func(expr string) string { return bigIntCastExpr(d, expr) }

	// 1. fee_types
	_, cols, err := sqliteTableCols(ctx, exec, "fee_types")
	if err != nil {
		return err
	}
	if err := sqliteRebuildTable(
		ctx, exec, "fee_types",
		`CREATE TABLE IF NOT EXISTS fee_types (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name VARCHAR(120) NOT NULL UNIQUE,
			default_amount BIGINT NOT NULL DEFAULT 0,
			is_monthly INTEGER NOT NULL DEFAULT 1,
			billing_cycle VARCHAR(20) NOT NULL DEFAULT 'monthly',
			allow_partial INTEGER NOT NULL DEFAULT 0,
			min_installment BIGINT NOT NULL DEFAULT 0
		)`,
		[]string{
			"id", "name",
			castBig(colExprOrDefault(cols, "default_amount", "0")),
			colExprOrDefault(cols, "is_monthly", "1"),
			colExprOrDefault(cols, "billing_cycle", "'monthly'"),
			colExprOrDefault(cols, "allow_partial", "0"),
			castBig(colExprOrDefault(cols, "min_installment", "0")),
		},
		[]string{"id", "name", "default_amount", "is_monthly", "billing_cycle", "allow_partial", "min_installment"},
		nil,
	); err != nil {
		return err
	}

	// 2. fee_tariffs
	_, cols, err = sqliteTableCols(ctx, exec, "fee_tariffs")
	if err != nil {
		return err
	}
	if err := sqliteRebuildTable(
		ctx, exec, "fee_tariffs",
		`CREATE TABLE IF NOT EXISTS fee_tariffs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			fee_type_id INTEGER NOT NULL,
			academic_year VARCHAR(30) NOT NULL,
			grade_level VARCHAR(10) NOT NULL DEFAULT 'ALL',
			major_id INTEGER NULL,
			amount BIGINT NOT NULL DEFAULT 0,
			FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE SET NULL,
			UNIQUE(fee_type_id, academic_year, grade_level, major_id)
		)`,
		[]string{
			"id", "fee_type_id", "academic_year",
			colExprOrDefault(cols, "grade_level", "'ALL'"),
			colExprOrDefault(cols, "major_id", "NULL"),
			castBig(colExprOrDefault(cols, "amount", "0")),
		},
		[]string{"id", "fee_type_id", "academic_year", "grade_level", "major_id", "amount"},
		nil,
	); err != nil {
		return err
	}

	// 3. student_invoices (BIGINT + DATE due_date + nullable student_id + ppdb_applicant_id)
	_, cols, err = sqliteTableCols(ctx, exec, "student_invoices")
	if err != nil {
		return err
	}
	dueExpr := "NULL"
	if cols["due_date"] {
		dueExpr = "CASE WHEN TRIM(COALESCE(due_date,'')) = '' OR LENGTH(TRIM(due_date)) < 10 THEN NULL ELSE SUBSTR(TRIM(due_date), 1, 10) END"
	}
	if err := sqliteRebuildTable(
		ctx, exec, "student_invoices",
		`CREATE TABLE IF NOT EXISTS student_invoices (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			invoice_no VARCHAR(50) DEFAULT '',
			student_id INTEGER NULL,
			ppdb_applicant_id INTEGER NULL,
			class_id INTEGER DEFAULT 0,
			academic_year VARCHAR(30) NOT NULL DEFAULT '2026/2027',
			fee_type_id INTEGER NOT NULL,
			period VARCHAR(40) NOT NULL,
			gross_amount BIGINT NOT NULL DEFAULT 0,
			discount_amount BIGINT NOT NULL DEFAULT 0,
			discount_reason VARCHAR(255) DEFAULT '',
			amount BIGINT NOT NULL DEFAULT 0,
			paid_amount BIGINT NOT NULL DEFAULT 0,
			status VARCHAR(20) NOT NULL DEFAULT 'unpaid',
			due_date DATE NULL,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (ppdb_applicant_id) REFERENCES ppdb_applicants(id) ON DELETE CASCADE,
			FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE,
			UNIQUE(student_id, fee_type_id, academic_year, period)
		)`,
		[]string{
			"id",
			colExprOrDefault(cols, "invoice_no", "''"),
			colExprOrDefault(cols, "student_id", "NULL"),
			colExprOrDefault(cols, "ppdb_applicant_id", "NULL"),
			colExprOrDefault(cols, "class_id", "0"),
			colExprOrDefault(cols, "academic_year", "'2026/2027'"),
			"fee_type_id",
			"period",
			castBig(colExprOrDefault(cols, "gross_amount", "0")),
			castBig(colExprOrDefault(cols, "discount_amount", "0")),
			colExprOrDefault(cols, "discount_reason", "''"),
			castBig(colExprOrDefault(cols, "amount", "0")),
			castBig(colExprOrDefault(cols, "paid_amount", "0")),
			colExprOrDefault(cols, "status", "'unpaid'"),
			dueExpr,
		},
		[]string{"id", "invoice_no", "student_id", "ppdb_applicant_id", "class_id", "academic_year", "fee_type_id", "period", "gross_amount", "discount_amount", "discount_reason", "amount", "paid_amount", "status", "due_date"},
		[]string{
			`CREATE INDEX IF NOT EXISTS idx_invoices_ppdb_applicant ON student_invoices(ppdb_applicant_id, status)`,
			`CREATE INDEX IF NOT EXISTS idx_invoices_status_due ON student_invoices(status, due_date)`,
			`CREATE INDEX IF NOT EXISTS idx_invoices_student_status ON student_invoices(student_id, status)`,
		},
	); err != nil {
		return err
	}

	// 4. payment_transactions (BIGINT + nullable student_id + ppdb_applicant_id)
	_, cols, err = sqliteTableCols(ctx, exec, "payment_transactions")
	if err != nil {
		return err
	}
	if err := sqliteRebuildTable(
		ctx, exec, "payment_transactions",
		`CREATE TABLE IF NOT EXISTS payment_transactions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			receipt_no VARCHAR(60) NOT NULL UNIQUE,
			student_id INTEGER NULL,
			ppdb_applicant_id INTEGER NULL,
			total_amount BIGINT NOT NULL DEFAULT 0,
			method VARCHAR(30) NOT NULL DEFAULT 'cash',
			note TEXT DEFAULT '',
			recorded_by VARCHAR(100) DEFAULT 'Admin',
			paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			voided_at DATETIME NULL,
			void_reason VARCHAR(255) DEFAULT '',
			voided_by VARCHAR(100) DEFAULT '',
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (ppdb_applicant_id) REFERENCES ppdb_applicants(id) ON DELETE SET NULL
		)`,
		[]string{
			"id", "receipt_no",
			colExprOrDefault(cols, "student_id", "NULL"),
			colExprOrDefault(cols, "ppdb_applicant_id", "NULL"),
			castBig(colExprOrDefault(cols, "total_amount", "0")),
			colExprOrDefault(cols, "method", "'cash'"),
			colExprOrDefault(cols, "note", "''"),
			colExprOrDefault(cols, "recorded_by", "'Admin'"),
			colExprOrDefault(cols, "paid_at", "CURRENT_TIMESTAMP"),
			colExprOrDefault(cols, "voided_at", "NULL"),
			colExprOrDefault(cols, "void_reason", "''"),
			colExprOrDefault(cols, "voided_by", "''"),
		},
		[]string{"id", "receipt_no", "student_id", "ppdb_applicant_id", "total_amount", "method", "note", "recorded_by", "paid_at", "voided_at", "void_reason", "voided_by"},
		[]string{
			`CREATE INDEX IF NOT EXISTS idx_pt_student_paid ON payment_transactions(student_id, paid_at)`,
		},
	); err != nil {
		return err
	}

	// 5. fee_payments
	_, cols, err = sqliteTableCols(ctx, exec, "fee_payments")
	if err != nil {
		return err
	}
	if err := sqliteRebuildTable(
		ctx, exec, "fee_payments",
		`CREATE TABLE IF NOT EXISTS fee_payments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			transaction_id INTEGER DEFAULT 0,
			invoice_id INTEGER NOT NULL,
			installment_no INTEGER NOT NULL DEFAULT 1,
			amount BIGINT NOT NULL DEFAULT 0,
			method VARCHAR(30) NOT NULL DEFAULT 'cash',
			paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			recorded_by VARCHAR(100) DEFAULT '',
			receipt_no VARCHAR(60) NOT NULL,
			is_voided INTEGER NOT NULL DEFAULT 0,
			FOREIGN KEY (invoice_id) REFERENCES student_invoices(id) ON DELETE CASCADE
		)`,
		[]string{
			"id",
			colExprOrDefault(cols, "transaction_id", "0"),
			"invoice_id",
			colExprOrDefault(cols, "installment_no", "1"),
			castBig(colExprOrDefault(cols, "amount", "0")),
			colExprOrDefault(cols, "method", "'cash'"),
			colExprOrDefault(cols, "paid_at", "CURRENT_TIMESTAMP"),
			colExprOrDefault(cols, "recorded_by", "''"),
			"receipt_no",
			colExprOrDefault(cols, "is_voided", "0"),
		},
		[]string{"id", "transaction_id", "invoice_id", "installment_no", "amount", "method", "paid_at", "recorded_by", "receipt_no", "is_voided"},
		[]string{
			`CREATE INDEX IF NOT EXISTS idx_fp_tx_voided ON fee_payments(transaction_id, is_voided)`,
		},
	); err != nil {
		return err
	}

	// 6. student_savings_accounts
	_, cols, err = sqliteTableCols(ctx, exec, "student_savings_accounts")
	if err != nil {
		return err
	}
	if err := sqliteRebuildTable(
		ctx, exec, "student_savings_accounts",
		`CREATE TABLE IF NOT EXISTS student_savings_accounts (
			student_id INTEGER PRIMARY KEY,
			balance BIGINT NOT NULL DEFAULT 0,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		[]string{
			"student_id",
			castBig(colExprOrDefault(cols, "balance", "0")),
			colExprOrDefault(cols, "updated_at", "CURRENT_TIMESTAMP"),
		},
		[]string{"student_id", "balance", "updated_at"},
		nil,
	); err != nil {
		return err
	}

	// 7. student_savings_transactions
	_, cols, err = sqliteTableCols(ctx, exec, "student_savings_transactions")
	if err != nil {
		return err
	}
	if err := sqliteRebuildTable(
		ctx, exec, "student_savings_transactions",
		`CREATE TABLE IF NOT EXISTS student_savings_transactions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tx_no VARCHAR(60) NOT NULL UNIQUE,
			student_id INTEGER NOT NULL,
			tx_type VARCHAR(20) NOT NULL,
			amount BIGINT NOT NULL DEFAULT 0,
			balance_after BIGINT NOT NULL DEFAULT 0,
			note TEXT DEFAULT '',
			recorded_by VARCHAR(100) DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		[]string{
			"id", "tx_no", "student_id", "tx_type",
			castBig(colExprOrDefault(cols, "amount", "0")),
			castBig(colExprOrDefault(cols, "balance_after", "0")),
			colExprOrDefault(cols, "note", "''"),
			colExprOrDefault(cols, "recorded_by", "'Admin'"),
			colExprOrDefault(cols, "created_at", "CURRENT_TIMESTAMP"),
		},
		[]string{"id", "tx_no", "student_id", "tx_type", "amount", "balance_after", "note", "recorded_by", "created_at"},
		nil,
	); err != nil {
		return err
	}

	// 8. finance_journal_entries (BIGINT + DATE entry_date)
	_, cols, err = sqliteTableCols(ctx, exec, "finance_journal_entries")
	if err != nil {
		return err
	}
	entryDateExpr := "DATE('now')"
	if cols["entry_date"] {
		entryDateExpr = "CASE WHEN TRIM(COALESCE(entry_date,'')) = '' OR LENGTH(TRIM(entry_date)) < 10 THEN DATE('now') ELSE SUBSTR(TRIM(entry_date), 1, 10) END"
	}
	if err := sqliteRebuildTable(
		ctx, exec, "finance_journal_entries",
		`CREATE TABLE IF NOT EXISTS finance_journal_entries (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tx_ref VARCHAR(60) NOT NULL,
			entry_date DATE NOT NULL,
			account_code VARCHAR(20) NOT NULL,
			account_name VARCHAR(100) NOT NULL,
			debit BIGINT NOT NULL DEFAULT 0,
			credit BIGINT NOT NULL DEFAULT 0,
			description TEXT DEFAULT '',
			created_by VARCHAR(100) DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		[]string{
			"id", "tx_ref", entryDateExpr, "account_code", "account_name",
			castBig(colExprOrDefault(cols, "debit", "0")),
			castBig(colExprOrDefault(cols, "credit", "0")),
			colExprOrDefault(cols, "description", "''"),
			colExprOrDefault(cols, "created_by", "'Admin'"),
			colExprOrDefault(cols, "created_at", "CURRENT_TIMESTAMP"),
		},
		[]string{"id", "tx_ref", "entry_date", "account_code", "account_name", "debit", "credit", "description", "created_by", "created_at"},
		[]string{
			`CREATE INDEX IF NOT EXISTS idx_fje_txref ON finance_journal_entries(tx_ref)`,
			`CREATE INDEX IF NOT EXISTS idx_fje_entry_date_acc ON finance_journal_entries(entry_date, account_code)`,
		},
	); err != nil {
		return err
	}

	// 9. finance_expenses (BIGINT + DATE expense_date + account_code + department)
	_, cols, err = sqliteTableCols(ctx, exec, "finance_expenses")
	if err != nil {
		return err
	}
	expDateExpr := "DATE('now')"
	if cols["expense_date"] {
		expDateExpr = "CASE WHEN TRIM(COALESCE(expense_date,'')) = '' OR LENGTH(TRIM(expense_date)) < 10 THEN DATE('now') ELSE SUBSTR(TRIM(expense_date), 1, 10) END"
	}
	if err := sqliteRebuildTable(
		ctx, exec, "finance_expenses",
		`CREATE TABLE IF NOT EXISTS finance_expenses (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			expense_no VARCHAR(60) NOT NULL UNIQUE,
			category VARCHAR(80) NOT NULL,
			account_code VARCHAR(20) NOT NULL DEFAULT '5101',
			department VARCHAR(80) DEFAULT '',
			amount BIGINT NOT NULL DEFAULT 0,
			method VARCHAR(30) NOT NULL DEFAULT 'cash',
			description TEXT DEFAULT '',
			expense_date DATE NOT NULL,
			recorded_by VARCHAR(100) DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		[]string{
			"id", "expense_no", "category",
			colExprOrDefault(cols, "account_code", "'5101'"),
			colExprOrDefault(cols, "department", "''"),
			castBig(colExprOrDefault(cols, "amount", "0")),
			colExprOrDefault(cols, "method", "'cash'"),
			colExprOrDefault(cols, "description", "''"),
			expDateExpr,
			colExprOrDefault(cols, "recorded_by", "'Admin'"),
			colExprOrDefault(cols, "created_at", "CURRENT_TIMESTAMP"),
		},
		[]string{"id", "expense_no", "category", "account_code", "department", "amount", "method", "description", "expense_date", "recorded_by", "created_at"},
		[]string{
			`CREATE INDEX IF NOT EXISTS idx_fexp_date_dept ON finance_expenses(expense_date, department)`,
		},
	); err != nil {
		return err
	}

	// 10. exam_periods (max_unpaid_amount BIGINT)
	existsEP, cols, err := sqliteTableCols(ctx, exec, "exam_periods")
	if err != nil {
		return err
	}
	if existsEP {
		if err := sqliteRebuildTable(
			ctx, exec, "exam_periods",
			`CREATE TABLE IF NOT EXISTS exam_periods (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				academic_year VARCHAR(30) NOT NULL,
				semester INTEGER NOT NULL DEFAULT 1,
				title VARCHAR(150) NOT NULL,
				exam_type VARCHAR(20) NOT NULL DEFAULT 'SAS',
				start_date VARCHAR(20) DEFAULT '',
				end_date VARCHAR(20) DEFAULT '',
				is_active INTEGER NOT NULL DEFAULT 1,
				require_finance_clear INTEGER NOT NULL DEFAULT 1,
				max_unpaid_amount BIGINT NOT NULL DEFAULT 0,
				require_grade_clear INTEGER NOT NULL DEFAULT 1,
				min_task_completion_pct REAL NOT NULL DEFAULT 80
			)`,
			[]string{
				"id", "academic_year",
				colExprOrDefault(cols, "semester", "1"),
				"title",
				colExprOrDefault(cols, "exam_type", "'SAS'"),
				colExprOrDefault(cols, "start_date", "''"),
				colExprOrDefault(cols, "end_date", "''"),
				colExprOrDefault(cols, "is_active", "1"),
				colExprOrDefault(cols, "require_finance_clear", "1"),
				castBig(colExprOrDefault(cols, "max_unpaid_amount", "0")),
				colExprOrDefault(cols, "require_grade_clear", "1"),
				colExprOrDefault(cols, "min_task_completion_pct", "80"),
			},
			[]string{"id", "academic_year", "semester", "title", "exam_type", "start_date", "end_date", "is_active", "require_finance_clear", "max_unpaid_amount", "require_grade_clear", "min_task_completion_pct"},
			nil,
		); err != nil {
			return err
		}
	}

	// 11. assets (purchase_price BIGINT + finance_expense_id)
	_, cols, err = sqliteTableCols(ctx, exec, "assets")
	if err != nil {
		return err
	}
	if err := sqliteRebuildTable(
		ctx, exec, "assets",
		`CREATE TABLE IF NOT EXISTS assets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			inventory_code VARCHAR(80) NOT NULL UNIQUE,
			qr_code VARCHAR(120) UNIQUE,
			category_id INTEGER NOT NULL,
			name VARCHAR(180) NOT NULL,
			specification TEXT,
			brand VARCHAR(100),
			serial_number VARCHAR(100),
			acquisition_year INTEGER,
			acquisition_date DATE,
			purchase_price BIGINT NOT NULL DEFAULT 0,
			funding_source_id INTEGER,
			location_id INTEGER,
			pic_staff_id INTEGER,
			condition VARCHAR(30) DEFAULT 'good',
			quantity INTEGER DEFAULT 1,
			unit VARCHAR(30),
			notes TEXT,
			photo_url TEXT,
			is_borrowable INTEGER DEFAULT 0,
			finance_expense_id INTEGER NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME,
			created_by INTEGER,
			FOREIGN KEY (category_id) REFERENCES asset_categories(id),
			FOREIGN KEY (location_id) REFERENCES asset_locations(id),
			FOREIGN KEY (funding_source_id) REFERENCES asset_funding_sources(id),
			FOREIGN KEY (finance_expense_id) REFERENCES finance_expenses(id) ON DELETE SET NULL
		)`,
		[]string{
			"id", "inventory_code", "qr_code", "category_id", "name",
			colExprOrDefault(cols, "specification", "''"),
			colExprOrDefault(cols, "brand", "''"),
			colExprOrDefault(cols, "serial_number", "''"),
			colExprOrDefault(cols, "acquisition_year", "NULL"),
			colExprOrDefault(cols, "acquisition_date", "NULL"),
			castBig(colExprOrDefault(cols, "purchase_price", "0")),
			colExprOrDefault(cols, "funding_source_id", "NULL"),
			colExprOrDefault(cols, "location_id", "NULL"),
			colExprOrDefault(cols, "pic_staff_id", "NULL"),
			colExprOrDefault(cols, "condition", "'good'"),
			colExprOrDefault(cols, "quantity", "1"),
			colExprOrDefault(cols, "unit", "'unit'"),
			colExprOrDefault(cols, "notes", "''"),
			colExprOrDefault(cols, "photo_url", "''"),
			colExprOrDefault(cols, "is_borrowable", "0"),
			colExprOrDefault(cols, "finance_expense_id", "NULL"),
			colExprOrDefault(cols, "created_at", "CURRENT_TIMESTAMP"),
			colExprOrDefault(cols, "updated_at", "NULL"),
			colExprOrDefault(cols, "created_by", "NULL"),
		},
		[]string{"id", "inventory_code", "qr_code", "category_id", "name", "specification", "brand", "serial_number", "acquisition_year", "acquisition_date", "purchase_price", "funding_source_id", "location_id", "pic_staff_id", "condition", "quantity", "unit", "notes", "photo_url", "is_borrowable", "finance_expense_id", "created_at", "updated_at", "created_by"},
		nil,
	); err != nil {
		return err
	}

	// 12. asset_maintenance_tickets (cost BIGINT + finance_expense_id)
	_, cols, err = sqliteTableCols(ctx, exec, "asset_maintenance_tickets")
	if err != nil {
		return err
	}
	if err := sqliteRebuildTable(
		ctx, exec, "asset_maintenance_tickets",
		`CREATE TABLE IF NOT EXISTS asset_maintenance_tickets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ticket_number VARCHAR(60) NOT NULL UNIQUE,
			asset_id INTEGER,
			location_id INTEGER,
			title VARCHAR(180) NOT NULL,
			description TEXT NOT NULL,
			priority VARCHAR(20) DEFAULT 'medium',
			status VARCHAR(30) DEFAULT 'open',
			reported_by INTEGER NOT NULL,
			reported_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			assigned_to INTEGER,
			photo_urls TEXT,
			resolution_notes TEXT,
			resolved_at DATETIME,
			closed_at DATETIME,
			cost BIGINT NOT NULL DEFAULT 0,
			finance_expense_id INTEGER NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME,
			FOREIGN KEY (asset_id) REFERENCES assets(id),
			FOREIGN KEY (location_id) REFERENCES asset_locations(id),
			FOREIGN KEY (finance_expense_id) REFERENCES finance_expenses(id) ON DELETE SET NULL
		)`,
		[]string{
			"id", "ticket_number",
			colExprOrDefault(cols, "asset_id", "NULL"),
			colExprOrDefault(cols, "location_id", "NULL"),
			"title", "description",
			colExprOrDefault(cols, "priority", "'medium'"),
			colExprOrDefault(cols, "status", "'open'"),
			"reported_by",
			colExprOrDefault(cols, "reported_at", "CURRENT_TIMESTAMP"),
			colExprOrDefault(cols, "assigned_to", "NULL"),
			colExprOrDefault(cols, "photo_urls", "''"),
			colExprOrDefault(cols, "resolution_notes", "''"),
			colExprOrDefault(cols, "resolved_at", "NULL"),
			colExprOrDefault(cols, "closed_at", "NULL"),
			castBig(colExprOrDefault(cols, "cost", "0")),
			colExprOrDefault(cols, "finance_expense_id", "NULL"),
			colExprOrDefault(cols, "created_at", "CURRENT_TIMESTAMP"),
			colExprOrDefault(cols, "updated_at", "NULL"),
		},
		[]string{"id", "ticket_number", "asset_id", "location_id", "title", "description", "priority", "status", "reported_by", "reported_at", "assigned_to", "photo_urls", "resolution_notes", "resolved_at", "closed_at", "cost", "finance_expense_id", "created_at", "updated_at"},
		nil,
	); err != nil {
		return err
	}

	// 13. asset_disposals (book_value & disposal_value BIGINT)
	_, cols, err = sqliteTableCols(ctx, exec, "asset_disposals")
	if err != nil {
		return err
	}
	if err := sqliteRebuildTable(
		ctx, exec, "asset_disposals",
		`CREATE TABLE IF NOT EXISTS asset_disposals (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			asset_id INTEGER NOT NULL,
			disposal_date DATE NOT NULL,
			reason TEXT NOT NULL,
			description TEXT,
			book_value BIGINT NOT NULL DEFAULT 0,
			disposal_value BIGINT NOT NULL DEFAULT 0,
			approved_by INTEGER,
			approved_at DATETIME,
			document_url TEXT,
			created_by INTEGER NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (asset_id) REFERENCES assets(id)
		)`,
		[]string{
			"id", "asset_id", "disposal_date", "reason",
			colExprOrDefault(cols, "description", "''"),
			castBig(colExprOrDefault(cols, "book_value", "0")),
			castBig(colExprOrDefault(cols, "disposal_value", "0")),
			colExprOrDefault(cols, "approved_by", "NULL"),
			colExprOrDefault(cols, "approved_at", "NULL"),
			colExprOrDefault(cols, "document_url", "''"),
			"created_by",
			colExprOrDefault(cols, "created_at", "CURRENT_TIMESTAMP"),
		},
		[]string{"id", "asset_id", "disposal_date", "reason", "description", "book_value", "disposal_value", "approved_by", "approved_at", "document_url", "created_by", "created_at"},
		nil,
	); err != nil {
		return err
	}

	return nil
}

func convertFinanceAndSarprasMySQL(ctx context.Context, exec shared.SQLExecutor, d shared.Dialect) error {
	opts := d.TableOptions()

	ensureAndAlter := []struct {
		table     string
		createDDL string
		preUpdates []string
		alters    []string
	}{
		{
			table: "fee_types",
			createDDL: `CREATE TABLE IF NOT EXISTS fee_types (
				id INT PRIMARY KEY AUTO_INCREMENT,
				name VARCHAR(120) NOT NULL UNIQUE,
				default_amount BIGINT NOT NULL DEFAULT 0,
				is_monthly TINYINT(1) NOT NULL DEFAULT 1,
				billing_cycle VARCHAR(20) NOT NULL DEFAULT 'monthly',
				allow_partial TINYINT(1) NOT NULL DEFAULT 0,
				min_installment BIGINT NOT NULL DEFAULT 0
			)` + opts,
			preUpdates: []string{
				`UPDATE fee_types SET default_amount = ROUND(COALESCE(default_amount, 0)), min_installment = ROUND(COALESCE(min_installment, 0))`,
			},
			alters: []string{
				`ALTER TABLE fee_types MODIFY COLUMN default_amount BIGINT NOT NULL DEFAULT 0, MODIFY COLUMN min_installment BIGINT NOT NULL DEFAULT 0`,
			},
		},
		{
			table: "fee_tariffs",
			createDDL: `CREATE TABLE IF NOT EXISTS fee_tariffs (
				id INT PRIMARY KEY AUTO_INCREMENT,
				fee_type_id INT NOT NULL,
				academic_year VARCHAR(30) NOT NULL,
				grade_level VARCHAR(10) NOT NULL DEFAULT 'ALL',
				major_id INT NULL,
				amount BIGINT NOT NULL DEFAULT 0,
				FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE,
				FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE SET NULL,
				UNIQUE KEY uq_fee_tariff (fee_type_id, academic_year, grade_level, major_id)
			)` + opts,
			preUpdates: []string{
				`UPDATE fee_tariffs SET amount = ROUND(COALESCE(amount, 0))`,
			},
			alters: []string{
				`ALTER TABLE fee_tariffs MODIFY COLUMN amount BIGINT NOT NULL DEFAULT 0`,
			},
		},
		{
			table: "student_invoices",
			createDDL: `CREATE TABLE IF NOT EXISTS student_invoices (
				id INT PRIMARY KEY AUTO_INCREMENT,
				invoice_no VARCHAR(50) DEFAULT '',
				student_id INT NULL,
				ppdb_applicant_id INT NULL,
				class_id INT DEFAULT 0,
				academic_year VARCHAR(30) NOT NULL DEFAULT '2026/2027',
				fee_type_id INT NOT NULL,
				period VARCHAR(40) NOT NULL,
				gross_amount BIGINT NOT NULL DEFAULT 0,
				discount_amount BIGINT NOT NULL DEFAULT 0,
				discount_reason VARCHAR(255) DEFAULT '',
				amount BIGINT NOT NULL DEFAULT 0,
				paid_amount BIGINT NOT NULL DEFAULT 0,
				status VARCHAR(20) NOT NULL DEFAULT 'unpaid',
				due_date DATE NULL,
				FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
				FOREIGN KEY (ppdb_applicant_id) REFERENCES ppdb_applicants(id) ON DELETE CASCADE,
				FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE,
				UNIQUE KEY uq_student_invoice (student_id, fee_type_id, academic_year, period)
			)` + opts,
			preUpdates: []string{
				`UPDATE student_invoices SET gross_amount = ROUND(COALESCE(gross_amount, 0)), discount_amount = ROUND(COALESCE(discount_amount, 0)), amount = ROUND(COALESCE(amount, 0)), paid_amount = ROUND(COALESCE(paid_amount, 0))`,
				`UPDATE student_invoices SET due_date = NULL WHERE TRIM(COALESCE(CAST(due_date AS CHAR), '')) = '' OR CAST(due_date AS CHAR) NOT REGEXP '^[0-9]{4}-[0-9]{2}-[0-9]{2}'`,
				`UPDATE student_invoices SET due_date = LEFT(TRIM(CAST(due_date AS CHAR)), 10) WHERE due_date IS NOT NULL`,
			},
			alters: []string{
				`ALTER TABLE student_invoices MODIFY COLUMN student_id INT NULL, MODIFY COLUMN gross_amount BIGINT NOT NULL DEFAULT 0, MODIFY COLUMN discount_amount BIGINT NOT NULL DEFAULT 0, MODIFY COLUMN amount BIGINT NOT NULL DEFAULT 0, MODIFY COLUMN paid_amount BIGINT NOT NULL DEFAULT 0, MODIFY COLUMN due_date DATE NULL`,
			},
		},
		{
			table: "payment_transactions",
			createDDL: `CREATE TABLE IF NOT EXISTS payment_transactions (
				id INT PRIMARY KEY AUTO_INCREMENT,
				receipt_no VARCHAR(60) NOT NULL UNIQUE,
				student_id INT NULL,
				ppdb_applicant_id INT NULL,
				total_amount BIGINT NOT NULL DEFAULT 0,
				method VARCHAR(30) NOT NULL DEFAULT 'cash',
				note TEXT,
				recorded_by VARCHAR(100) DEFAULT 'Admin',
				paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				voided_at DATETIME NULL,
				void_reason VARCHAR(255) DEFAULT '',
				voided_by VARCHAR(100) DEFAULT '',
				FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
				FOREIGN KEY (ppdb_applicant_id) REFERENCES ppdb_applicants(id) ON DELETE SET NULL
			)` + opts,
			preUpdates: []string{
				`UPDATE payment_transactions SET total_amount = ROUND(COALESCE(total_amount, 0))`,
			},
			alters: []string{
				`ALTER TABLE payment_transactions MODIFY COLUMN student_id INT NULL, MODIFY COLUMN total_amount BIGINT NOT NULL DEFAULT 0`,
			},
		},
		{
			table: "fee_payments",
			createDDL: `CREATE TABLE IF NOT EXISTS fee_payments (
				id INT PRIMARY KEY AUTO_INCREMENT,
				transaction_id INT DEFAULT 0,
				invoice_id INT NOT NULL,
				installment_no INT NOT NULL DEFAULT 1,
				amount BIGINT NOT NULL DEFAULT 0,
				method VARCHAR(30) NOT NULL DEFAULT 'cash',
				paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				recorded_by VARCHAR(100) DEFAULT '',
				receipt_no VARCHAR(60) NOT NULL,
				is_voided TINYINT(1) NOT NULL DEFAULT 0,
				FOREIGN KEY (invoice_id) REFERENCES student_invoices(id) ON DELETE CASCADE
			)` + opts,
			preUpdates: []string{
				`UPDATE fee_payments SET amount = ROUND(COALESCE(amount, 0))`,
			},
			alters: []string{
				`ALTER TABLE fee_payments MODIFY COLUMN amount BIGINT NOT NULL DEFAULT 0`,
			},
		},
		{
			table: "student_savings_accounts",
			createDDL: `CREATE TABLE IF NOT EXISTS student_savings_accounts (
				student_id INT PRIMARY KEY,
				balance BIGINT NOT NULL DEFAULT 0,
				updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
			)` + opts,
			preUpdates: []string{
				`UPDATE student_savings_accounts SET balance = ROUND(COALESCE(balance, 0))`,
			},
			alters: []string{
				`ALTER TABLE student_savings_accounts MODIFY COLUMN balance BIGINT NOT NULL DEFAULT 0`,
			},
		},
		{
			table: "student_savings_transactions",
			createDDL: `CREATE TABLE IF NOT EXISTS student_savings_transactions (
				id INT PRIMARY KEY AUTO_INCREMENT,
				tx_no VARCHAR(60) NOT NULL UNIQUE,
				student_id INT NOT NULL,
				tx_type VARCHAR(20) NOT NULL,
				amount BIGINT NOT NULL DEFAULT 0,
				balance_after BIGINT NOT NULL DEFAULT 0,
				note TEXT,
				recorded_by VARCHAR(100) DEFAULT 'Admin',
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
			)` + opts,
			preUpdates: []string{
				`UPDATE student_savings_transactions SET amount = ROUND(COALESCE(amount, 0)), balance_after = ROUND(COALESCE(balance_after, 0))`,
			},
			alters: []string{
				`ALTER TABLE student_savings_transactions MODIFY COLUMN amount BIGINT NOT NULL DEFAULT 0, MODIFY COLUMN balance_after BIGINT NOT NULL DEFAULT 0`,
			},
		},
		{
			table: "finance_journal_entries",
			createDDL: `CREATE TABLE IF NOT EXISTS finance_journal_entries (
				id INT PRIMARY KEY AUTO_INCREMENT,
				tx_ref VARCHAR(60) NOT NULL,
				entry_date DATE NOT NULL,
				account_code VARCHAR(20) NOT NULL,
				account_name VARCHAR(100) NOT NULL,
				debit BIGINT NOT NULL DEFAULT 0,
				credit BIGINT NOT NULL DEFAULT 0,
				description TEXT,
				created_by VARCHAR(100) DEFAULT 'Admin',
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP
			)` + opts,
			preUpdates: []string{
				`UPDATE finance_journal_entries SET debit = ROUND(COALESCE(debit, 0)), credit = ROUND(COALESCE(credit, 0))`,
				`UPDATE finance_journal_entries SET entry_date = CURDATE() WHERE TRIM(COALESCE(CAST(entry_date AS CHAR), '')) = '' OR CAST(entry_date AS CHAR) NOT REGEXP '^[0-9]{4}-[0-9]{2}-[0-9]{2}'`,
				`UPDATE finance_journal_entries SET entry_date = LEFT(TRIM(CAST(entry_date AS CHAR)), 10)`,
			},
			alters: []string{
				`ALTER TABLE finance_journal_entries MODIFY COLUMN entry_date DATE NOT NULL, MODIFY COLUMN debit BIGINT NOT NULL DEFAULT 0, MODIFY COLUMN credit BIGINT NOT NULL DEFAULT 0`,
			},
		},
		{
			table: "finance_expenses",
			createDDL: `CREATE TABLE IF NOT EXISTS finance_expenses (
				id INT PRIMARY KEY AUTO_INCREMENT,
				expense_no VARCHAR(60) NOT NULL UNIQUE,
				category VARCHAR(80) NOT NULL,
				account_code VARCHAR(20) NOT NULL DEFAULT '5101',
				department VARCHAR(80) DEFAULT '',
				amount BIGINT NOT NULL DEFAULT 0,
				method VARCHAR(30) NOT NULL DEFAULT 'cash',
				description TEXT,
				expense_date DATE NOT NULL,
				recorded_by VARCHAR(100) DEFAULT 'Admin',
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP
			)` + opts,
			preUpdates: []string{
				`UPDATE finance_expenses SET amount = ROUND(COALESCE(amount, 0))`,
				`UPDATE finance_expenses SET expense_date = CURDATE() WHERE TRIM(COALESCE(CAST(expense_date AS CHAR), '')) = '' OR CAST(expense_date AS CHAR) NOT REGEXP '^[0-9]{4}-[0-9]{2}-[0-9]{2}'`,
				`UPDATE finance_expenses SET expense_date = LEFT(TRIM(CAST(expense_date AS CHAR)), 10)`,
			},
			alters: []string{
				`ALTER TABLE finance_expenses MODIFY COLUMN amount BIGINT NOT NULL DEFAULT 0, MODIFY COLUMN expense_date DATE NOT NULL`,
			},
		},
		{
			table: "assets",
			createDDL: `CREATE TABLE IF NOT EXISTS assets (
				id INT PRIMARY KEY AUTO_INCREMENT,
				inventory_code VARCHAR(80) NOT NULL UNIQUE,
				qr_code VARCHAR(120) UNIQUE,
				category_id INT NOT NULL,
				name VARCHAR(180) NOT NULL,
				specification TEXT,
				brand VARCHAR(100),
				serial_number VARCHAR(100),
				acquisition_year INT,
				acquisition_date DATE NULL,
				purchase_price BIGINT NOT NULL DEFAULT 0,
				funding_source_id INT NULL,
				location_id INT NULL,
				pic_staff_id INT NULL,
				` + "`condition`" + ` VARCHAR(30) DEFAULT 'good',
				quantity INT DEFAULT 1,
				unit VARCHAR(30),
				notes TEXT,
				photo_url TEXT,
				is_borrowable TINYINT(1) DEFAULT 0,
				finance_expense_id INT NULL,
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				updated_at DATETIME NULL,
				created_by INT NULL,
				FOREIGN KEY (category_id) REFERENCES asset_categories(id),
				FOREIGN KEY (location_id) REFERENCES asset_locations(id),
				FOREIGN KEY (funding_source_id) REFERENCES asset_funding_sources(id),
				FOREIGN KEY (finance_expense_id) REFERENCES finance_expenses(id) ON DELETE SET NULL
			)` + opts,
			preUpdates: []string{
				`UPDATE assets SET purchase_price = ROUND(COALESCE(purchase_price, 0))`,
			},
			alters: []string{
				`ALTER TABLE assets MODIFY COLUMN purchase_price BIGINT NOT NULL DEFAULT 0`,
			},
		},
		{
			table: "asset_maintenance_tickets",
			createDDL: `CREATE TABLE IF NOT EXISTS asset_maintenance_tickets (
				id INT PRIMARY KEY AUTO_INCREMENT,
				ticket_number VARCHAR(60) NOT NULL UNIQUE,
				asset_id INT NULL,
				location_id INT NULL,
				title VARCHAR(180) NOT NULL,
				description TEXT NOT NULL,
				priority VARCHAR(20) DEFAULT 'medium',
				status VARCHAR(30) DEFAULT 'open',
				reported_by INT NOT NULL,
				reported_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				assigned_to INT NULL,
				photo_urls TEXT,
				resolution_notes TEXT,
				resolved_at DATETIME NULL,
				closed_at DATETIME NULL,
				cost BIGINT NOT NULL DEFAULT 0,
				finance_expense_id INT NULL,
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				updated_at DATETIME NULL,
				FOREIGN KEY (asset_id) REFERENCES assets(id),
				FOREIGN KEY (location_id) REFERENCES asset_locations(id),
				FOREIGN KEY (finance_expense_id) REFERENCES finance_expenses(id) ON DELETE SET NULL
			)` + opts,
			preUpdates: []string{
				`UPDATE asset_maintenance_tickets SET cost = ROUND(COALESCE(cost, 0))`,
			},
			alters: []string{
				`ALTER TABLE asset_maintenance_tickets MODIFY COLUMN cost BIGINT NOT NULL DEFAULT 0`,
			},
		},
		{
			table: "asset_disposals",
			createDDL: `CREATE TABLE IF NOT EXISTS asset_disposals (
				id INT PRIMARY KEY AUTO_INCREMENT,
				asset_id INT NOT NULL,
				disposal_date DATE NOT NULL,
				reason TEXT NOT NULL,
				description TEXT,
				book_value BIGINT NOT NULL DEFAULT 0,
				disposal_value BIGINT NOT NULL DEFAULT 0,
				approved_by INT NULL,
				approved_at DATETIME NULL,
				document_url TEXT,
				created_by INT NOT NULL,
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				FOREIGN KEY (asset_id) REFERENCES assets(id)
			)` + opts,
			preUpdates: []string{
				`UPDATE asset_disposals SET book_value = ROUND(COALESCE(book_value, 0)), disposal_value = ROUND(COALESCE(disposal_value, 0))`,
			},
			alters: []string{
				`ALTER TABLE asset_disposals MODIFY COLUMN book_value BIGINT NOT NULL DEFAULT 0, MODIFY COLUMN disposal_value BIGINT NOT NULL DEFAULT 0`,
			},
		},
	}

	for _, item := range ensureAndAlter {
		exists, err := shared.TableExists(ctx, exec, d, item.table)
		if err != nil {
			return err
		}
		if !exists {
			if _, err := exec.ExecContext(ctx, item.createDDL); err != nil {
				return fmt.Errorf("create mysql %s: %w", item.table, err)
			}
			continue
		}
		for _, u := range item.preUpdates {
			if _, err := exec.ExecContext(ctx, u); err != nil {
				return fmt.Errorf("pre-update mysql %s: %w", item.table, err)
			}
		}
		for _, a := range item.alters {
			if _, err := exec.ExecContext(ctx, a); err != nil {
				return fmt.Errorf("alter mysql %s: %w", item.table, err)
			}
		}
	}

	if err := AddColumnIfNotExists(ctx, exec, d, "student_invoices", "ppdb_applicant_id", "INT NULL"); err != nil {
		return err
	}
	if err := mysqlAddFKIfNotExists(ctx, exec, "student_invoices", "fk_invoices_ppdb_applicant", "FOREIGN KEY (ppdb_applicant_id) REFERENCES ppdb_applicants(id) ON DELETE CASCADE"); err != nil {
		return err
	}
	if err := AddColumnIfNotExists(ctx, exec, d, "payment_transactions", "ppdb_applicant_id", "INT NULL"); err != nil {
		return err
	}
	if err := mysqlAddFKIfNotExists(ctx, exec, "payment_transactions", "fk_pt_ppdb_applicant", "FOREIGN KEY (ppdb_applicant_id) REFERENCES ppdb_applicants(id) ON DELETE SET NULL"); err != nil {
		return err
	}
	if err := AddColumnIfNotExists(ctx, exec, d, "finance_expenses", "account_code", "VARCHAR(20) NOT NULL DEFAULT '5101'"); err != nil {
		return err
	}
	if err := AddColumnIfNotExists(ctx, exec, d, "finance_expenses", "department", "VARCHAR(80) DEFAULT ''"); err != nil {
		return err
	}
	if err := AddColumnIfNotExists(ctx, exec, d, "assets", "finance_expense_id", "INT NULL"); err != nil {
		return err
	}
	if err := mysqlAddFKIfNotExists(ctx, exec, "assets", "fk_assets_finance_expense", "FOREIGN KEY (finance_expense_id) REFERENCES finance_expenses(id) ON DELETE SET NULL"); err != nil {
		return err
	}
	if err := AddColumnIfNotExists(ctx, exec, d, "asset_maintenance_tickets", "finance_expense_id", "INT NULL"); err != nil {
		return err
	}
	if err := mysqlAddFKIfNotExists(ctx, exec, "asset_maintenance_tickets", "fk_tickets_finance_expense", "FOREIGN KEY (finance_expense_id) REFERENCES finance_expenses(id) ON DELETE SET NULL"); err != nil {
		return err
	}

	epExists, err := shared.TableExists(ctx, exec, d, "exam_periods")
	if err != nil {
		return err
	}
	if epExists {
		if _, err := exec.ExecContext(ctx, `UPDATE exam_periods SET max_unpaid_amount = ROUND(COALESCE(max_unpaid_amount, 0))`); err != nil {
			return err
		}
		if _, err := exec.ExecContext(ctx, `ALTER TABLE exam_periods MODIFY COLUMN max_unpaid_amount BIGINT NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}

	for _, idx := range []struct {
		table, name, cols string
	}{
		{"student_invoices", "idx_invoices_ppdb_applicant", "ppdb_applicant_id, status"},
		{"student_invoices", "idx_invoices_status_due", "status, due_date"},
		{"student_invoices", "idx_invoices_student_status", "student_id, status"},
		{"payment_transactions", "idx_pt_student_paid", "student_id, paid_at"},
		{"fee_payments", "idx_fp_tx_voided", "transaction_id, is_voided"},
		{"finance_journal_entries", "idx_fje_txref", "tx_ref"},
		{"finance_journal_entries", "idx_fje_entry_date_acc", "entry_date, account_code"},
		{"finance_expenses", "idx_fexp_date_dept", "expense_date, department"},
	} {
		if err := CreateIndexIfNotExists(ctx, exec, d, idx.table, idx.name, idx.cols, false); err != nil {
			return err
		}
	}

	return nil
}

func buildMigration004NewTablesDDL(d shared.Dialect) []string {
	pk := d.AutoIncrementPK()
	intT := intColType(d)
	boolT := d.BooleanType()
	opts := d.TableOptions()

	return []string{
		// Domain F: Master COA & RAB Departemen
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS coa_accounts (
			code VARCHAR(20) PRIMARY KEY,
			name VARCHAR(120) NOT NULL,
			account_type VARCHAR(20) NOT NULL CHECK (account_type IN ('asset', 'liability', 'equity', 'revenue', 'expense')),
			parent_code VARCHAR(20) NULL,
			is_active %s NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1))
		)%s`, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS department_budgets (
			id %s,
			academic_year_id %s NOT NULL,
			department VARCHAR(80) NOT NULL,
			account_code VARCHAR(20) NOT NULL,
			title VARCHAR(150) NOT NULL,
			planned_amount BIGINT NOT NULL DEFAULT 0 CHECK (planned_amount >= 0),
			approved_by_user_id %s NULL,
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
			FOREIGN KEY (account_code) REFERENCES coa_accounts(code),
			FOREIGN KEY (approved_by_user_id) REFERENCES users(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, opts),

		// Domain E: PPDB Quotas & Documents
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS ppdb_major_quotas (
			period_id %s NOT NULL,
			major_id %s NOT NULL,
			quota %s NOT NULL DEFAULT 36 CHECK (quota >= 0),
			wave_number %s NOT NULL DEFAULT 1,
			registration_fee_type_id %s NULL,
			reregistration_fee_type_id %s NULL,
			PRIMARY KEY (period_id, major_id, wave_number),
			FOREIGN KEY (period_id) REFERENCES ppdb_periods(id) ON DELETE CASCADE,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE CASCADE,
			FOREIGN KEY (registration_fee_type_id) REFERENCES fee_types(id) ON DELETE SET NULL,
			FOREIGN KEY (reregistration_fee_type_id) REFERENCES fee_types(id) ON DELETE SET NULL
		)%s`, intT, intT, intT, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS ppdb_documents (
			id %s,
			applicant_id %s NOT NULL,
			doc_type VARCHAR(40) NOT NULL CHECK (doc_type IN ('kk', 'akta_lahir', 'ijazah_skl', 'rapor_smp', 'pas_foto', 'kip_pkh', 'bukti_bayar', 'lainnya')),
			file_url VARCHAR(500) NOT NULL,
			file_key VARCHAR(500) DEFAULT '',
			verification_status VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (verification_status IN ('pending', 'valid', 'invalid')),
			rejection_note VARCHAR(255) DEFAULT '',
			verified_by_user_id %s NULL,
			verified_at DATETIME NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (applicant_id) REFERENCES ppdb_applicants(id) ON DELETE CASCADE,
			FOREIGN KEY (verified_by_user_id) REFERENCES users(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, opts),

		// Domain F: Payment Gateway Lokal
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS payment_gateway_orders (
			id %s,
			order_ref VARCHAR(80) NOT NULL UNIQUE,
			provider VARCHAR(30) NOT NULL CHECK (provider IN ('midtrans', 'xendit', 'tripay', 'local_sandbox')),
			payer_type VARCHAR(20) NOT NULL CHECK (payer_type IN ('student', 'ppdb_applicant')),
			payer_id %s NOT NULL,
			gross_amount BIGINT NOT NULL CHECK (gross_amount >= 0),
			admin_fee BIGINT NOT NULL DEFAULT 0 CHECK (admin_fee >= 0),
			total_amount BIGINT NOT NULL CHECK (total_amount >= 0),
			channel VARCHAR(40) DEFAULT '',
			payment_url VARCHAR(500) DEFAULT '',
			va_number VARCHAR(80) DEFAULT '',
			status VARCHAR(30) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid', 'expired', 'failed')),
			paid_at DATETIME NULL,
			raw_webhook_json TEXT,
			transaction_id %s NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			expires_at DATETIME NULL,
			FOREIGN KEY (transaction_id) REFERENCES payment_transactions(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS payment_gateway_order_items (
			order_id %s NOT NULL,
			invoice_id %s NOT NULL,
			allocated_amount BIGINT NOT NULL CHECK (allocated_amount > 0),
			PRIMARY KEY (order_id, invoice_id),
			FOREIGN KEY (order_id) REFERENCES payment_gateway_orders(id) ON DELETE CASCADE,
			FOREIGN KEY (invoice_id) REFERENCES student_invoices(id) ON DELETE CASCADE
		)%s`, intT, intT, opts),

		// Domain G: Parents' Evening Booking & Broadcast Wizard
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS parent_booking_events (
			id %s,
			academic_year_id %s NOT NULL,
			title VARCHAR(150) NOT NULL,
			event_date DATE NOT NULL,
			slot_duration_minutes %s NOT NULL DEFAULT 15 CHECK (slot_duration_minutes > 0),
			is_published %s NOT NULL DEFAULT 1 CHECK (is_published IN (0, 1)),
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE
		)%s`, pk, intT, intT, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS parent_booking_slots (
			id %s,
			event_id %s NOT NULL,
			staff_id %s NOT NULL,
			class_id %s NULL,
			start_time VARCHAR(5) NOT NULL,
			end_time VARCHAR(5) NOT NULL,
			guardian_id %s NULL,
			student_id %s NULL,
			status VARCHAR(20) NOT NULL DEFAULT 'available' CHECK (status IN ('available', 'booked', 'cancelled')),
			notes TEXT,
			booked_at DATETIME NULL,
			FOREIGN KEY (event_id) REFERENCES parent_booking_events(id) ON DELETE CASCADE,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE,
			FOREIGN KEY (class_id) REFERENCES classes(id) ON DELETE SET NULL,
			FOREIGN KEY (guardian_id) REFERENCES guardians(id) ON DELETE SET NULL,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS broadcast_campaigns (
			id %s,
			title VARCHAR(150) NOT NULL,
			channel VARCHAR(20) NOT NULL DEFAULT 'whatsapp' CHECK (channel IN ('whatsapp', 'email', 'portal')),
			audience_filter_json TEXT NOT NULL,
			message_template TEXT NOT NULL,
			total_targets %s NOT NULL DEFAULT 0,
			sent_count %s NOT NULL DEFAULT 0,
			status VARCHAR(20) NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'sending', 'completed', 'cancelled')),
			created_by_user_id %s NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (created_by_user_id) REFERENCES users(id)
		)%s`, pk, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS broadcast_recipients (
			id %s,
			campaign_id %s NOT NULL,
			recipient_type VARCHAR(20) NOT NULL CHECK (recipient_type IN ('guardian', 'student', 'staff')),
			recipient_id %s NOT NULL,
			target_address VARCHAR(191) NOT NULL,
			status VARCHAR(20) NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sent', 'failed')),
			error_message TEXT,
			sent_at DATETIME NULL,
			FOREIGN KEY (campaign_id) REFERENCES broadcast_campaigns(id) ON DELETE CASCADE
		)%s`, pk, intT, intT, opts),
	}
}

func migration004FinanceBigintPPDBParent() Migration {
	return Migration{
		Version:         "004_v2_finance_bigint_ppdb_parent",
		Name:            "domain_efg_bigint_finance_sarpras_coa_ppdb_gateway_parent_broadcast",
		SQLiteDisableFK: true,
		SQLite:          buildMigration004PrereqDDL(shared.DialectSQLite),
		MySQL:           buildMigration004PrereqDDL(shared.DialectMySQL),
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			intT := intColType(dialect)

			// 1. Convert existing Finance & Sarpras money columns (REAL/DOUBLE -> BIGINT) and date columns to DATE.
			if err := convertFinanceAndSarprasToBigInt(ctx, exec, dialect); err != nil {
				return err
			}

			// 2. Expand ppdb_applicants, guardians, and parent_sessions idempotently.
			ppdbCols := []struct {
				col string
				def string
			}{
				{"stage", "VARCHAR(30) NOT NULL DEFAULT 'registered'"},
				{"wave_number", intT + " NOT NULL DEFAULT 1"},
				{"feeder_school_id", intT + " NULL"},
				{"guardian_name", "VARCHAR(150) DEFAULT ''"},
				{"guardian_phone", "VARCHAR(30) DEFAULT ''"},
				{"medical_allergies", "TEXT"},
				{"has_sibling_student_id", intT + " NULL"},
				{"referrer_label", "VARCHAR(120) DEFAULT ''"},
				{"test_schedule", "DATETIME NULL"},
				{"test_score", "DECIMAL(5,2) NOT NULL DEFAULT 0"},
				{"offer_letter_no", "VARCHAR(60) DEFAULT ''"},
			}
			for _, c := range ppdbCols {
				if err := AddColumnIfNotExists(ctx, exec, dialect, "ppdb_applicants", c.col, c.def); err != nil {
					return err
				}
			}
			// Sync legacy ppdb_applicants.status -> stage for existing rows.
			_, _ = exec.ExecContext(ctx, `
				UPDATE ppdb_applicants
				SET stage = CASE
					WHEN converted_student_id IS NOT NULL AND converted_student_id > 0 THEN 'enrolled'
					WHEN status = 'accepted' THEN 'accepted'
					WHEN status = 'rejected' THEN 'rejected'
					ELSE 'registered'
				END
				WHERE stage = 'registered' AND (status IN ('accepted', 'rejected') OR (converted_student_id IS NOT NULL AND converted_student_id > 0))
			`)

			if err := AddColumnIfNotExists(ctx, exec, dialect, "guardians", "portal_pin_hash", "VARCHAR(255) DEFAULT ''"); err != nil {
				return err
			}
			if err := AddColumnIfNotExists(ctx, exec, dialect, "parent_sessions", "guardian_id", intT+" NULL"); err != nil {
				return err
			}

			// 3. Create new Domain E/F/G tables (now that fee_types, student_invoices, payment_transactions are BIGINT).
			for _, ddl := range buildMigration004NewTablesDDL(dialect) {
				if _, err := exec.ExecContext(ctx, ddl); err != nil {
					return fmt.Errorf("create epic6 table: %w", err)
				}
			}

			// 4. Create composite & SARGable lookup indexes.
			indexes := []struct {
				table   string
				name    string
				columns string
				unique  bool
			}{
				{"ppdb_applicants", "idx_ppdb_applicants_stage", "period_id, major_id, wave_number, stage", false},
				{"ppdb_documents", "idx_ppdb_documents_applicant", "applicant_id, doc_type", false},
				{"payment_gateway_orders", "idx_pg_orders_status", "status, expires_at", false},
				{"payment_gateway_orders", "idx_pg_orders_payer", "payer_type, payer_id, status", false},
				{"department_budgets", "idx_dept_budgets_ay", "academic_year_id, department", false},
				{"parent_sessions", "idx_parent_sessions_guardian", "guardian_id, expires_at", false},
				{"parent_booking_slots", "idx_booking_slots_event", "event_id, status, start_time", false},
				{"parent_booking_slots", "idx_booking_slots_guardian", "guardian_id, status", false},
				{"broadcast_recipients", "idx_broadcast_recipients_status", "campaign_id, status", false},
			}
			for _, idx := range indexes {
				if err := CreateIndexIfNotExists(ctx, exec, dialect, idx.table, idx.name, idx.columns, idx.unique); err != nil {
					return err
				}
			}

			return nil
		},
	}
}

var defaultCOASeed = []struct {
	Code       string
	Name       string
	Type       string
	ParentCode sql.NullString
}{
	{Code: "1101", Name: "Kas Tunai", Type: "asset"},
	{Code: "1102", Name: "Kas Bank / Transfer", Type: "asset"},
	{Code: "1103", Name: "Kas QRIS / Payment Gateway", Type: "asset"},
	{Code: "1201", Name: "Piutang Tagihan Siswa", Type: "asset"},
	{Code: "1501", Name: "Aset Tetap & Inventaris Sarpras", Type: "asset"},
	{Code: "2101", Name: "Hutang Tabungan Siswa", Type: "liability"},
	{Code: "2102", Name: "Pendapatan Diterima Dimuka (PPDB)", Type: "liability"},
	{Code: "4101", Name: "Pendapatan SPP & Pendidikan", Type: "revenue"},
	{Code: "4102", Name: "Pendapatan Pendaftaran & Daftar Ulang PPDB", Type: "revenue"},
	{Code: "5101", Name: "Beban Operasional Sekolah", Type: "expense"},
	{Code: "5102", Name: "Beban Pemeliharaan & Perbaikan Sarpras", Type: "expense", ParentCode: sql.NullString{String: "5101", Valid: true}},
	{Code: "5103", Name: "Belanja Pengadaan Aset Sarpras", Type: "expense", ParentCode: sql.NullString{String: "5101", Valid: true}},
}

var epic6PermissionsSeed = []permSeed{
	{Code: "finance.coa.manage", Module: "finance", Description: "Kelola master Bagan Akun (COA)"},
	{Code: "finance.budget.manage", Module: "finance", Description: "Kelola penyusunan & persetujuan RAB Departemen"},
	{Code: "ppdb.quotas.manage", Module: "ppdb", Description: "Kelola kuota jurusan, gelombang, dan tarif auto-billing PPDB"},
	{Code: "portal.booking.manage", Module: "portal", Description: "Kelola jadwal Parents' Evening Booking & slot konsultasi wali kelas"},
	{Code: "broadcast.campaigns.manage", Module: "portal", Description: "Kirim dan kelola Broadcast Wizard WhatsApp/Email/Portal"},
}

// Keep superadmin & bendahara strictly ZERO-access to wellbeing.* and medical.*!
var epic6RoleMatrix = map[string][]string{
	"superadmin": {
		"finance.coa.manage", "finance.budget.manage",
		"ppdb.quotas.manage",
		"portal.booking.manage", "broadcast.campaigns.manage",
	},
	"kepsek": {
		"portal.booking.manage", "broadcast.campaigns.manage",
	},
	"bendahara": {
		"finance.coa.manage", "finance.budget.manage",
	},
	"kesiswaan": {
		"ppdb.quotas.manage",
		"portal.booking.manage", "broadcast.campaigns.manage",
	},
	"kurikulum": {
		"portal.booking.manage",
	},
	"tu": {
		"ppdb.quotas.manage",
		"portal.booking.manage", "broadcast.campaigns.manage",
	},
}

func migration004bFinancePPDBParentSeed() Migration {
	return Migration{
		Version: "004b_v2_finance_ppdb_parent_seed",
		Name:    "seed_coa_accounts_and_epic6_permissions",
		SQLite:  []string{"SELECT 1"},
		MySQL:   []string{"SELECT 1"},
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			return BackfillEpic6COAAndPermissions(ctx, exec, dialect)
		},
	}
}

// BackfillEpic6COAAndPermissions idempotently seeds default COA accounts and Epic 6 permissions.
func BackfillEpic6COAAndPermissions(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	ins := dialect.InsertIgnoreVerb()

	for _, acc := range defaultCOASeed {
		if _, err := exec.ExecContext(ctx,
			fmt.Sprintf(`%s INTO coa_accounts (code, name, account_type, parent_code, is_active) VALUES (?, ?, ?, ?, 1)`, ins),
			acc.Code, acc.Name, acc.Type, acc.ParentCode,
		); err != nil {
			return err
		}
	}

	for _, p := range epic6PermissionsSeed {
		if _, err := exec.ExecContext(ctx,
			fmt.Sprintf(`%s INTO permissions (code, module, description) VALUES (?, ?, ?)`, ins),
			p.Code, p.Module, p.Description,
		); err != nil {
			return err
		}
	}

	roleIDs, err := loadCodeIDMap(ctx, exec, "roles")
	if err != nil {
		return err
	}
	permIDs, err := loadCodeIDMap(ctx, exec, "permissions")
	if err != nil {
		return err
	}

	for roleCode, perms := range epic6RoleMatrix {
		roleID, ok := roleIDs[roleCode]
		if !ok {
			continue
		}
		for _, permCode := range perms {
			permID, ok := permIDs[permCode]
			if !ok {
				continue
			}
			if _, err := exec.ExecContext(ctx,
				fmt.Sprintf(`%s INTO role_permissions (role_id, permission_id) VALUES (?, ?)`, ins),
				roleID, permID,
			); err != nil {
				return err
			}
		}
	}

	return nil
}
