package tests

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/handler"
	"nibasuperapps/pkg/utils"
)

func TestFS04_SafeUploadFilename_BlocksTraversal(t *testing.T) {
	cases := []string{
		"../../evil",
		"..\\..\\windows\\system32\\cmd",
		"..",
		".",
		"123/../../etc/passwd",
		"  2024001  ",
	}
	for _, nis := range cases {
		name := utils.SafeUploadFilename("claim", nis, ".jpg")
		assert.NotContains(t, name, "..", "filename must not contain '..' for input %q", nis)
		assert.NotContains(t, name, "/", "filename must not contain '/' for input %q", nis)
		assert.NotContains(t, name, "\\", "filename must not contain '\\' for input %q", nis)
		assert.True(t, strings.HasPrefix(name, "claim_"), "filename must keep prefix for input %q", nis)
		assert.True(t, strings.HasSuffix(name, ".jpg"), "filename must keep extension for input %q", nis)
	}
}

func TestFS02_ProtectedUploads_RequiresAuth(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	// Ensure a dummy file exists under public/uploads/lms/ppdb/test/
	tmpDir := filepath.Join("public", "uploads", "lms", "ppdb", "test")
	require.NoError(t, os.MkdirAll(tmpDir, 0755))
	tmpFile := filepath.Join(tmpDir, "doc.txt")
	require.NoError(t, os.WriteFile(tmpFile, []byte("sensitive pii"), 0644))
	defer os.RemoveAll(filepath.Join("public", "uploads", "lms", "ppdb", "test"))

	e := echo.New()
	e.GET("/assets/uploads/*", handler.ServeProtectedUpload(app.DB))

	// 1. Unauthenticated request must return 401
	req := httptest.NewRequest(http.MethodGet, "/assets/uploads/lms/ppdb/test/doc.txt", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// 2. Path traversal attempt must return 403
	reqTrav := httptest.NewRequest(http.MethodGet, "/assets/uploads/../../config.yaml", nil)
	recTrav := httptest.NewRecorder()
	e.ServeHTTP(recTrav, reqTrav)
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, recTrav.Code)
}

func TestFS02_LeaveAttachmentRequiresOwnership(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("UPLOAD_PATH", "bells")
	app, teardown := setupTestApp(t)
	defer teardown()
	seedStudent(t, app, "FS-OWNER", "Owner", "", true)
	seedStudent(t, app, "FS-OTHER", "Other", "", true)
	for nis, token := range map[string]string{"FS-OWNER": "owner-session", "FS-OTHER": "other-session"} {
		_, err := app.DB.Exec("INSERT INTO student_sessions (student_id, token, expires_at) SELECT id, ?, ? FROM students WHERE nis=?",
			token, time.Now().Add(time.Hour), nis)
		require.NoError(t, err)
	}
	key := "leaves/attachment.pdf"
	_, err := app.DB.Exec(`INSERT INTO student_leave_requests (student_id, leave_type, start_date, end_date, reason, attachment_key)
		SELECT id, 'Izin', '2026-01-01', '2026-01-01', 'Fixture', ? FROM students WHERE nis='FS-OWNER'`, key)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join("public", "uploads", "lms", "leaves"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join("public", "uploads", "lms", key), []byte("fixture"), 0600))

	e := echo.New()
	e.GET("/assets/uploads/*", handler.ServeProtectedUpload(app.DB))
	for token, status := range map[string]int{"owner-session": http.StatusOK, "other-session": http.StatusForbidden} {
		req := httptest.NewRequest(http.MethodGet, "/assets/uploads/lms/"+key, nil)
		req.AddCookie(&http.Cookie{Name: handler.StudentSessionCookie, Value: token})
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, token)
		if status == http.StatusOK {
			require.Equal(t, "fixture", rec.Body.String())
			require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		}
	}
}

func TestFS03_BackupIncludesManifest(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("UPLOAD_PATH", "bells")
	t.Setenv("AUDIO_PATH", "announcements")
	t.Setenv("PHOTO_PATH", "photos")
	t.Setenv("SIGNAGE_PATH", "signage")
	t.Setenv("DB_PATH", "restore.db")
	app, teardown := setupTestApp(t)
	defer teardown()

	require.NoError(t, os.WriteFile("bells/test.mp3", []byte("original audio"), 0600))
	_, err := app.DB.Exec("CREATE TABLE backup_probe (label TEXT); INSERT INTO backup_probe VALUES ('snapshot')")
	require.NoError(t, err)
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/admin/backup", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err = handler.BackupDatabase(app.DB)(c)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"))

	data, err := io.ReadAll(rec.Body)
	require.NoError(t, err)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)

	found := map[string]bool{}
	for _, f := range zr.File {
		found[f.Name] = true
	}
	assert.True(t, found["database.db"], "backup zip must include database.db")
	assert.True(t, found["manifest.json"], "backup zip must include manifest.json")
	require.True(t, found["uploads/bells/test.mp3"])

	var changed bytes.Buffer
	zipWriter := zip.NewWriter(&changed)
	for _, entry := range zr.File {
		dst, err := zipWriter.Create(entry.Name)
		require.NoError(t, err)
		if entry.Name == "uploads/bells/test.mp3" {
			_, err = dst.Write([]byte("replaced audio"))
			require.NoError(t, err)
			continue
		}
		src, err := entry.Open()
		require.NoError(t, err)
		_, err = io.Copy(dst, src)
		require.NoError(t, err)
		require.NoError(t, src.Close())
	}
	require.NoError(t, zipWriter.Close())
	rejected := submitRestoreFixture(t, e, app.DB, changed.Bytes())
	require.Equal(t, http.StatusBadRequest, rejected.Code, rejected.Body.String())
	require.Contains(t, rejected.Body.String(), "checksum file tidak cocok")
	require.NoFileExists(t, "restore.db.restore-pending.zip")

	rec = submitRestoreFixture(t, e, app.DB, data)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	require.NoError(t, app.DB.Ping())
	require.NoFileExists(t, "restore.db")

	require.NoError(t, os.Remove("bells/test.mp3"))
	require.NoError(t, os.Mkdir("bells/test.mp3", 0755))
	require.Error(t, handler.ApplyPendingRestore())
	require.FileExists(t, "restore.db.restore-pending.zip")
	require.NoFileExists(t, "restore.db")
	require.NoError(t, os.Remove("bells/test.mp3"))

	require.NoError(t, os.WriteFile("bells/test.mp3", []byte("changed"), 0600))
	require.NoError(t, handler.ApplyPendingRestore())
	require.NoFileExists(t, "restore.db.restore-pending.zip")
	audio, err := os.ReadFile("bells/test.mp3")
	require.NoError(t, err)
	require.Equal(t, "original audio", string(audio))

	restored, err := sql.Open("sqlite", "restore.db")
	require.NoError(t, err)
	defer restored.Close()
	var label string
	require.NoError(t, restored.QueryRow("SELECT label FROM backup_probe").Scan(&label))
	require.Equal(t, "snapshot", label)
}

func submitRestoreFixture(t *testing.T, e *echo.Echo, db *sql.DB, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("backup_file", "backup.zip")
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, form.Close())

	req := httptest.NewRequest(http.MethodPost, "/admin/restore", &body)
	req.Header.Set(echo.HeaderContentType, form.FormDataContentType())
	rec := httptest.NewRecorder()
	require.NoError(t, handler.RestoreDatabase(db)(e.NewContext(req, rec)))
	return rec
}
