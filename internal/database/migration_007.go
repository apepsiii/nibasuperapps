package database

import (
	"context"
	"fmt"

	"nibasuperapps/internal/modules/shared"
)

func buildMigration007DDL(d shared.Dialect) []string {
	pk := d.AutoIncrementPK()
	intT := intColType(d)
	opts := d.TableOptions()

	return []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS cashier_shifts (
			id %s,
			shift_no VARCHAR(50) NOT NULL UNIQUE,
			cashier_user_id %s NULL,
			cashier_username VARCHAR(100) NOT NULL DEFAULT '',
			cashier_name VARCHAR(150) NOT NULL DEFAULT '',
			opening_cash BIGINT NOT NULL DEFAULT 0,
			total_cash_in BIGINT NOT NULL DEFAULT 0,
			total_transfer_in BIGINT NOT NULL DEFAULT 0,
			total_qris_in BIGINT NOT NULL DEFAULT 0,
			total_savings_in BIGINT NOT NULL DEFAULT 0,
			total_savings_out BIGINT NOT NULL DEFAULT 0,
			total_expense_cash BIGINT NOT NULL DEFAULT 0,
			total_void_amount BIGINT NOT NULL DEFAULT 0,
			tx_count INT NOT NULL DEFAULT 0,
			void_count INT NOT NULL DEFAULT 0,
			expected_cash BIGINT NOT NULL DEFAULT 0,
			actual_cash BIGINT NOT NULL DEFAULT 0,
			cash_variance BIGINT NOT NULL DEFAULT 0,
			status VARCHAR(20) NOT NULL DEFAULT 'open',
			opened_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			closed_at DATETIME NULL,
			closed_by VARCHAR(150) DEFAULT '',
			notes TEXT
		)%s`, pk, intT, opts),
	}
}

func migration007FinancePOSRevamp() Migration {
	return Migration{
		Version: "007_v3_finance_pos_revamp",
		Name:    "finance_pos_cashier_shifts_and_receipt_cash_fields",
		SQLite:  buildMigration007DDL(shared.DialectSQLite),
		MySQL:   buildMigration007DDL(shared.DialectMySQL),
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			intT := intColType(dialect)
			cols := []struct {
				table string
				col   string
				def   string
			}{
				{"payment_transactions", "shift_id", intT + " NULL"},
				{"payment_transactions", "cash_received", "BIGINT NOT NULL DEFAULT 0"},
				{"payment_transactions", "change_amount", "BIGINT NOT NULL DEFAULT 0"},
				{"payment_transactions", "cashier_user_id", intT + " NULL"},
			}
			for _, c := range cols {
				if err := AddColumnIfNotExists(ctx, exec, dialect, c.table, c.col, c.def); err != nil {
					return err
				}
			}

			indexes := []struct {
				table, name, columns string
				unique               bool
			}{
				{"cashier_shifts", "idx_cashier_shifts_status", "status, opened_at", false},
				{"cashier_shifts", "idx_cashier_shifts_user", "cashier_user_id, status", false},
				{"payment_transactions", "idx_pt_shift_id", "shift_id", false},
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
