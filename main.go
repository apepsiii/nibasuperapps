package main

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	_ "modernc.org/sqlite"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/repository"
	"nibasuperapps/internal/router"
	"nibasuperapps/internal/service"
)

// --- DRY HELPER FUNCTIONS ---

func getSetting(db *sql.DB, key string) string {
	var value string
	db.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key=?", key).Scan(&value)
	return value
}

func getSettingsMap(db *sql.DB, keys ...string) map[string]string {
	result := make(map[string]string)
	for _, key := range keys {
		result[key] = getSetting(db, key)
	}
	return result
}

func getAllSettings(db *sql.DB) map[string]string {
	rows, _ := db.Query("SELECT setting_key, setting_value FROM attendance_settings")
	defer rows.Close()
	result := make(map[string]string)
	for rows.Next() {
		var k, v string
		rows.Scan(&k, &v)
		result[k] = v
	}
	return result
}

//go:embed views/*.html views/admin/*.html views/mobile/*.html views/parent/*.html views/student/*.html views/teacher/*.html views/print/*.html public/assets/icons/lifestyle/*.svg public/assets/banners/*.svg public/assets/pwa/*.png public/assets/pwa/*.ico public/manifest.json public/sw.js
var viewsFS embed.FS

// --- STRUCTS & MODELS ---

type App struct {
	DB *sql.DB
	// Mutex to protect active announcement state
	mu                sync.Mutex
	activeAnnouncment *Announcement
}

type Schedule struct {
	ID        int
	Time      string
	Label     string
	AudioFile string
}

type Announcement struct {
	ID          int
	Title       string
	Message     string
	AudioFile   string
	ScheduledAt sql.NullTime
	PlayedAt    sql.NullTime
	Status      string
	CreatedAt   time.Time
}

type AudioFile struct {
	ID          int
	FileName    string
	DisplayName string
}

type Device struct {
	ID        int
	Name      string
	IPAddress string
	Status    string
	LastSync  string
}

type Major struct {
	ID   int
	Name string
}

type Class struct {
	ID        int
	Name      string
	MajorID   int
	MajorName string // For display
	WAGroupID string // OneSender Group ID
}

type Student struct {
	ID          int
	RFID        string
	NIS         string
	NIS_Siswa   string
	Name        string
	ParentPhone string
	ParentName  string
	ClassID     int
	ClassName   string // For display
	Photo       string // Filename
	Birthday    string
	Status      string // "active" or "inactive"
}

type Staff struct {
	ID        int
	RFID      string
	NIP       string
	Name      string
	Phone     string
	Role      string // Guru/Staff
	Gender    string // L or P
	Honorific string // Bapak or Ibu
	HasFace   bool
}

type AttendanceLog struct {
	ID        int
	RFID      string
	UserName  string
	UserType  string // student/staff
	Status    string // Check-In/Check-Out
	Method    string // RFID / MANUAL
	Timestamp string
	Date      string
	UserPhoto string // For UI display
}

type RunningText struct {
	ID       int
	Content  string
	IsActive bool
}

type SignageMedia struct {
	ID       int
	Filename string
	FileType string // image/video
	Duration int    // Seconds
	IsActive bool
}

// Helper struct for Dashboard presentation
type StudentStatus struct {
	Student
	Status string // Hadir, Sakit, Izin, Terlambat
	Method string // RFID / MANUAL
	Time   string
}

type StaffAttendanceItem struct {
	Staff
	CheckInTime  string // HH:MM or "-"
	CheckOutTime string // HH:MM or "-"
	Status       string // Hadir, Terlambat, Sakit, Izin, Alpha, Belum Hadir
	Method       string // FACE, RFID, MANUAL, or "-"
	Note         string
}

type StaffAttendanceStats struct {
	TotalStaff    int
	PresentStaff  int
	OnTimeStaff   int
	LateStaff     int
	DepartedStaff int
	AbsentStaff   int
}

type ChartDataset struct {
	Label       string `json:"label"`
	Data        []int  `json:"data"`
	BorderColor string `json:"borderColor"`
	Fill        bool   `json:"fill"`
}

type ChartStruct struct {
	Labels   []string       `json:"labels"`
	Datasets []ChartDataset `json:"datasets"`
}

type DashboardData struct {
	PageTitle          string
	Username           string
	Role               string
	Schedules          []Schedule
	AudioFiles         []AudioFile
	Devices            []Device
	Majors             []Major
	Classes            []Class
	Students           []Student
	StaffList          []Staff
	Announcements      []Announcement
	AttendanceLogs     []AttendanceLog
	AttendanceSettings map[string]string

	// New Fields for Attendance Control
	PresentStudents []StudentStatus
	AbsentStudents  []Student

	// Staff Attendance Monitoring
	StaffAttendanceList  []StaffAttendanceItem
	StaffAttendanceStats StaffAttendanceStats

	// Signage Data
	RunningTexts []RunningText
	SignageMedia []SignageMedia

	// Charts Data (JSON Pre-rendered)
	ChartWeeklyClass string
	ChartStatus      string
	ChartArrival     string

	// Leaderboard Data
	Leaderboard []LeaderboardItem

	Stats struct {
		TotalSchedules   int
		NextBell         string
		OnlineDevices    int
		TotalDevices     int
		TotalStudents    int
		TotalStaff       int
		ActiveStudents   int
		InactiveStudents int
	}
	AppVersion  string
	AppName     string
	BuildDate   string
	GitCommit   string
	FullVersion string
	VersionInfo map[string]string
}

type LeaderboardItem struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	ClassName string `json:"class_name"`
	Points    int    `json:"points"`
}

// --- LOGIC HELPERS ---

func DateToIndo(t time.Time) string {
	days := []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
	months := []string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

	day := days[t.Weekday()]
	month := months[t.Month()]
	return fmt.Sprintf("%s, %d %s %d", day, t.Day(), month, t.Year())
}

func (a *App) VersionHandler(c echo.Context) error {
	return c.JSON(http.StatusOK, GetVersionInfo())
}

func normalizePhoneNumber(phone string) string {
	phone = strings.TrimSpace(phone)
	phone = strings.TrimPrefix(phone, "+")
	if strings.HasPrefix(phone, "0") {
		phone = "62" + phone[1:]
	}
	if !strings.HasPrefix(phone, "62") {
		phone = "62" + phone
	}
	return phone
}

func (a *App) SendOneSenderMessage(to, message, token, apiUrl, recipientType, imageUrl string) (string, error) {
	if to == "" || token == "" || apiUrl == "" {
		return "", nil
	}

	to = normalizePhoneNumber(to)

	var username, deviceID string
	a.DB.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key='onesender_username'").Scan(&username)
	a.DB.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key='onesender_device_id'").Scan(&deviceID)

	if username != "" && deviceID != "" {
		return a.sendGowaMessage(to, message, token, apiUrl, username, deviceID, imageUrl)
	}

	var payload map[string]interface{}

	if imageUrl != "" {
		payload = map[string]interface{}{
			"to":             to,
			"recipient_type": recipientType,
			"type":           "image",
			"image": map[string]string{
				"link":    imageUrl,
				"caption": message,
			},
		}
	} else {
		payload = map[string]interface{}{
			"to":             to,
			"recipient_type": recipientType,
			"type":           "text",
			"text": map[string]string{
				"body": message,
			},
		}
	}

	jsonPayload, _ := json.Marshal(payload)

	req, err := http.NewRequest("POST", apiUrl, bytes.NewBuffer(jsonPayload))
	if err != nil {
		log.Println("WA Error (Req):", err)
		a.DB.Exec("INSERT INTO whatsapp_logs (target, message, status, response) VALUES (?, ?, ?, ?)", to, message, "failed", err.Error())
		return "", err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		log.Println("WA Error (Do):", err)
		a.DB.Exec("INSERT INTO whatsapp_logs (target, message, status, response) VALUES (?, ?, ?, ?)", to, message, "failed", err.Error())
		return "", err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	responseStr := string(body)

	status := "success"
	if resp.StatusCode >= 400 {
		status = "failed"
	}

	a.DB.Exec("INSERT INTO whatsapp_logs (target, message, status, response) VALUES (?, ?, ?, ?)", to, message, status, responseStr)

	return responseStr, nil
}

func (a *App) sendGowaMessage(to, message, password, apiUrl, username, deviceID, imageUrl string) (string, error) {
	// NOTE: Gowa image endpoint expects multipart form data.
	// We send text-only for now to ensure delivery works.
	// TODO: Implement multipart image upload when needed.
	endpoint := strings.TrimRight(apiUrl, "/") + "/api/whatsapp/send"

	payload := map[string]string{
		"phone":   to,
		"message": message,
	}

	jsonPayload, _ := json.Marshal(payload)

	req, err := http.NewRequest("POST", endpoint, bytes.NewBuffer(jsonPayload))
	if err != nil {
		log.Println("Gowa Error (Req):", err)
		a.DB.Exec("INSERT INTO whatsapp_logs (target, message, status, response) VALUES (?, ?, ?, ?)", to, message, "failed", err.Error())
		return "", err
	}

	authStr := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	req.Header.Set("Authorization", "Basic "+authStr)
	req.Header.Set("X-Device-Id", deviceID)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		log.Println("Gowa Error (Do):", err)
		a.DB.Exec("INSERT INTO whatsapp_logs (target, message, status, response) VALUES (?, ?, ?, ?)", to, message, "failed", err.Error())
		return "", err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	responseStr := string(body)

	status := "success"
	if resp.StatusCode >= 400 {
		status = "failed"
	}

	a.DB.Exec("INSERT INTO whatsapp_logs (target, message, status, response) VALUES (?, ?, ?, ?)", to, message, status, responseStr)

	return responseStr, nil
}

func (a *App) GetNextBell() string {
	now := time.Now().Format("15:04")
	var timeStr, label string
	err := a.DB.QueryRow("SELECT time, label FROM schedules WHERE time > ? ORDER BY time ASC LIMIT 1", now).Scan(&timeStr, &label)
	if err != nil {
		err = a.DB.QueryRow("SELECT time, label FROM schedules ORDER BY time ASC LIMIT 1").Scan(&timeStr, &label)
		if err != nil {
			return "Tidak ada jadwal"
		}
		return timeStr + " (Besok) - " + label
	}
	return timeStr + " - " + label
}

// --- HANDLERS ---

func (a *App) getDashboardData() DashboardData {
	config.AppVersion = GetVersionString()
	rows, _ := a.DB.Query("SELECT id, time, label, audio_file FROM schedules ORDER BY time ASC")
	var schedules []Schedule
	for rows.Next() {
		var s Schedule
		rows.Scan(&s.ID, &s.Time, &s.Label, &s.AudioFile)
		schedules = append(schedules, s)
	}
	rows.Close()

	rowsAudio, _ := a.DB.Query("SELECT id, file_name, display_name FROM audio_files ORDER BY display_name ASC")
	var audios []AudioFile
	for rowsAudio.Next() {
		var af AudioFile
		rowsAudio.Scan(&af.ID, &af.FileName, &af.DisplayName)
		audios = append(audios, af)
	}
	rowsAudio.Close()

	rowsDevice, _ := a.DB.Query("SELECT id, name, ip_address, status, last_sync FROM devices")
	var devices []Device
	onlineCount := 0
	for rowsDevice.Next() {
		var d Device
		rowsDevice.Scan(&d.ID, &d.Name, &d.IPAddress, &d.Status, &d.LastSync)
		if d.Status == "online" {
			onlineCount++
		}
		devices = append(devices, d)
	}
	rowsDevice.Close()

	// --- DATA MASTER FETCH ---

	// 1. Majors
	rowsMajor, _ := a.DB.Query("SELECT id, name FROM majors ORDER BY name ASC")
	var majors []Major
	for rowsMajor.Next() {
		var m Major
		rowsMajor.Scan(&m.ID, &m.Name)
		majors = append(majors, m)
	}
	rowsMajor.Close()

	// 2. Classes (Join Majors)
	rowsClass, _ := a.DB.Query(`
		SELECT c.id, c.name, c.major_id, m.name, c.wa_group_id 
		FROM classes c 
		LEFT JOIN majors m ON c.major_id = m.id 
		ORDER BY c.name ASC`)
	var classes []Class
	for rowsClass.Next() {
		var c Class
		var majorName sql.NullString // Handle null if major deleted
		var waGroup sql.NullString
		rowsClass.Scan(&c.ID, &c.Name, &c.MajorID, &majorName, &waGroup)
		c.MajorName = majorName.String
		c.WAGroupID = waGroup.String
		classes = append(classes, c)
	}
	rowsClass.Close()

	// 3. Students (Join Classes) - Only active students for attendance
	rowsStudent, _ := a.DB.Query(`
		SELECT s.id, s.rfid_uid, s.nis, s.nis_siswa, s.name, s.parent_phone, s.class_id, c.name, s.photo, s.birthday, s.status
		FROM students s
		LEFT JOIN classes c ON s.class_id = c.id
		ORDER BY (CASE WHEN s.status = 'inactive' THEN 1 ELSE 0 END) ASC, s.name ASC`)
	var students []Student
	for rowsStudent.Next() {
		var s Student
		var className, photo, nisSiswa sql.NullString
		var birthday sql.NullString
		rowsStudent.Scan(&s.ID, &s.RFID, &s.NIS, &nisSiswa, &s.Name, &s.ParentPhone, &s.ClassID, &className, &photo, &birthday, &s.Status)
		s.ClassName = className.String
		s.Photo = photo.String
		s.Birthday = birthday.String
		s.NIS_Siswa = nisSiswa.String
		if s.Status == "" {
			s.Status = "active"
		}
		students = append(students, s)
	}
	rowsStudent.Close()

	// 4. Staff
	rowsStaff, _ := a.DB.Query(`
		SELECT s.id, COALESCE(s.rfid_uid, ''), s.nip, s.name, COALESCE(s.phone, ''), s.role, COALESCE(s.gender, 'L'),
		       CASE WHEN sf.id IS NOT NULL THEN 1 ELSE 0 END as has_face
		FROM staff s
		LEFT JOIN staff_faces sf ON s.id = sf.staff_id
		ORDER BY s.name ASC`)
	var staffList []Staff
	if rowsStaff != nil {
		for rowsStaff.Next() {
			var st Staff
			var hasFaceInt int
			rowsStaff.Scan(&st.ID, &st.RFID, &st.NIP, &st.Name, &st.Phone, &st.Role, &st.Gender, &hasFaceInt)
			st.HasFace = (hasFaceInt == 1)
			st.Honorific = handler.DetermineStaffHonorific(st.Gender, st.Name)
			staffList = append(staffList, st)
		}
		rowsStaff.Close()
	}

	// 5. Attendance (Today's Logs & Settings)
	// Logs (Join Students for Photo)
	today := time.Now().Format("2006-01-02")
	rowsLog, _ := a.DB.Query(`
		SELECT a.id, a.rfid_uid, a.user_name, a.user_type, a.status, a.method, a.timestamp, a.date, s.photo
		FROM attendance_logs a
		LEFT JOIN students s ON (a.student_id > 0 AND a.student_id = s.id) OR (a.rfid_uid != '' AND a.rfid_uid = s.rfid_uid)
		WHERE a.date = ? 
		ORDER BY a.timestamp DESC`, today)

	var logs []AttendanceLog

	// Map to track who is present (Key: RFID) -> Value: Status Details
	presentMap := make(map[string]AttendanceLog)

	for rowsLog.Next() {
		var l AttendanceLog
		var photo sql.NullString
		rowsLog.Scan(&l.ID, &l.RFID, &l.UserName, &l.UserType, &l.Status, &l.Method, &l.Timestamp, &l.Date, &photo)
		l.UserPhoto = photo.String

		if t, err := time.Parse("2006-01-02 15:04:05", l.Timestamp); err == nil {
			l.Timestamp = t.Format("15:04")
		}
		logs = append(logs, l)

		// Only track Students for the specific lists
		if l.UserType == "Siswa" {
			presentMap[l.RFID] = l
		}
	}
	rowsLog.Close()

	// Separate Students into Present/Absent Lists
	var presentList []StudentStatus
	var absentList []Student

	for _, s := range students {
		// Skip inactive students for attendance tracking
		if s.Status == "inactive" {
			continue
		}
		if logData, ok := presentMap[s.RFID]; ok {
			presentList = append(presentList, StudentStatus{
				Student: s,
				Status:  logData.Status,
				Method:  logData.Method,
				Time:    logData.Timestamp,
			})
		} else {
			absentList = append(absentList, s)
		}
	}

	// Sort presentList by Time descending (newest arrival first)
	sort.Slice(presentList, func(i, j int) bool {
		return presentList[i].Time > presentList[j].Time
	})

	// Process Staff Attendance for Today
	type staffLogRecord struct {
		CheckIn  string
		CheckOut string
		Status   string
		Method   string
		Note     string
	}
	staffLogMap := make(map[string]*staffLogRecord)
	staffIDLogMap := make(map[int]*staffLogRecord)

	rowsStaffLog, _ := a.DB.Query(`
		SELECT COALESCE(student_id, 0), COALESCE(rfid_uid, ''), user_name, status, COALESCE(method, 'RFID'), timestamp, COALESCE(note, '')
		FROM attendance_logs
		WHERE user_type = 'Staff' AND date = ?
		ORDER BY timestamp ASC`, today)

	if rowsStaffLog != nil {
		for rowsStaffLog.Next() {
			var stID int
			var rfid, userName, status, method, ts, note string
			rowsStaffLog.Scan(&stID, &rfid, &userName, &status, &method, &ts, &note)

			timeOnly := "-"
			if len(ts) >= 16 {
				timeOnly = ts[11:16]
			}

			key := strings.ToLower(strings.TrimSpace(userName))
			var rec *staffLogRecord
			if stID > 0 {
				rec = staffIDLogMap[stID]
			}
			if rec == nil && rfid != "" {
				rec = staffLogMap[rfid]
			}
			if rec == nil && key != "" {
				rec = staffLogMap[key]
			}

			if rec == nil {
				rec = &staffLogRecord{CheckIn: "-", CheckOut: "-", Status: "Belum Hadir", Method: method}
				if stID > 0 {
					staffIDLogMap[stID] = rec
				}
				if rfid != "" {
					staffLogMap[rfid] = rec
				}
				if key != "" {
					staffLogMap[key] = rec
				}
			}

			// Ensure all available identifiers point to this record
			if stID > 0 {
				staffIDLogMap[stID] = rec
			}
			if rfid != "" {
				staffLogMap[rfid] = rec
			}
			if key != "" {
				staffLogMap[key] = rec
			}

			if method != "" {
				rec.Method = method
			}
			if note != "" {
				rec.Note = note
			}

			if status == "Pulang" {
				rec.CheckOut = timeOnly
				rec.Status = "Pulang"
			} else {
				if rec.CheckIn == "-" {
					rec.CheckIn = timeOnly
				}
				if rec.Status == "Belum Hadir" || rec.Status == "" {
					rec.Status = status
				} else if rec.Status != "Pulang" {
					rec.Status = status
				}
			}
		}
		rowsStaffLog.Close()
	}

	var staffAttendanceList []StaffAttendanceItem
	var staffStats StaffAttendanceStats
	staffStats.TotalStaff = len(staffList)

	for _, st := range staffList {
		item := StaffAttendanceItem{
			Staff:        st,
			CheckInTime:  "-",
			CheckOutTime: "-",
			Status:       "Belum Hadir",
			Method:       "-",
			Note:         "",
		}

		var rec *staffLogRecord
		if r, ok := staffIDLogMap[st.ID]; ok && r != nil {
			rec = r
		} else if r, ok := staffLogMap[st.RFID]; ok && st.RFID != "" && r != nil {
			rec = r
		} else if r, ok := staffLogMap[strings.ToLower(strings.TrimSpace(st.Name))]; ok && r != nil {
			rec = r
		}

		if rec != nil {
			item.CheckInTime = rec.CheckIn
			item.CheckOutTime = rec.CheckOut
			item.Status = rec.Status
			item.Method = rec.Method
			item.Note = rec.Note

			if rec.Status == "Datang" || rec.Status == "Hadir" {
				staffStats.PresentStaff++
				staffStats.OnTimeStaff++
			} else if rec.Status == "Pulang" {
				staffStats.PresentStaff++
				staffStats.DepartedStaff++
				staffStats.OnTimeStaff++
			} else if rec.Status == "Terlambat" {
				staffStats.PresentStaff++
				staffStats.LateStaff++
			} else if rec.Status == "Sakit" || rec.Status == "Izin" || rec.Status == "Alpha" {
				staffStats.AbsentStaff++
			} else {
				staffStats.AbsentStaff++
			}
		} else {
			staffStats.AbsentStaff++
		}

		staffAttendanceList = append(staffAttendanceList, item)
	}

	// Settings
	rowsSet, _ := a.DB.Query("SELECT setting_key, setting_value FROM attendance_settings")
	attSettings := make(map[string]string)
	for rowsSet.Next() {
		var k, v string
		rowsSet.Scan(&k, &v)
		attSettings[k] = v
	}
	rowsSet.Close()

	// --- SIGNAGE DATA FETCH ---

	// 1. Running Texts
	rowsRT, _ := a.DB.Query("SELECT id, content, is_active FROM running_texts ORDER BY id DESC")
	var runningTexts []RunningText
	for rowsRT.Next() {
		var rt RunningText
		rowsRT.Scan(&rt.ID, &rt.Content, &rt.IsActive)
		runningTexts = append(runningTexts, rt)
	}
	rowsRT.Close()

	// 2. Signage Media
	rowsSM, _ := a.DB.Query("SELECT id, filename, file_type, duration, is_active FROM signage_media ORDER BY id DESC")
	var signageMedia []SignageMedia
	for rowsSM.Next() {
		var sm SignageMedia
		rowsSM.Scan(&sm.ID, &sm.Filename, &sm.FileType, &sm.Duration, &sm.IsActive)
		signageMedia = append(signageMedia, sm)
	}
	rowsSM.Close()

	// 3. Announcements
	rowsAnn, _ := a.DB.Query("SELECT id, title, message, audio_file, scheduled_at, played_at, status, created_at FROM announcements ORDER BY created_at DESC")
	var announcements []Announcement
	for rowsAnn.Next() {
		var ann Announcement
		rowsAnn.Scan(&ann.ID, &ann.Title, &ann.Message, &ann.AudioFile, &ann.ScheduledAt, &ann.PlayedAt, &ann.Status, &ann.CreatedAt)
		announcements = append(announcements, ann)
	}
	rowsAnn.Close()

	// 4. Leaderboard (Top 10 Students by Points)
	rowsLB, _ := a.DB.Query(`
		SELECT s.id, s.name, COALESCE(c.name, '-') as class_name, 
		       COALESCE(SUM(sp.points_change), 0) + COALESCE((SELECT total_xp FROM english_streaks es WHERE es.student_id = s.id), 0) as total_points
		FROM students s
		LEFT JOIN classes c ON s.class_id = c.id
		LEFT JOIN student_points sp ON s.id = sp.student_id
		WHERE s.status = 'active'
		GROUP BY s.id
		ORDER BY total_points DESC
		LIMIT 10`)
	var leaderboard []LeaderboardItem
	for rowsLB.Next() {
		var lb LeaderboardItem
		var className sql.NullString
		rowsLB.Scan(&lb.ID, &lb.Name, &className, &lb.Points)
		lb.ClassName = className.String
		leaderboard = append(leaderboard, lb)
	}
	rowsLB.Close()
	if leaderboard == nil {
		leaderboard = []LeaderboardItem{}
	}

	// --- CHARTS DATA GENERATION ---

	// 1. Weekly Class Progress (Last 7 Days)
	// Output: {labels: [Date1, ...], datasets: [{label: 'ClassA', data: [10, ...]}, ...]}

	// Generate Dates (Last 7 days)
	var chartDates []string
	dateMap := make(map[string]int) // Date -> Index
	for i := 6; i >= 0; i-- {
		d := time.Now().AddDate(0, 0, -i).Format("2006-01-02")
		chartDates = append(chartDates, d)
		dateMap[d] = 6 - i
	}

	// Query DB
	rowsChart1, _ := a.DB.Query(`
		SELECT c.name, a.date, COUNT(a.id)
		FROM attendance_logs a
		JOIN students s ON (a.student_id > 0 AND a.student_id = s.id) OR (a.rfid_uid != '' AND a.rfid_uid = s.rfid_uid)
		JOIN classes c ON s.class_id = c.id
		WHERE a.user_type = 'Siswa' 
		  AND (a.status = 'Datang' OR a.status = 'Terlambat')
		  AND a.date >= ?
		GROUP BY c.name, a.date
		ORDER BY c.name`, chartDates[0])

	classDataMap := make(map[string][]int)
	for rowsChart1.Next() {
		var cName, cDate string
		var cCount int
		rowsChart1.Scan(&cName, &cDate, &cCount)

		if _, ok := classDataMap[cName]; !ok {
			classDataMap[cName] = make([]int, 7)
		}
		if idx, ok := dateMap[cDate]; ok {
			classDataMap[cName][idx] = cCount
		}
	}
	rowsChart1.Close()

	datasets1 := []ChartDataset{}
	colors := []string{"#3b82f6", "#ef4444", "#10b981", "#f59e0b", "#8b5cf6", "#ec4899", "#6366f1"}
	cIdx := 0
	for cName, cCounts := range classDataMap {
		col := colors[cIdx%len(colors)]
		datasets1 = append(datasets1, ChartDataset{
			Label:       cName,
			Data:        cCounts,
			BorderColor: col,
			Fill:        false,
		})
		cIdx++
	}

	jsonChart1, _ := json.Marshal(ChartStruct{Labels: chartDates, Datasets: datasets1})

	// 2. Status Distribution (Weekly)
	// Query
	rowsChart2, _ := a.DB.Query(`
		SELECT status, COUNT(*)
		FROM attendance_logs
		WHERE user_type = 'Siswa'
		  AND date >= ?
		GROUP BY status`, chartDates[0])

	statusLabels := []string{}
	statusCounts := []int{}
	for rowsChart2.Next() {
		var sLabel string
		var sCount int
		rowsChart2.Scan(&sLabel, &sCount)
		statusLabels = append(statusLabels, sLabel)
		statusCounts = append(statusCounts, sCount)
	}
	rowsChart2.Close()

	jsonChart2, _ := json.Marshal(map[string]interface{}{
		"labels": statusLabels,
		"datasets": []map[string]interface{}{{
			"data":            statusCounts,
			"backgroundColor": []string{"#10b981", "#ef4444", "#3b82f6", "#f59e0b", "#6b7280"},
		}},
	})

	// 3. Average Arrival Time (Weekly)
	// SQLite Time calc - Include all present statuses (Datang, Hadir, Terlambat)
	rowsChart3, _ := a.DB.Query(`
		SELECT date, AVG(strftime('%H', timestamp) * 60 + strftime('%M', timestamp))
		FROM attendance_logs
		WHERE user_type = 'Siswa'
		  AND status IN ('Datang', 'Hadir', 'Terlambat')
		  AND date >= ?
		GROUP BY date
		ORDER BY date ASC`, chartDates[0])

	avgTimeData := make([]float64, 7)
	for rowsChart3.Next() {
		var tDate string
		var tAvg float64
		rowsChart3.Scan(&tDate, &tAvg)
		if idx, ok := dateMap[tDate]; ok {
			avgTimeData[idx] = tAvg
		}
	}
	rowsChart3.Close()

	jsonChart3, _ := json.Marshal(map[string]interface{}{
		"labels": chartDates,
		"datasets": []map[string]interface{}{{
			"label":           "Rata-rata Jam Kedatangan",
			"data":            avgTimeData,
			"borderColor":     "#8b5cf6",
			"backgroundColor": "rgba(139, 92, 246, 0.2)",
			"fill":            true,
			"tension":         0.4,
		}},
	})

	data := DashboardData{
		Username:             "Administrator",
		Schedules:            schedules,
		AudioFiles:           audios,
		Devices:              devices,
		Majors:               majors,
		Classes:              classes,
		Students:             students,
		StaffList:            staffList,
		Announcements:        announcements,
		AttendanceLogs:       logs,
		AttendanceSettings:   attSettings,
		PresentStudents:      presentList,
		AbsentStudents:       absentList,
		StaffAttendanceList:  staffAttendanceList,
		StaffAttendanceStats: staffStats,
		RunningTexts:         runningTexts,
		SignageMedia:         signageMedia,
		ChartWeeklyClass:     string(jsonChart1),
		ChartStatus:          string(jsonChart2),
		ChartArrival:         string(jsonChart3),
		Leaderboard:          leaderboard,
		AppVersion:           GetVersionString(),
		AppName:              AppName,
		BuildDate:            BuildDate,
		GitCommit:            GitCommit,
		FullVersion:          GetFullVersionString(),
		VersionInfo:          GetVersionInfo(),
	}
	data.Stats.TotalSchedules = len(schedules)
	data.Stats.NextBell = a.GetNextBell()
	data.Stats.OnlineDevices = onlineCount
	data.Stats.TotalDevices = len(devices)
	data.Stats.TotalStudents = len(students)
	data.Stats.TotalStaff = len(staffList)

	// Count active and inactive students
	activeCount := 0
	inactiveCount := 0
	for _, s := range students {
		if s.Status == "inactive" {
			inactiveCount++
		} else {
			activeCount++
		}
	}
	data.Stats.ActiveStudents = activeCount
	data.Stats.InactiveStudents = inactiveCount

	return data
}

func withContextAuth(c echo.Context, data DashboardData) DashboardData {
	if u, ok := c.Get("user").(string); ok && u != "" {
		data.Username = u
	}
	if r, ok := c.Get("role").(string); ok && r != "" {
		data.Role = r
	}
	return data
}

func (a *App) DashboardHandler(c echo.Context) error {
	data := withContextAuth(c, a.getDashboardData())
	data.PageTitle = "Dashboard"
	return c.Render(http.StatusOK, "dashboard.html", data)
}

func (a *App) ManualAttendanceHandler(c echo.Context) error {
	studentID := c.FormValue("student_id")
	status := c.FormValue("status") // Hadir, Terlambat, Sakit, Dispensasi, Alpha
	timeStr := c.FormValue("time")
	note := c.FormValue("note")
	letterStatus := c.FormValue("letter_status") // "with" or "without"

	// 1. Get Student Data
	var rfid, name string
	err := a.DB.QueryRow("SELECT rfid_uid, name FROM students WHERE id=?", studentID).Scan(&rfid, &name)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"message": "Siswa tidak ditemukan"})
	}

	// 2. Prepare timestamp
	now := time.Now()
	var timestamp string
	dateStr := now.Format("2006-01-02")

	// For Hadir/Terlambat: use provided time, else use current time
	if (status == "Hadir" || status == "Terlambat") && timeStr != "" {
		// Validate time format
		if _, err := time.Parse("15:04", timeStr); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Format jam tidak valid"})
		}
		timestamp = fmt.Sprintf("%s %s:00", dateStr, timeStr)
	} else {
		timestamp = now.Format("2006-01-02 15:04:05")
	}

	// 3. Build extended status for Sakit
	finalStatus := status
	if status == "Sakit" {
		if letterStatus == "with" {
			finalStatus = "Sakit (Dengan Surat)"
		} else if letterStatus == "without" {
			finalStatus = "Sakit (Tanpa Surat)"
		}
		// else: just "Sakit" if no radio selected
	}

	// 4. Insert Log with note field
	_, err = a.DB.Exec(`INSERT INTO attendance_logs 
		(student_id, rfid_uid, user_name, user_type, status, method, timestamp, date, note) 
		VALUES (?, ?, ?, 'Siswa', ?, 'MANUAL', ?, ?, ?)`,
		studentID, rfid, name, finalStatus, timestamp, dateStr, note)

	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
	}

	// --- NOTIFIKASI WA (Async) ---
	// Ambil Settings
	wa := getSettingsMap(a.DB, "onesender_api_url", "onesender_api_token", "wa_template_in", "wa_template_late", "wa_template_out", "wa_template_staff", "wa_image_link")

	// Determine Template based on Status
	var msgTemplate string
	if status == "Hadir" {
		msgTemplate = wa["wa_template_in"]
	}
	if status == "Terlambat" {
		msgTemplate = wa["wa_template_late"]
	}
	if msgTemplate == "" {
		msgTemplate = wa["wa_template_in"]
	}

	// Ambil Data HP Ortu & Grup Kelas
	var parentPhone, classGroup string
	a.DB.QueryRow(`
		SELECT s.parent_phone, c.wa_group_id 
		FROM students s 
		JOIN classes c ON s.class_id = c.id 
		WHERE s.rfid_uid=?`, rfid).Scan(&parentPhone, &classGroup)

	// Only send WA for Hadir/Terlambat status
	if status == "Hadir" || status == "Terlambat" {
		go func() {
			// Replace Template Variables
			msg := msgTemplate
			msg = strings.ReplaceAll(msg, "{name}", name)
			msg = strings.ReplaceAll(msg, "{time}", timeStr)
			msg = strings.ReplaceAll(msg, "{status}", status)

			// 1. Send to Parent
			if parentPhone != "" {
				a.SendOneSenderMessage(parentPhone, msg, wa["onesender_api_token"], wa["onesender_api_url"], "individual", wa["wa_image_link"])
			}
			// 2. Send to Class Group
			if classGroup != "" {
				a.SendOneSenderMessage(classGroup, msg, wa["onesender_api_token"], wa["onesender_api_url"], "group", wa["wa_image_link"])
			}
		}()
	}

	return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Absensi manual berhasil disimpan"})
}

// API for RFID Reader (IoT Device)
// Endpoint: /api/attendance/record?rfid=...
func (a *App) RecordAttendanceHandler(c echo.Context) error {
	rfid := c.QueryParam("rfid")
	studentIDParam := c.QueryParam("student_id")
	if rfid == "" && studentIDParam == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"message": "RFID kosong"})
	}

	// 1. Identify User
	var studentID int
	var name, userType, photo, identityNo, className string
	var photoNull, classNameNull sql.NullString
	var studentStatus string

	var err error
	if studentIDParam != "" {
		var rfidNull sql.NullString
		err = a.DB.QueryRow(`
			SELECT s.id, s.rfid_uid, s.name, s.photo, s.nis, c.name, s.status
			FROM students s 
			LEFT JOIN classes c ON s.class_id = c.id 
			WHERE s.id=?`, studentIDParam).Scan(&studentID, &rfidNull, &name, &photoNull, &identityNo, &classNameNull, &studentStatus)
		if err == nil {
			rfid = rfidNull.String
		}
	} else {
		// Try Student first by RFID
		err = a.DB.QueryRow(`
			SELECT s.id, s.name, s.photo, s.nis, c.name, s.status
			FROM students s 
			LEFT JOIN classes c ON s.class_id = c.id 
			WHERE s.rfid_uid=?`, rfid).Scan(&studentID, &name, &photoNull, &identityNo, &classNameNull, &studentStatus)
	}

	if err == nil {
		// Reject inactive students
		if studentStatus == "inactive" {
			return c.JSON(http.StatusForbidden, map[string]string{"message": "Akun tidak aktif. Hubungi admin.", "name": name})
		}
		userType = "Siswa"
		photo = photoNull.String
		className = classNameNull.String
	} else {
		// Try Staff
		err = a.DB.QueryRow("SELECT id, name, nip FROM staff WHERE rfid_uid=?", rfid).Scan(&studentID, &name, &identityNo)
		if err == nil {
			userType = "Staff"
			className = "" // Staff doesn't have class
		} else if studentIDParam == "" {
			// Fallback: QR cards for students without RFID encode their numeric student ID.
			if parsedID, convErr := strconv.Atoi(strings.TrimSpace(rfid)); convErr == nil && parsedID > 0 {
				var rfidNull sql.NullString
				err = a.DB.QueryRow(`
					SELECT s.id, s.rfid_uid, s.name, s.photo, s.nis, c.name, s.status
					FROM students s
					LEFT JOIN classes c ON s.class_id = c.id
					WHERE s.id=?`, parsedID).Scan(&studentID, &rfidNull, &name, &photoNull, &identityNo, &classNameNull, &studentStatus)
				if err == nil {
					if studentStatus == "inactive" {
						return c.JSON(http.StatusForbidden, map[string]string{"message": "Akun tidak aktif. Hubungi admin.", "name": name})
					}
					rfid = rfidNull.String
					userType = "Siswa"
					photo = photoNull.String
					className = classNameNull.String
				}
			}
		}
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Kartu tidak dikenali"})
		}
	}

	// 2. Determine Logic (Check-In / Check-Out) based on Time
	now := time.Now()
	timeStr := now.Format("15:04")
	dateStr := now.Format("2006-01-02")
	timestamp := now.Format("2006-01-02 15:04:05")

	// Get Settings
	var arrStart, arrEnd, depStart, depEnd string
	var waURL, waToken, waTemplateIn, waTemplateLate, waTemplateOut, waTemplateStaffIn, waTemplateStaffOut, waImage string // WA Settings

	rows, _ := a.DB.Query("SELECT setting_key, setting_value FROM attendance_settings")
	settings := make(map[string]string)
	for rows.Next() {
		var k, v string
		rows.Scan(&k, &v)
		settings[k] = v
	}
	rows.Close()

	arrStart, arrEnd = settings["arrival_start"], settings["arrival_end"]
	depStart, depEnd = settings["departure_start"], settings["departure_end"]
	waURL, waToken = settings["onesender_api_url"], settings["onesender_api_token"]
	waTemplateIn, waTemplateLate = settings["wa_template_in"], settings["wa_template_late"]
	waTemplateOut, waImage = settings["wa_template_out"], settings["wa_image_link"]
	waTemplateStaffIn, waTemplateStaffOut = settings["wa_template_staff_in"], settings["wa_template_staff_out"]

	status := "Unknown"

	if userType == "Staff" {
		// Staff Attendance: ONLY "Hadir" and "Pulang", flexible hours for teachers
		var checkInCount, checkOutCount int
		var lastTimestamp string
		rowsStaffLogs, _ := a.DB.Query(`
			SELECT status, timestamp 
			FROM attendance_logs 
			WHERE user_type = 'Staff' AND date = ? 
			  AND (staff_id = ? OR student_id = ? OR (rfid_uid = ? AND rfid_uid != '') OR user_name = ?)
			ORDER BY timestamp ASC`,
			dateStr, studentID, studentID, rfid, name)
		if rowsStaffLogs != nil {
			for rowsStaffLogs.Next() {
				var st, ts string
				rowsStaffLogs.Scan(&st, &ts)
				lastTimestamp = ts
				if st == "Pulang" {
					checkOutCount++
				} else {
					checkInCount++
				}
			}
			rowsStaffLogs.Close()
		}

		if checkOutCount > 0 {
			return c.JSON(http.StatusOK, map[string]string{"status": "duplicate", "message": "Sudah absen pulang hari ini", "name": name})
		} else if checkInCount > 0 {
			cleaned := strings.TrimSuffix(strings.Replace(lastTimestamp, "T", " ", 1), "Z")
			lastTime, errParse := time.ParseInLocation("2006-01-02 15:04:05", cleaned, time.Local)
			if errParse == nil && now.Sub(lastTime) >= 0 && now.Sub(lastTime) < 2*time.Minute {
				return c.JSON(http.StatusOK, map[string]string{"status": "duplicate", "message": "Baru saja absen Hadir", "name": name})
			}
			status = "Pulang"
		} else {
			status = "Hadir"
		}
	} else {
		if timeStr >= arrStart && timeStr <= arrEnd {
			status = "Datang"
			// Cek duplikasi hari ini
			var count int
			a.DB.QueryRow("SELECT COUNT(*) FROM attendance_logs WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid = ? AND rfid_uid != '')) AND date=? AND status='Datang'", studentID, rfid, dateStr).Scan(&count)
			if count > 0 {
				return c.JSON(http.StatusOK, map[string]string{"status": "duplicate", "message": "Sudah absen datang hari ini", "name": name})
			}
		} else if timeStr >= depStart && timeStr <= depEnd {
			status = "Pulang"
			var count int
			a.DB.QueryRow("SELECT COUNT(*) FROM attendance_logs WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid = ? AND rfid_uid != '')) AND date=? AND status='Pulang'", studentID, rfid, dateStr).Scan(&count)
			if count > 0 {
				return c.JSON(http.StatusOK, map[string]string{"status": "duplicate", "message": "Sudah absen pulang hari ini", "name": name})
			}
		} else {
			// Di luar jam (bisa dianggap Terlambat datang jika > arrEnd && < depStart)
			if timeStr > arrEnd && timeStr < depStart {
				status = "Terlambat"
				// Cek duplikat
				var count int
				a.DB.QueryRow("SELECT COUNT(*) FROM attendance_logs WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid = ? AND rfid_uid != '')) AND date=? AND (status='Datang' OR status='Terlambat')", studentID, rfid, dateStr).Scan(&count)
				if count > 0 {
					return c.JSON(http.StatusOK, map[string]string{"status": "duplicate", "message": "Sudah absen hari ini", "name": name})
				}
			} else {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": "Di luar jam absen", "name": name})
			}
		}
	}

	// 2b. Calculate Points for Students
	var pointsChange int
	var pointDescription string
	if userType == "Siswa" {
		switch status {
		case "Datang":
			// Base +20, bonus if before 06:30
			pointsChange = 20
			arrivalTime, _ := time.Parse("15:04", timeStr)
			bonusCutoff, _ := time.Parse("15:04", "06:30")
			if arrivalTime.Before(bonusCutoff) {
				minutesEarly := int(bonusCutoff.Sub(arrivalTime).Minutes())
				bonus := minutesEarly * 1 // 1 point per minute early
				pointsChange += bonus
				pointDescription = fmt.Sprintf("Hadir Tepat Waktu (+20) + Bonus Early (%d menit × 1 = +%d)", minutesEarly, bonus)
			} else {
				pointDescription = "Hadir Tepat Waktu (+20)"
			}
		case "Terlambat":
			pointsChange = -10
			pointDescription = "Terlambat (-10)"
		case "Pulang":
			// Check if early departure (before scheduled departure start)
			depStartTime, _ := time.Parse("15:04", depStart)
			arrDepTime, _ := time.Parse("15:04", timeStr)
			if depStart != "" && arrDepTime.Before(depStartTime) {
				pointsChange = -10
				pointDescription = "Pulang Cepat (-10)"
			} else {
				pointsChange = 0
				pointDescription = "Pulang Tepat Waktu (+0)"
			}
		}
	}

	// 3. Record Attendance
	var sID, stID interface{}
	if userType == "Staff" {
		if studentID > 0 {
			stID = studentID
		}
	} else if studentID > 0 {
		sID = studentID
	}
	_, err = a.DB.Exec("INSERT INTO attendance_logs (student_id, staff_id, rfid_uid, user_name, user_type, status, method, timestamp, date) VALUES (?, ?, ?, ?, ?, ?, 'RFID', ?, ?)",
		sID, stID, rfid, name, userType, status, timestamp, dateStr)

	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
	}

	// 3b. Record Point Transaction for Students
	if userType == "Siswa" && pointsChange != 0 && studentID > 0 {
		_, err = a.DB.Exec("INSERT INTO student_points (student_id, points_change, description, recorded_by) VALUES (?, ?, ?, ?)",
			studentID, pointsChange, pointDescription, "System-Auto")
		if err != nil {
			// Log error but don't fail the attendance
			log.Printf("Failed to record point: %v", err)
		}
	}

	// Send Broadcast (WA) Only for Students
	if userType == "Siswa" {
		go func() {
			// Determine Template based on Status
			msg := waTemplateIn
			if status == "Terlambat" {
				msg = waTemplateLate
			}
			if status == "Pulang" {
				msg = waTemplateOut
			}

			if msg == "" {
				msg = "Halo, {name} presensi {status} pada {time}."
			}

			// Ambil Data HP Ortu & Grup Kelas
			var parentPhone, classGroup string
			a.DB.QueryRow(`
				SELECT s.parent_phone, c.wa_group_id 
				FROM students s 
				JOIN classes c ON s.class_id = c.id 
				WHERE s.rfid_uid=?`, rfid).Scan(&parentPhone, &classGroup)

			// Format Date properly (e.g. "Senin, 02 Januari 2006")
			formattedDate := now.Format("02-01-2006") // Default fallback

			// Replace Template Variables
			msg = strings.ReplaceAll(msg, "{name}", name)
			msg = strings.ReplaceAll(msg, "{time}", timeStr)
			msg = strings.ReplaceAll(msg, "{status}", status)
			msg = strings.ReplaceAll(msg, "{date}", formattedDate)

			// 1. Send to Parent
			if parentPhone != "" {
				a.SendOneSenderMessage(parentPhone, msg, waToken, waURL, "individual", waImage)
			}
			// 2. Send to Class Group
			if classGroup != "" {
				a.SendOneSenderMessage(classGroup, msg, waToken, waURL, "group", waImage)
			}
		}()
	} else if userType == "Staff" {
		// Staff Broadcast
		go func() {
			var msg string
			// Select template based on status
			if status == "Pulang" {
				msg = waTemplateStaffOut
			} else {
				msg = waTemplateStaffIn
			}

			// Fallback if empty
			if msg == "" && status == "Pulang" {
				msg = "✅ KONFIRMASI KEPULANGAN GURU/STAF\n\nYth. Bapak/Ibu {teacher_name},\n\nPresensi {type} Anda pada hari {date} telah berhasil dicatat sistem.\n\n🕒 Pukul: {time} WIB\n\nTerima kasih atas dedikasi hari ini. Selamat beristirahat.\n\n— Sistem Presensi Sekolah —"
			} else if msg == "" {
				msg = "✅ KONFIRMASI KEDATANGAN GURU/STAF\n\nYth. Bapak/Ibu {teacher_name},\n\nPresensi {type} Anda pada hari {date} telah berhasil dicatat sistem.\n\n🕒 Pukul: {time} WIB\n\nSelamat bertugas dan semoga hari Anda menyenangkan!\n\n— Sistem Presensi Sekolah —"
			}

			// Replacements
			msg = strings.ReplaceAll(msg, "{teacher_name}", name)
			msg = strings.ReplaceAll(msg, "{name}", name) // Fallback support
			msg = strings.ReplaceAll(msg, "{type}", status)
			msg = strings.ReplaceAll(msg, "{status}", status) // Fallback support
			msg = strings.ReplaceAll(msg, "{time}", timeStr)
			msg = strings.ReplaceAll(msg, "{date}", DateToIndo(now))

			// Get Staff Phone
			var staffPhone string
			a.DB.QueryRow("SELECT phone FROM staff WHERE rfid_uid=?", rfid).Scan(&staffPhone)

			if staffPhone != "" {
				a.SendOneSenderMessage(staffPhone, msg, waToken, waURL, "individual", waImage)
			}
		}()
	}

	// Return response with points info
	response := map[string]interface{}{
		"status":      "success",
		"message":     "Absen " + status + " Berhasil",
		"name":        name,
		"type":        userType,
		"time":        timeStr,
		"photo":       photo,
		"identity_no": identityNo, // NIS or NIP
		"class_name":  className,  // Class name for students
	}

	// Add points info for students
	if userType == "Siswa" && pointsChange != 0 {
		response["points"] = pointsChange
		response["point_description"] = pointDescription
	}

	return c.JSON(http.StatusOK, response)
}

// API for Face Recognition Attendance
// Endpoint: /api/attendance/verify-face
func (a *App) VerifyFaceAttendanceHandler(c echo.Context) error {
	type VerifyRequest struct {
		StudentID   interface{} `json:"student_id"`
		StaffID     interface{} `json:"staff_id"`
		UserType    string      `json:"user_type"`
		Distance    float64     `json:"distance"`
		ImageBase64 string      `json:"image_base64"`
	}

	var req VerifyRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
	}

	var staffID int
	switch v := req.StaffID.(type) {
	case float64:
		staffID = int(v)
	case int:
		staffID = v
	case string:
		staffID, _ = strconv.Atoi(v)
	}
	if staffID <= 0 {
		staffID, _ = strconv.Atoi(c.FormValue("staff_id"))
		if staffID <= 0 {
			staffID, _ = strconv.Atoi(c.QueryParam("staff_id"))
		}
	}

	userType := req.UserType
	if userType == "" {
		userType = c.FormValue("user_type")
		if userType == "" {
			userType = c.QueryParam("user_type")
		}
	}

	// Strict Server-side Safety Threshold: Reject distance > 0.44 to prevent false matches
	if req.Distance > 0.44 {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"message": "Tingkat kecocokan wajah belum memenuhi syarat akurasi presensi",
		})
	}

	// -------------------------------------------------------------
	// STAFF FACE RECOGNITION BRANCH
	// -------------------------------------------------------------
	if userType == "Staff" || staffID > 0 {
		if staffID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Valid staff_id required"})
		}

		// 1. Get Staff Data
		var name, nip, phone, role, gender string
		var rfidNull sql.NullString
		err := a.DB.QueryRow(`
			SELECT name, nip, COALESCE(phone, ''), role, rfid_uid, COALESCE(gender, 'L')
			FROM staff
			WHERE id = ?`, staffID).Scan(&name, &nip, &phone, &role, &rfidNull, &gender)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Guru/Staff tidak ditemukan"})
		}
		rfid := rfidNull.String
		honorific := handler.DetermineStaffHonorific(gender, name)

		now := time.Now()
		timeStr := now.Format("15:04")
		dateStr := now.Format("2006-01-02")
		timestamp := now.Format("2006-01-02 15:04:05")

		// 2. Query today's logs for this staff
		// Note: Staff attendances are strictly "Hadir" (Check-In) and "Pulang" (Check-Out)
		// because teacher schedules vary throughout the day.
		var checkInCount, checkOutCount int
		var lastTimestamp string
		rowsStaffLogs, err := a.DB.Query(`
			SELECT status, timestamp 
			FROM attendance_logs
			WHERE user_type = 'Staff' AND date = ?
			  AND (staff_id = ? OR student_id = ? OR (rfid_uid = ? AND rfid_uid != '') OR user_name = ?)
			ORDER BY timestamp ASC`,
			dateStr, staffID, staffID, rfid, name)
		if err == nil {
			for rowsStaffLogs.Next() {
				var st, ts string
				rowsStaffLogs.Scan(&st, &ts)
				lastTimestamp = ts
				if st == "Pulang" {
					checkOutCount++
				} else {
					checkInCount++
				}
			}
			rowsStaffLogs.Close()
		}

		// 3. Determine status & responses
		var status, speechMessage string

		if checkOutCount > 0 {
			// Already completed check-in and check-out today
			return c.JSON(http.StatusOK, map[string]interface{}{
				"status":            "duplicate",
				"attendance_status": "Pulang",
				"user_type":         "Staff",
				"staff_id":          staffID,
				"name":              name,
				"nip":               nip,
				"role":              role,
				"gender":            gender,
				"honorific":         honorific,
				"message":           fmt.Sprintf("%s %s sudah presensi pulang hari ini", honorific, name),
				"speech_message":    fmt.Sprintf("%s %s sudah presensi pulang hari ini", honorific, name),
				"time":              timeStr,
			})
		} else if checkInCount > 0 {
			// Already checked in. Check cooldown between Hadir and Pulang (jeda 2 menit untuk mencegah double tap tak sengaja)
			cleaned := strings.TrimSuffix(strings.Replace(lastTimestamp, "T", " ", 1), "Z")
			var lastTime time.Time
			var errParse error
			for _, f := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02T15:04:05", time.RFC3339} {
				lastTime, errParse = time.ParseInLocation(f, cleaned, time.Local)
				if errParse == nil {
					break
				}
			}
			if errParse == nil {
				diff := now.Sub(lastTime)
				if diff >= 0 && diff < 2*time.Minute {
					return c.JSON(http.StatusOK, map[string]interface{}{
						"status":            "duplicate",
						"attendance_status": "Hadir",
						"user_type":         "Staff",
						"staff_id":          staffID,
						"name":              name,
						"nip":               nip,
						"role":              role,
						"gender":            gender,
						"honorific":         honorific,
						"message":           fmt.Sprintf("%s %s baru saja presensi Hadir", honorific, name),
						"speech_message":    fmt.Sprintf("%s %s sudah presensi Hadir tadi", honorific, name),
						"time":              timeStr,
					})
				}
			}
			status = "Pulang"
			speechMessage = fmt.Sprintf("Terima kasih %s %s", honorific, name)
		} else {
			// First scan of the day -> Hadir
			status = "Hadir"
			speechMessage = fmt.Sprintf("Selamat Datang %s %s", honorific, name)
		}

		// 4. Record Attendance Log for Staff (strict staff_id)
		_, err = a.DB.Exec(`
			INSERT INTO attendance_logs (staff_id, rfid_uid, user_name, user_type, status, method, timestamp, date)
			VALUES (?, ?, ?, 'Staff', ?, 'FACE', ?, ?)`,
			staffID, rfid, name, status, timestamp, dateStr)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mencatat presensi: " + err.Error()})
		}

		// 5. WA Notification (Async)
		settings := getAllSettings(a.DB)
		go func() {
			waURL := settings["onesender_api_url"]
			waToken := settings["onesender_api_token"]
			waTemplateStaff := settings["wa_template_staff"]
			if status == "Hadir" && settings["wa_template_staff_in"] != "" {
				waTemplateStaff = settings["wa_template_staff_in"]
			} else if status == "Pulang" && settings["wa_template_staff_out"] != "" {
				waTemplateStaff = settings["wa_template_staff_out"]
			}
			waImage := settings["wa_image_link"]
			if waTemplateStaff == "" {
				waTemplateStaff = "Halo {honorific} {name}, presensi {status} Anda tercatat pada {time}."
			}
			msg := strings.ReplaceAll(waTemplateStaff, "{honorific}", honorific)
			msg = strings.ReplaceAll(msg, "{name}", name)
			msg = strings.ReplaceAll(msg, "{status}", status)
			msg = strings.ReplaceAll(msg, "{time}", timeStr)

			if phone != "" {
				a.SendOneSenderMessage(phone, msg, waToken, waURL, "individual", waImage)
			}
		}()

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":            "matched",
			"attendance_status": status,
			"user_type":         "Staff",
			"staff_id":          staffID,
			"name":              name,
			"nip":               nip,
			"role":              role,
			"gender":            gender,
			"honorific":         honorific,
			"speech_message":    speechMessage,
			"message":           "Presensi " + status + " Berhasil",
			"time":              timeStr,
		})
	}

	// -------------------------------------------------------------
	// STUDENT FACE RECOGNITION BRANCH
	// -------------------------------------------------------------
	var studentID int
	switch v := req.StudentID.(type) {
	case float64:
		studentID = int(v)
	case int:
		studentID = v
	case string:
		studentID, _ = strconv.Atoi(v)
	}

	if studentID <= 0 {
		studentID, _ = strconv.Atoi(c.FormValue("student_id"))
		if studentID <= 0 {
			studentID, _ = strconv.Atoi(c.QueryParam("student_id"))
		}
	}

	if studentID <= 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"message": "Valid student_id required"})
	}

	// 1. Get Student Data
	var name, className, rfid, photo string
	var photoNull, rfidNull, classNull sql.NullString
	err := a.DB.QueryRow(`
		SELECT s.name, COALESCE(c.name, ''), s.rfid_uid, s.photo
		FROM students s
		LEFT JOIN classes c ON s.class_id = c.id
		WHERE s.id = ?`, studentID).Scan(&name, &classNull, &rfidNull, &photoNull)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"message": "Siswa tidak ditemukan"})
	}
	className = classNull.String
	rfid = rfidNull.String
	photo = photoNull.String

	// 2. Fetch Settings for Attendance Window
	settings := getAllSettings(a.DB)
	arrStart := settings["arrival_start"]
	if arrStart == "" {
		arrStart = "06:00"
	}
	arrEnd := settings["arrival_end"]
	if arrEnd == "" {
		arrEnd = "07:15"
	}
	depStart := settings["departure_start"]
	if depStart == "" {
		depStart = "15:00"
	}
	depEnd := settings["departure_end"]
	if depEnd == "" {
		depEnd = "18:00"
	}

	now := time.Now()
	timeStr := now.Format("15:04")
	dateStr := now.Format("2006-01-02")
	timestamp := now.Format("2006-01-02 15:04:05")

	// 3. Determine Check-In vs Check-Out & Duplicate Control based on Schedule Windows
	var status string
	var pointsChange int
	var pointDescription string

	// Check if already checked in today (Datang or Terlambat)
	var checkInCount int
	a.DB.QueryRow(`
		SELECT COUNT(*) FROM attendance_logs
		WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid = ? AND rfid_uid != ''))
		  AND date = ? AND (status = 'Datang' OR status = 'Terlambat')`,
		studentID, rfid, dateStr).Scan(&checkInCount)

	// Check if already checked out today
	var checkOutCount int
	a.DB.QueryRow(`
		SELECT COUNT(*) FROM attendance_logs
		WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid = ? AND rfid_uid != ''))
		  AND date = ? AND status = 'Pulang'`,
		studentID, rfid, dateStr).Scan(&checkOutCount)

	// A. Jam Datang Normal (misal 06:00 - 07:15)
	if timeStr >= arrStart && timeStr <= arrEnd {
		if checkInCount > 0 {
			return c.JSON(http.StatusOK, map[string]interface{}{
				"status":            "duplicate",
				"attendance_status": "Datang",
				"user_type":         "Siswa",
				"message":           "Sudah absen datang hari ini",
				"student_id":        studentID,
				"name":              name,
				"class_name":        className,
				"photo":             photo,
				"time":              timeStr,
			})
		}
		status = "Datang"
		pointsChange = 20
		arrivalTime, _ := time.Parse("15:04", timeStr)
		bonusCutoff, _ := time.Parse("15:04", "06:30")
		if arrivalTime.Before(bonusCutoff) {
			minutesEarly := int(bonusCutoff.Sub(arrivalTime).Minutes())
			bonus := minutesEarly * 1
			pointsChange += bonus
			pointDescription = fmt.Sprintf("Hadir Wajah Tepat Waktu (+20) + Bonus Early (%d menit × 1 = +%d)", minutesEarly, bonus)
		} else {
			pointDescription = "Hadir Wajah Tepat Waktu (+20)"
		}

		// B. Jam Terlambat (misal 07:16 s/d sebelum jam pulang)
	} else if timeStr > arrEnd && timeStr < depStart {
		if checkInCount > 0 {
			// Sudah absen datang, sekarang belum masuk jam pulang!
			return c.JSON(http.StatusOK, map[string]interface{}{
				"status":            "not_time",
				"attendance_status": "Belum Pulang",
				"user_type":         "Siswa",
				"message":           "Presensi Pulang belum tersedia",
				"student_id":        studentID,
				"name":              name,
				"class_name":        className,
				"photo":             photo,
				"time":              timeStr,
			})
		}
		// Belum pernah absen hari ini -> Siswa hadir terlambat
		status = "Terlambat"
		pointsChange = -10
		pointDescription = "Terlambat Wajah (-10)"

		// C. Jam Pulang (misal 15:00/15:30 s/d 18:00)
	} else if timeStr >= depStart && (depEnd == "" || timeStr <= depEnd) {
		if checkOutCount > 0 {
			return c.JSON(http.StatusOK, map[string]interface{}{
				"status":            "duplicate",
				"attendance_status": "Pulang",
				"user_type":         "Siswa",
				"message":           "Sudah absen pulang hari ini",
				"student_id":        studentID,
				"name":              name,
				"class_name":        className,
				"photo":             photo,
				"time":              timeStr,
			})
		}
		status = "Pulang"
		pointsChange = 0
		pointDescription = "Pulang Tepat Waktu (+0)"

		// D. Di luar jam operasional (misal sebelum 06:00 pagi atau tengah malam lewat 18:00)
	} else {
		if checkInCount > 0 && checkOutCount > 0 {
			return c.JSON(http.StatusOK, map[string]interface{}{
				"status":            "duplicate",
				"attendance_status": "Selesai",
				"user_type":         "Siswa",
				"message":           "Sudah menyelesaikan presensi hari ini",
				"student_id":        studentID,
				"name":              name,
				"class_name":        className,
				"photo":             photo,
				"time":              timeStr,
			})
		} else if checkInCount > 0 {
			return c.JSON(http.StatusOK, map[string]interface{}{
				"status":            "not_time",
				"attendance_status": "Di Luar Jam",
				"user_type":         "Siswa",
				"message":           "Presensi Pulang belum tersedia",
				"student_id":        studentID,
				"name":              name,
				"class_name":        className,
				"photo":             photo,
				"time":              timeStr,
			})
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":            "out_of_hours",
			"attendance_status": "Di Luar Jam",
			"user_type":         "Siswa",
			"message":           "Di luar jam operasional presensi",
			"student_id":        studentID,
			"name":              name,
			"class_name":        className,
			"photo":             photo,
			"time":              timeStr,
		})
	}

	// 4. Record Attendance Log
	var sID interface{} = studentID
	_, err = a.DB.Exec(`
		INSERT INTO attendance_logs (student_id, rfid_uid, user_name, user_type, status, method, timestamp, date)
		VALUES (?, ?, ?, 'Siswa', ?, 'FACE', ?, ?)`,
		sID, rfid, name, status, timestamp, dateStr)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mencatat presensi: " + err.Error()})
	}

	// 5. Record Student Points
	if pointsChange != 0 {
		_, _ = a.DB.Exec(`
			INSERT INTO student_points (student_id, points_change, description, recorded_by)
			VALUES (?, ?, ?, 'Terminal-Face')`,
			studentID, pointsChange, pointDescription)
	}

	// 6. Send WA Notification (Async)
	go func() {
		waURL := settings["onesender_api_url"]
		waToken := settings["onesender_api_token"]
		waTemplateIn := settings["wa_template_in"]
		waTemplateLate := settings["wa_template_late"]
		waTemplateOut := settings["wa_template_out"]
		waImage := settings["wa_image_link"]

		msg := waTemplateIn
		if status == "Terlambat" {
			msg = waTemplateLate
		} else if status == "Pulang" {
			msg = waTemplateOut
		}

		if msg == "" {
			msg = "Halo, {name} presensi {status} pada {time}."
		}
		msg = strings.ReplaceAll(msg, "{name}", name)
		msg = strings.ReplaceAll(msg, "{time}", timeStr)
		msg = strings.ReplaceAll(msg, "{status}", status)

		var parentPhone, classGroup string
		_ = a.DB.QueryRow(`
			SELECT s.parent_phone, COALESCE(c.wa_group_id, '')
			FROM students s
			LEFT JOIN classes c ON s.class_id = c.id
			WHERE s.id = ?`, studentID).Scan(&parentPhone, &classGroup)

		if parentPhone != "" {
			a.SendOneSenderMessage(parentPhone, msg, waToken, waURL, "individual", waImage)
		}
		if classGroup != "" {
			a.SendOneSenderMessage(classGroup, msg, waToken, waURL, "group", waImage)
		}
	}()

	welcomeMsg := "Selamat Datang, " + name
	if status == "Pulang" {
		welcomeMsg = "Terima kasih " + name + ", hati-hati di jalan"
	} else if status == "Terlambat" {
		welcomeMsg = "Selamat Datang, " + name + " (Presensi Terlambat)"
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"status":            "matched",
		"attendance_status": status,
		"user_type":         "Siswa",
		"student_id":        studentID,
		"name":              name,
		"class_name":        className,
		"message":           welcomeMsg,
		"photo":             photo,
		"time":              timeStr,
	})
}

// API for Today's Statistics (for Kiosk Display)
// Endpoint: /api/attendance/today-stats
func (a *App) TodayStatsHandler(c echo.Context) error {
	dateStr := time.Now().Format("2006-01-02")

	// Count students (only active ones are tracked for attendance)
	var totalStudents, presentStudents, lateStudents int
	a.DB.QueryRow("SELECT COUNT(*) FROM students WHERE status='active'").Scan(&totalStudents)
	a.DB.QueryRow("SELECT COUNT(DISTINCT CASE WHEN student_id > 0 THEN student_id ELSE rfid_uid END) FROM attendance_logs WHERE date=? AND user_type='Siswa' AND status='Datang'", dateStr).Scan(&presentStudents)
	a.DB.QueryRow("SELECT COUNT(DISTINCT CASE WHEN student_id > 0 THEN student_id ELSE rfid_uid END) FROM attendance_logs WHERE date=? AND user_type='Siswa' AND status='Terlambat'", dateStr).Scan(&lateStudents)

	// Count staff (including FACE scans with empty rfid_uid and manual entries)
	var totalStaff, presentStaff int
	a.DB.QueryRow("SELECT COUNT(*) FROM staff").Scan(&totalStaff)
	a.DB.QueryRow(`
		SELECT COUNT(DISTINCT CASE 
			WHEN student_id > 0 THEN student_id 
			WHEN rfid_uid != '' THEN rfid_uid 
			ELSE user_name 
		END) 
		FROM attendance_logs 
		WHERE date=? AND user_type='Staff' AND (status='Datang' OR status='Hadir' OR status='Pulang' OR status='Terlambat')`, dateStr).Scan(&presentStaff)

	// Calculate percentage
	var attendancePercentage float64
	if totalStudents > 0 {
		attendancePercentage = float64(presentStudents+lateStudents) / float64(totalStudents) * 100
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"total_students":        totalStudents,
		"present_students":      presentStudents,
		"late_students":         lateStudents,
		"total_staff":           totalStaff,
		"present_staff":         presentStaff,
		"attendance_percentage": attendancePercentage,
		"date":                  dateStr,
	})
}

// API for Recent Attendance Logs (for Kiosk Display)
// Endpoint: /api/attendance/recent-logs
func (a *App) RecentLogsHandler(c echo.Context) error {
	limit := 10 // Last 10 logs

	rows, err := a.DB.Query(`
		SELECT al.user_name, al.user_type, al.status, COALESCE(al.method, 'RFID'), al.timestamp, s.photo
		FROM attendance_logs al
		LEFT JOIN students s ON (al.student_id > 0 AND al.student_id = s.id) OR (al.rfid_uid != '' AND al.rfid_uid = s.rfid_uid)
		ORDER BY al.timestamp DESC
		LIMIT ?`, limit)

	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	defer rows.Close()

	var logs []map[string]interface{}
	for rows.Next() {
		var name, userType, status, method, timestamp string
		var photoNull sql.NullString
		rows.Scan(&name, &userType, &status, &method, &timestamp, &photoNull)

		// Parse timestamp to get time only
		timeOnly := "00:00"
		if len(timestamp) >= 16 {
			timeOnly = timestamp[11:16]
		}

		logs = append(logs, map[string]interface{}{
			"name":      name,
			"user_name": name,
			"type":      userType,
			"status":    status,
			"method":    method,
			"time":      timeOnly,
			"timestamp": timestamp,
			"photo":     photoNull.String,
		})
	}

	return c.JSON(http.StatusOK, logs)
}

func (a *App) SyncHandler(c echo.Context) error {
	// 1. Get regular schedules
	rows, err := a.DB.Query("SELECT time, label, audio_file FROM schedules ORDER BY time ASC")
	if err != nil {
		log.Printf("Error querying schedules: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "could not query schedules"})
	}
	defer rows.Close()

	var schedules []map[string]string
	for rows.Next() {
		var t, l, af string
		rows.Scan(&t, &l, &af)
		schedules = append(schedules, map[string]string{
			"time":      t,
			"label":     l,
			"audio":     af,
			"audio_url": "/assets/audio/" + af,
		})
	}

	// 2. Check for an active announcement
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.activeAnnouncment != nil {
		// Prepend the announcement to the schedule list
		announcementSchedule := map[string]string{
			"time":      time.Now().Format("15:04"), // Play now
			"label":     a.activeAnnouncment.Title,
			"audio":     a.activeAnnouncment.AudioFile,
			"audio_url": "/assets/announcement-audio/" + a.activeAnnouncment.AudioFile,
			"type":      "announcement", // Differentiate from regular bell
		}
		// Add to the beginning of the slice
		schedules = append([]map[string]string{announcementSchedule}, schedules...)

		// Mark as played in DB and clear from active state
		// Do this in a goroutine to not block the response
		go func(annID int) {
			a.DB.Exec("UPDATE announcements SET status='played', played_at=? WHERE id=?", time.Now(), annID)
		}(a.activeAnnouncment.ID)

		// Clear the active announcement so it only plays once per sync
		a.activeAnnouncment = nil
	}

	return c.JSON(http.StatusOK, schedules)
}

func (a *App) PublicLeaderboardHandler(c echo.Context) error {
	rows, err := a.DB.Query(`
		SELECT s.id, s.name, COALESCE(c.name, '-') as class_name, COALESCE(SUM(sp.points_change), 0) as total_points
		FROM students s
		LEFT JOIN classes c ON s.class_id = c.id
		LEFT JOIN student_points sp ON s.id = sp.student_id
		WHERE s.status = 'active'
		GROUP BY s.id
		ORDER BY total_points DESC
		LIMIT 20
	`)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	defer rows.Close()

	type LeaderboardEntry struct {
		ID        int    `json:"id"`
		Name      string `json:"name"`
		ClassName string `json:"class_name"`
		Points    int    `json:"points"`
	}

	var entries []LeaderboardEntry
	for rows.Next() {
		var e LeaderboardEntry
		var className sql.NullString
		if err := rows.Scan(&e.ID, &e.Name, &className, &e.Points); err != nil {
			continue
		}
		e.ClassName = className.String
		entries = append(entries, e)
	}

	if entries == nil {
		entries = []LeaderboardEntry{}
	}

	return c.JSON(http.StatusOK, entries)
}

func (a *App) SchedulesPageHandler(c echo.Context) error {
	data := withContextAuth(c, a.getDashboardData())
	data.PageTitle = "Jadwal Bel"
	return c.Render(http.StatusOK, "schedules.html", data)
}

func (a *App) AudioPageHandler(c echo.Context) error {
	data := withContextAuth(c, a.getDashboardData())
	data.PageTitle = "Audio Library"
	return c.Render(http.StatusOK, "audio.html", data)
}

func (a *App) AttendancePageHandler(c echo.Context) error {
	data := withContextAuth(c, a.getDashboardData())
	data.PageTitle = "Presensi Siswa"
	return c.Render(http.StatusOK, "attendance.html", data)
}

func (a *App) AcademicsPageHandler(c echo.Context) error {
	data := withContextAuth(c, a.getDashboardData())
	data.PageTitle = "Master Akademik"
	return c.Render(http.StatusOK, "academics.html", data)
}

func (a *App) PointsPageHandler(c echo.Context) error {
	data := withContextAuth(c, a.getDashboardData())
	data.PageTitle = "Poin & Karakter"
	return c.Render(http.StatusOK, "points.html", data)
}

func (a *App) SettingsPageHandler(c echo.Context) error {
	data := withContextAuth(c, a.getDashboardData())
	data.PageTitle = "Pengaturan Sistem"
	return c.Render(http.StatusOK, "settings.html", data)
}

func (a *App) ReportsPageHandler(c echo.Context) error {
	data := withContextAuth(c, a.getDashboardData())
	data.PageTitle = "Laporan"
	return c.Render(http.StatusOK, "reports.html", data)
}

// --- ANNOUNCEMENT SCHEDULER ---
func (a *App) StartAnnouncementScheduler() {
	log.Println("📢 Starting Announcement Scheduler...")
	ticker := time.NewTicker(30 * time.Second) // Check every 30 seconds for more responsiveness

	go func() {
		for {
			<-ticker.C
			a.checkForPendingAnnouncements()
		}
	}()
}

func (a *App) checkForPendingAnnouncements() {
	a.mu.Lock()
	// If an announcement is already active, wait for it to be cleared by the sync handler
	if a.activeAnnouncment != nil {
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()

	now := time.Now()
	// Check for announcements scheduled in the past minute that are still pending
	rows, err := a.DB.Query("SELECT id, title, message, audio_file, scheduled_at, status FROM announcements WHERE status = 'pending' AND scheduled_at <= ?", now)
	if err != nil {
		log.Printf("Error checking for announcements: %v", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var ann Announcement
		var scheduledAt sql.NullTime
		rows.Scan(&ann.ID, &ann.Title, &ann.Message, &ann.AudioFile, &scheduledAt, &ann.Status)
		ann.ScheduledAt = scheduledAt

		log.Printf("Found pending announcement: %s (ID: %d)", ann.Title, ann.ID)

		// Set as active announcement
		a.mu.Lock()
		a.activeAnnouncment = &ann
		a.mu.Unlock()

		// Update status to 'playing' to prevent it from being picked up again
		a.DB.Exec("UPDATE announcements SET status='playing' WHERE id=?", ann.ID)

		// We only play one announcement at a time. Break after the first one.
		// The next tick will pick up others if they were scheduled for the same minute.
		break
	}
}

// --- BIRTHDAY GREETING SCHEDULER ---
func (a *App) StartBirthdayScheduler() {
	log.Println("🎂 Starting Birthday Scheduler...")
	ticker := time.NewTicker(1 * time.Minute) // Check every minute
	var lastRunDate string

	go func() {
		for t := range ticker.C {
			var enabled string
			err := a.DB.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key='birthday_enabled'").Scan(&enabled)
			if err != nil || enabled != "true" {
				continue
			}

			var birthdayTime string
			a.DB.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key='birthday_time'").Scan(&birthdayTime)
			if birthdayTime == "" {
				birthdayTime = "08:00"
			}

			currentTime := t.Format("15:04")
			today := t.Format("2006-01-02")
			if currentTime == birthdayTime && lastRunDate != today {
				lastRunDate = today
				a.checkBirthdayGreetings()
			}
		}
	}()
}

func (a *App) checkBirthdayGreetings() {
	// Get today's date in MM-DD format
	today := time.Now().Format("01-02")

	// Query students with birthday today
	rows, err := a.DB.Query(`
		SELECT s.id, s.name, s.parent_phone, s.photo, c.name as class_name
		FROM students s
		LEFT JOIN classes c ON s.class_id = c.id
		WHERE s.birthday IS NOT NULL AND s.birthday != '' AND substr(s.birthday, 6, 5) = ?`, today)
	if err != nil {
		log.Printf("Error checking birthdays: %v", err)
		return
	}
	defer rows.Close()

	// Get settings
	var template, imageURL, waToken, waURL string
	a.DB.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key='wa_template_birthday'").Scan(&template)
	a.DB.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key='wa_image_birthday'").Scan(&imageURL)
	a.DB.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key='onesender_api_token'").Scan(&waToken)
	a.DB.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key='onesender_api_url'").Scan(&waURL)

	if waToken == "" || waURL == "" {
		log.Println("WhatsApp not configured for birthday greetings")
		return
	}

	count := 0
	for rows.Next() {
		var id int
		var name, parentPhone, className string
		var photoNull, classNameNull sql.NullString

		rows.Scan(&id, &name, &parentPhone, &photoNull, &classNameNull)
		if photoNull.Valid {
			// Photo available if needed for future enhancement
		}
		if classNameNull.Valid {
			className = classNameNull.String
		}

		if parentPhone == "" {
			continue
		}

		// Replace template variables
		msg := template
		msg = strings.ReplaceAll(msg, "{name}", name)
		msg = strings.ReplaceAll(msg, "{class}", className)
		msg = strings.ReplaceAll(msg, "{date}", time.Now().Format("02 January 2006"))

		// Send WhatsApp message with image
		go func(phone, message, imgURL string) {
			a.SendOneSenderMessage(phone, message, waToken, waURL, "individual", imgURL)
		}(parentPhone, msg, imageURL)

		count++
		log.Printf("🎂 Sending birthday greeting to %s (%s)", name, parentPhone)
	}

	if count > 0 {
		log.Printf("🎂 Sent %d birthday greetings", count)
	}
}

// --- ALPHA TRACKING SCHEDULER ---
func (a *App) StartAlphaTrackerScheduler() {
	log.Println("📋 Starting Alpha Tracker Scheduler...")
	ticker := time.NewTicker(1 * time.Minute)
	var lastRunDate string

	go func() {
		for t := range ticker.C {
			today := t.Format("2006-01-02")
			// Run at 15:00 (3 PM) daily
			if t.Hour() == 15 && t.Minute() == 0 && lastRunDate != today {
				lastRunDate = today
				a.markAlphaStudents()
			}
		}
	}()
}

func (a *App) markAlphaStudents() {
	now := time.Now()
	isWorking, _ := handler.IsWorkingDay(a.DB, now)
	if !isWorking {
		log.Println("📋 Alpha tracking skipped: today is not an active school working day / holiday")
		return
	}
	today := now.Format("2006-01-02")

	// Get all active students
	rows, err := a.DB.Query(`
		SELECT s.id, s.name, s.rfid_uid, c.name, s.parent_phone
		FROM students s
		LEFT JOIN classes c ON s.class_id = c.id
		WHERE s.status = 'active'
	`)
	if err != nil {
		log.Printf("Alpha tracking error: %v", err)
		return
	}
	defer rows.Close()

	type studentInfo struct {
		ID          int
		Name        string
		RFID        string
		ClassName   string
		ParentPhone string
	}

	var students []studentInfo
	for rows.Next() {
		var s studentInfo
		var className, parentPhone sql.NullString
		rows.Scan(&s.ID, &s.Name, &s.RFID, &className, &parentPhone)
		s.ClassName = className.String
		s.ParentPhone = parentPhone.String
		students = append(students, s)
	}

	alphaCount := 0
	for _, s := range students {
		// Check if student has any attendance today
		var count int
		a.DB.QueryRow(`
			SELECT COUNT(*) FROM attendance_logs
			WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid = ? AND rfid_uid != '')) AND date = ? AND user_type = 'Siswa'
		`, s.ID, s.RFID, today).Scan(&count)

		if count == 0 {
			// Mark as Alpha
			_, err = a.DB.Exec(`
				INSERT INTO attendance_logs (student_id, rfid_uid, user_name, user_type, status, method, timestamp, date)
				VALUES (?, ?, ?, 'Siswa', 'Alpha', 'System-Auto', ?, ?)
			`, s.ID, s.RFID, s.Name, time.Now().Format("2006-01-02 15:00:00"), today)
			if err != nil {
				log.Printf("Failed to mark alpha for %s: %v", s.Name, err)
				continue
			}

			// Add -20 points
			_, err = a.DB.Exec(`
				INSERT INTO student_points (student_id, points_change, description, recorded_by)
				VALUES (?, -20, 'Alpha/Tidak Hadir (-20)', 'System-Auto')
			`, s.ID)
			if err != nil {
				log.Printf("Failed to add alpha points for %s: %v", s.Name, err)
			}

			alphaCount++
			log.Printf("📋 Marked as Alpha: %s (%s)", s.Name, s.ClassName)
		}
	}

	if alphaCount > 0 {
		log.Printf("📋 Alpha tracking complete: %d students marked as Alpha", alphaCount)
	}
}

// --- MAIN ---

func main() {
	// Load config from disk (config.yaml), falling back to config.example.yaml or defaults
	if err := config.Load(); err != nil {
		log.Fatalf("Failed to initialize config: %v", err)
	}

	// Initialize structured logging (slog -> stdout + logs/app.log) before
	// any component starts, so DB connection and startup errors are persisted.
	if err := config.InitLogging(config.GetLogDir()); err != nil {
		log.Fatalf("Failed to init logging: %v", err)
	}

	// Sync version info: ldflags/env (version.go) is source of truth.
	// Config also reads APP_VERSION env, so keep them consistent.
	if Version != "" {
		config.AppVersion = GetVersionString()
	}
	slog.Info("starting "+AppName, "version", GetVersionString(), "build", BuildDate, "commit", GitCommit)

	// Ensure all media and upload directories exist at startup (FS-09, FS-19).
	for _, dir := range []string{
		config.GetPhotoPath(),
		config.GetAudioPath(),
		config.GetUploadPath(),
		config.GetSignagePath(),
		filepath.Join(".", "public", "uploads", "lms"),
	} {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0755); err != nil {
			log.Fatalf("Failed to create required directory %q: %v", dir, err)
		}
	}

	if err := handler.ApplyPendingRestore(); err != nil {
		log.Fatalf("Failed to apply pending SQLite restore: %v", err)
	}

	app := &App{}

	db := repository.InitDB()
	app.DB = db
	if err := service.NewStorageService(db).MigrateLegacyUploadURLs(context.Background()); err != nil {
		log.Fatalf("Failed to migrate legacy R2 upload links: %v", err)
	}
	repository.CreateDefaultOperator(db)

	// Start the scheduler
	app.StartAnnouncementScheduler()
	app.StartBirthdayScheduler()
	app.StartAlphaTrackerScheduler()

	e := echo.New()
	router.Register(e, db, viewsFS, app)

}

func (a *App) PrayerAttendanceHandler(c echo.Context) error {
	rfid := c.QueryParam("rfid")
	studentIDParam := c.QueryParam("student_id")
	if rfid == "" && studentIDParam == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"message": "RFID kosong"})
	}

	// 1. Identify User (Students Only)
	var studentID int
	var name, className_res, studentStatus string
	var classNameNull sql.NullString
	var err error

	if studentIDParam != "" {
		var rfidNull sql.NullString
		err = a.DB.QueryRow(`
			SELECT s.id, s.rfid_uid, s.name, c.name, s.status
			FROM students s 
			LEFT JOIN classes c ON s.class_id = c.id 
			WHERE s.id=?`, studentIDParam).Scan(&studentID, &rfidNull, &name, &classNameNull, &studentStatus)
		if err == nil {
			rfid = rfidNull.String
		}
	} else {
		err = a.DB.QueryRow(`
			SELECT s.id, s.name, c.name, s.status
			FROM students s 
			LEFT JOIN classes c ON s.class_id = c.id 
			WHERE s.rfid_uid=?`, rfid).Scan(&studentID, &name, &classNameNull, &studentStatus)
		if err != nil {
			// Fallback: QR cards for students without RFID encode their numeric student ID.
			if parsedID, convErr := strconv.Atoi(strings.TrimSpace(rfid)); convErr == nil && parsedID > 0 {
				var rfidNull sql.NullString
				err = a.DB.QueryRow(`
					SELECT s.id, s.rfid_uid, s.name, c.name, s.status
					FROM students s
					LEFT JOIN classes c ON s.class_id = c.id
					WHERE s.id=?`, parsedID).Scan(&studentID, &rfidNull, &name, &classNameNull, &studentStatus)
				if err == nil {
					rfid = rfidNull.String
				}
			}
		}
	}

	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"message": "Kartu tidak dikenali"})
	}

	// Reject inactive students
	if studentStatus == "inactive" {
		return c.JSON(http.StatusForbidden, map[string]string{"message": "Akun tidak aktif. Hubungi admin.", "name": name})
	}
	className_res = classNameNull.String

	// 2. Determine Prayer Type based on Time
	now := time.Now()
	timeStr := now.Format("15:04")
	dateStr := now.Format("2006-01-02")
	timestamp := now.Format("2006-01-02 15:04:05")

	prayerSettings := getSettingsMap(a.DB, "dzuhur_start", "dzuhur_end", "ashar_start", "ashar_end")

	dzStart := prayerSettings["dzuhur_start"]
	dzEnd := prayerSettings["dzuhur_end"]
	asStart := prayerSettings["ashar_start"]
	asEnd := prayerSettings["ashar_end"]

	// Defaults if empty
	if dzStart == "" {
		dzStart = "11:30"
	}
	if dzEnd == "" {
		dzEnd = "13:00"
	}
	if asStart == "" {
		asStart = "15:00"
	}
	if asEnd == "" {
		asEnd = "16:00"
	}

	prayerType := ""

	if timeStr >= dzStart && timeStr <= dzEnd {
		prayerType = "Dzuhur"
	} else if timeStr >= asStart && timeStr <= asEnd {
		prayerType = "Ashar"
	} else {
		return c.JSON(http.StatusBadRequest, map[string]string{"message": "Bukan waktu sholat"})
	}

	// 3. Check Duplicate
	var count int
	a.DB.QueryRow("SELECT COUNT(*) FROM prayer_logs WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid = ? AND rfid_uid != '')) AND date=? AND prayer_type=?", studentID, rfid, dateStr, prayerType).Scan(&count)
	if count > 0 {
		return c.JSON(http.StatusOK, map[string]string{"status": "duplicate", "message": "Sudah absen sholat " + prayerType, "name": name})
	}

	// 4. Record
	var sID interface{}
	if studentID > 0 {
		sID = studentID
	}
	_, err = a.DB.Exec("INSERT INTO prayer_logs (student_id, rfid_uid, name, class_name, prayer_type, timestamp, date) VALUES (?, ?, ?, ?, ?, ?, ?)",
		sID, rfid, name, className_res, prayerType, timestamp, dateStr)

	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
	}

	return c.JSON(http.StatusOK, map[string]string{
		"status":      "success",
		"message":     "Absen Sholat " + prayerType + " Berhasil",
		"name":        name,
		"prayer_type": prayerType,
		"time":        timeStr,
	})
}
