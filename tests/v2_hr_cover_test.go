package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/handler"
)

func loginTestTeacher(t *testing.T, e *echo.Echo, nip, password string) *http.Cookie {
	t.Helper()
	form := url.Values{
		"nip":      {nip},
		"password": {password},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/guru/login", strings.NewReader(form.Encode()))
	req.RemoteAddr = "10.30.1.50:12345"
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	csrfCK, csrfTok := fetchCSRFCookieAndToken(t, e)
	req.AddCookie(csrfCK)
	req.Header.Set("X-CSRF-Token", csrfTok)

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "teacher login failed: %s", rec.Body.String())

	for _, ck := range rec.Result().Cookies() {
		if ck.Name == handler.TeacherSessionCookie && ck.Value != "" {
			return ck
		}
	}
	t.Fatalf("expected teacher_session cookie")
	return nil
}

func TestV2HRCover_LeaveApproval_Candidates_Assign_And_PortalGuruTempAccess(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	pass := "R0lePass#2026!"
	createRoleUserViaAPI(t, e, adminCK, "kurikulum_hr", "Waka Kurikulum", pass, []string{"kurikulum"}, true)
	createRoleUserViaAPI(t, e, adminCK, "bendahara_hr", "Staf Keuangan", pass, []string{"bendahara"}, true)

	kurikulumCK, kCode, _ := loginTestUser(t, e, "kurikulum_hr", pass)
	require.Equal(t, http.StatusSeeOther, kCode)
	bendaharaCK, bCode, _ := loginTestUser(t, e, "bendahara_hr", pass)
	require.Equal(t, http.StatusSeeOther, bCode)

	// 1. RBAC Isolation: Bendahara must get 403 Forbidden on HR & Cover endpoints
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/admin/hr/staff"},
		{http.MethodGet, "/admin/hr/leaves"},
		{http.MethodGet, "/admin/cover/slots"},
		{http.MethodPost, "/admin/cover/assign"},
	} {
		rec := doAuthRequest(t, e, tc.method, tc.path, bendaharaCK, nil, true)
		assert.Equal(t, http.StatusForbidden, rec.Code, "bendahara must be blocked on %s %s", tc.method, tc.path)
	}

	// 2. Seed academic & staff fixtures: 3 teachers (1 absent, 1 free same-dept, 1 busy same-dept, 1 free other-dept)
	tPassHash, err := bcrypt.GenerateFromPassword([]byte("guru123"), bcrypt.DefaultCost)
	require.NoError(t, err)

	resMaj, err := app.DB.Exec(`INSERT INTO majors (name) VALUES ('RPL')`)
	require.NoError(t, err)
	majID, _ := resMaj.LastInsertId()

	resCls1, err := app.DB.Exec(`INSERT INTO classes (name, major_id, grade_level) VALUES ('XI RPL 1', ?, 'XI')`, majID)
	require.NoError(t, err)
	cls1ID, _ := resCls1.LastInsertId()

	resCls2, err := app.DB.Exec(`INSERT INTO classes (name, major_id, grade_level) VALUES ('XII RPL 1', ?, 'XII')`, majID)
	require.NoError(t, err)
	cls2ID, _ := resCls2.LastInsertId()

	resStu, err := app.DB.Exec(`INSERT INTO students (rfid_uid, nis, name, class_id, status) VALUES ('RF-COV-1', '24901', 'Siswa Cover', ?, 'active')`, cls1ID)
	require.NoError(t, err)
	stuID, _ := resStu.LastInsertId()

	// Insert teachers
	insertStaff := func(nip, name, role string) int {
		res, err := app.DB.Exec(`INSERT INTO staff (nip, name, role, password) VALUES (?, ?, ?, ?)`, nip, name, role, string(tPassHash))
		require.NoError(t, err)
		id, _ := res.LastInsertId()
		return int(id)
	}
	absentID := insertStaff("198001", "Pak Absent", "Guru Produktif")
	subFreeSameDeptID := insertStaff("198002", "Bu Serumpun Kosong", "Guru Produktif")
	subBusySameDeptID := insertStaff("198003", "Pak Serumpun Sibuk", "Guru Produktif")
	subFreeOtherDeptID := insertStaff("198004", "Bu Lintas Rumpun", "Guru Mapel")
	unrelatedTeacherID := insertStaff("198005", "Pak Tidak Terkait", "Guru Mapel")
	_ = unrelatedTeacherID

	// Departments & Subjects
	var prodDeptID, normDeptID int
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM subject_departments WHERE code = 'PROD'`).Scan(&prodDeptID))
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM subject_departments WHERE code = 'NORM'`).Scan(&normDeptID))

	resSub1, err := app.DB.Exec(`INSERT INTO subjects (code, name, department_id) VALUES ('PBO', 'Pemrograman Berorientasi Objek', ?)`, prodDeptID)
	require.NoError(t, err)
	sub1ID, _ := resSub1.LastInsertId()

	resSub2, err := app.DB.Exec(`INSERT INTO subjects (code, name, department_id) VALUES ('WEB', 'Pemrograman Web', ?)`, prodDeptID)
	require.NoError(t, err)
	sub2ID, _ := resSub2.LastInsertId()

	resSub3, err := app.DB.Exec(`INSERT INTO subjects (code, name, department_id) VALUES ('PPKN', 'Pendidikan Pancasila', ?)`, normDeptID)
	require.NoError(t, err)
	sub3ID, _ := resSub3.LastInsertId()

	// Assignments
	resTA1, err := app.DB.Exec(`INSERT INTO teacher_assignments (staff_id, subject_id, class_id, weekly_jp) VALUES (?, ?, ?, 4)`, absentID, sub1ID, cls1ID)
	require.NoError(t, err)
	taAbsentID, _ := resTA1.LastInsertId()

	// Same-dept free teacher teaches WEB on another day (so they share department PROD, free on Monday 07:30-09:00)
	_, err = app.DB.Exec(`INSERT INTO teacher_assignments (staff_id, subject_id, class_id, weekly_jp) VALUES (?, ?, ?, 4)`, subFreeSameDeptID, sub2ID, cls2ID)
	require.NoError(t, err)

	// Same-dept busy teacher teaches WEB in XII RPL 1 on Monday 08:00-09:30 (overlaps 07:30-09:00)
	resTABusy, err := app.DB.Exec(`INSERT INTO teacher_assignments (staff_id, subject_id, class_id, weekly_jp) VALUES (?, ?, ?, 4)`, subBusySameDeptID, sub2ID, cls2ID)
	require.NoError(t, err)
	taBusyID, _ := resTABusy.LastInsertId()

	// Other-dept free teacher teaches PPKN
	_, err = app.DB.Exec(`INSERT INTO teacher_assignments (staff_id, subject_id, class_id, weekly_jp) VALUES (?, ?, ?, 2)`, subFreeOtherDeptID, sub3ID, cls1ID)
	require.NoError(t, err)

	// Timetables: 2026-12-07 is a Monday (day_of_week = 1)
	resTT1, err := app.DB.Exec(`INSERT INTO class_timetables (assignment_id, day_of_week, start_time, end_time, room) VALUES (?, 1, '07:30', '09:00', 'Lab 1')`, taAbsentID)
	require.NoError(t, err)
	ttAbsentID, _ := resTT1.LastInsertId()

	_, err = app.DB.Exec(`INSERT INTO class_timetables (assignment_id, day_of_week, start_time, end_time, room) VALUES (?, 1, '08:00', '09:30', 'Lab 2')`, taBusyID)
	require.NoError(t, err)

	// Existing meeting for absent teacher's assignment
	resMeet, err := app.DB.Exec(`INSERT INTO lms_meetings (assignment_id, meeting_order, title, meeting_date) VALUES (?, 1, 'Pertemuan 1 PBO', '2026-12-07')`, taAbsentID)
	require.NoError(t, err)
	meetingID, _ := resMeet.LastInsertId()

	// 3. Test HR Profile & Document management (Kurikulum can read, Superadmin/TU can write)
	hrProfUpd := doAuthRequest(t, e, http.MethodPut, fmt.Sprintf("/admin/hr/staff/%d/profile", absentID), adminCK, map[string]any{
		"nik":                   "3201010101018888",
		"nuptk":                 "1234567890123456",
		"niy_nigk":              "NIY-2020-01",
		"nrg":                   "NRG-9988",
		"ptk_type":              "Guru Produktif",
		"employment_status":     "GTY",
		"base_teaching_hours":   24,
		"is_certified_educator": true,
	}, true)
	require.Equal(t, http.StatusOK, hrProfUpd.Code, hrProfUpd.Body.String())

	hrDocAdd := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/hr/staff/%d/documents", absentID), adminCK, map[string]any{
		"doc_type":   "sk_pengangkatan",
		"title":      "SK GTY 2020",
		"doc_number": "SK/001/2020",
	}, true)
	require.Equal(t, http.StatusCreated, hrDocAdd.Code, hrDocAdd.Body.String())

	// 4. Absent teacher submits leave request from Portal Guru for Monday 2026-12-07
	absentTeacherCK := loginTestTeacher(t, e, "198001", "guru123")
	leaveRec := doAuthRequest(t, e, http.MethodPost, "/api/guru/leave-requests", absentTeacherCK, map[string]any{
		"leave_type": "dinas_luar",
		"start_date": "2026-12-07",
		"end_date":   "2026-12-07",
		"reason":     "Pelatihan Kurikulum Merdeka Industri",
	}, true)
	require.Equal(t, http.StatusCreated, leaveRec.Code, leaveRec.Body.String())
	var leaveCreated struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(leaveRec.Body.Bytes(), &leaveCreated))
	require.Greater(t, leaveCreated.Data.ID, int64(0))

	// 5. Kurikulum approves leave -> automatically generates needed slot in teacher_cover_assignments + syncs attendance_logs
	appRec := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/hr/leaves/%d/approve", leaveCreated.Data.ID), kurikulumCK, nil, true)
	require.Equal(t, http.StatusOK, appRec.Code, appRec.Body.String())
	var appPayload struct {
		Data struct {
			AffectedSlots []struct {
				CoverID     int    `json:"cover_id"`
				TimetableID int    `json:"timetable_id"`
				Status      string `json:"status"`
			} `json:"affected_slots"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(appRec.Body.Bytes(), &appPayload))
	require.Len(t, appPayload.Data.AffectedSlots, 1)
	coverID := appPayload.Data.AffectedSlots[0].CoverID
	assert.Equal(t, int(ttAbsentID), appPayload.Data.AffectedSlots[0].TimetableID)
	assert.Equal(t, "needed", appPayload.Data.AffectedSlots[0].Status)

	// Verify attendance_logs synced
	var attStatus string
	require.NoError(t, app.DB.QueryRow(`SELECT status FROM attendance_logs WHERE staff_id = ? AND date = '2026-12-07'`, absentID).Scan(&attStatus))
	assert.Equal(t, "Dinas Luar", attStatus)

	// 6. Find candidates: Bu Serumpun Kosong must rank #1 (available + same department), Pak Serumpun Sibuk must be unavailable
	candRec := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/cover/candidates?cover_id=%d", coverID), kurikulumCK, nil, true)
	require.Equal(t, http.StatusOK, candRec.Code, candRec.Body.String())
	var candPayload struct {
		Data []struct {
			StaffID          int    `json:"staff_id"`
			Name             string `json:"name"`
			IsSameDepartment bool   `json:"is_same_department"`
			IsAvailable      bool   `json:"is_available"`
			ConflictReason   string `json:"conflict_reason"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(candRec.Body.Bytes(), &candPayload))
	require.NotEmpty(t, candPayload.Data)
	assert.Equal(t, subFreeSameDeptID, candPayload.Data[0].StaffID, "same-department free teacher must be top candidate")
	assert.True(t, candPayload.Data[0].IsSameDepartment)
	assert.True(t, candPayload.Data[0].IsAvailable)

	var foundBusy bool
	for _, c := range candPayload.Data {
		if c.StaffID == subBusySameDeptID {
			foundBusy = true
			assert.False(t, c.IsAvailable)
			assert.NotEmpty(t, c.ConflictReason)
		}
	}
	assert.True(t, foundBusy)

	// 7. Assigning busy teacher must fail with 409 Conflict
	conflictAssign := doAuthRequest(t, e, http.MethodPost, "/admin/cover/assign", kurikulumCK, map[string]any{
		"cover_id":            coverID,
		"substitute_staff_id": subBusySameDeptID,
	}, true)
	assert.Equal(t, http.StatusConflict, conflictAssign.Code)

	// 8. Assign Bu Serumpun Kosong -> succeeds + creates teacher notification
	okAssign := doAuthRequest(t, e, http.MethodPost, "/admin/cover/assign", kurikulumCK, map[string]any{
		"cover_id":            coverID,
		"substitute_staff_id": subFreeSameDeptID,
		"instruction_note":    "Lanjutkan materi Encapsulation bab 3",
	}, true)
	require.Equal(t, http.StatusOK, okAssign.Code, okAssign.Body.String())

	// 9. Portal Guru Temporary Access:
	// - Unrelated teacher must still receive 403 Forbidden
	unrelatedCK := loginTestTeacher(t, e, "198005", "guru123")
	unrelMeetings := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/api/guru/meetings/%d", taAbsentID), unrelatedCK, nil, true)
	assert.Equal(t, http.StatusForbidden, unrelMeetings.Code)

	// - Assigned substitute teacher sees the cover assignment in /api/guru/cover-assignments and /api/guru/profile
	subCK := loginTestTeacher(t, e, "198002", "guru123")
	covListRec := doAuthRequest(t, e, http.MethodGet, "/api/guru/cover-assignments", subCK, nil, true)
	require.Equal(t, http.StatusOK, covListRec.Code)
	assert.Contains(t, covListRec.Body.String(), "Pemrograman Berorientasi Objek")

	profRec := doAuthRequest(t, e, http.MethodGet, "/api/guru/profile", subCK, nil, true)
	require.Equal(t, http.StatusOK, profRec.Code)
	assert.Contains(t, profRec.Body.String(), "cover_assignments")

	// - Substitute teacher can view meetings and save meeting attendance
	subMeetings := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/api/guru/meetings/%d", taAbsentID), subCK, nil, true)
	require.Equal(t, http.StatusOK, subMeetings.Code)

	attSaveRec := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/api/guru/meetings/%d/attendance", meetingID), subCK, map[string]any{
		"attendances": []map[string]any{
			{"student_id": stuID, "status": "H", "notes": "Hadir tepat waktu (inval)"},
		},
	}, true)
	require.Equal(t, http.StatusOK, attSaveRec.Code, attSaveRec.Body.String())

	// - Substitute teacher can create & submit teacher_journal via form POST
	jForm := url.Values{
		"assignment_id": {strconv.FormatInt(taAbsentID, 10)},
		"meeting_id":    {strconv.FormatInt(meetingID, 10)},
		"journal_date":  {"2026-12-07"},
		"meeting_order": {"1"},
		"lesson_topic":  {"Encapsulation (Guru Pengganti)"},
	}
	jReq := httptest.NewRequest(http.MethodPost, "/api/guru/journals", strings.NewReader(jForm.Encode()))
	jReq.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	jReq.AddCookie(subCK)
	csrfCK, csrfTok := fetchCSRFCookieAndToken(t, e, subCK)
	jReq.AddCookie(csrfCK)
	jReq.Header.Set("X-CSRF-Token", csrfTok)
	jRec := httptest.NewRecorder()
	e.ServeHTTP(jRec, jReq)
	require.Equal(t, http.StatusCreated, jRec.Code, jRec.Body.String())

	// 10. Verify substitute teacher's attendance & journal actions were audited in unified_audit_logs
	var auditCnt int
	require.NoError(t, app.DB.QueryRow(`
		SELECT COUNT(*) FROM unified_audit_logs
		WHERE actor_type = 'teacher' AND actor_id = ? AND entity_type IN ('lms_attendance', 'teacher_journal')
	`, subFreeSameDeptID).Scan(&auditCnt))
	assert.GreaterOrEqual(t, auditCnt, 2, "substitute teacher actions must be recorded in unified_audit_logs")
}
