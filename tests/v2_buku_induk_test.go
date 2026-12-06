package tests

import (
	"net/http"
	"strconv"
	"testing"

	"encoding/json"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/modules/students"
)

func seedBukuIndukFixtureStudents(t *testing.T, app *TestApp) (studentA, studentB, classID, majorID, ayID int) {
	t.Helper()

	resMaj, err := app.DB.Exec(`INSERT INTO majors (name) VALUES ('Rekayasa Perangkat Lunak')`)
	require.NoError(t, err)
	mID, _ := resMaj.LastInsertId()
	majorID = int(mID)

	resCls, err := app.DB.Exec(`INSERT INTO classes (name, major_id) VALUES ('XI RPL 1', ?)`, majorID)
	require.NoError(t, err)
	cID, _ := resCls.LastInsertId()
	classID = int(cID)

	resAY, err := app.DB.Exec(`INSERT INTO academic_years (name, semester, is_active) VALUES ('2026/2027', 1, 1)`)
	if err != nil {
		// Reuse existing active academic year if already seeded
		err = app.DB.QueryRow(`SELECT id FROM academic_years WHERE is_active = 1 LIMIT 1`).Scan(&ayID)
		require.NoError(t, err)
	} else {
		aID, _ := resAY.LastInsertId()
		ayID = int(aID)
	}

	resA, err := app.DB.Exec(`INSERT INTO students (rfid_uid, nis, name, class_id, status) VALUES ('RFID-BI-A', '24001', 'Andi Pratama', ?, 'active')`, classID)
	require.NoError(t, err)
	aID, _ := resA.LastInsertId()
	studentA = int(aID)

	resB, err := app.DB.Exec(`INSERT INTO students (rfid_uid, nis, name, class_id, status) VALUES ('RFID-BI-B', '24002', 'Budi Pratama', ?, 'active')`, classID)
	require.NoError(t, err)
	bID, _ := resB.LastInsertId()
	studentB = int(bID)

	return studentA, studentB, classID, majorID, ayID
}

func TestV2BukuInduk_CRUD_Siblings_Validator_CSV_Print(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	studentA, studentB, classID, majorID, ayID := seedBukuIndukFixtureStudents(t, app)
	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	idA := strconv.Itoa(studentA)
	idB := strconv.Itoa(studentB)

	// 1. Invalid NIK rejected with 400
	badCore := doAuthRequest(t, e, http.MethodPut, "/admin/students/"+idA+"/buku-induk/core", adminCK, map[string]any{
		"name": "Andi Pratama",
		"nis":  "24001",
		"nik":  "12345",
	}, true)
	assert.Equal(t, http.StatusBadRequest, badCore.Code)

	// 2. Valid Core update syncs legacy nis_siswa & birthday too
	okCore := doAuthRequest(t, e, http.MethodPut, "/admin/students/"+idA+"/buku-induk/core", adminCK, map[string]any{
		"name":        "Andi Pratama Putra",
		"nickname":    "Andi",
		"nis":         "24001",
		"nisn":        "0081234567",
		"nik":         "3201010101010001",
		"gender":      "L",
		"birth_place": "Bogor",
		"birth_date":  "2008-05-12",
		"email":       "andi@student.smkniba.sch.id",
		"class_id":    classID,
		"major_id":    majorID,
		"status":      "active",
	}, true)
	require.Equal(t, http.StatusOK, okCore.Code, okCore.Body.String())

	var legNIS, legBday string
	err := app.DB.QueryRow(`SELECT COALESCE(nis_siswa, ''), COALESCE(birthday, '') FROM students WHERE id = ?`, studentA).Scan(&legNIS, &legBday)
	require.NoError(t, err)
	assert.Equal(t, "0081234567", legNIS)
	assert.Equal(t, "2008-05-12", legBday)

	// 3. Profile (KK & Address)
	profRec := doAuthRequest(t, e, http.MethodPut, "/admin/students/"+idA+"/buku-induk/profile", adminCK, map[string]any{
		"no_kk":               "3201010101019999",
		"birth_cert_reg_no":   "AKTA-2008-001",
		"religion":            "Islam",
		"citizenship":         "WNI",
		"special_needs":       "Tidak",
		"daily_language":      "Indonesia",
		"child_order":         1,
		"siblings_count":      1,
		"address_street":      "Jl. Merdeka No. 10",
		"rt":                  "002",
		"rw":                  "005",
		"kelurahan":           "Cibinong",
		"kecamatan":           "Cibinong",
		"city":                "Kab. Bogor",
		"province":            "Jawa Barat",
		"postal_code":         "16911",
		"residence_type":      "Bersama Orang Tua",
		"transportation_mode": "Kendaraan Pribadi",
	}, true)
	require.Equal(t, http.StatusOK, profRec.Code, profRec.Body.String())

	// 4. Guardians on Student A & Student B -> verifies normalization, legacy sync, and sibling detection
	birthYearFather := 1978
	birthYearMother := 1981
	gARec := doAuthRequest(t, e, http.MethodPut, "/admin/students/"+idA+"/buku-induk/guardians", adminCK, map[string]any{
		"guardians": []map[string]any{
			{
				"relationship":         "ayah_kandung",
				"nik":                  "3201010101010010",
				"full_name":            "Hendra Pratama",
				"gender":               "L",
				"birth_year":           birthYearFather,
				"life_status":          "Masih Hidup",
				"education_level":      "S1",
				"occupation":           "Karyawan Swasta",
				"monthly_income_range": "Rp 5.000.000 - Rp 9.999.999",
				"phone":                "081234567890",
				"is_primary_contact":   false,
			},
			{
				"relationship":         "ibu_kandung",
				"nik":                  "3201010101010011",
				"full_name":            "Siti Rahayu",
				"gender":               "P",
				"birth_year":           birthYearMother,
				"life_status":          "Masih Hidup",
				"education_level":      "SMA",
				"occupation":           "Wiraswasta",
				"monthly_income_range": "Rp 2.000.000 - Rp 4.999.999",
				"phone":                "081298765432",
				"is_primary_contact":   true,
			},
		},
	}, true)
	require.Equal(t, http.StatusOK, gARec.Code, gARec.Body.String())

	var pName, pPhone string
	err = app.DB.QueryRow(`SELECT COALESCE(parent_name, ''), COALESCE(parent_phone, '') FROM students WHERE id = ?`, studentA).Scan(&pName, &pPhone)
	require.NoError(t, err)
	assert.Equal(t, "Siti Rahayu", pName)
	assert.Equal(t, "6281298765432", pPhone)

	// Link Student B to the SAME Father by NIK -> triggers automatic sibling detection
	gBRec := doAuthRequest(t, e, http.MethodPut, "/admin/students/"+idB+"/buku-induk/guardians", adminCK, map[string]any{
		"guardians": []map[string]any{
			{
				"relationship":       "ayah_kandung",
				"nik":                "3201010101010010",
				"full_name":          "Hendra Pratama",
				"gender":             "L",
				"phone":              "081234567890",
				"is_primary_contact": true,
			},
		},
	}, true)
	require.Equal(t, http.StatusOK, gBRec.Code, gBRec.Body.String())

	// 5. Feeder School + Registration
	fdrRec := doAuthRequest(t, e, http.MethodPost, "/admin/feeder-schools", adminCK, map[string]any{
		"npsn":        "20200123",
		"name":        "SMPN 1 Cibinong",
		"school_type": "SMP",
		"city":        "Kab. Bogor",
		"is_partner":  true,
	}, true)
	require.Equal(t, http.StatusCreated, fdrRec.Code, fdrRec.Body.String())
	var fdrResp struct {
		Data students.FeederSchool `json:"data"`
	}
	require.NoError(t, json.Unmarshal(fdrRec.Body.Bytes(), &fdrResp))
	require.Greater(t, fdrResp.Data.ID, 0)

	regRec := doAuthRequest(t, e, http.MethodPut, "/admin/students/"+idA+"/buku-induk/registration", adminCK, map[string]any{
		"registration_type":        "Siswa Baru",
		"enrollment_pathway":       "Reguler",
		"enrolled_date":            "2024-07-15",
		"entry_academic_year":      "2024/2025",
		"entry_class_name":         "X RPL 1",
		"feeder_school_id":         fdrResp.Data.ID,
		"origin_school_name":       "SMPN 1 Cibinong",
		"prev_exam_participant_no": "UN-24-001",
		"prev_diploma_no":          "DN-02/D-SMP/2024",
	}, true)
	require.Equal(t, http.StatusOK, regRec.Code, regRec.Body.String())

	// 6. Periodic record create -> delete -> re-create
	perRec := doAuthRequest(t, e, http.MethodPost, "/admin/students/"+idA+"/buku-induk/periodic", adminCK, map[string]any{
		"academic_year_id":      ayID,
		"measured_date":         "2026-08-10",
		"height_cm":             170.5,
		"weight_kg":             61.0,
		"head_circumference_cm": 56.0,
		"distance_to_school_km": 3.5,
		"travel_time_minutes":   15,
	}, true)
	require.Equal(t, http.StatusOK, perRec.Code, perRec.Body.String())

	var bundleResp struct {
		Data students.BukuIndukBundle `json:"data"`
	}
	require.NoError(t, json.Unmarshal(perRec.Body.Bytes(), &bundleResp))
	require.Len(t, bundleResp.Data.PeriodicRecords, 1)
	recID := bundleResp.Data.PeriodicRecords[0].ID

	delPer := doAuthRequest(t, e, http.MethodDelete, "/admin/students/"+idA+"/buku-induk/periodic/"+strconv.Itoa(recID), adminCK, nil, true)
	require.Equal(t, http.StatusOK, delPer.Code)

	perRec2 := doAuthRequest(t, e, http.MethodPost, "/admin/students/"+idA+"/buku-induk/periodic", adminCK, map[string]any{
		"academic_year_id":      ayID,
		"measured_date":         "2026-08-11",
		"height_cm":             171.0,
		"weight_kg":             61.5,
		"distance_to_school_km": 3.5,
	}, true)
	require.Equal(t, http.StatusOK, perRec2.Code)

	// 7. Welfare KIP/PIP
	welRec := doAuthRequest(t, e, http.MethodPut, "/admin/students/"+idA+"/buku-induk/welfare", adminCK, map[string]any{
		"has_kps_pkh":             true,
		"kps_pkh_number":          "PKH-7788",
		"has_kip":                 true,
		"kip_number":              "KIP-998877",
		"kip_name":                "ANDI PRATAMA PUTRA",
		"is_pip_eligible":         true,
		"pip_eligibility_reason":  "Pemegang KIP",
		"pip_bank_name":           "BRI",
		"pip_bank_account_no":     "123401000999501",
		"pip_bank_account_holder": "Andi Pratama Putra",
	}, true)
	require.Equal(t, http.StatusOK, welRec.Code, welRec.Body.String())

	// 8. Fetch full bundle -> check Siblings & 100% Dapodik Completeness
	getARec := doAuthRequest(t, e, http.MethodGet, "/admin/students/"+idA+"/buku-induk", adminCK, nil, true)
	require.Equal(t, http.StatusOK, getARec.Code)
	var fullA struct {
		Data students.BukuIndukBundle `json:"data"`
	}
	require.NoError(t, json.Unmarshal(getARec.Body.Bytes(), &fullA))
	assert.Equal(t, 100, fullA.Data.Validation.CompletenessScore)
	assert.True(t, fullA.Data.Validation.IsDapodikReady)
	require.Len(t, fullA.Data.Siblings, 1)
	assert.Equal(t, studentB, fullA.Data.Siblings[0].StudentID)
	assert.Equal(t, "Budi Pratama", fullA.Data.Siblings[0].Name)

	// 9. Batch validator across all students
	batchRec := doAuthRequest(t, e, http.MethodGet, "/admin/students/dapodik-validator", adminCK, nil, true)
	require.Equal(t, http.StatusOK, batchRec.Code)
	var batchResp struct {
		Data students.BatchValidationSummary `json:"data"`
	}
	require.NoError(t, json.Unmarshal(batchRec.Body.Bytes(), &batchResp))
	assert.Equal(t, 2, batchResp.Data.TotalStudents)
	assert.Equal(t, 1, batchResp.Data.ReadyCount)
	assert.Greater(t, batchResp.Data.AverageScore, 0)

	// 10. Export CSV Dapodik
	csvRec := doAuthRequest(t, e, http.MethodGet, "/admin/students/dapodik-export", adminCK, nil, false)
	require.Equal(t, http.StatusOK, csvRec.Code)
	assert.Contains(t, csvRec.Header().Get("Content-Type"), "text/csv")
	csvBody := csvRec.Body.String()
	assert.Contains(t, csvBody, "NISN")
	assert.Contains(t, csvBody, "0081234567")
	assert.Contains(t, csvBody, "KIP-998877")

	// 11. Digital A4 Buku Induk Print
	printRec := doAuthRequest(t, e, http.MethodGet, "/admin/student/"+idA+"/buku-induk/print", adminCK, nil, false)
	require.Equal(t, http.StatusOK, printRec.Code, printRec.Body.String())
	printHTML := printRec.Body.String()
	assert.Contains(t, printHTML, "LEMBAR BUKU INDUK PESERTA DIDIK")
	assert.Contains(t, printHTML, "Andi Pratama Putra")
	assert.Contains(t, printHTML, "3201010101010001")
	assert.Contains(t, printHTML, "Hendra Pratama")
	assert.Contains(t, printHTML, "Siti Rahayu")
	assert.Contains(t, printHTML, "171.0")

	// 12. Setting exit_reason = 'Lulus' syncs students.status to 'graduated'
	exitRec := doAuthRequest(t, e, http.MethodPut, "/admin/students/"+idA+"/buku-induk/registration", adminCK, map[string]any{
		"registration_type": "Siswa Baru",
		"exit_reason":       "Lulus",
		"exit_date":         "2027-05-05",
		"smk_diploma_no":    "IJZ-SMK-2027-01",
	}, true)
	require.Equal(t, http.StatusOK, exitRec.Code)
	var newStatus string
	require.NoError(t, app.DB.QueryRow(`SELECT status FROM students WHERE id = ?`, studentA).Scan(&newStatus))
	assert.Equal(t, "graduated", newStatus)
}

func TestV2BukuInduk_RBAC_Isolation(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	studentA, _, _, _, _ := seedBukuIndukFixtureStudents(t, app)
	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	pass := "BukuInduk#2026!"
	createRoleUserViaAPI(t, e, adminCK, "bi_tu", "Staf TU", pass, []string{"tu"}, true)
	createRoleUserViaAPI(t, e, adminCK, "bi_bendahara", "Bendahara", pass, []string{"bendahara"}, true)
	createRoleUserViaAPI(t, e, adminCK, "bi_sarpras", "Sarpras", pass, []string{"sarpras"}, true)

	tuCK, _, _ := loginTestUser(t, e, "bi_tu", pass)
	benCK, _, _ := loginTestUser(t, e, "bi_bendahara", pass)
	sarCK, _, _ := loginTestUser(t, e, "bi_sarpras", pass)

	idA := strconv.Itoa(studentA)

	// TU can read, write, validate, and print Buku Induk
	assert.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodGet, "/admin/students/"+idA+"/buku-induk", tuCK, nil, true).Code)
	assert.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodGet, "/admin/students/dapodik-validator", tuCK, nil, true).Code)
	assert.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodGet, "/admin/student/"+idA+"/buku-induk/print", tuCK, nil, false).Code)

	// Bendahara (has only students.basic.read) MUST get 403 on all Buku Induk endpoints
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/students/"+idA+"/buku-induk", benCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodPut, "/admin/students/"+idA+"/buku-induk/core", benCK, map[string]any{"name": "X", "nis": "1"}, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/students/dapodik-validator", benCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/students/dapodik-export", benCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/student/"+idA+"/buku-induk/print", benCK, nil, false).Code)

	// Sarpras MUST get 403 on all Buku Induk endpoints
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/students/"+idA+"/buku-induk", sarCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodPut, "/admin/students/"+idA+"/buku-induk/profile", sarCK, map[string]any{}, true).Code)
}
