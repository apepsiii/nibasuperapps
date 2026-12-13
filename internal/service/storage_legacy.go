package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// MigrateLegacyUploadURLs rewrites links previously generated for the
// configured R2 bucket. Other external attachments are preserved.
func (s *StorageService) MigrateLegacyUploadURLs(ctx context.Context) error {
	snap := s.refreshSnapshot()
	if snap.s3Client == nil {
		return nil
	}
	prefixes := []string{fmt.Sprintf("https://%s.r2.cloudflarestorage.com/%s/", snap.accountID, snap.bucketName)}
	if snap.publicURL != "" {
		prefixes = append(prefixes, snap.publicURL+"/")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, target := range []struct{ table, column, keyColumn, category string }{
		{"lms_materials", "content_url", "file_key", "materials/"},
		{"lms_submissions", "file_url", "file_key", "submissions/"},
		{"student_leave_requests", "attachment_url", "attachment_key", "leaves/"},
		{"staff_documents", "file_url", "file_key", "hr/"},
		{"ppdb_documents", "file_url", "file_key", "ppdb/"},
		{"student_disciplinary_actions", "document_url", "''", "disciplinary/"},
		{"student_disciplinary_actions", "attachment_url", "''", "disciplinary/"},
		{"student_disciplinary_actions", "evidence_url", "''", "disciplinary/"},
	} {
		query := fmt.Sprintf("SELECT id, %s, COALESCE(%s, '') FROM %s WHERE %s LIKE 'https://%%' OR %s LIKE 'http://%%'",
			target.column, target.keyColumn, target.table, target.column, target.column)
		rows, err := tx.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		type update struct {
			id       int64
			old, new string
		}
		var updates []update
		for rows.Next() {
			var id int64
			var old, fileKey string
			if err := rows.Scan(&id, &old, &fileKey); err != nil {
				rows.Close()
				return err
			}
			key := matchLegacyStorageURL(old, prefixes, fileKey, target.category)
			if key != "" {
				updates = append(updates, update{id, old, storageURL(key)})
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		query = fmt.Sprintf("UPDATE %s SET %s=? WHERE id=? AND %s=?", target.table, target.column, target.column)
		for _, item := range updates {
			if _, err := tx.ExecContext(ctx, query, item.new, item.id, item.old); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func matchLegacyStorageURL(old string, prefixes []string, fileKey, category string) string {
	for _, prefix := range prefixes {
		raw, ok := strings.CutPrefix(old, prefix)
		if !ok {
			continue
		}
		key, err := url.PathUnescape(raw)
		if err == nil && strings.HasPrefix(key, category) && validStorageKey(key) && (fileKey == "" || fileKey == key) {
			return key
		}
	}
	return ""
}
