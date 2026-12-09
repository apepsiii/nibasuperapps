package database

import (
	"context"
	"fmt"

	"nibasuperapps/internal/modules/shared"
)

func migration008ERPImprovements() Migration {
	return Migration{
		Version: "008_v3_erp_improvements",
		Name:    "fee_types_unique_code_and_disciplinary_attachments",
		SQLite:  []string{},
		MySQL:   []string{},
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			// 1. Add unique code to fee_types and backfill existing rows
			if err := AddColumnIfNotExists(ctx, exec, dialect, "fee_types", "code", "VARCHAR(30) DEFAULT ''"); err != nil {
				return err
			}
			// Backfill empty codes deterministically before creating index
			if dialect.IsMySQL() {
				if _, err := exec.ExecContext(ctx, `UPDATE fee_types SET code = CONCAT('FEE-', id) WHERE COALESCE(TRIM(code), '') = ''`); err != nil {
					return err
				}
				if err := CreateIndexIfNotExists(ctx, exec, dialect, "fee_types", "idx_fee_types_code", "code", false); err != nil {
					return fmt.Errorf("create idx_fee_types_code: %w", err)
				}
			} else {
				if _, err := exec.ExecContext(ctx, `UPDATE fee_types SET code = 'FEE-' || id WHERE COALESCE(TRIM(code), '') = ''`); err != nil {
					return err
				}
				if _, err := exec.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS uq_fee_types_code ON fee_types(code) WHERE code <> ''`); err != nil {
					return fmt.Errorf("create uq_fee_types_code: %w", err)
				}
			}

			// 2. Add evidence_url & document_url to student_disciplinary_actions (preserving attachment_url)
			if err := AddColumnIfNotExists(ctx, exec, dialect, "student_disciplinary_actions", "evidence_url", "VARCHAR(500) DEFAULT ''"); err != nil {
				return err
			}
			if err := AddColumnIfNotExists(ctx, exec, dialect, "student_disciplinary_actions", "document_url", "VARCHAR(500) DEFAULT ''"); err != nil {
				return err
			}
			if _, err := exec.ExecContext(ctx, `UPDATE student_disciplinary_actions SET document_url = attachment_url WHERE COALESCE(TRIM(document_url), '') = '' AND COALESCE(TRIM(attachment_url), '') != ''`); err != nil {
				return err
			}
			return nil
		},
	}
}
