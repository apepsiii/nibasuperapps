package tests

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/service"
)

func TestFS07_PhotoPreservedOnUpdateConflict(t *testing.T) {
	photoDir := t.TempDir()
	t.Setenv("PHOTO_PATH", photoDir)
	previous := filepath.Join(photoDir, "old.jpg")
	require.NoError(t, os.WriteFile(previous, []byte("old image"), 0600))
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE students (id INTEGER PRIMARY KEY, rfid_uid TEXT UNIQUE, nis TEXT, nis_siswa TEXT,
		name TEXT, parent_name TEXT, parent_phone TEXT, class_id INTEGER, photo TEXT, birthday TEXT, status TEXT);
		INSERT INTO students (id, rfid_uid, nis, photo) VALUES (1, 'one', '001', 'old.jpg'), (2, 'two', '002', '')`)
	require.NoError(t, err)

	form := url.Values{"rfid_uid": {"two"}, "nis": {"001"}, "name": {"New Name"}, "captured_photo": {"/9j/2Q=="}}
	req := httptest.NewRequest(http.MethodPost, "/admin/student/update/1", strings.NewReader(form.Encode()))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	require.NoError(t, handler.UpdateStudent(db)(c))
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	var photo string
	require.NoError(t, db.QueryRow("SELECT photo FROM students WHERE id=1").Scan(&photo))
	require.Equal(t, "old.jpg", photo)
	files, err := os.ReadDir(photoDir)
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.Equal(t, "old.jpg", files[0].Name())
}

func TestFS06_FS12_StorageService_DeleteGuardAndConcurrency(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	svc := service.NewStorageService(app.DB)
	ctx := context.Background()

	// Empty key must be rejected
	assert.Error(t, svc.DeleteFile(ctx, ""))
	assert.Error(t, svc.DeleteFile(ctx, "   "))

	// Traversal keys must be rejected
	assert.Error(t, svc.DeleteFile(ctx, "../../config.yaml"))
	assert.Error(t, svc.DeleteFile(ctx, "../secret.txt"))
	assert.Error(t, svc.DeleteFile(ctx, "..\\..\\config.yaml"))

	// Concurrent uploads/deletes must not race or panic
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			key := "test_race/file_" + string(rune('a'+idx)) + ".txt"
			url, err := svc.UploadFile(ctx, key, strings.NewReader("hello"), "text/plain")
			assert.NoError(t, err)
			assert.Contains(t, url, key)
			assert.NoError(t, svc.DeleteFile(ctx, key))
		}(i)
	}
	wg.Wait()
}
