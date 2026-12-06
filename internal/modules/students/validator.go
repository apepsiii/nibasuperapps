package students

import (
	"strings"
	"unicode"
)

func isExactDigits(raw string, expectedLen int) bool {
	s := strings.TrimSpace(raw)
	if len(s) != expectedLen {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// ValidateDapodik evaluates completeness of a student's Buku Induk against Dapodik rules.
func ValidateDapodik(bundle BukuIndukBundle) DapodikValidationReport {
	issues := make([]ValidationIssue, 0)
	addIssue := func(section, field, label, severity string) {
		issues = append(issues, ValidationIssue{
			Section:  section,
			Field:    field,
			Label:    label,
			Severity: severity,
		})
	}

	earned := 0
	total := 0
	check := func(ok bool, weight int, section, field, label, severity string) {
		total += weight
		if ok {
			earned += weight
		} else {
			addIssue(section, field, label, severity)
		}
	}

	st := bundle.Student
	prof := bundle.Profile
	reg := bundle.Registration

	// 1. Identitas Inti (core) - 30 pts
	hasName := strings.TrimSpace(st.Name) != ""
	hasNIS := strings.TrimSpace(st.NIS) != ""
	hasNISN := isExactDigits(st.NISN, 10)
	hasNIK := isExactDigits(st.NIK, 16)
	hasGender := st.Gender == "L" || st.Gender == "P"
	hasBirthPlace := strings.TrimSpace(st.BirthPlace) != ""
	hasBirthDate := strings.TrimSpace(st.BirthDate) != "" || strings.TrimSpace(st.Birthday) != ""

	check(hasName, 5, "core", "name", "Nama Lengkap Siswa wajib diisi", "error")
	check(hasNIS, 4, "core", "nis", "NIS Sekolah wajib diisi", "error")
	check(hasNIK, 6, "core", "nik", "NIK Siswa wajib 16 digit angka", "error")
	check(hasNISN, 5, "core", "nisn", "NISN sebaiknya 10 digit angka valid", "warning")
	check(hasGender, 4, "core", "gender", "Jenis Kelamin (L/P) wajib dipilih", "error")
	check(hasBirthPlace, 3, "core", "birth_place", "Tempat Lahir wajib diisi", "error")
	check(hasBirthDate, 3, "core", "birth_date", "Tanggal Lahir wajib diisi", "error")

	// 2. Kependudukan & Alamat (profile) - 25 pts
	hasKK := isExactDigits(prof.NoKK, 16)
	hasReligion := strings.TrimSpace(prof.Religion) != ""
	hasStreet := strings.TrimSpace(prof.AddressStreet) != ""
	hasKel := strings.TrimSpace(prof.Kelurahan) != ""
	hasKec := strings.TrimSpace(prof.Kecamatan) != ""
	hasCity := strings.TrimSpace(prof.City) != ""
	hasProv := strings.TrimSpace(prof.Province) != ""
	hasPostal := isExactDigits(prof.PostalCode, 5)

	check(hasKK, 6, "profile", "no_kk", "Nomor Kartu Keluarga (KK) wajib 16 digit", "error")
	check(hasReligion, 3, "profile", "religion", "Agama wajib diisi", "error")
	check(hasStreet, 4, "profile", "address_street", "Alamat Jalan wajib diisi", "error")
	check(hasKel, 3, "profile", "kelurahan", "Kelurahan/Desa wajib diisi", "error")
	check(hasKec, 3, "profile", "kecamatan", "Kecamatan wajib diisi", "error")
	check(hasCity, 2, "profile", "city", "Kabupaten/Kota sebaiknya diisi", "warning")
	check(hasProv, 2, "profile", "province", "Provinsi sebaiknya diisi", "warning")
	check(hasPostal, 2, "profile", "postal_code", "Kode Pos sebaiknya 5 digit", "warning")

	// 3. Orang Tua / Wali (guardians) - 25 pts
	var hasIbu, hasPrimaryPhone, hasAnyGuardian bool
	for _, g := range bundle.Guardians {
		if strings.TrimSpace(g.FullName) == "" {
			continue
		}
		hasAnyGuardian = true
		if g.Relationship == "ibu_kandung" {
			hasIbu = true
		}
		if strings.TrimSpace(g.Phone) != "" {
			hasPrimaryPhone = true
		}
	}
	check(hasAnyGuardian, 8, "guardians", "guardians", "Minimal satu data Orang Tua atau Wali wajib diisi", "error")
	check(hasIbu, 10, "guardians", "ibu_kandung", "Data Ibu Kandung wajib dilengkapi sesuai standar Dapodik", "error")
	check(hasPrimaryPhone, 7, "guardians", "phone", "Minimal satu nomor HP/WA aktif orang tua wajib diisi", "warning")

	// 4. Registrasi (registration) - 12 pts
	hasRegType := strings.TrimSpace(reg.RegistrationType) != ""
	hasEnrolledDate := strings.TrimSpace(reg.EnrolledDate) != ""
	hasOriginSchool := strings.TrimSpace(reg.OriginSchoolName) != "" || (reg.FeederSchoolID != nil && *reg.FeederSchoolID > 0)

	check(hasRegType, 4, "registration", "registration_type", "Jenis Pendaftaran wajib dipilih", "error")
	check(hasEnrolledDate, 4, "registration", "enrolled_date", "Tanggal Masuk Sekolah sebaiknya diisi", "warning")
	check(hasOriginSchool, 4, "registration", "origin_school_name", "Asal Sekolah (SMP/MTs) sebaiknya diisi", "warning")

	// 5. Data Periodik (periodic) - 8 pts
	hasPeriodic := false
	for _, p := range bundle.PeriodicRecords {
		if p.HeightCM != nil && *p.HeightCM > 0 && p.WeightKG != nil && *p.WeightKG > 0 {
			hasPeriodic = true
			break
		}
	}
	check(hasPeriodic, 8, "periodic", "periodic_records", "Minimal 1 catatan Tinggi & Berat Badan semester sebaiknya diisi", "warning")

	errorCount := 0
	warningCount := 0
	for _, iss := range issues {
		if iss.Severity == "error" {
			errorCount++
		} else {
			warningCount++
		}
	}

	score := 0
	if total > 0 {
		score = (earned * 100) / total
	}

	sectionScores := map[string]bool{
		"core":         hasName && hasNIS && hasNIK && hasGender && hasBirthPlace && hasBirthDate,
		"profile":      hasKK && hasReligion && hasStreet && hasKel && hasKec,
		"guardians":    hasAnyGuardian && hasIbu,
		"registration": hasRegType && hasOriginSchool,
		"periodic":     hasPeriodic,
	}

	return DapodikValidationReport{
		StudentID:         st.ID,
		NIS:               st.NIS,
		NISN:              st.NISN,
		StudentName:       st.Name,
		ClassName:         st.ClassName,
		Status:            st.Status,
		CompletenessScore: score,
		IsDapodikReady:    errorCount == 0,
		SectionScores:     sectionScores,
		ErrorCount:        errorCount,
		WarningCount:      warningCount,
		MissingFields:     issues,
	}
}
