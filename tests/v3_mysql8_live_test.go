//go:build mysql_live

package tests

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/database"
	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/repository"
)

// TestV3Epic8_MySQL8Live runs the complete MySQL baseline schema + v2/v3
// versioned migrations (001 through 006) plus Epic 8 Phase 0-3 endpoints against
// a live MySQL 8+ server configured via DB_DRIVER=mysql env vars.
func TestV3Epic8_MySQL8Live(t *testing.T) {
	if os.Getenv("DB_DRIVER") != "mysql" {
		t.Fatal("set DB_DRIVER=mysql, DB_HOST, DB_PORT, DB_USER, DB_PASSWORD, DB_NAME to run mysql_live tests")
	}

	db := repository.InitDB()
	defer db.Close()

	// Re-run versioned migrations to confirm strict idempotency on MySQL 8.
	res, err := database.RunDefaultMigrations(context.Background(), db)
	require.NoError(t, err)
	assert.Empty(t, res.Applied, "re-running migrations on MySQL 8 must be a no-op")
	assert.Contains(t, res.Skipped, "006_v3_student_portal")

	app := &TestApp{DB: db}
	e := bootTestRouter(t, app)

	suffix := time.Now().Format("150405")
	nisActive := "M8A" + suffix
	nisPeer := "M8B" + suffix
	nisAlumni := "M8G" + suffix

	majorID := epic8InsertID(t, app, `INSERT INTO majors (code, name) VALUES (?, ?)`, "TKJ-M8-"+suffix, "TKJ MySQL Live")
	classID := epic8InsertID(t, app, `INSERT INTO classes (name, major_id, grade_level) VALUES (?, ?, 'XII')`, "XII TKJ M8 "+suffix, majorID)
	staffID := epic8InsertID(t, app, `INSERT INTO staff (nip, name, role) VALUES (?, 'Guru M8', 'Guru')`, "NIP-M8-"+suffix)
	subjID := epic8InsertID(t, app, `INSERT INTO subjects (code, name, category) VALUES (?, 'Pemrograman Web M8', 'kejuruan')`, "WEB-M8-"+suffix)
	userID := epic8InsertID(t, app, `INSERT INTO users (username, password_hash, full_name) VALUES (?, 'x', 'Admin M8')`, "admin_m8_"+suffix)

	var ayID int64
	err = db.QueryRow(`SELECT id FROM academic_years WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&ayID)
	if err != nil {
		ayID = epic8InsertID(t, app, `INSERT INTO academic_years (name, semester, is_active) VALUES (?, 1, 1)`, "2026/2027-M8-"+suffix)
	}
	var ayName string
	var aySem int
	require.NoError(t, db.QueryRow(`SELECT name, semester FROM academic_years WHERE id = ?`, ayID).Scan(&ayName, &aySem))

	assignID := epic8InsertID(t, app, `INSERT INTO teacher_assignments (staff_id, subject_id, class_id, academic_year, semester) VALUES (?, ?, ?, ?, ?)`, staffID, subjID, classID, ayName, aySem)

	studentAID := epic8InsertID(t, app, `INSERT INTO students (nis, nisn, nik, name, gender, birth_place, birth_date, class_id, major_id, status) VALUES (?, '0091122334', '3271001122334455', 'Siswa M8 Aktif', 'L', 'Bogor', '2008-06-01', ?, ?, 'active')`, nisActive, classID, majorID)
	epic8InsertID(t, app, `INSERT INTO students (nis, name, class_id, status) VALUES (?, 'Siswa M8 Peer', ?, 'active')`, nisPeer, classID)
	gradID := epic8InsertID(t, app, `INSERT INTO students (nis, name, class_id, major_id, status) VALUES (?, 'Alumni M8', ?, ?, 'graduated')`, nisAlumni, classID, majorID)

	// Finance, Agenda, Notifications, Broadcast
	ftID := epic8InsertID(t, app, `INSERT INTO fee_types (name, default_amount) VALUES (?, 250000)`, "SPP M8 "+suffix)
	invID := epic8InsertID(t, app, `INSERT INTO student_invoices (invoice_no, student_id, fee_type_id, period, amount, paid_amount, status, due_date) VALUES (?, ?, ?, '2026-12', 250000, 0, 'unpaid', '2026-12-25')`, "INV-M8-"+suffix, studentAID, ftID)
	annID := epic8InsertID(t, app, `INSERT INTO announcements (title, message, status) VALUES ('Pengumuman M8', 'Uji MySQL 8 live', 'published')`)
	campID := epic8InsertID(t, app, `INSERT INTO broadcast_campaigns (title, channel, audience_filter_json, message_template, status, created_by_user_id) VALUES ('Tagihan M8', 'portal', '{}', 'Halo {{nama}} {{kelas}} {{tunggakan}}', 'completed', ?)`, userID)
	epic8InsertID(t, app, `INSERT INTO broadcast_recipients (campaign_id, recipient_type, recipient_id, target_address, status) VALUES (?, 'student', ?, ?, 'sent')`, campID, studentAID, "student:"+nisActive)
	today := time.Now().Format("2006-01-02")
	inTwoDays := time.Now().AddDate(0, 0, 2).Format("2006-01-02")
	epic8InsertID(t, app, `INSERT INTO academic_calendar_events (academic_year, semester, title, category, start_date, end_date, is_published) VALUES (?, ?, 'Agenda M8', 'exam', ?, ?, 1)`, ayName, aySem, inTwoDays, inTwoDays)
	epic8InsertID(t, app, `INSERT INTO lms_meetings (assignment_id, meeting_order, title, meeting_date, is_published) VALUES (?, 1, 'LMS M8', ?, 1)`, assignID, inTwoDays)

	// Academic Highlights, PKL V2, Ekskul quota=1, Dual-Point V2
	epic8InsertID(t, app, `INSERT INTO subject_grades (student_id, assignment_id, final_score, highest_achievement_desc, lowest_achievement_desc, erapor_sync_status, status) VALUES (?, ?, 91.0, 'Kuasai REST MySQL', 'Latih optimasi query', 'synced', 'published')`, studentAID, assignID)
	tpID := epic8InsertID(t, app, `INSERT INTO learning_objectives (subject_id, academic_year_id, grade_level, phase, element_name, tp_code, description) VALUES (?, ?, 'XII', 'F', 'Web', 'TP-M8', 'Membangun API Dual-Engine')`, subjID, ayID)
	planID := epic8InsertID(t, app, `INSERT INTO assessment_plans (assignment_id, academic_year_id, assessment_category, title, weight) VALUES (?, ?, 'sumatif_lingkup_materi', 'Sumatif M8', 1.0)`, assignID, ayID)
	epic8InsertID(t, app, `INSERT INTO student_tp_scores (student_id, assessment_plan_id, tp_id, score, is_achieved) VALUES (?, ?, ?, 92.0, 1)`, studentAID, planID, tpID)
	epic8InsertID(t, app, `INSERT INTO student_grade_targets (student_id, subject_id, academic_year_id, baseline_score, target_score, notes) VALUES (?, ?, ?, 80.0, 88.0, 'Target M8')`, studentAID, subjID, ayID)
	p5ID := epic8InsertID(t, app, `INSERT INTO p5_projects (academic_year, semester, title, theme) VALUES (?, ?, 'Proyek M8', 'Kebekerjaan')`, ayName, aySem)
	subElID := epic8InsertID(t, app, `INSERT INTO p5_sub_elements (project_id, dimension_code, element_name, sub_element_name) VALUES (?, 'mandiri', 'Kemandirian', 'Eksekusi terukur')`, p5ID)
	epic8InsertID(t, app, `INSERT INTO p5_student_sub_element_scores (sub_element_id, student_id, achievement_level, notes) VALUES (?, ?, 'SB', 'Mandiri')`, subElID, studentAID)
	epic8InsertID(t, app, `INSERT INTO external_assessments (student_id, academic_year_id, assessment_type, title, organizer, score, predicate, certificate_no, assessed_at) VALUES (?, ?, 'UKK', 'UKK M8', 'BNSP', 93.0, 'Kompeten', ?, ?)`, studentAID, ayID, "CERT-M8-"+suffix, today)

	indID := epic8InsertID(t, app, `INSERT INTO pkl_industries (name, address, industry_sector, city, mou_number) VALUES ('PT M8 Solusi', 'Bogor', 'TI', 'Bogor', 'MOU-M8')`)
	epic8InsertID(t, app, `INSERT INTO pkl_placements (student_id, industry_id, mentor_staff_id, academic_year, start_date, end_date, sk_number, dudi_instructor_name, dudi_score, school_score, final_score, predicate, att_present_days, att_sick_days, att_absent_days, competency_desc, report_signatory) VALUES (?, ?, ?, ?, '2026-07-01', '2026-10-31', 'SK-M8', 'Instruktur M8', 95.0, 90.0, 93.5, 'A', 80, 1, 0, 'API MySQL Production', 'kepsek')`, studentAID, indID, staffID, ayName)

	ekID := epic8InsertID(t, app, `INSERT INTO extracurriculars (name, coach_staff_id, max_quota, category, schedule_info, is_active) VALUES (?, ?, 1, 'teknologi', 'Sabtu 10:00', 1)`, "Ekskul M8 "+suffix, staffID)
	_, err = db.Exec(`INSERT INTO school_settings (setting_key, setting_value) VALUES ('allow_student_ekskul_enroll', 'true') ON DUPLICATE KEY UPDATE setting_value = 'true'`)
	require.NoError(t, err)

	achRuleID := epic8InsertID(t, app, `INSERT INTO achievement_rules (code, category, category_code, name, points) VALUES (?, 'Akademik', 'AKD', 'Juara M8', 60)`, "ACH-M8-"+suffix)
	epic8InsertID(t, app, `INSERT INTO student_achievement_points (student_id, rule_id, points, description, recorded_by, academic_year) VALUES (?, ?, 60, 'Juara M8', 'Admin', ?)`, studentAID, achRuleID, ayName)

	// Dapodik + Medical Safety + UU PDP Secrets + Alumni
	epic8InsertID(t, app, `INSERT INTO student_dapodik_profiles (student_id, no_kk, religion, citizenship, address_street, city, province) VALUES (?, '3271009988776655', 'Islam', 'WNI', 'Jl. M8', 'Bogor', 'Jawa Barat')`, studentAID)
	guardID := epic8InsertID(t, app, `INSERT INTO guardians (nik, full_name, phone) VALUES (?, 'Wali M8', '081234567899')`, "327199"+suffix)
	epic8InsertID(t, app, `INSERT INTO student_guardians (student_id, guardian_id, relationship, is_primary_contact) VALUES (?, ?, 'ayah_kandung', 1)`, studentAID, guardID)
	epic8InsertID(t, app, `INSERT INTO student_welfare_programs (student_id, has_kip, kip_name, is_pip_eligible, pip_bank_account_no) VALUES (?, 1, 'KIP M8', 1, '1122334455')`, studentAID)
	epic8InsertID(t, app, `INSERT INTO student_medical_profiles (student_id, blood_type, rhesus, allergies, chronic_conditions, medication_permission, emergency_notes) VALUES (?, 'A', '+', 'Debu', 'RAHASIA_KRONIS_M8', 1, 'RAHASIA_EMERG_M8')`, studentAID)
	epic8InsertID(t, app, `INSERT INTO student_activity_exemptions (student_id, exemption_scope, start_date, end_date, reason, issued_by_user_id, is_active) VALUES (?, 'pjok', ?, ?, 'Pemulihan M8', ?, 1)`, studentAID, today, inTwoDays, userID)
	caseID := epic8InsertID(t, app, `INSERT INTO wellbeing_cases (case_code, student_id, category, sensitivity_tier, status, opened_by_user_id, summary_neutral) VALUES (?, ?, 'safeguarding', 3, 'open', ?, 'RAHASIA_BK_M8')`, "WB-M8-"+suffix, studentAID, userID)
	epic8InsertID(t, app, `INSERT INTO wellbeing_notes (case_id, author_user_id, note_type, note_body, is_encrypted) VALUES (?, ?, 'counseling', 'RAHASIA_NOTE_M8', 0)`, caseID, userID)
	epic8InsertID(t, app, `INSERT INTO uks_visit_logs (student_id, complaints, vital_signs, treatment_given, outcome, handled_by_user_id) VALUES (?, 'RAHASIA_UKS_M8', '38C', 'Obat', 'rest_at_uks', ?)`, studentAID, userID)
	epic8InsertID(t, app, `INSERT INTO alumni_profiles (student_id, graduation_year, major_id, current_activity) VALUES (?, 2026, ?, 'seeking')`, gradID, majorID)

	sessA := epic8LoginStudent(t, e, nisActive, handler.StudentDefaultPIN)
	sessB := epic8LoginStudent(t, e, nisPeer, handler.StudentDefaultPIN)
	sessG := epic8LoginStudent(t, e, nisAlumni, handler.StudentDefaultPIN)

	// 1. Dashboard + Read Receipts + Broadcast + Agenda + Gateway Checkout + Core SIAKAD
	rec := sessA.do(t, e, http.MethodGet, "/api/student/dashboard", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "Pengumuman M8")
	assert.Contains(t, rec.Body.String(), "Rp 250000")

	assert.Equal(t, http.StatusOK, sessA.do(t, e, http.MethodGet, "/api/student/invoices", "").Code)
	assert.Equal(t, http.StatusOK, sessA.do(t, e, http.MethodGet, "/api/student/savings", "").Code)
	assert.Equal(t, http.StatusOK, sessA.do(t, e, http.MethodGet, "/api/student/exam-card/status", "").Code)
	assert.Equal(t, http.StatusOK, sessA.do(t, e, http.MethodGet, "/api/student/report-cards", "").Code)
	assert.NotEqual(t, http.StatusInternalServerError, sessA.do(t, e, http.MethodGet, "/student/report-card/print", "").Code)
	assert.Equal(t, http.StatusOK, sessA.do(t, e, http.MethodGet, "/api/student/notifications", "").Code)
	assert.Equal(t, http.StatusOK, sessA.do(t, e, http.MethodPost, "/api/student/notifications/read-all", "").Code)
	assert.Equal(t, http.StatusCreated, sessA.do(t, e, http.MethodPost, "/api/student/pkl/journals", `{"journal_date":"2026-07-10","activity":"Uji PKL MySQL 8"}`).Code)

	rec = sessA.do(t, e, http.MethodPost, fmt.Sprintf("/api/student/announcement/%d/read", annID), "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = sessA.do(t, e, http.MethodPost, fmt.Sprintf("/api/student/announcement/%d/read?source=broadcast", campID), "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = sessA.do(t, e, http.MethodPost, "/api/student/announcements/read-all", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = sessA.do(t, e, http.MethodGet, fmt.Sprintf("/api/student/agenda?start=%s&end=%s", today, inTwoDays), "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "Agenda M8")
	assert.Contains(t, rec.Body.String(), "LMS M8")

	rec = sessA.do(t, e, http.MethodPost, "/api/student/finance/gateway/orders", fmt.Sprintf(`{"provider":"local_sandbox","channel":"va_bri","items":[{"invoice_id":%d,"amount":250000}]}`, invID))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	rec = sessA.do(t, e, http.MethodGet, "/api/student/finance/gateway/orders?limit=5", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// 2. Academic Highlights, PKL V2, Ekskul FOR UPDATE race, Points V2
	rec = sessA.do(t, e, http.MethodGet, "/api/student/academic-highlights", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "TP-M8")
	assert.Contains(t, rec.Body.String(), "CERT-M8-"+suffix)

	rec = sessA.do(t, e, http.MethodGet, "/api/student/pkl", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "Instruktur M8")

	var wg sync.WaitGroup
	codes := make([]int, 2)
	enrollBody := fmt.Sprintf(`{"extracurricular_id":%d}`, ekID)
	wg.Add(2)
	go func() { defer wg.Done(); codes[0] = sessA.do(t, e, http.MethodPost, "/api/student/extracurriculars/enroll", enrollBody).Code }()
	go func() { defer wg.Done(); codes[1] = sessB.do(t, e, http.MethodPost, "/api/student/extracurriculars/enroll", enrollBody).Code }()
	wg.Wait()
	createdCnt, conflictCnt := 0, 0
	for _, code := range codes {
		if code == http.StatusCreated {
			createdCnt++
		} else if code == http.StatusConflict {
			conflictCnt++
		}
	}
	assert.Equal(t, 1, createdCnt, "MySQL FOR UPDATE must allow exactly 1 seat: %v", codes)
	assert.Equal(t, 1, conflictCnt, "MySQL FOR UPDATE must return 409 for 2nd concurrent student: %v", codes)

	rec = sessA.do(t, e, http.MethodGet, "/api/student/extracurriculars", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = sessA.do(t, e, http.MethodGet, "/api/student/points/v2", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "Akademik")

	// 3. Profile 360, Medical Safety, UU PDP Secrets, Alumni Mode & Audit
	rec = sessA.do(t, e, http.MethodGet, "/api/student/profile", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "3271001122334455")
	assert.NotContains(t, rec.Body.String(), "3271009988776655")
	assert.NotContains(t, rec.Body.String(), "1122334455")
	assert.Contains(t, rec.Body.String(), "Bogor")

	rec = sessA.do(t, e, http.MethodGet, "/api/student/medical-safety", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, secret := range []string{"RAHASIA_KRONIS_M8", "RAHASIA_EMERG_M8", "RAHASIA_BK_M8", "RAHASIA_NOTE_M8", "RAHASIA_UKS_M8"} {
		assert.NotContains(t, rec.Body.String(), secret)
	}

	rec = sessA.do(t, e, http.MethodPut, "/api/student/profile", `{"birthday":"2008-06-01","parent_name":"Wali M8 Update","parent_phone":"08123456789"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = sessG.do(t, e, http.MethodGet, "/api/student/dashboard", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"portal_mode":"alumni"`)
	rec = sessG.do(t, e, http.MethodPut, "/api/student/alumni-tracer", `{"current_activity":"working","institution_or_company":"PT MySQL Nusantara","position_or_major":"DBA","is_relevant_to_major":true,"contact_phone":"081200001111","notes":"Lulus M8"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, http.StatusForbidden, sessG.do(t, e, http.MethodPost, "/api/student/leave-requests", `{}`).Code)
}
