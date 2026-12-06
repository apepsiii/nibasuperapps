package tests

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"
)

func TestV2Epic7_EraporSMK_TP_AutoDesc_ExcelRoundTrip_P5_PKL_And_AgentBridge(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	pass := "GuruEpic7!2026"
	hashBytes, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.MinCost)
	require.NoError(t, err)

	_, err = app.DB.Exec(`INSERT INTO majors (id, name, code) VALUES (1, 'Teknik Komputer & Jaringan', 'TKJ')`)
	require.NoError(t, err)

	recMajors := doAuthRequest(t, e, http.MethodGet, "/admin/majors/json", adminCK, nil, true)
	require.Equal(t, http.StatusOK, recMajors.Code)
	assert.Contains(t, recMajors.Body.String(), "Teknik Komputer")
	_, err = app.DB.Exec(`INSERT INTO classes (id, name, major_id, grade_level) VALUES (1, 'XI TKJ 1', 1, 'XI')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO subjects (id, code, name, major_id, category) VALUES (1, 'TKJ-301', 'Administrasi Infrastruktur Jaringan', 1, 'muatan_kejuruan')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO staff (id, nip, name, role, password) VALUES (1, '19880101', 'Guru Utama TKJ', 'Guru Produktif', ?), (2, '19880102', 'Guru Lain', 'Guru Mapel', ?)`, string(hashBytes), string(hashBytes))
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO teacher_assignments (id, staff_id, subject_id, class_id, academic_year, semester) VALUES (1, 1, 1, 1, '2026/2027', 1)`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO students (id, rfid_uid, nis, nisn, nis_siswa, name, class_id, status) VALUES (1, 'RF-701', '26701', '0099112233', '0099112233', 'Siti Nurhaliza', 1, 'active')`)
	require.NoError(t, err)

	guruCK := loginTestTeacher(t, e, "19880101", pass)
	otherGuruCK := loginTestTeacher(t, e, "19880102", pass)

	// 1. Unassigned teacher gets 403 Forbidden on TP scores
	recForbidden := doAuthRequest(t, e, http.MethodGet, "/api/guru/tp-scores/1", otherGuruCK, nil, true)
	assert.Equal(t, http.StatusForbidden, recForbidden.Code)

	// 2. Create 2 Learning Objectives (TP) with long descriptions to test <= 300 rune truncation
	var ayID int
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM academic_years WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&ayID))

	longDesc1 := "mengkonfigurasi routing dinamis OSPF, BGP multihoming, serta manajemen bandwidth firewall Mikrotik enterprise skala jaringan kampus terdistribusi dengan failover link ganda dan keamanan akses bertingkat"
	longDesc2 := "melakukan troubleshoot VLAN trunking IEEE 802.1Q, DHCP snooping, spanning tree rapid-pvst, serta analisis paket Wireshark pada perangkat switch managed core network"

	recTP1 := doAuthRequest(t, e, http.MethodPost, "/api/guru/learning-objectives", guruCK, map[string]any{
		"subject_id":       1,
		"academic_year_id": ayID,
		"grade_level":      "XI",
		"phase":            "F",
		"element_name":     "Administrasi Routing",
		"tp_code":          "TP.1",
		"description":      longDesc1,
	}, true)
	require.Equal(t, http.StatusCreated, recTP1.Code)
	var tp1Resp struct {
		Data struct {
			ID int `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recTP1.Body.Bytes(), &tp1Resp))

	recTP2 := doAuthRequest(t, e, http.MethodPost, "/api/guru/learning-objectives", guruCK, map[string]any{
		"subject_id":       1,
		"academic_year_id": ayID,
		"grade_level":      "XI",
		"phase":            "F",
		"element_name":     "Switching & Keamanan",
		"tp_code":          "TP.2",
		"description":      longDesc2,
	}, true)
	require.Equal(t, http.StatusCreated, recTP2.Code)
	var tp2Resp struct {
		Data struct {
			ID int `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recTP2.Body.Bytes(), &tp2Resp))

	// 3. Create Assessment Plan bound to TP1 & TP2, then submit TP scores with auto_describe=true
	recPlan := doAuthRequest(t, e, http.MethodPost, "/api/guru/assessment-plans", guruCK, map[string]any{
		"assignment_id":          1,
		"academic_year_id":       ayID,
		"assessment_category":    "sumatif_lingkup_materi",
		"title":                  "Sumatif Jaringan Dasar",
		"weight":                 1.0,
		"is_included_in_erapor":  true,
		"tp_ids":                 []int{tp1Resp.Data.ID, tp2Resp.Data.ID},
	}, true)
	require.Equal(t, http.StatusCreated, recPlan.Code)
	var planResp struct {
		Data struct {
			ID int `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recPlan.Body.Bytes(), &planResp))

	recScores := doAuthRequest(t, e, http.MethodPost, "/api/guru/tp-scores/1", guruCK, map[string]any{
		"auto_describe": true,
		"items": []map[string]any{
			{"student_id": 1, "assessment_plan_id": planResp.Data.ID, "tp_id": tp1Resp.Data.ID, "score": 92},
			{"student_id": 1, "assessment_plan_id": planResp.Data.ID, "tp_id": tp2Resp.Data.ID, "score": 68},
		},
	}, true)
	require.Equal(t, http.StatusOK, recScores.Code)

	var hiDesc, loDesc string
	var finalSc float64
	require.NoError(t, app.DB.QueryRow(`SELECT final_score, highest_achievement_desc, lowest_achievement_desc FROM subject_grades WHERE student_id = 1 AND assignment_id = 1`).Scan(&finalSc, &hiDesc, &loDesc))
	assert.Equal(t, 80.0, finalSc)
	assert.NotEmpty(t, hiDesc)
	assert.NotEmpty(t, loDesc)
	assert.LessOrEqual(t, utf8.RuneCountInString(hiDesc), 300)
	assert.LessOrEqual(t, utf8.RuneCountInString(loDesc), 300)

	// 4. Smart Excel Export -> modify grade -> Import Leger Excel round-trip
	recExp := doAuthRequest(t, e, http.MethodGet, "/api/guru/erapor/export/1", guruCK, nil, false)
	require.Equal(t, http.StatusOK, recExp.Code)
	wb, err := excelize.OpenReader(bytes.NewReader(recExp.Body.Bytes()))
	require.NoError(t, err)
	sheet := wb.GetSheetList()[0]
	require.NoError(t, wb.SetCellValue(sheet, "F2", 95.5))
	require.NoError(t, wb.SetCellValue(sheet, "G2", "Sangat menguasai konfigurasi OSPF & BGP."))
	var modBuf bytes.Buffer
	require.NoError(t, wb.Write(&modBuf))
	require.NoError(t, wb.Close())

	var mpBody bytes.Buffer
	mw := multipart.NewWriter(&mpBody)
	fw, err := mw.CreateFormFile("file", "leger_import.xlsx")
	require.NoError(t, err)
	_, err = fw.Write(modBuf.Bytes())
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	csrfCK, csrfTok := fetchCSRFCookieAndToken(t, e, guruCK)
	impReq := httptest.NewRequest(http.MethodPost, "/api/guru/erapor/import/1", &mpBody)
	impReq.Header.Set("Content-Type", mw.FormDataContentType())
	impReq.Header.Set("Accept", echo.MIMEApplicationJSON)
	impReq.AddCookie(guruCK)
	impReq.AddCookie(csrfCK)
	impReq.Header.Set("X-CSRF-Token", csrfTok)
	impRec := httptest.NewRecorder()
	e.ServeHTTP(impRec, impReq)
	require.Equal(t, http.StatusOK, impRec.Code)

	var syncStatus string
	require.NoError(t, app.DB.QueryRow(`SELECT final_score, erapor_sync_status FROM subject_grades WHERE student_id = 1 AND assignment_id = 1`).Scan(&finalSc, &syncStatus))
	assert.Equal(t, 95.5, finalSc)
	assert.Equal(t, "synced", syncStatus)

	// 5. P5 Sub-Element & PKL Dual Scoring (70% DUDI + 30% School)
	resP5, err := app.DB.Exec(`INSERT INTO p5_projects (academic_year, semester, title, theme) VALUES ('2026/2027', 1, 'Gaya Hidup Berkelanjutan', 'Ekologi')`)
	require.NoError(t, err)
	p5ID, _ := resP5.LastInsertId()

	recSub := doAuthRequest(t, e, http.MethodPost, "/admin/p5-sub-elements", adminCK, map[string]any{
		"project_id":       p5ID,
		"dimension_code":   "gotong_royong",
		"element_name":     "Kolaborasi",
		"sub_element_name": "Kerja sama membangun solusi energi bersih",
	}, true)
	require.Equal(t, http.StatusCreated, recSub.Code)
	var subResp struct {
		Data struct {
			ID int `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recSub.Body.Bytes(), &subResp))

	recP5Score := doAuthRequest(t, e, http.MethodPost, "/api/guru/p5-sub-elements/scores", guruCK, map[string]any{
		"items": []map[string]any{
			{"sub_element_id": subResp.Data.ID, "student_id": 1, "achievement_level": "SB", "notes": "Aktif memimpin tim"},
		},
	}, true)
	require.Equal(t, http.StatusOK, recP5Score.Code)

	resInd, err := app.DB.Exec(`INSERT INTO pkl_industries (id, name) VALUES (1, 'PT Telkom Akses')`)
	require.NoError(t, err)
	_ = resInd
	resPl, err := app.DB.Exec(`INSERT INTO pkl_placements (id, student_id, industry_id, mentor_staff_id, academic_year) VALUES (1, 1, 1, 1, '2026/2027')`)
	require.NoError(t, err)
	_ = resPl

	recPKL := doAuthRequest(t, e, http.MethodPost, "/api/guru/pkl/v2/placements/1/grade", guruCK, map[string]any{
		"dudi_instructor_name":  "Bpk. Hendra",
		"dudi_score":            90,
		"school_score":          80,
		"att_present_days":      90,
		"att_sick_days":         2,
		"att_absent_days":       0,
		"competency_desc":       "Terampil melakukan terminasi fiber optic FTTH.",
		"report_signatory":      "dudi",
	}, true)
	require.Equal(t, http.StatusOK, recPKL.Code)
	var pklScore float64
	var pklPred string
	require.NoError(t, app.DB.QueryRow(`SELECT final_score, predicate FROM pkl_placements WHERE id = 1`).Scan(&pklScore, &pklPred))
	assert.Equal(t, 87.0, pklScore)
	assert.Equal(t, "Baik", pklPred)

	// 6. Local Operator Sync Agent Bridge (/api/erapor-agent/bundle & ack)
	_, err = app.DB.Exec(`INSERT OR REPLACE INTO attendance_settings (setting_key, setting_value) VALUES ('erapor_agent_token', 'tok-local-agent-001')`)
	require.NoError(t, err)

	unauthReq := httptest.NewRequest(http.MethodGet, "/api/erapor-agent/bundle", nil)
	unauthRec := httptest.NewRecorder()
	e.ServeHTTP(unauthRec, unauthReq)
	assert.Equal(t, http.StatusUnauthorized, unauthRec.Code)

	bundleReq := httptest.NewRequest(http.MethodGet, "/api/erapor-agent/bundle", nil)
	bundleReq.Header.Set("X-Agent-Token", "tok-local-agent-001")
	bundleRec := httptest.NewRecorder()
	e.ServeHTTP(bundleRec, bundleReq)
	require.Equal(t, http.StatusOK, bundleRec.Code)
	assert.Contains(t, bundleRec.Body.String(), "0099112233")

	ackPayload, _ := json.Marshal(map[string]any{
		"assignment_ids": []int{1},
		"status":         "success",
		"notes":          "Synced via local agent test",
	})
	ackReq := httptest.NewRequest(http.MethodPost, "/api/erapor-agent/ack", bytes.NewReader(ackPayload))
	ackReq.Header.Set("Content-Type", echo.MIMEApplicationJSON)
	ackReq.Header.Set("X-Agent-Token", "tok-local-agent-001")
	ackRec := httptest.NewRecorder()
	e.ServeHTTP(ackRec, ackReq)
	require.Equal(t, http.StatusOK, ackRec.Code)

	var logCnt int
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM erapor_sync_logs WHERE sync_method = 'local_agent_hybrid'`).Scan(&logCnt))
	assert.Equal(t, 1, logCnt)
}

func TestV2Epic7_RolloverWizard_CarryForward_And_AlumniTracerStudy(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	pass := "R0llover!2026"
	createRoleUserViaAPI(t, e, adminCK, "ro_kurikulum", "Waka Kurikulum", pass, []string{"kurikulum"}, true)
	createRoleUserViaAPI(t, e, adminCK, "ro_bendahara", "Bendahara", pass, []string{"bendahara"}, true)

	kurikulumCK, kCode, _ := loginTestUser(t, e, "ro_kurikulum", pass)
	require.Equal(t, http.StatusSeeOther, kCode)
	bendaharaCK, bCode, _ := loginTestUser(t, e, "ro_bendahara", pass)
	require.Equal(t, http.StatusSeeOther, bCode)

	// RBAC check: Bendahara must get 403 on Rollover endpoints
	recBen := doAuthRequest(t, e, http.MethodGet, "/admin/academic/rollover/preflight", bendaharaCK, nil, true)
	assert.Equal(t, http.StatusForbidden, recBen.Code)

	pinHash, err := bcrypt.GenerateFromPassword([]byte("123456"), bcrypt.MinCost)
	require.NoError(t, err)

	_, err = app.DB.Exec(`INSERT INTO majors (id, name, code) VALUES (1, 'Rekayasa Perangkat Lunak', 'RPL')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO classes (id, name, major_id, grade_level) VALUES (1, 'XII RPL 1', 1, 'XII'), (2, 'X RPL 1', 1, 'X')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO staff (id, nip, name, role) VALUES (1, '199001', 'Guru Wali XII', 'Guru')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO subjects (id, code, name) VALUES (1, 'RPL-1', 'Pemrograman Web')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO teacher_assignments (id, staff_id, subject_id, class_id, academic_year, semester) VALUES (1, 1, 1, 1, '2026/2027', 1)`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO class_timetables (id, assignment_id, day_of_week, start_time, end_time) VALUES (1, 1, 1, '07:00', '08:30')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO homeroom_teachers (class_id, staff_id, academic_year, semester) VALUES (1, 1, '2026/2027', 1)`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO grading_schemes (subject_id, academic_year, semester, kktp) VALUES (1, '2026/2027', 1, 78)`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO fee_types (id, name, default_amount) VALUES (1, 'SPP Bulanan', 250000)`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO fee_tariffs (fee_type_id, academic_year, grade_level, major_id, amount) VALUES (1, '2026/2027', 'ALL', NULL, 250000)`)
	require.NoError(t, err)

	// Two students: #1 in XII RPL 1 (to graduate), #2 in X RPL 1 (stays active)
	_, err = app.DB.Exec(`INSERT INTO students (id, rfid_uid, nis, name, class_id, status, parent_phone, password) VALUES (1, 'RF-A1', '24001', 'Alumni Kandidat', 1, 'active', '0812345001', ?), (2, 'RF-A2', '26002', 'Siswa Aktif', 2, 'active', '0812345002', ?)`, string(pinHash), string(pinHash))
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO student_enrollments (student_id, class_id, academic_year, semester, status) VALUES (1, 1, '2026/2027', 1, 'active')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO student_invoices (invoice_no, student_id, academic_year, fee_type_id, period, gross_amount, amount, paid_amount, status) VALUES ('INV-RO-1', 1, '2026/2027', 1, '2026-11', 500000, 500000, 0, 'unpaid')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO student_savings_accounts (student_id, balance) VALUES (1, 250000)`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO report_cards (student_id, class_id, academic_year, semester, status) VALUES (1, 1, '2026/2027', 1, 'draft')`)
	require.NoError(t, err)

	// 1. Preflight fails readiness while report_card is draft, and previews carry-forward balances
	recPre := doAuthRequest(t, e, http.MethodGet, "/admin/academic/rollover/preflight", kurikulumCK, nil, true)
	require.Equal(t, http.StatusOK, recPre.Code)
	var preResp struct {
		Data struct {
			UnpublishedReportCount   int   `json:"unpublished_report_count"`
			CarryForwardUnpaidAmount int64 `json:"carry_forward_unpaid_amount"`
			CarryForwardSavingsTotal int64 `json:"carry_forward_savings_total"`
			Ready                    bool  `json:"ready"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recPre.Body.Bytes(), &preResp))
	assert.False(t, preResp.Data.Ready)
	assert.Equal(t, 1, preResp.Data.UnpublishedReportCount)
	assert.Equal(t, int64(500000), preResp.Data.CarryForwardUnpaidAmount)
	assert.Equal(t, int64(250000), preResp.Data.CarryForwardSavingsTotal)

	// Blocked without ForceIgnoreUnpub
	recBlock := doAuthRequest(t, e, http.MethodPost, "/admin/academic/rollover/execute", kurikulumCK, map[string]any{
		"source_academic_year": "2026/2027",
		"source_semester":      1,
		"target_academic_year": "2027/2028",
		"target_semester":      1,
	}, true)
	assert.Equal(t, http.StatusBadRequest, recBlock.Code)

	// Pre-login active student (#2 stays active and cannot access alumni tracer)
	activeCK := loginStudentCookie(t, e, "26002", "123456")

	// 2. Publish report card -> Execute guided Rollover
	_, err = app.DB.Exec(`UPDATE report_cards SET status = 'published' WHERE student_id = 1`)
	require.NoError(t, err)

	recExec := doAuthRequest(t, e, http.MethodPost, "/admin/academic/rollover/execute", kurikulumCK, map[string]any{
		"source_academic_year":    "2026/2027",
		"source_semester":         1,
		"target_academic_year":    "2027/2028",
		"target_semester":         1,
		"lock_source_grading":     true,
		"archive_old_schedules":   true,
		"clone_fee_tariffs":       true,
		"clone_grading_schemes":   true,
		"clone_homeroom_teachers": true,
		"activate_target_period":  true,
		"promotion_groups": []map[string]any{
			{"action": "graduated", "student_ids": []int{1}},
		},
	}, true)
	require.Equal(t, http.StatusOK, recExec.Code)

	// Verify lock, archives, cloned tariff/scheme/homeroom, active target, carry-forward intact, alumni provisioned
	var locked, activeNew, archivedTA, archivedTT, clonedTariffs int
	require.NoError(t, app.DB.QueryRow(`SELECT grading_locked FROM academic_years WHERE name = '2026/2027' AND semester = 1`).Scan(&locked))
	require.NoError(t, app.DB.QueryRow(`SELECT is_active FROM academic_years WHERE name = '2027/2028' AND semester = 1`).Scan(&activeNew))
	require.NoError(t, app.DB.QueryRow(`SELECT is_archived FROM teacher_assignments WHERE id = 1`).Scan(&archivedTA))
	require.NoError(t, app.DB.QueryRow(`SELECT is_archived FROM class_timetables WHERE id = 1`).Scan(&archivedTT))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM fee_tariffs WHERE academic_year = '2027/2028'`).Scan(&clonedTariffs))
	assert.Equal(t, 1, locked)
	assert.Equal(t, 1, activeNew)
	assert.Equal(t, 1, archivedTA)
	assert.Equal(t, 1, archivedTT)
	assert.Equal(t, 1, clonedTariffs)

	// Financial carry-forward untouched
	var unpaidStill, savStill int64
	require.NoError(t, app.DB.QueryRow(`SELECT amount - paid_amount FROM student_invoices WHERE invoice_no = 'INV-RO-1'`).Scan(&unpaidStill))
	require.NoError(t, app.DB.QueryRow(`SELECT balance FROM student_savings_accounts WHERE student_id = 1`).Scan(&savStill))
	assert.Equal(t, int64(500000), unpaidStill)
	assert.Equal(t, int64(250000), savStill)

	// 3. Alumni profile was auto-created on graduation; active student gets 403 on self-tracer; admin updates tracer & checks BMW stats
	var alumniCnt int
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM alumni_profiles WHERE student_id = 1 AND current_activity = 'unknown'`).Scan(&alumniCnt))
	assert.Equal(t, 1, alumniCnt)

	recActiveForb := doAuthRequest(t, e, http.MethodPut, "/api/student/alumni-tracer", activeCK, map[string]any{
		"current_activity": "working",
	}, true)
	assert.Equal(t, http.StatusForbidden, recActiveForb.Code)

	recAdminUpd := doAuthRequest(t, e, http.MethodPost, "/admin/alumni", kurikulumCK, map[string]any{
		"student_id":             1,
		"graduation_year":        2027,
		"current_activity":       "working",
		"institution_or_company": "PT Nusantara Cloud",
		"position_or_major":      "Backend Junior Engineer",
		"is_relevant_to_major":   true,
	}, true)
	require.Equal(t, http.StatusOK, recAdminUpd.Code)

	recStats := doAuthRequest(t, e, http.MethodGet, "/admin/alumni/stats", kurikulumCK, nil, true)
	require.Equal(t, http.StatusOK, recStats.Code)
	assert.Contains(t, recStats.Body.String(), `"working":1`)

	recListAlumni := doAuthRequest(t, e, http.MethodGet, "/admin/alumni?q=Alumni", kurikulumCK, nil, true)
	require.Equal(t, http.StatusOK, recListAlumni.Code)
	assert.Contains(t, recListAlumni.Body.String(), "PT Nusantara Cloud")
}

func TestV2Epic7_NIBACentralBI_RiskRadar_RBACProjection_And_AIAnalyst(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	pass := "C3ntralBI!2026"
	createRoleUserViaAPI(t, e, adminCK, "bi_kepsek", "Kepala Sekolah", pass, []string{"kepsek"}, true)
	createRoleUserViaAPI(t, e, adminCK, "bi_bendahara", "Bendahara BI", pass, []string{"bendahara"}, true)

	kepsekCK, kCode, _ := loginTestUser(t, e, "bi_kepsek", pass)
	require.Equal(t, http.StatusSeeOther, kCode)
	bendaharaCK, bCode, _ := loginTestUser(t, e, "bi_bendahara", pass)
	require.Equal(t, http.StatusSeeOther, bCode)

	_, err := app.DB.Exec(`INSERT INTO classes (id, name) VALUES (1, 'XI AKL 1')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO students (id, rfid_uid, nis, name, class_id, status) VALUES (1, 'RF-BI-1', '26901', 'Siswa Berisiko Tinggi', 1, 'active')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO attendance_logs (student_id, rfid_uid, user_name, user_type, status, date) VALUES (1, 'RF-BI-1', 'Siswa Berisiko Tinggi', 'student', 'Alpa', date('now')), (1, 'RF-BI-1', 'Siswa Berisiko Tinggi', 'student', 'Alpa', date('now', '-1 day'))`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO fee_types (id, name, default_amount) VALUES (1, 'SPP', 250000)`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO student_invoices (invoice_no, student_id, academic_year, fee_type_id, period, gross_amount, amount, paid_amount, status) VALUES ('INV-BI-1', 1, '2026/2027', 1, '2026-12', 1500000, 1500000, 0, 'unpaid')`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO wellbeing_cases (case_code, student_id, category, summary_neutral, sensitivity_tier, status, opened_by_user_id) VALUES ('WB-BI-001', 1, 'keluarga', 'Pendampingan intensif', 2, 'open', 1)`)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO uks_visit_logs (student_id, complaints, treatment_given, handled_by_user_id, visited_at) VALUES (1, 'Pusing', 'Istirahat UKS', 1, CURRENT_TIMESTAMP)`)
	require.NoError(t, err)

	// Bendahara cannot trigger recompute (central.bi.recompute is forbidden)
	recRecompForb := doAuthRequest(t, e, http.MethodPost, "/admin/central/snapshots/recompute", bendaharaCK, nil, true)
	assert.Equal(t, http.StatusForbidden, recRecompForb.Code)

	// Kepsek recomputes Risk Radar snapshot
	recRecomp := doAuthRequest(t, e, http.MethodPost, "/admin/central/snapshots/recompute", kepsekCK, nil, true)
	require.Equal(t, http.StatusOK, recRecomp.Code)

	// RBAC Projection on KPIs & Risk Radar: Bendahara MUST NOT see wellbeing/medical fields
	recBenKPI := doAuthRequest(t, e, http.MethodGet, "/admin/central/kpis", bendaharaCK, nil, true)
	require.Equal(t, http.StatusOK, recBenKPI.Code)
	var benKPI struct {
		Data struct {
			Scope struct {
				Finance   bool `json:"finance"`
				Wellbeing bool `json:"wellbeing"`
				Medical   bool `json:"medical"`
			} `json:"scope"`
			Finance *struct {
				UnpaidInvoicesAmount int64 `json:"unpaid_invoices_amount"`
			} `json:"finance"`
			Wellbeing any `json:"wellbeing"`
			Medical   any `json:"medical"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recBenKPI.Body.Bytes(), &benKPI))
	assert.True(t, benKPI.Data.Scope.Finance)
	assert.False(t, benKPI.Data.Scope.Wellbeing)
	assert.False(t, benKPI.Data.Scope.Medical)
	require.NotNil(t, benKPI.Data.Finance)
	assert.Equal(t, int64(1500000), benKPI.Data.Finance.UnpaidInvoicesAmount)
	assert.Nil(t, benKPI.Data.Wellbeing)
	assert.Nil(t, benKPI.Data.Medical)

	recBenRadar := doAuthRequest(t, e, http.MethodGet, "/admin/central/risk-radar", bendaharaCK, nil, true)
	require.Equal(t, http.StatusOK, recBenRadar.Code)
	assert.Contains(t, recBenRadar.Body.String(), `"unpaid_invoice_amount"`)
	assert.NotContains(t, recBenRadar.Body.String(), `"has_active_wellbeing_case"`)

	// AI Q&A Analyst Privacy Wall for Bendahara asking about BK + UKS + SPP
	recBenAI := doAuthRequest(t, e, http.MethodPost, "/admin/central/ai-ask", bendaharaCK, map[string]any{
		"question": "Bagaimana kondisi konseling BK, kunjungan UKS, dan tunggakan SPP saat ini?",
	}, true)
	require.Equal(t, http.StatusOK, recBenAI.Code)
	var benAIResp struct {
		Data struct {
			BlockedDomains []string       `json:"blocked_domains"`
			SummaryData    map[string]any `json:"summary_data"`
			Answer         string         `json:"answer"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recBenAI.Body.Bytes(), &benAIResp))
	assert.Contains(t, benAIResp.Data.BlockedDomains, "wellbeing")
	assert.Contains(t, benAIResp.Data.BlockedDomains, "medical")
	assert.NotContains(t, benAIResp.Data.SummaryData, "wellbeing")
	assert.NotContains(t, benAIResp.Data.SummaryData, "medical")
	assert.Contains(t, benAIResp.Data.SummaryData, "finance")

	// Kepsek sees Wellbeing & Medical AND can query mocked external LLM via ai_settings safely
	llmMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": "Ringkasan AI Terverifikasi: terdapat 1 kasus BK aktif & tunggakan Rp 1.500.000."}},
			},
		})
	}))
	defer llmMock.Close()
	t.Setenv("NIBA_ALLOW_PRIVATE_AI", "true")
	_, err = app.DB.Exec(`INSERT OR REPLACE INTO ai_settings (setting_key, setting_value) VALUES ('ai_base_url', ?), ('ai_api_key', 'sk-test-123'), ('ai_model', 'gpt-4o-mini')`, llmMock.URL)
	require.NoError(t, err)

	recKepsekAI := doAuthRequest(t, e, http.MethodPost, "/admin/central/ai-ask", kepsekCK, map[string]any{
		"question": "Ringkas kondisi konseling BK, kunjungan UKS, dan tunggakan SPP",
	}, true)
	require.Equal(t, http.StatusOK, recKepsekAI.Code)
	assert.Contains(t, recKepsekAI.Body.String(), "Ringkasan AI Terverifikasi")
	assert.Contains(t, recKepsekAI.Body.String(), `"used_external_ai":true`)

	var aiAuditCount int
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM unified_audit_logs WHERE action = 'AI_QUERY' AND module = 'central'`).Scan(&aiAuditCount))
	assert.Equal(t, 2, aiAuditCount)
}
