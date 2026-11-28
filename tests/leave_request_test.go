package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"

	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/service"
)

func TestLeaveRequest_StudentSubmitAndOverlapValidation(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	seedStudent(t, app, "9001", "Rina", "1234", true)

	var sid int
	err := app.DB.QueryRow("SELECT id FROM students WHERE nis = '9001'").Scan(&sid)
	assert.NoError(t, err)

	e := echo.New()
	storage := service.NewStorageService(app.DB)

	// 1. Invalid leave_type rejected
	formBad := url.Values{
		"leave_type": {"Bolos"},
		"start_date": {"2026-11-30"},
		"end_date":   {"2026-11-30"},
		"reason":     {"Alasan tidak valid"},
	}
	reqBad := httptest.NewRequest(http.MethodPost, "/api/student/leave-requests", strings.NewReader(formBad.Encode()))
	reqBad.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	recBad := httptest.NewRecorder()
	cBad := e.NewContext(reqBad, recBad)
	cBad.Set("student_id", strconv.Itoa(sid))

	assert.NoError(t, handler.SubmitStudentLeaveRequest(app.DB, storage)(cBad))
	assert.Equal(t, http.StatusBadRequest, recBad.Code)

	// 2. Valid submit with PNG attachment
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("leave_type", "Sakit")
	_ = writer.WriteField("start_date", "2026-11-30")
	_ = writer.WriteField("end_date", "2026-12-01")
	_ = writer.WriteField("reason", "Demam tinggi, ada surat dokter")
	part, err := writer.CreateFormFile("attachment", "surat_dokter.png")
	assert.NoError(t, err)
	// Minimal PNG signature so http.DetectContentType identifies image/png
	_, _ = part.Write([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	_ = writer.Close()

	reqOK := httptest.NewRequest(http.MethodPost, "/api/student/leave-requests", &body)
	reqOK.Header.Set(echo.HeaderContentType, writer.FormDataContentType())
	recOK := httptest.NewRecorder()
	cOK := e.NewContext(reqOK, recOK)
	cOK.Set("student_id", strconv.Itoa(sid))

	assert.NoError(t, handler.SubmitStudentLeaveRequest(app.DB, storage)(cOK))
	assert.Equal(t, http.StatusCreated, recOK.Code)

	var resp map[string]interface{}
	assert.NoError(t, json.Unmarshal(recOK.Body.Bytes(), &resp))
	assert.Equal(t, "pending", resp["status"])
	attURL, _ := resp["attachment_url"].(string)
	assert.NotEmpty(t, attURL)
	if strings.HasPrefix(attURL, "/assets/uploads/") {
		rel := strings.TrimPrefix(attURL, "/assets/uploads/")
		defer os.Remove(filepath.Join("public", "uploads", rel))
	}

	// 3. Overlapping date range rejected with 409 Conflict
	formOverlap := url.Values{
		"leave_type": {"Izin"},
		"start_date": {"2026-12-01"},
		"end_date":   {"2026-12-02"},
		"reason":     {"Acara keluarga"},
	}
	reqOv := httptest.NewRequest(http.MethodPost, "/api/student/leave-requests", strings.NewReader(formOverlap.Encode()))
	reqOv.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	recOv := httptest.NewRecorder()
	cOv := e.NewContext(reqOv, recOv)
	cOv.Set("student_id", strconv.Itoa(sid))

	assert.NoError(t, handler.SubmitStudentLeaveRequest(app.DB, storage)(cOv))
	assert.Equal(t, http.StatusConflict, recOv.Code)

	// 4. Student history lists the created request
	reqList := httptest.NewRequest(http.MethodGet, "/api/student/leave-requests", nil)
	recList := httptest.NewRecorder()
	cList := e.NewContext(reqList, recList)
	cList.Set("student_id", strconv.Itoa(sid))

	assert.NoError(t, handler.GetStudentLeaveRequests(app.DB)(cList))
	assert.Equal(t, http.StatusOK, recList.Code)
	assert.Contains(t, recList.Body.String(), "Demam tinggi")
}

func TestLeaveRequest_CancelIDORAndOwner(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	seedStudent(t, app, "9002", "Owner", "1234", true)
	seedStudent(t, app, "9003", "Other", "1234", true)

	var ownerID, otherID int
	assert.NoError(t, app.DB.QueryRow("SELECT id FROM students WHERE nis = '9002'").Scan(&ownerID))
	assert.NoError(t, app.DB.QueryRow("SELECT id FROM students WHERE nis = '9003'").Scan(&otherID))

	res, err := app.DB.Exec(`
		INSERT INTO student_leave_requests (student_id, leave_type, start_date, end_date, reason, status)
		VALUES (?, 'Izin', '2026-11-30', '2026-11-30', 'Keperluan keluarga', 'pending')`, ownerID)
	assert.NoError(t, err)
	reqID, _ := res.LastInsertId()

	e := echo.New()
	storage := service.NewStorageService(app.DB)

	// Other student cannot cancel (403 Forbidden)
	reqOther := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/student/leave-requests/%d", reqID), nil)
	recOther := httptest.NewRecorder()
	cOther := e.NewContext(reqOther, recOther)
	cOther.SetParamNames("id")
	cOther.SetParamValues(strconv.FormatInt(reqID, 10))
	cOther.Set("student_id", strconv.Itoa(otherID))

	assert.NoError(t, handler.CancelStudentLeaveRequest(app.DB, storage)(cOther))
	assert.Equal(t, http.StatusForbidden, recOther.Code)

	// Owner can cancel pending request (200 OK)
	reqOwner := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/student/leave-requests/%d", reqID), nil)
	recOwner := httptest.NewRecorder()
	cOwner := e.NewContext(reqOwner, recOwner)
	cOwner.SetParamNames("id")
	cOwner.SetParamValues(strconv.FormatInt(reqID, 10))
	cOwner.Set("student_id", strconv.Itoa(ownerID))

	assert.NoError(t, handler.CancelStudentLeaveRequest(app.DB, storage)(cOwner))
	assert.Equal(t, http.StatusOK, recOwner.Code)

	var count int
	_ = app.DB.QueryRow("SELECT COUNT(*) FROM student_leave_requests WHERE id = ?", reqID).Scan(&count)
	assert.Equal(t, 0, count)
}

func TestLeaveRequest_AdminApproveAndRejectWorkflow(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	seedStudent(t, app, "9004", "Dewi", "1234", true)

	var sid int
	assert.NoError(t, app.DB.QueryRow("SELECT id FROM students WHERE nis = '9004'").Scan(&sid))

	// Add a national holiday on Tuesday 2026-12-01; Sunday 2026-11-29 is weekend.
	// Monday 2026-11-30 and Wednesday 2026-12-02 should be logged as working days.
	_, err := app.DB.Exec("INSERT INTO holidays (date, name, type, description) VALUES ('2026-12-01', 'Libur Tes', 'national', 'Libur Tes')")
	assert.NoError(t, err)

	res1, err := app.DB.Exec(`
		INSERT INTO student_leave_requests (student_id, leave_type, start_date, end_date, reason, status)
		VALUES (?, 'Sakit', '2026-11-29', '2026-12-02', 'Sakit flu berat', 'pending')`, sid)
	assert.NoError(t, err)
	approveID, _ := res1.LastInsertId()

	res2, err := app.DB.Exec(`
		INSERT INTO student_leave_requests (student_id, leave_type, start_date, end_date, reason, status)
		VALUES (?, 'Izin', '2026-12-04', '2026-12-04', 'Tanpa keterangan jelas', 'pending')`, sid)
	assert.NoError(t, err)
	rejectID, _ := res2.LastInsertId()

	e := echo.New()

	// Admin lists pending requests
	reqList := httptest.NewRequest(http.MethodGet, "/admin/leave-requests?status=pending", nil)
	recList := httptest.NewRecorder()
	assert.NoError(t, handler.AdminGetLeaveRequests(app.DB)(e.NewContext(reqList, recList)))
	assert.Equal(t, http.StatusOK, recList.Code)

	var listBody map[string]interface{}
	assert.NoError(t, json.Unmarshal(recList.Body.Bytes(), &listBody))
	counts := listBody["counts"].(map[string]interface{})
	assert.Equal(t, float64(2), counts["pending"])

	// Approve request #1
	reqApp := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/admin/leave-requests/%d/approve", approveID), strings.NewReader(`{"note":"Surat valid"}`))
	reqApp.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	recApp := httptest.NewRecorder()
	cApp := e.NewContext(reqApp, recApp)
	cApp.SetParamNames("id")
	cApp.SetParamValues(strconv.FormatInt(approveID, 10))
	assert.NoError(t, handler.AdminApproveLeaveRequest(app.DB)(cApp))
	assert.Equal(t, http.StatusOK, recApp.Code)

	// Verify 2 working days logged (2026-11-30 & 2026-12-02; skipped Sunday 11-29 and holiday 12-01)
	var loggedCount int
	assert.NoError(t, app.DB.QueryRow("SELECT COUNT(*) FROM attendance_logs WHERE student_id = ? AND status = 'Sakit' AND method = 'IZIN_ONLINE'", sid).Scan(&loggedCount))
	assert.Equal(t, 2, loggedCount)

	// Double-approve rejected
	reqApp2 := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/admin/leave-requests/%d/approve", approveID), nil)
	recApp2 := httptest.NewRecorder()
	cApp2 := e.NewContext(reqApp2, recApp2)
	cApp2.SetParamNames("id")
	cApp2.SetParamValues(strconv.FormatInt(approveID, 10))
	assert.NoError(t, handler.AdminApproveLeaveRequest(app.DB)(cApp2))
	assert.Equal(t, http.StatusBadRequest, recApp2.Code)

	// Reject request #2
	reqRej := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/admin/leave-requests/%d/reject", rejectID), strings.NewReader(`{"note":"Lampiran belum ada"}`))
	reqRej.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	recRej := httptest.NewRecorder()
	cRej := e.NewContext(reqRej, recRej)
	cRej.SetParamNames("id")
	cRej.SetParamValues(strconv.FormatInt(rejectID, 10))
	assert.NoError(t, handler.AdminRejectLeaveRequest(app.DB)(cRej))
	assert.Equal(t, http.StatusOK, recRej.Code)

	var rejStatus, rejNote string
	assert.NoError(t, app.DB.QueryRow("SELECT status, admin_note FROM student_leave_requests WHERE id = ?", rejectID).Scan(&rejStatus, &rejNote))
	assert.Equal(t, "rejected", rejStatus)
	assert.Equal(t, "Lampiran belum ada", rejNote)

	// Verify 2 in-app notifications created (1 approved + 1 rejected)
	var notifCount int
	assert.NoError(t, app.DB.QueryRow("SELECT COUNT(*) FROM notifications WHERE recipient_type = 'student' AND recipient_id = ?", sid).Scan(&notifCount))
	assert.Equal(t, 2, notifCount)
}
