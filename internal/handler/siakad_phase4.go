package handler

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/models"
	"nibasuperapps/internal/modules/shared"
)

func AdminListPKLIndustries(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rows, err := db.Query(`SELECT id, name, COALESCE(address,''), COALESCE(contact_person,''), COALESCE(contact_phone,'') FROM pkl_industries ORDER BY name ASC`)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat data DUDI"})
		}
		defer rows.Close()
		var list []models.PKLIndustry
		for rows.Next() {
			var ind models.PKLIndustry
			if rows.Scan(&ind.ID, &ind.Name, &ind.Address, &ind.ContactPerson, &ind.ContactPhone) == nil {
				list = append(list, ind)
			}
		}
		if list == nil {
			list = []models.PKLIndustry{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

func AdminCreatePKLIndustry(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.PKLIndustry
		if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Name) == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Nama DUDI wajib diisi"})
		}
		res, err := db.Exec(`INSERT INTO pkl_industries (name, address, contact_person, contact_phone) VALUES (?, ?, ?, ?)`,
			strings.TrimSpace(req.Name), strings.TrimSpace(req.Address), strings.TrimSpace(req.ContactPerson), strings.TrimSpace(req.ContactPhone))
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan DUDI"})
		}
		id, _ := res.LastInsertId()
		return c.JSON(http.StatusCreated, map[string]interface{}{"status": "success", "id": id})
	}
}

func AdminDeletePKLIndustry(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		if id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID tidak valid"})
		}
		_, _ = db.Exec("DELETE FROM pkl_industries WHERE id = ?", id)
		return c.JSON(http.StatusOK, map[string]string{"status": "success"})
	}
}

func AdminListPKLPlacements(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		year, _ := GetActiveAcademicPeriod(db)
		if qy := strings.TrimSpace(c.QueryParam("academic_year")); qy != "" {
			year = qy
		}
		rows, err := db.Query(`
			SELECT p.id, p.student_id, COALESCE(s.nis,''), COALESCE(s.name,''), COALESCE(cl.name,''),
				p.industry_id, COALESCE(i.name,''), p.mentor_staff_id, COALESCE(st.name,''),
				p.academic_year, COALESCE(p.start_date,''), COALESCE(p.end_date,''),
				COALESCE(p.final_score,0), COALESCE(p.predicate,''), COALESCE(p.notes,'')
			FROM pkl_placements p
			JOIN students s ON s.id = p.student_id
			LEFT JOIN classes cl ON cl.id = s.class_id
			JOIN pkl_industries i ON i.id = p.industry_id
			LEFT JOIN staff st ON st.id = p.mentor_staff_id
			WHERE p.academic_year = ?
			ORDER BY s.name ASC`, year)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat penempatan PKL"})
		}
		defer rows.Close()

		var list []models.PKLPlacement
		for rows.Next() {
			var p models.PKLPlacement
			var mid sql.NullInt64
			if rows.Scan(&p.ID, &p.StudentID, &p.StudentNIS, &p.StudentName, &p.ClassName,
				&p.IndustryID, &p.IndustryName, &mid, &p.MentorName,
				&p.AcademicYear, &p.StartDate, &p.EndDate, &p.FinalScore, &p.Predicate, &p.Notes) == nil {
				if mid.Valid {
					v := int(mid.Int64)
					p.MentorStaffID = &v
				}
				list = append(list, p)
			}
		}
		if list == nil {
			list = []models.PKLPlacement{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

func AdminCreatePKLPlacement(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.PKLPlacement
		if err := c.Bind(&req); err != nil || req.StudentID <= 0 || req.IndustryID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Siswa dan DUDI wajib dipilih"})
		}
		year, _ := GetActiveAcademicPeriod(db)
		if strings.TrimSpace(req.AcademicYear) == "" {
			req.AcademicYear = year
		}
		var err error
		if config.IsMySQL() {
			_, err = db.Exec(`INSERT INTO pkl_placements (student_id, industry_id, mentor_staff_id, academic_year, start_date, end_date)
				VALUES (?, ?, ?, ?, ?, ?)
				ON DUPLICATE KEY UPDATE industry_id=VALUES(industry_id), mentor_staff_id=VALUES(mentor_staff_id), start_date=VALUES(start_date), end_date=VALUES(end_date)`,
				req.StudentID, req.IndustryID, req.MentorStaffID, req.AcademicYear, req.StartDate, req.EndDate)
		} else {
			_, err = db.Exec(`INSERT INTO pkl_placements (student_id, industry_id, mentor_staff_id, academic_year, start_date, end_date)
				VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT(student_id, academic_year) DO UPDATE SET industry_id=excluded.industry_id, mentor_staff_id=excluded.mentor_staff_id, start_date=excluded.start_date, end_date=excluded.end_date`,
				req.StudentID, req.IndustryID, req.MentorStaffID, req.AcademicYear, req.StartDate, req.EndDate)
		}
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan penempatan PKL"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Penempatan PKL disimpan"})
	}
}

func AdminDeletePKLPlacement(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		if id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID tidak valid"})
		}
		_, _ = db.Exec("DELETE FROM pkl_placements WHERE id = ?", id)
		return c.JSON(http.StatusOK, map[string]string{"status": "success"})
	}
}

// GetTeacherPKLMentorships lists students mentored by the logged-in teacher for PKL.
func GetTeacherPKLMentorships(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		staffID, _ := c.Get("teacher_staff_id").(int)
		year, _ := GetActiveAcademicPeriod(db)
		rows, err := db.Query(`
			SELECT p.id, p.student_id, COALESCE(s.nis,''), COALESCE(s.name,''), COALESCE(cl.name,''),
				p.industry_id, COALESCE(i.name,''), p.academic_year, COALESCE(p.start_date,''), COALESCE(p.end_date,''),
				COALESCE(p.final_score,0), COALESCE(p.predicate,''), COALESCE(p.notes,'')
			FROM pkl_placements p
			JOIN students s ON s.id = p.student_id
			LEFT JOIN classes cl ON cl.id = s.class_id
			JOIN pkl_industries i ON i.id = p.industry_id
			WHERE p.mentor_staff_id = ? AND p.academic_year = ?
			ORDER BY s.name ASC`, staffID, year)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat bimbingan PKL"})
		}
		defer rows.Close()
		var list []models.PKLPlacement
		for rows.Next() {
			var p models.PKLPlacement
			if rows.Scan(&p.ID, &p.StudentID, &p.StudentNIS, &p.StudentName, &p.ClassName,
				&p.IndustryID, &p.IndustryName, &p.AcademicYear, &p.StartDate, &p.EndDate,
				&p.FinalScore, &p.Predicate, &p.Notes) == nil {
				list = append(list, p)
			}
		}
		if list == nil {
			list = []models.PKLPlacement{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

// GradePKLPlacement allows the mentor teacher to grade a student's PKL placement.
func GradePKLPlacement(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		staffID, _ := c.Get("teacher_staff_id").(int)
		placementID, _ := strconv.Atoi(c.Param("id"))
		var req struct {
			FinalScore float64 `json:"final_score"`
			Predicate  string  `json:"predicate"`
			Notes      string  `json:"notes"`
		}
		if err := c.Bind(&req); err != nil || placementID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tidak valid"})
		}
		res, err := db.Exec(`UPDATE pkl_placements SET final_score = ?, predicate = ?, notes = ? WHERE id = ? AND mentor_staff_id = ?`,
			req.FinalScore, strings.TrimSpace(req.Predicate), strings.TrimSpace(req.Notes), placementID, staffID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan nilai PKL"})
		}
		if aff, _ := res.RowsAffected(); aff == 0 {
			return c.JSON(http.StatusForbidden, map[string]string{"message": "Penempatan PKL tidak ditemukan atau bukan bimbingan Anda"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Nilai PKL berhasil disimpan"})
	}
}

// ApprovePKLJournal lets a mentor teacher approve a student's PKL journal entry.
func ApprovePKLJournal(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		journalID, _ := strconv.Atoi(c.Param("id"))
		var req struct {
			MentorNote string `json:"mentor_note"`
		}
		_ = c.Bind(&req)
		if _, err := db.Exec(`UPDATE pkl_journals SET status = 'approved', mentor_note = ? WHERE id = ?`, strings.TrimSpace(req.MentorNote), journalID); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyetujui jurnal PKL"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success"})
	}
}

// GetStudentPKL returns the student's active PKL placement and journal entries.
func GetStudentPKL(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)
		year, _ := GetActiveAcademicPeriod(db)

		var p models.PKLPlacement
		var mid sql.NullInt64
		err := db.QueryRow(`
			SELECT p.id, p.student_id, p.industry_id, COALESCE(i.name,''),
				COALESCE(i.industry_sector,''), COALESCE(i.city,''), COALESCE(i.mou_number,''),
				p.mentor_staff_id, COALESCE(st.name,''),
				p.academic_year, COALESCE(p.start_date,''), COALESCE(p.end_date,''),
				COALESCE(p.sk_number,''), COALESCE(p.dudi_instructor_name,''), COALESCE(p.dudi_instructor_phone,''),
				COALESCE(p.dudi_score,0), COALESCE(p.school_score,0), COALESCE(p.final_score,0),
				COALESCE(p.predicate,''), COALESCE(p.att_present_days,0), COALESCE(p.att_sick_days,0), COALESCE(p.att_absent_days,0),
				COALESCE(p.competency_desc,''), COALESCE(p.report_signatory,'kepsek'), COALESCE(p.notes,'')
			FROM pkl_placements p
			JOIN pkl_industries i ON i.id = p.industry_id
			LEFT JOIN staff st ON st.id = p.mentor_staff_id
			WHERE p.student_id = ? AND p.academic_year = ?`, studentID, year).Scan(
			&p.ID, &p.StudentID, &p.IndustryID, &p.IndustryName,
			&p.IndustrySector, &p.City, &p.MoUNumber,
			&mid, &p.MentorName,
			&p.AcademicYear, &p.StartDate, &p.EndDate,
			&p.SKNumber, &p.DUDIInstructorName, &p.DUDIInstructorPhone,
			&p.DUDIScore, &p.SchoolScore, &p.FinalScore,
			&p.Predicate, &p.AttPresentDays, &p.AttSickDays, &p.AttAbsentDays,
			&p.CompetencyDesc, &p.ReportSignatory, &p.Notes)
		if err != nil {
			return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "placement": nil, "journals": []models.PKLJournal{}})
		}
		if mid.Valid {
			v := int(mid.Int64)
			p.MentorStaffID = &v
		}

		var journals []models.PKLJournal
		jRows, err := db.Query(`SELECT id, placement_id, journal_date, activity, status, COALESCE(mentor_note,'')
			FROM pkl_journals WHERE placement_id = ? ORDER BY journal_date DESC, id DESC`, p.ID)
		if err == nil {
			defer jRows.Close()
			for jRows.Next() {
				var j models.PKLJournal
				if jRows.Scan(&j.ID, &j.PlacementID, &j.JournalDate, &j.Activity, &j.Status, &j.MentorNote) == nil {
					journals = append(journals, j)
				}
			}
		}
		if journals == nil {
			journals = []models.PKLJournal{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "placement": p, "journals": journals})
	}
}

// CreateStudentPKLJournal creates a PKL journal entry for the student's active placement.
func CreateStudentPKLJournal(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)
		year, _ := GetActiveAcademicPeriod(db)

		var placementID int
		if err := db.QueryRow(`SELECT id FROM pkl_placements WHERE student_id = ? AND academic_year = ?`, studentID, year).Scan(&placementID); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Anda belum memiliki penempatan PKL aktif"})
		}

		var req struct {
			JournalDate string `json:"journal_date"`
			Activity    string `json:"activity"`
		}
		if err := c.Bind(&req); err != nil || strings.TrimSpace(req.JournalDate) == "" || strings.TrimSpace(req.Activity) == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Tanggal dan kegiatan jurnal wajib diisi"})
		}
		res, err := db.Exec(`INSERT INTO pkl_journals (placement_id, journal_date, activity, status) VALUES (?, ?, ?, 'pending')`,
			placementID, strings.TrimSpace(req.JournalDate), strings.TrimSpace(req.Activity))
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan jurnal PKL"})
		}
		id, _ := res.LastInsertId()
		return c.JSON(http.StatusCreated, map[string]interface{}{"status": "success", "id": id})
	}
}
