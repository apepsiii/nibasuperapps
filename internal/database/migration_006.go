package database

import (
	"context"
	"fmt"

	"nibasuperapps/internal/modules/shared"
)

// buildMigration006DDL returns the Epic 8 Phase 0 student portal schema:
// 1) point_rules / point_claims normalized out of legacy runtime handler DDL
//    (previously SQLite-only AUTOINCREMENT executed per-request in
//    student_portal.go — DB anti-pattern) into the versioned Dual-Engine
//    migration runner, and
// 2) student_announcement_reads so read receipts persist server-side
//    instead of the previous client-side-only stub.
func buildMigration006DDL(d shared.Dialect) []string {
	pk := d.AutoIncrementPK()
	intT := intColType(d)
	opts := d.TableOptions()

	return []string{
		// 1. Claimable point rules (moved out of student_portal.go handler DDL).
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS point_rules (
			id %s,
			category VARCHAR(100),
			name VARCHAR(255),
			points INT,
			description TEXT
		)%s`, pk, opts),

		// 2. Student point claims (moved out of student_portal.go handler DDL).
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS point_claims (
			id %s,
			student_id %s NOT NULL,
			rule_id %s NOT NULL,
			description TEXT,
			evidence VARCHAR(255),
			status VARCHAR(20) DEFAULT 'pending',
			submitted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			reviewed_at DATETIME,
			reviewed_by %s,
			FOREIGN KEY (student_id) REFERENCES students(id),
			FOREIGN KEY (rule_id) REFERENCES point_rules(id)
		)%s`, pk, intT, intT, intT, opts),

		// 3. Persistent announcement read receipts (Epic 8 / STD-002).
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_announcement_reads (
			student_id %s NOT NULL,
			announcement_id %s NOT NULL,
			read_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (student_id, announcement_id),
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (announcement_id) REFERENCES announcements(id) ON DELETE CASCADE
		)%s`, intT, intT, opts),

		// 4. Portal broadcast read receipts (Epic 8 / STD-002). Kept separate
		//    from broadcast_recipients so marking a message read never locks
		//    rows the admin delivery monitor reads.
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_broadcast_reads (
			student_id %s NOT NULL,
			campaign_id %s NOT NULL,
			read_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (student_id, campaign_id),
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (campaign_id) REFERENCES broadcast_campaigns(id) ON DELETE CASCADE
		)%s`, intT, intT, opts),
	}
}

func migration006StudentPortal() Migration {
	return Migration{
		Version: "006_v3_student_portal",
		Name:    "student_portal_point_claims_and_announcement_reads",
		SQLite:  buildMigration006DDL(shared.DialectSQLite),
		MySQL:   buildMigration006DDL(shared.DialectMySQL),
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			indexes := []struct {
				table, name, columns string
				unique               bool
			}{
				{"point_claims", "idx_point_claims_student", "student_id", false},
				{"point_claims", "idx_point_claims_status", "status", false},
				{"student_announcement_reads", "idx_student_announcement_reads_student", "student_id, read_at", false},
				{"student_broadcast_reads", "idx_student_broadcast_reads_student", "student_id, read_at", false},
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
