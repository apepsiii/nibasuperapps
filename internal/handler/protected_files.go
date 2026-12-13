package handler

import (
	"database/sql"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/service"
)

// ServeProtectedUpload checks the same enrollment, ownership, and staff
// permissions for local uploads and objects fetched from private R2 storage.
func ServeProtectedUpload(db *sql.DB) echo.HandlerFunc {
	return ServeStorageUpload(db, service.NewStorageService(db))
}

func ServeStorageUpload(db *sql.DB, storage *service.StorageService) echo.HandlerFunc {
	return func(c echo.Context) error {
		rel := c.Param("*")
		if rel == "." || !fs.ValidPath(rel) || !filepath.IsLocal(filepath.FromSlash(rel)) || strings.ContainsAny(rel, "\\:\x00") {
			return echo.ErrForbidden
		}
		key, ok := strings.CutPrefix(rel, "lms/")
		if !ok {
			return echo.ErrNotFound
		}
		ctx := c.Request().Context()
		admin, adminOK := uploadAdminSession(c, db)
		teacherID, studentID := uploadPortalIDs(c, db)
		if !adminOK && teacherID == 0 && studentID == 0 {
			return echo.ErrUnauthorized
		}

		category, _, _ := strings.Cut(key, "/")
		var permissions []string
		var portalAllowed bool
		switch category {
		case "hr":
			permissions = []string{"hr.staff.read", "hr.staff.write"}
		case "ppdb":
			permissions = []string{"ppdb.applicants.read", "ppdb.applicants.write"}
		case "disciplinary":
			permissions = []string{"pastoral.disciplinary.read", "pastoral.disciplinary.write"}
		case "leaves":
			permissions = []string{"attendance.logs.read", "attendance.logs.write"}
			var found int
			portalAllowed = studentID > 0 && db.QueryRowContext(ctx, "SELECT 1 FROM student_leave_requests WHERE attachment_key=? AND student_id=? LIMIT 1", key, studentID).Scan(&found) == nil
		case "submissions":
			permissions = []string{"academic.master.read"}
			var found int
			portalAllowed = (teacherID > 0 || studentID > 0) && db.QueryRowContext(ctx, `
				SELECT 1 FROM lms_submissions sub
				JOIN lms_assignments a ON a.id=sub.assignment_id
				JOIN lms_meetings m ON m.id=a.meeting_id
				JOIN teacher_assignments ta ON ta.id=m.assignment_id
				WHERE sub.file_key=? AND (sub.student_id=? OR ta.staff_id=?) LIMIT 1`,
				key, studentID, teacherID).Scan(&found) == nil
		case "materials":
			permissions = []string{"academic.master.read"}
			var found int
			portalAllowed = (teacherID > 0 || studentID > 0) && db.QueryRowContext(ctx, `
				SELECT 1 FROM lms_materials mat
				JOIN lms_meetings m ON m.id=mat.meeting_id
				JOIN teacher_assignments ta ON ta.id=m.assignment_id
				LEFT JOIN students s ON s.id=? AND s.class_id=ta.class_id
				WHERE mat.file_key=? AND (ta.staff_id=? OR (m.is_published=1 AND s.id IS NOT NULL AND s.status='active')) LIMIT 1`,
				studentID, key, teacherID).Scan(&found) == nil
		default:
			return echo.ErrNotFound
		}
		if !portalAllowed {
			if !adminOK {
				return echo.ErrForbidden
			}
			granted, err := iam.NewRepository(db).GetUserPermissions(ctx, admin.UserID)
			if err != nil || !slices.ContainsFunc(permissions, func(perm string) bool { return slices.Contains(granted, perm) }) {
				return echo.ErrForbidden
			}
		}

		filename := path.Base(key)
		header := c.Response().Header()
		header.Set("Cache-Control", "private, no-store")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
		header.Set("Content-Type", "application/octet-stream")

		root, err := os.OpenRoot(filepath.Join("public", "uploads"))
		if err == nil {
			defer root.Close()
			file, openErr := root.Open(filepath.FromSlash(rel))
			if openErr == nil {
				defer file.Close()
				info, err := file.Stat()
				if err != nil || !info.Mode().IsRegular() {
					return echo.ErrNotFound
				}
				http.ServeContent(c.Response(), c.Request(), filename, info.ModTime(), file)
				return nil
			}
			err = openErr
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return echo.ErrNotFound
		}

		body, size, err := storage.OpenRemoteFile(ctx, key, c.Request().Method == http.MethodHead)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return echo.ErrNotFound
			}
			return echo.ErrBadGateway
		}
		if size >= 0 {
			header.Set("Content-Length", strconv.FormatInt(size, 10))
		}
		if body == nil {
			c.Response().WriteHeader(http.StatusOK)
			return nil
		}
		defer body.Close()
		return c.Stream(http.StatusOK, "application/octet-stream", body)
	}
}

func uploadAdminSession(c echo.Context, db *sql.DB) (AdminSessionInfo, bool) {
	if db == nil {
		return AdminSessionInfo{}, false
	}
	cookie, err := c.Cookie(config.GetCookieName())
	if err != nil || cookie.Value == "" {
		return AdminSessionInfo{}, false
	}
	return GetAdminSessionFromDB(db, cookie.Value)
}

func uploadPortalIDs(c echo.Context, db *sql.DB) (teacherID, studentID int) {
	if db == nil {
		return 0, 0
	}
	ctx := c.Request().Context()
	if cookie, err := c.Cookie(TeacherSessionCookie); err == nil && cookie.Value != "" {
		var expires time.Time
		err = db.QueryRowContext(ctx, `SELECT ts.staff_id, ts.expires_at FROM teacher_sessions ts
			JOIN staff s ON s.id=ts.staff_id WHERE ts.token=?`, cookie.Value).Scan(&teacherID, &expires)
		if err != nil || !time.Now().Before(expires) {
			teacherID = 0
		}
	}
	if cookie, err := c.Cookie(StudentSessionCookie); err == nil && cookie.Value != "" {
		var expires time.Time
		err = db.QueryRowContext(ctx, `SELECT ss.student_id, ss.expires_at FROM student_sessions ss
			JOIN students s ON s.id=ss.student_id WHERE ss.token=?`, cookie.Value).Scan(&studentID, &expires)
		if err == nil && time.Now().Before(expires) {
			return teacherID, studentID
		}
		studentID = 0
		if errors.Is(err, sql.ErrNoRows) {
			var legacy string
			if db.QueryRowContext(ctx, "SELECT setting_value FROM attendance_settings WHERE setting_key=?", studentSessionPrefix+cookie.Value).Scan(&legacy) == nil {
				if id, err := strconv.Atoi(strings.TrimSpace(legacy)); err == nil && id > 0 {
					if err := db.QueryRowContext(ctx, "SELECT id FROM students WHERE id=?", id).Scan(&studentID); err != nil {
						studentID = 0
					}
				}
			}
		}
	}
	return teacherID, studentID
}
