package database

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/modules/shared"
)

func TestMigration004_FinanceBigIntPPDBParent_SQLite(t *testing.T) {
	db := openMemorySQLite(t)
	seedBaselineV1AcademicAndSarprasTables(t, db)

	// Seed pre-existing v1 REAL-typed Finance, Sarpras, and PPDB tables with fractional float values.
	v1DDL := []string{
		`CREATE TABLE fee_types (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			default_amount REAL NOT NULL DEFAULT 0,
			is_monthly INTEGER NOT NULL DEFAULT 1,
			billing_cycle TEXT NOT NULL DEFAULT 'monthly',
			allow_partial INTEGER NOT NULL DEFAULT 0,
			min_installment REAL NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE fee_tariffs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			fee_type_id INTEGER NOT NULL,
			academic_year TEXT NOT NULL,
			grade_level TEXT NOT NULL DEFAULT 'ALL',
			major_id INTEGER,
			amount REAL NOT NULL DEFAULT 0,
			FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE,
			UNIQUE(fee_type_id, academic_year, grade_level, major_id)
		)`,
		`CREATE TABLE student_invoices (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			invoice_no TEXT DEFAULT '',
			student_id INTEGER NOT NULL,
			class_id INTEGER DEFAULT 0,
			academic_year TEXT NOT NULL DEFAULT '2026/2027',
			fee_type_id INTEGER NOT NULL,
			period TEXT NOT NULL,
			gross_amount REAL NOT NULL DEFAULT 0,
			discount_amount REAL NOT NULL DEFAULT 0,
			discount_reason TEXT DEFAULT '',
			amount REAL NOT NULL DEFAULT 0,
			paid_amount REAL NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'unpaid',
			due_date TEXT DEFAULT '',
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE,
			UNIQUE(student_id, fee_type_id, academic_year, period)
		)`,
		`CREATE TABLE payment_transactions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			receipt_no TEXT NOT NULL UNIQUE,
			student_id INTEGER NOT NULL,
			total_amount REAL NOT NULL DEFAULT 0,
			method TEXT NOT NULL DEFAULT 'cash',
			note TEXT DEFAULT '',
			recorded_by TEXT DEFAULT 'Admin',
			paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			voided_at DATETIME,
			void_reason TEXT DEFAULT '',
			voided_by TEXT DEFAULT '',
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE fee_payments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			transaction_id INTEGER DEFAULT 0,
			invoice_id INTEGER NOT NULL,
			installment_no INTEGER NOT NULL DEFAULT 1,
			amount REAL NOT NULL DEFAULT 0,
			method TEXT NOT NULL DEFAULT 'cash',
			paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			recorded_by TEXT DEFAULT '',
			receipt_no TEXT NOT NULL,
			is_voided INTEGER NOT NULL DEFAULT 0,
			FOREIGN KEY (invoice_id) REFERENCES student_invoices(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE student_savings_accounts (
			student_id INTEGER PRIMARY KEY,
			balance REAL NOT NULL DEFAULT 0,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE student_savings_transactions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tx_no TEXT NOT NULL UNIQUE,
			student_id INTEGER NOT NULL,
			tx_type TEXT NOT NULL,
			amount REAL NOT NULL DEFAULT 0,
			balance_after REAL NOT NULL DEFAULT 0,
			note TEXT DEFAULT '',
			recorded_by TEXT DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE finance_journal_entries (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tx_ref TEXT NOT NULL,
			entry_date TEXT NOT NULL,
			account_code TEXT NOT NULL,
			account_name TEXT NOT NULL,
			debit REAL NOT NULL DEFAULT 0,
			credit REAL NOT NULL DEFAULT 0,
			description TEXT DEFAULT '',
			created_by TEXT DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE finance_expenses (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			expense_no TEXT NOT NULL UNIQUE,
			category TEXT NOT NULL,
			amount REAL NOT NULL DEFAULT 0,
			method TEXT NOT NULL DEFAULT 'cash',
			description TEXT DEFAULT '',
			expense_date TEXT NOT NULL,
			recorded_by TEXT DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE asset_categories (id INTEGER PRIMARY KEY AUTOINCREMENT, code TEXT NOT NULL UNIQUE, name TEXT NOT NULL)`,
		`CREATE TABLE asset_funding_sources (id INTEGER PRIMARY KEY AUTOINCREMENT, code TEXT NOT NULL UNIQUE, name TEXT NOT NULL)`,
		`CREATE TABLE assets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			inventory_code TEXT NOT NULL UNIQUE,
			qr_code TEXT UNIQUE,
			category_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			purchase_price REAL,
			location_id INTEGER,
			condition TEXT DEFAULT 'good',
			quantity INTEGER DEFAULT 1,
			FOREIGN KEY (category_id) REFERENCES asset_categories(id),
			FOREIGN KEY (location_id) REFERENCES asset_locations(id)
		)`,
		`CREATE TABLE asset_borrowings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			asset_id INTEGER NOT NULL,
			borrower_type TEXT NOT NULL,
			borrower_id INTEGER NOT NULL,
			purpose TEXT NOT NULL,
			borrow_date DATETIME NOT NULL,
			due_date DATETIME NOT NULL,
			status TEXT DEFAULT 'borrowed',
			FOREIGN KEY (asset_id) REFERENCES assets(id)
		)`,
		`CREATE TABLE asset_maintenance_tickets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ticket_number TEXT NOT NULL UNIQUE,
			asset_id INTEGER,
			location_id INTEGER,
			title TEXT NOT NULL,
			description TEXT NOT NULL,
			reported_by INTEGER NOT NULL,
			cost REAL,
			FOREIGN KEY (asset_id) REFERENCES assets(id),
			FOREIGN KEY (location_id) REFERENCES asset_locations(id)
		)`,
		`CREATE TABLE asset_disposals (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			asset_id INTEGER NOT NULL,
			disposal_date DATE NOT NULL,
			reason TEXT NOT NULL,
			book_value REAL,
			disposal_value REAL,
			created_by INTEGER NOT NULL,
			FOREIGN KEY (asset_id) REFERENCES assets(id)
		)`,
		`CREATE TABLE ppdb_periods (id INTEGER PRIMARY KEY AUTOINCREMENT, academic_year TEXT NOT NULL, title TEXT NOT NULL, is_active INTEGER NOT NULL DEFAULT 1)`,
		`CREATE TABLE ppdb_applicants (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			period_id INTEGER NOT NULL,
			reg_number TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			nisn TEXT DEFAULT '',
			phone TEXT DEFAULT '',
			origin_school TEXT DEFAULT '',
			major_id INTEGER NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			converted_student_id INTEGER,
			FOREIGN KEY (period_id) REFERENCES ppdb_periods(id) ON DELETE CASCADE,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE CASCADE
		)`,
	}
	for _, ddl := range v1DDL {
		_, err := db.Exec(ddl)
		require.NoError(t, err)
	}

	// Populate v1 data with fractional REAL amounts & empty due_date to verify safe rounding and FK preservation.
	_, err := db.Exec(`INSERT INTO majors (id, name) VALUES (1, 'RPL')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO classes (id, name, major_id) VALUES (1, 'X RPL 1', 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO students (id, rfid_uid, nis, name, class_id, status) VALUES (1, 'RF-1', '1001', 'Siti', 1, 'active')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO staff (id, rfid_uid, nip, name, role) VALUES (1, 'ST-1', '1980', 'Pak Budi', 'Sarpras')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO academic_years (id, name, semester, is_active) VALUES (1, '2026/2027', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO fee_types (id, name, default_amount, min_installment) VALUES (1, 'SPP', 250000.6, 50000.4)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO fee_tariffs (id, fee_type_id, academic_year, grade_level, amount) VALUES (1, 1, '2026/2027', 'X', 249999.7)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO student_invoices (id, invoice_no, student_id, fee_type_id, period, gross_amount, discount_amount, amount, paid_amount, status, due_date) VALUES (1, 'INV-1', 1, 1, '2026-07', 250000.6, 0.0, 250000.6, 100000.4, 'partial', '')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO payment_transactions (id, receipt_no, student_id, total_amount, method) VALUES (1, 'KWT-1', 1, 100000.4, 'cash')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO fee_payments (id, transaction_id, invoice_id, amount, receipt_no) VALUES (1, 1, 1, 100000.4, 'KWT-1')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO student_savings_accounts (student_id, balance) VALUES (1, 150000.8)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO student_savings_transactions (id, tx_no, student_id, tx_type, amount, balance_after) VALUES (1, 'TAB-1', 1, 'deposit', 150000.8, 150000.8)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO finance_journal_entries (id, tx_ref, entry_date, account_code, account_name, debit, credit) VALUES (1, 'KWT-1', '2026-07-01', '1101', 'Kas', 100000.4, 0)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO finance_expenses (id, expense_no, category, amount, expense_date) VALUES (1, 'EXP-1', 'Operasional', 75500.6, '2026-07-02')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO asset_categories (id, code, name) VALUES (1, 'TIK', 'Perangkat TIK')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO asset_locations (id, code, name) VALUES (1, 'LAB-1', 'Lab 1')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO assets (id, inventory_code, qr_code, category_id, name, purchase_price, location_id) VALUES (1, 'TIK-2026-0001', 'ASSET:TIK-2026-0001', 1, 'Proyektor', 7500000.6, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO asset_borrowings (id, asset_id, borrower_type, borrower_id, purpose, borrow_date, due_date) VALUES (1, 1, 'staff', 1, 'Mengajar', '2026-07-01 07:00:00', '2026-07-01 15:00:00')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO asset_maintenance_tickets (id, ticket_number, asset_id, location_id, title, description, reported_by, cost) VALUES (1, 'TKT-1', 1, 1, 'Lampu redup', 'Ganti lampu', 1, 450000.5)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO asset_disposals (id, asset_id, disposal_date, reason, book_value, disposal_value, created_by) VALUES (1, 1, '2026-12-01', 'Rusak', 1200000.4, 250000.6, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO ppdb_periods (id, academic_year, title) VALUES (1, '2027/2028', 'PPDB 2027')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO ppdb_applicants (id, period_id, reg_number, name, major_id, status) VALUES (1, 1, 'PPDB-1', 'Budi', 1, 'accepted')`)
	require.NoError(t, err)

	ctx := context.Background()
	res1, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Contains(t, res1.Applied, "004_v2_finance_bigint_ppdb_parent")
	assert.Contains(t, res1.Applied, "004b_v2_finance_ppdb_parent_seed")

	// Idempotent re-run skips cleanly
	res2, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Empty(t, res2.Applied)
	assert.Contains(t, res2.Skipped, "004_v2_finance_bigint_ppdb_parent")

	// Verify rounding & BIGINT conversion across finance + sarpras
	var defAmt, minInst int64
	require.NoError(t, db.QueryRow(`SELECT default_amount, min_installment FROM fee_types WHERE id = 1`).Scan(&defAmt, &minInst))
	assert.Equal(t, int64(250001), defAmt)
	assert.Equal(t, int64(50000), minInst)

	var tariffAmt int64
	require.NoError(t, db.QueryRow(`SELECT amount FROM fee_tariffs WHERE id = 1`).Scan(&tariffAmt))
	assert.Equal(t, int64(250000), tariffAmt)

	var invAmt, invPaid int64
	var dueNull bool
	require.NoError(t, db.QueryRow(`SELECT amount, paid_amount, due_date IS NULL FROM student_invoices WHERE id = 1`).Scan(&invAmt, &invPaid, &dueNull))
	assert.Equal(t, int64(250001), invAmt)
	assert.Equal(t, int64(100000), invPaid)
	assert.True(t, dueNull, "empty due_date must normalize to NULL")

	var savBal int64
	require.NoError(t, db.QueryRow(`SELECT balance FROM student_savings_accounts WHERE student_id = 1`).Scan(&savBal))
	assert.Equal(t, int64(150001), savBal)

	var expAmt int64
	require.NoError(t, db.QueryRow(`SELECT amount FROM finance_expenses WHERE id = 1`).Scan(&expAmt))
	assert.Equal(t, int64(75501), expAmt)

	var assetPrice, ticketCost, bookVal, dispVal int64
	require.NoError(t, db.QueryRow(`SELECT purchase_price FROM assets WHERE id = 1`).Scan(&assetPrice))
	require.NoError(t, db.QueryRow(`SELECT cost FROM asset_maintenance_tickets WHERE id = 1`).Scan(&ticketCost))
	require.NoError(t, db.QueryRow(`SELECT book_value, disposal_value FROM asset_disposals WHERE id = 1`).Scan(&bookVal, &dispVal))
	assert.Equal(t, int64(7500001), assetPrice)
	assert.Equal(t, int64(450001), ticketCost)
	assert.Equal(t, int64(1200000), bookVal)
	assert.Equal(t, int64(250001), dispVal)

	// Verify student_invoices accepts ppdb_applicant_id with NULL student_id
	_, err = db.Exec(`INSERT INTO student_invoices (invoice_no, student_id, ppdb_applicant_id, academic_year, fee_type_id, period, amount, status) VALUES ('TAG-PPDB-1', NULL, 1, '2027/2028', 1, 'PPDB-REG', 150000, 'unpaid')`)
	require.NoError(t, err)

	// Verify column types in SQLite pragma are BIGINT & DATE (no REAL/DOUBLE)
	for _, check := range []struct {
		table, col, wantType string
	}{
		{"student_invoices", "amount", "BIGINT"},
		{"student_invoices", "due_date", "DATE"},
		{"finance_journal_entries", "debit", "BIGINT"},
		{"finance_journal_entries", "entry_date", "DATE"},
		{"finance_expenses", "amount", "BIGINT"},
		{"finance_expenses", "expense_date", "DATE"},
		{"assets", "purchase_price", "BIGINT"},
		{"asset_maintenance_tickets", "cost", "BIGINT"},
		{"asset_disposals", "book_value", "BIGINT"},
	} {
		rows, err := db.Query(`PRAGMA table_info(` + check.table + `)`)
		require.NoError(t, err)
		found := false
		for rows.Next() {
			var cid, nn, pk int
			var name, ctype string
			var dflt interface{}
			require.NoError(t, rows.Scan(&cid, &name, &ctype, &nn, &dflt, &pk))
			if name == check.col {
				found = true
				assert.Equal(t, check.wantType, strings.ToUpper(ctype), "%s.%s type", check.table, check.col)
			}
		}
		rows.Close()
		assert.True(t, found, "%s.%s must exist", check.table, check.col)
	}

	// Verify all new Epic 6 tables exist and COA is seeded
	for _, tbl := range []string{
		"coa_accounts", "department_budgets",
		"ppdb_major_quotas", "ppdb_documents",
		"payment_gateway_orders", "payment_gateway_order_items",
		"parent_booking_events", "parent_booking_slots",
		"broadcast_campaigns", "broadcast_recipients",
	} {
		ok, err := shared.TableExists(ctx, db, shared.DialectSQLite, tbl)
		require.NoError(t, err)
		assert.True(t, ok, "table %s must exist", tbl)
	}

	var coaCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM coa_accounts`).Scan(&coaCount))
	assert.GreaterOrEqual(t, coaCount, 12)

	// Verify superadmin & bendahara retain ZERO access to wellbeing.* and medical.*
	for _, roleCode := range []string{"superadmin", "bendahara"} {
		var forbidden int
		require.NoError(t, db.QueryRow(`
			SELECT COUNT(*) FROM role_permissions rp
			JOIN roles r ON r.id = rp.role_id
			JOIN permissions p ON p.id = rp.permission_id
			WHERE r.code = ? AND (p.code LIKE 'wellbeing.%' OR p.code LIKE 'medical.%')
		`, roleCode).Scan(&forbidden))
		assert.Equal(t, 0, forbidden)
	}

	// Verify FK check passes with PRAGMA foreign_keys = ON
	var fkViolations int
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	require.NoError(t, err)
	for rows.Next() {
		fkViolations++
	}
	rows.Close()
	assert.Equal(t, 0, fkViolations)
}

func TestMigration004_MySQLDDLValidation(t *testing.T) {
	stmts := buildMigration004NewTablesDDL(shared.DialectMySQL)
	joined := strings.Join(stmts, "\n")

	assert.Contains(t, joined, "BIGINT")
	assert.Contains(t, joined, "InnoDB")
	assert.Contains(t, joined, "utf8mb4")
	assert.Contains(t, joined, "coa_accounts")
	assert.Contains(t, joined, "department_budgets")
	assert.Contains(t, joined, "ppdb_major_quotas")
	assert.Contains(t, joined, "ppdb_documents")
	assert.Contains(t, joined, "payment_gateway_orders")
	assert.Contains(t, joined, "payment_gateway_order_items")
	assert.Contains(t, joined, "parent_booking_events")
	assert.Contains(t, joined, "parent_booking_slots")
	assert.Contains(t, joined, "broadcast_campaigns")
	assert.Contains(t, joined, "broadcast_recipients")
	assert.NotContains(t, strings.ToUpper(joined), "DOUBLE")
	assert.NotContains(t, strings.ToUpper(joined), "REAL")
}
