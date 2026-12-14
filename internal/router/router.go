package router

import (
	"bytes"
	"database/sql"
	"html/template"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/handler"
	appMiddleware "nibasuperapps/internal/middleware"
	v2Academic "nibasuperapps/internal/modules/academic"
	v2Admissions "nibasuperapps/internal/modules/admissions"
	v2Central "nibasuperapps/internal/modules/central"
	v2Finance "nibasuperapps/internal/modules/finance"
	v2HR "nibasuperapps/internal/modules/hr"
	"nibasuperapps/internal/modules/iam"
	v2Pastoral "nibasuperapps/internal/modules/pastoral"
	v2Portal "nibasuperapps/internal/modules/portal"
	v3StudentPortal "nibasuperapps/internal/modules/studentportal"
	v2Students "nibasuperapps/internal/modules/students"
	"nibasuperapps/internal/service"
	"nibasuperapps/internal/version"
)

type templateRenderer struct {
	templates *template.Template
}

func (t *templateRenderer) Render(w io.Writer, name string, data interface{}, c echo.Context) error {
	data = withVersionAndAuthData(c, data)
	return t.templates.ExecuteTemplate(w, name, data)
}

func withVersionAndAuthData(c echo.Context, data interface{}) interface{} {
	versionInfo := version.Info()
	appVersion := version.String()
	fullVersion := version.FullString()

	authUser := ""
	authRole := ""
	if c != nil {
		if u, ok := c.Get("user").(string); ok {
			authUser = u
		}
		if r, ok := c.Get("role").(string); ok {
			authRole = r
		}
	}

	if data == nil {
		m := map[string]interface{}{
			"AppVersion":  appVersion,
			"AppName":     versionInfo["app_name"],
			"BuildDate":   versionInfo["build_date"],
			"GitCommit":   versionInfo["git_commit"],
			"FullVersion": fullVersion,
			"VersionInfo": versionInfo,
		}
		if authUser != "" {
			m["Username"] = authUser
		}
		if authRole != "" {
			m["Role"] = authRole
		}
		return m
	}
	if m, ok := data.(map[string]interface{}); ok {
		m["AppVersion"] = appVersion
		m["AppName"] = versionInfo["app_name"]
		m["BuildDate"] = versionInfo["build_date"]
		m["GitCommit"] = versionInfo["git_commit"]
		m["FullVersion"] = fullVersion
		m["VersionInfo"] = versionInfo
		if authUser != "" {
			m["Username"] = authUser
		}
		if authRole != "" {
			m["Role"] = authRole
		}
		return m
	}
	return data
}

// AppHandlers contains handlers that are still methods on the main App struct.
// Once those are extracted, this interface can be removed.
type AppHandlers interface {
	DashboardHandler(c echo.Context) error
	SchedulesPageHandler(c echo.Context) error
	AudioPageHandler(c echo.Context) error
	AttendancePageHandler(c echo.Context) error
	AcademicsPageHandler(c echo.Context) error
	PointsPageHandler(c echo.Context) error
	SettingsPageHandler(c echo.Context) error
	ReportsPageHandler(c echo.Context) error
	ManualAttendanceHandler(c echo.Context) error
	RecordAttendanceHandler(c echo.Context) error
	PrayerAttendanceHandler(c echo.Context) error
	TodayStatsHandler(c echo.Context) error
	RecentLogsHandler(c echo.Context) error
	VerifyFaceAttendanceHandler(c echo.Context) error
	SyncHandler(c echo.Context) error
	PublicLeaderboardHandler(c echo.Context) error
	VersionHandler(c echo.Context) error
}

// Register sets up all routes on the given Echo instance and starts the HTTP server.
func Register(e *echo.Echo, db *sql.DB, viewsFS fs.FS, app AppHandlers) {
	RegisterRoutes(e, db, viewsFS, app)

	port := getEnv("PORT", config.GetServerPort())
	host := config.GetServerHost()
	e.Logger.Printf("Starting SMK NIBA Super Apps server on %s:%s", host, port)
	e.Logger.Fatal(e.Start(host + ":" + port))
}

func wantsJSONError(c echo.Context) bool {
	if c == nil || c.Request() == nil {
		return true
	}
	path := c.Request().URL.Path
	if strings.HasPrefix(path, "/api") {
		return true
	}
	if strings.Contains(c.Request().Header.Get("Accept"), "application/json") ||
		strings.Contains(c.Request().Header.Get("Content-Type"), "application/json") ||
		c.Request().Header.Get("X-Requested-With") == "XMLHttpRequest" {
		return true
	}
	return c.Request().Method != http.MethodGet
}

// RegisterRoutes sets up all routes and middlewares on the given Echo instance without starting the HTTP server.
func RegisterRoutes(e *echo.Echo, db *sql.DB, viewsFS fs.FS, app AppHandlers) {
	storageService := service.NewStorageService(db)
	handler.SetIslamicDB(db)
	iamHandler := iam.NewHandler(db)
	studentsHandler := v2Students.NewHandler(db)
	hrHandler := v2HR.NewHandler(db)
	pastoralHandler := v2Pastoral.NewHandler(db)
	financeHandler := v2Finance.NewHandler(db)
	portalHandler := v2Portal.NewHandler(v2Portal.NewService(db), financeHandler.Service())
	admissionsHandler := v2Admissions.NewHandler(db, storageService)
	academicHandler := v2Academic.NewHandler(db)
	centralHandler := v2Central.NewHandler(db)
	studentPortalHandler := v3StudentPortal.NewHandler(db)

	// SEC-09: Secure IP Extraction against IP spoofing via X-Forwarded-For / X-Real-IP headers
	e.IPExtractor = echo.ExtractIPDirect()

	e.Use(middleware.Logger())
	e.Use(middleware.Recover())
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: []string{"http://localhost:4173", "http://127.0.0.1:4173", "http://localhost:5173", "http://127.0.0.1:5173", "*"},
		AllowMethods: []string{http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPatch, http.MethodPost, http.MethodDelete, http.MethodOptions},
		AllowHeaders: []string{echo.HeaderOrigin, echo.HeaderContentType, echo.HeaderAccept, echo.HeaderAuthorization},
	}))
	e.Use(appMiddleware.SecurityHeaders())
	isRestore := func(c echo.Context) bool {
		return c.Path() == "/admin/restore" || c.Path() == "/admin/backup/restore"
	}
	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
		Limit:   "64M",
		Skipper: isRestore,
	}))
	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
		Limit:   handler.RestoreBodyLimit,
		Skipper: func(c echo.Context) bool { return !isRestore(c) },
	}))
	e.Use(appMiddleware.CSRF())

	e.HTTPErrorHandler = func(err error, c echo.Context) {
		code := http.StatusInternalServerError
		var message interface{} = "Terjadi kesalahan server"
		if he, ok := err.(*echo.HTTPError); ok {
			code = he.Code
			message = he.Message
		}

		if code == http.StatusNotFound {
			if wantsJSONError(c) || e.Renderer == nil {
				c.JSON(http.StatusNotFound, map[string]string{"message": "Not Found"})
				return
			}
			if err := c.Render(http.StatusNotFound, "404.html", nil); err != nil {
				c.Logger().Error(err)
			}
			return
		}

		if code == http.StatusForbidden {
			msgStr, ok := message.(string)
			if !ok || msgStr == "" {
				msgStr = "Akses ditolak"
			}
			if wantsJSONError(c) || e.Renderer == nil {
				c.JSON(http.StatusForbidden, map[string]interface{}{
					"success": false,
					"message": msgStr,
					"error": map[string]string{
						"code":    "FORBIDDEN",
						"message": msgStr,
					},
				})
				return
			}
			if err := c.Render(http.StatusForbidden, "403.html", nil); err != nil {
				c.Logger().Error(err)
			}
			return
		}

		e.DefaultHTTPErrorHandler(err, c)
	}

	e.Renderer = &templateRenderer{
		templates: template.Must(template.ParseFS(viewsFS, "views/*.html", "views/admin/*.html", "views/print/*.html")),
	}
	e.Static("/assets", "public/assets")
	mediaMethods := []string{http.MethodGet, http.MethodHead}
	e.Match(mediaMethods, "/manifest.json", serveEmbeddedStaticFile(viewsFS, "public/manifest.json", "public/manifest.json", "application/manifest+json; charset=utf-8"))
	e.Match(mediaMethods, "/favicon.ico", serveEmbeddedStaticFile(viewsFS, "public/assets/pwa/favicon.ico", "public/assets/pwa/favicon.ico", "image/x-icon"))
	swHandler := serveEmbeddedStaticFile(viewsFS, "public/sw.js", "public/sw.js", "application/javascript; charset=utf-8")
	e.Match(mediaMethods, "/sw.js", func(c echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-cache")
		c.Response().Header().Set("Service-Worker-Allowed", "/")
		return swHandler(c)
	})
	e.Match(mediaMethods, "/assets/icons/*", serveEmbeddedStaticDir(viewsFS, "public/assets/icons", "public/assets/icons"))
	e.Match(mediaMethods, "/assets/banners/*", serveEmbeddedStaticDir(viewsFS, "public/assets/banners", "public/assets/banners"))
	e.Match(mediaMethods, "/assets/pwa/*", serveEmbeddedStaticDir(viewsFS, "public/assets/pwa", "public/assets/pwa"))
	e.Match(mediaMethods, "/assets/uploads/*", handler.ServeStorageUpload(db, storageService))
	e.Match(mediaMethods, "/assets/audio/*", handler.ServeConfiguredMedia(config.GetUploadPath(), "public/assets/audio"))
	e.Match(mediaMethods, "/assets/announcement-audio/*", handler.ServeConfiguredMedia(config.GetAudioPath(), "public/assets/audio"))
	e.Match(mediaMethods, "/assets/photos/*", handler.ServeConfiguredMedia(config.GetPhotoPath(), "public/assets/photos"))

	// --- PUBLIC ROUTES ---
	e.GET("/", func(c echo.Context) error { return c.Render(http.StatusOK, "index.html", nil) })
	e.GET("/404", func(c echo.Context) error { return c.Render(http.StatusNotFound, "404.html", nil) })
	e.GET("/403", func(c echo.Context) error { return c.Render(http.StatusForbidden, "403.html", nil) })
	e.GET("/login", func(c echo.Context) error {
		return c.Render(http.StatusOK, "login.html", nil)
	}, appMiddleware.AlreadyLoggedIn(db))
	e.GET("/scan", handler.ScanPage(db))
	e.GET("/scan-face", handler.ScanFacePage(db))
	e.GET("/scan-sholat", handler.ScanPrayerPage(db))

	e.POST("/api/login", handler.Login(db), appMiddleware.AuthRateLimiter())
	e.GET("/logout", handler.Logout(db))
	e.POST("/logout", handler.Logout(db))
	e.GET("/api/logout", handler.Logout(db))
	e.POST("/api/logout", handler.Logout(db))
	e.GET("/api/version", app.VersionHandler)
	e.GET("/api/sync", app.SyncHandler)
	e.GET("/api/leaderboard", app.PublicLeaderboardHandler)
	e.GET("/api/wilayah/provinces", handler.GetWilayahProvinces())
	e.GET("/api/wilayah/regencies/:id", handler.GetWilayahRegencies())
	e.GET("/api/wilayah/districts/:id", handler.GetWilayahDistricts())
	e.GET("/api/wilayah/villages/:id", handler.GetWilayahVillages())
	e.GET("/health", func(c echo.Context) error {
		if err := db.Ping(); err != nil {
			return c.JSON(http.StatusServiceUnavailable, map[string]string{
				"status": "unhealthy",
				"error":  err.Error(),
			})
		}
		cur := version.Current()
		return c.JSON(http.StatusOK, map[string]string{
			"status":     "ok",
			"app":        cur.AppName,
			"version":    version.FormatTag(cur.Version),
			"git_commit": cur.GitCommit,
		})
	})
	e.GET("/api/point-rules", handler.GetPointRulesV2(db))
	e.GET("/api/attendance/prayer-logs", handler.PrayerLogs(db))
	e.GET("/api/attendance/record", app.RecordAttendanceHandler, handler.DeviceAuth(db))
	e.POST("/api/attendance/record", app.RecordAttendanceHandler, handler.DeviceAuth(db))
	e.GET("/api/attendance/prayer", app.PrayerAttendanceHandler, handler.DeviceAuth(db))
	e.POST("/api/attendance/prayer", app.PrayerAttendanceHandler, handler.DeviceAuth(db))
	e.GET("/api/attendance/today-stats", app.TodayStatsHandler, handler.DeviceAuth(db))
	e.GET("/api/attendance/recent-logs", app.RecentLogsHandler, handler.DeviceAuth(db))
	e.POST("/api/attendance/verify-face", app.VerifyFaceAttendanceHandler, handler.DeviceAuth(db))
	e.GET("/api/face/descriptors", handler.GetFaceDescriptors(db), handler.DeviceAuth(db))
	e.POST("/api/attendance/test-wa", handler.TestWA(db), appMiddleware.AdminAuth(db), appMiddleware.RequirePermission(db, "system.settings.manage"))

	// --- VIRTUAL SCHOOL INTEGRATION API ---
	e.GET("/api/virtual-school/state", handler.GetVirtualSchoolState(db))
	e.GET("/api/virtual-school/bells", handler.GetVirtualSchoolBells(db))
	e.POST("/api/virtual-school/points", handler.AddVirtualSchoolPoint(db))
	e.POST("/api/virtual-school/attendance", handler.UpdateVirtualSchoolAttendance(db))

	// --- LOCAL OPERATOR e-RAPOR AGENT BRIDGE (V2-028) ---
	e.GET("/api/erapor-agent/bundle", academicHandler.AgentGetBundle)
	e.POST("/api/erapor-agent/ack", academicHandler.AgentAckSync)

	// --- ADMIN / MANAGEMENT PANEL ROUTES (Multi-User + Granular RBAC) ---
	requirePerm := func(perm string) echo.MiddlewareFunc {
		return appMiddleware.RequirePermission(db, perm)
	}
	requireAny := func(perms ...string) echo.MiddlewareFunc {
		return appMiddleware.RequireAnyPermission(db, perms...)
	}

	admin := e.Group("/admin", appMiddleware.AdminAuth(db))
	admin.GET("", app.DashboardHandler)
	admin.GET("/dashboard", app.DashboardHandler)
	admin.GET("/logout", handler.Logout(db))
	admin.POST("/logout", handler.Logout(db))
	admin.PUT("/password", handler.AdminChangePassword(db))
	admin.GET("/iam/me", iamHandler.GetCurrentUserIAM)
	admin.GET("/search", handler.AdminGlobalSearch(db))
	admin.GET("/recent-activity", handler.GetRecentActivity(db))

	// IAM Control Panel (User, Role, Permission Matrix, Unified Audit Log)
	admin.GET("/iam/users", iamHandler.ListUsers, requirePerm("system.rbac.manage"))
	admin.POST("/iam/users", iamHandler.CreateUser, requirePerm("system.rbac.manage"))
	admin.PUT("/iam/users/:id", iamHandler.UpdateUser, requirePerm("system.rbac.manage"))
	admin.DELETE("/iam/users/:id", iamHandler.DeleteUser, requirePerm("system.rbac.manage"))
	admin.GET("/iam/staff-options", iamHandler.ListStaffOptions, requireAny("system.rbac.manage", "system.settings.manage"))
	admin.GET("/iam/roles", iamHandler.ListRolesAndPermissions, requirePerm("system.rbac.manage"))
	admin.PUT("/iam/roles/:id/permissions", iamHandler.UpdateRolePermissions, requirePerm("system.rbac.manage"))
	admin.GET("/iam/audit-logs", iamHandler.ListAuditLogs, requireAny("system.audit.read", "system.rbac.manage"))

	// Settings, School Identity, Devices, Holidays, Backup & AI
	admin.GET("/settings", app.SettingsPageHandler, requireAny("system.settings.manage", "system.rbac.manage"))
	admin.GET("/school-profile", iamHandler.GetSchoolProfile, requireAny("system.settings.manage", "system.rbac.manage", "students.buku_induk.read"))
	admin.PUT("/school-profile", iamHandler.UpdateSchoolProfile, requirePerm("system.settings.manage"))
	admin.GET("/settings/school", handler.GetSchoolSettings(db), requireAny("system.settings.manage", "system.rbac.manage"))
	admin.PUT("/settings/school", handler.UpdateSchoolSettings(db), requirePerm("system.settings.manage"))
	admin.POST("/settings/school", handler.UpdateSchoolSettings(db), requirePerm("system.settings.manage"))
	admin.POST("/settings/reset-data", handler.AdminResetSystemData(db), requirePerm("system.settings.manage"))
	admin.POST("/device/add", handler.AddDevice(db), requirePerm("system.settings.manage"))
	admin.POST("/device/update/:id", handler.UpdateDevice(db), requirePerm("system.settings.manage"))
	admin.DELETE("/device/:id", handler.DeleteDevice(db), requirePerm("system.settings.manage"))
	admin.GET("/holidays", handler.GetHolidays(db), requireAny("system.settings.manage", "academic.master.read", "attendance.logs.read"))
	admin.GET("/academic-calendar", handler.GetAcademicCalendar(db), requireAny("system.settings.manage", "academic.master.read", "attendance.logs.read"))
	admin.POST("/academic-calendar", handler.CreateAcademicCalendarEvent(db), requireAny("system.settings.manage", "academic.master.write"))
	admin.PUT("/academic-calendar/:id", handler.UpdateAcademicCalendarEvent(db), requireAny("system.settings.manage", "academic.master.write"))
	admin.DELETE("/academic-calendar/:id", handler.DeleteAcademicCalendarEvent(db), requireAny("system.settings.manage", "academic.master.write"))
	admin.POST("/holiday/add", handler.AddHoliday(db), requireAny("system.settings.manage", "academic.master.write"))
	admin.PUT("/holiday/:id", handler.UpdateHoliday(db), requireAny("system.settings.manage", "academic.master.write"))
	admin.DELETE("/holiday/:id", handler.DeleteHoliday(db), requireAny("system.settings.manage", "academic.master.write"))
	admin.POST("/holidays/import-national", handler.ImportNationalHolidays(db), requireAny("system.settings.manage", "academic.master.write"))
	admin.GET("/wa-logs", handler.GetWhatsAppLogs(db), requirePerm("system.settings.manage"))
	admin.POST("/attendance/test-wa", handler.TestWA(db), requirePerm("system.settings.manage"))
	admin.POST("/attendance/settings", handler.UpdateAttendanceSettings(db), requirePerm("system.settings.manage"))

	admin.GET("/ai/settings", handler.GetAISettings(db), requirePerm("system.settings.manage"))
	admin.POST("/ai/settings", handler.UpdateAISettings(db), requirePerm("system.settings.manage"))
	admin.GET("/ai/test", handler.TestAIConnection(db), requirePerm("system.settings.manage"))
	admin.POST("/ai/test", handler.TestAIConnection(db), requirePerm("system.settings.manage"))
	admin.GET("/ai/models", handler.GetAIModels(db), requirePerm("system.settings.manage"))
	admin.POST("/ai/models", handler.GetAIModels(db), requirePerm("system.settings.manage"))
	admin.POST("/ai/generate-quest", handler.GenerateAIQuest(db), requirePerm("system.settings.manage"))
	admin.GET("/islamic/settings", handler.GetIslamicAPISettings(db), requirePerm("system.settings.manage"))
	admin.POST("/islamic/settings", handler.UpdateIslamicAPISettings(db), requirePerm("system.settings.manage"))
	admin.POST("/islamic/test", handler.TestIslamicAPIConnection(db), requirePerm("system.settings.manage"))

	aiAPI := e.Group("/api/ai", appMiddleware.AdminAuth(db), requirePerm("system.settings.manage"))
	aiAPI.GET("/settings", handler.GetAISettings(db))
	aiAPI.POST("/settings", handler.UpdateAISettings(db))
	aiAPI.GET("/test", handler.TestAIConnection(db))
	aiAPI.POST("/test", handler.TestAIConnection(db))
	aiAPI.GET("/models", handler.GetAIModels(db))
	aiAPI.POST("/models", handler.GetAIModels(db))
	aiAPI.POST("/generate-quest", handler.GenerateAIQuest(db))

	admin.GET("/backup", handler.BackupDatabase(db), requirePerm("system.backup.manage"))
	admin.GET("/backup/download", handler.BackupDatabase(db), requirePerm("system.backup.manage"))
	admin.POST("/restore", handler.RestoreDatabase(db), requirePerm("system.backup.manage"))
	admin.POST("/backup/restore", handler.RestoreDatabase(db), requirePerm("system.backup.manage"))

	// Bell Schedules, Audio & Announcements
	admin.GET("/schedules", app.SchedulesPageHandler, requirePerm("academic.bell.manage"))
	admin.GET("/audio", app.AudioPageHandler, requirePerm("academic.bell.manage"))
	admin.GET("/announcements", handler.GetAnnouncements(db), requirePerm("academic.bell.manage"))
	admin.POST("/announcement/add", handler.CreateAnnouncement(db), requirePerm("academic.bell.manage"))
	admin.DELETE("/announcement/:id", handler.DeleteAnnouncement(db), requirePerm("academic.bell.manage"))
	admin.POST("/announcement/play/:id", handler.PlayAnnouncement(db), requirePerm("academic.bell.manage"))
	admin.POST("/schedule/add", handler.AddSchedule(db), requirePerm("academic.bell.manage"))
	admin.POST("/schedule/update/:id", handler.UpdateSchedule(db), requirePerm("academic.bell.manage"))
	admin.DELETE("/schedule/:id", handler.DeleteSchedule(db), requirePerm("academic.bell.manage"))
	admin.POST("/audio/upload", handler.UploadAudio(db), requirePerm("academic.bell.manage"))
	admin.POST("/audio/rename/:id", handler.RenameAudio(db), requirePerm("academic.bell.manage"))
	admin.DELETE("/audio/:id", handler.DeleteAudio(db), requirePerm("academic.bell.manage"))

	// Academics, Students & Staff Master
	admin.GET("/academics", app.AcademicsPageHandler, requireAny("academic.master.read", "students.basic.write"))
	admin.GET("/journals", func(c echo.Context) error { return c.Render(http.StatusOK, "journals.html", nil) }, requirePerm("academic.master.read"))
	admin.GET("/exam-cards", func(c echo.Context) error {
		return c.Render(http.StatusOK, "exam_cards.html", map[string]interface{}{"PageTitle": "Kartu Ujian & Dispensasi"})
	}, requireAny("academic.master.read", "academic.master.write"))
	admin.GET("/journals/json", handler.AdminListJournals(db), requirePerm("academic.master.read"))
	admin.POST("/journals/:id/approve", handler.AdminApproveJournal(db), requirePerm("academic.master.write"))
	admin.POST("/journals/:id/reject", handler.AdminRejectJournal(db), requirePerm("academic.master.write"))
	admin.GET("/lms-analytics", handler.AdminLMSAnalytics(db), requirePerm("academic.master.read"))

	admin.POST("/major/add", handler.AddMajor(db), requirePerm("academic.master.write"))
	admin.POST("/major/update/:id", handler.UpdateMajor(db), requirePerm("academic.master.write"))
	admin.DELETE("/major/:id", handler.DeleteMajor(db), requirePerm("academic.master.write"))
	admin.POST("/class/add", handler.AddClass(db), requirePerm("academic.master.write"))
	admin.POST("/class/update/:id", handler.UpdateClass(db), requirePerm("academic.master.write"))
	admin.DELETE("/class/:id", handler.DeleteClass(db), requirePerm("academic.master.write"))
	admin.GET("/classes/json", handler.GetClassesJSON(db), requireAny("academic.master.read", "students.basic.read"))
	admin.GET("/majors/json", handler.GetMajorsJSON(db), requireAny("academic.master.read", "students.basic.read", "ppdb.applicants.read", "ppdb.quotas.manage"))

	admin.GET("/students/json", handler.GetStudentsJSON(db), requirePerm("students.basic.read"))
	admin.GET("/students/dapodik-validator", studentsHandler.ValidateBatch, requirePerm("students.buku_induk.read"))
	admin.GET("/students/dapodik-export", studentsHandler.ExportDapodikCSV, requirePerm("students.buku_induk.read"))
	admin.GET("/feeder-schools", studentsHandler.ListFeederSchools, requirePerm("students.buku_induk.read"))
	admin.POST("/feeder-schools", studentsHandler.CreateFeederSchool, requirePerm("students.buku_induk.write"))
	admin.GET("/idcard", func(c echo.Context) error { return c.Render(http.StatusOK, "idcard.html", nil) }, requirePerm("students.basic.read"))
	admin.GET("/student/:id", studentsHandler.RenderProfile360Page, requirePerm("students.basic.read"))
	admin.GET("/students/:id/profile360", studentsHandler.GetProfile360, requirePerm("students.basic.read"))
	e.GET("/api/v2/students/:id/profile360", studentsHandler.GetProfile360, appMiddleware.AdminAuth(db), requirePerm("students.basic.read"))
	admin.GET("/student/:id/buku-induk/print", studentsHandler.PrintBukuInduk, requirePerm("students.buku_induk.print"))
	admin.GET("/students/:id/buku-induk", studentsHandler.GetBukuInduk, requirePerm("students.buku_induk.read"))
	admin.GET("/students/:id/buku-induk/validate", studentsHandler.ValidateStudent, requirePerm("students.buku_induk.read"))
	admin.GET("/buku-induk-requests", handler.ListAdminBukuIndukRequests(db), requirePerm("students.buku_induk.read"))
	admin.POST("/buku-induk-requests/:id/approve", handler.ApproveBukuIndukRequest(db), requirePerm("students.buku_induk.write"))
	admin.POST("/buku-induk-requests/:id/reject", handler.RejectBukuIndukRequest(db), requirePerm("students.buku_induk.write"))
	admin.PUT("/students/:id/buku-induk/core", studentsHandler.UpdateCore, requirePerm("students.buku_induk.write"))
	admin.PUT("/students/:id/buku-induk/profile", studentsHandler.UpdateProfile, requirePerm("students.buku_induk.write"))
	admin.PUT("/students/:id/buku-induk/guardians", studentsHandler.UpdateGuardians, requirePerm("students.buku_induk.write"))
	admin.PUT("/students/:id/buku-induk/registration", studentsHandler.UpdateRegistration, requirePerm("students.buku_induk.write"))
	admin.POST("/students/:id/buku-induk/periodic", studentsHandler.UpsertPeriodic, requirePerm("students.buku_induk.write"))
	admin.DELETE("/students/:id/buku-induk/periodic/:record_id", studentsHandler.DeletePeriodic, requirePerm("students.buku_induk.write"))
	admin.PUT("/students/:id/buku-induk/welfare", studentsHandler.UpdateWelfare, requirePerm("students.buku_induk.write"))
	admin.GET("/student/idcard/:id", handler.GetStudentIDCard(db), requirePerm("students.basic.read"))
	admin.GET("/students/idcard", handler.GetAllStudentsForIDCard(db), requirePerm("students.basic.read"))
	admin.POST("/student/add", handler.AddStudent(db), requirePerm("students.basic.write"))
	admin.POST("/student/update/:id", handler.UpdateStudent(db), requirePerm("students.basic.write"))
	admin.POST("/student/status/:id", handler.UpdateStudentStatus(db), requirePerm("students.basic.write"))
	admin.DELETE("/student/:id", handler.DeleteStudent(db), requirePerm("students.basic.write"))
	admin.POST("/student/import", handler.ImportStudents(db), requirePerm("students.basic.write"))
	admin.POST("/student/import-json", handler.ImportStudentsJSON(db), requirePerm("students.basic.write"))
	admin.POST("/students/delete-multiple", handler.BulkDeleteStudents(db), requirePerm("students.basic.write"))
	admin.POST("/students/promote", handler.PromoteStudents(db), requirePerm("students.basic.write"))
	admin.POST("/students/bulk-status", handler.BulkUpdateStudentStatus(db), requirePerm("students.basic.write"))

	admin.GET("/staff/:id", handler.StaffProfile(db), requireAny("academic.master.read", "hr.staff.read"))
	admin.POST("/staff/add", handler.AddStaff(db), requirePerm("academic.master.write"))
	admin.POST("/staff/update/:id", handler.UpdateStaff(db), requirePerm("academic.master.write"))
	admin.DELETE("/staff/:id", handler.DeleteStaff(db), requirePerm("academic.master.write"))
	admin.POST("/staff/import", handler.ImportStaff(db), requirePerm("academic.master.write"))

	// HR Staf, Cuti/Izin, Cover Manager, Ruangan & Rumpun Mapel (V2-016)
	admin.GET("/hr", hrHandler.Page, requireAny("hr.staff.read", "hr.leave.read", "academic.cover.read"))
	admin.GET("/cover-manager", hrHandler.Page, requireAny("academic.cover.read", "hr.leave.read"))
	admin.GET("/hr/staff", hrHandler.ListStaffDirectory, requirePerm("hr.staff.read"))
	admin.GET("/hr/staff/:id/profile", hrHandler.GetStaffHRProfile, requirePerm("hr.staff.read"))
	admin.PUT("/hr/staff/:id/profile", hrHandler.UpsertStaffHRProfile, requirePerm("hr.staff.write"))
	admin.POST("/hr/staff/:id/documents", hrHandler.AddStaffDocument, requirePerm("hr.staff.write"))
	admin.PUT("/hr/staff/:id/documents/:doc_id", hrHandler.UpdateStaffDocument, requirePerm("hr.staff.write"))
	admin.POST("/hr/staff/:id/documents/upload", hrHandler.UploadStaffDocumentFile, requirePerm("hr.staff.write"))
	admin.DELETE("/hr/staff/:id/documents/:doc_id", hrHandler.DeleteStaffDocument, requirePerm("hr.staff.write"))
	admin.GET("/hr/leaves", hrHandler.ListLeaveRequests, requirePerm("hr.leave.read"))
	admin.POST("/hr/leaves", hrHandler.CreateLeaveRequest, requirePerm("hr.leave.write"))
	admin.POST("/hr/leaves/:id/approve", hrHandler.ApproveLeaveRequest, requirePerm("hr.leave.approve"))
	admin.POST("/hr/leaves/:id/reject", hrHandler.RejectLeaveRequest, requirePerm("hr.leave.approve"))
	admin.GET("/cover/detect-slots", hrHandler.DetectAffectedSlots, requirePerm("academic.cover.read"))
	admin.GET("/cover/slots", hrHandler.ListCoverSlots, requirePerm("academic.cover.read"))
	admin.GET("/cover/candidates", hrHandler.FindCoverCandidates, requirePerm("academic.cover.read"))
	admin.POST("/cover/assign", hrHandler.AssignCoverTeacher, requirePerm("academic.cover.write"))
	admin.PUT("/cover/:id/status", hrHandler.UpdateCoverStatus, requirePerm("academic.cover.write"))
	admin.GET("/academic/departments", hrHandler.ListDepartments, requireAny("academic.cover.read", "academic.master.read"))
	admin.POST("/academic/departments", hrHandler.CreateDepartment, requireAny("academic.cover.write", "academic.master.write"))
	admin.PUT("/academic/departments/:id", hrHandler.UpdateDepartment, requireAny("academic.cover.write", "academic.master.write"))
	admin.GET("/academic/rooms", hrHandler.ListRooms, requireAny("academic.cover.read", "academic.master.read"))
	admin.POST("/academic/rooms", hrHandler.CreateRoom, requireAny("academic.cover.write", "academic.master.write"))
	admin.PUT("/academic/rooms/:id", hrHandler.UpdateRoom, requireAny("academic.cover.write", "academic.master.write"))

	admin.GET("/subjects", handler.GetSubjects(db), requireAny("academic.master.read", "academic.erapor.sync"))
	admin.POST("/subject/add", handler.AddSubject(db), requirePerm("academic.master.write"))
	admin.POST("/subject/update/:id", handler.UpdateSubject(db), requirePerm("academic.master.write"))
	admin.DELETE("/subject/:id", handler.DeleteSubject(db), requirePerm("academic.master.write"))
	admin.GET("/teacher-assignments", handler.GetTeacherAssignments(db), requirePerm("academic.master.read"))
	admin.POST("/teacher-assignment/add", handler.AddTeacherAssignment(db), requirePerm("academic.master.write"))
	admin.DELETE("/teacher-assignment/:id", handler.DeleteTeacherAssignment(db), requirePerm("academic.master.write"))
	admin.GET("/timetables", handler.AdminGetTimetables(db), requirePerm("academic.master.read"))
	admin.POST("/timetable/add", handler.AdminAddTimetable(db), requirePerm("academic.master.write"))
	admin.POST("/timetable/update/:id", handler.AdminUpdateTimetable(db), requirePerm("academic.master.write"))
	admin.DELETE("/timetable/:id", handler.AdminDeleteTimetable(db), requirePerm("academic.master.write"))

	// SIAKAD Phases 1-4 & 6
	admin.GET("/academic-years", handler.AdminListAcademicYears(db), requireAny("academic.master.read", "students.buku_induk.read", "students.basic.read", "finance.invoices.read", "academic.erapor.sync", "academic.rollover.manage"))
	admin.POST("/academic-years", handler.AdminCreateAcademicYear(db), requirePerm("academic.master.write"))
	admin.POST("/academic-years/:id/activate", handler.AdminActivateAcademicYear(db), requirePerm("academic.master.write"))
	admin.POST("/academic-years/:id/lock", handler.AdminToggleAcademicYearLock(db), requirePerm("academic.master.write"))
	admin.GET("/homeroom-teachers", handler.AdminListHomeroomTeachers(db), requirePerm("academic.master.read"))
	admin.POST("/homeroom-teachers", handler.AdminSetHomeroomTeacher(db), requirePerm("academic.master.write"))
	admin.DELETE("/homeroom-teachers/:id", handler.AdminDeleteHomeroomTeacher(db), requirePerm("academic.master.write"))
	admin.GET("/enrollments", handler.AdminListEnrollments(db), requirePerm("academic.master.read"))
	admin.POST("/enrollments/promote", handler.AdminProcessPromotion(db), requirePerm("academic.master.write"))
	admin.GET("/grading-schemes", handler.AdminListGradingSchemes(db), requirePerm("academic.master.read"))
	admin.POST("/grading-schemes", handler.AdminUpsertGradingScheme(db), requirePerm("academic.master.write"))
	admin.GET("/extracurriculars", handler.AdminListExtracurriculars(db), requirePerm("academic.master.read"))
	admin.POST("/extracurriculars", handler.AdminCreateExtracurricular(db), requirePerm("academic.master.write"))
	admin.DELETE("/extracurriculars/:id", handler.AdminDeleteExtracurricular(db), requirePerm("academic.master.write"))
	admin.GET("/p5-projects", handler.AdminListP5Projects(db), requirePerm("academic.master.read"))
	admin.POST("/p5-projects", handler.AdminCreateP5Project(db), requirePerm("academic.master.write"))
	admin.DELETE("/p5-projects/:id", handler.AdminDeleteP5Project(db), requirePerm("academic.master.write"))
	admin.GET("/report-card/print/:student_id", handler.PrintReportCardPage(db, false), requireAny("academic.master.read", "academic.master.write"))
	admin.GET("/pkl/industries", handler.AdminListPKLIndustries(db), requirePerm("academic.master.read"))
	admin.POST("/pkl/industries", handler.AdminCreatePKLIndustry(db), requirePerm("academic.master.write"))
	admin.DELETE("/pkl/industries/:id", handler.AdminDeletePKLIndustry(db), requirePerm("academic.master.write"))
	admin.GET("/pkl/placements", handler.AdminListPKLPlacements(db), requirePerm("academic.master.read"))
	admin.POST("/pkl/placements", handler.AdminCreatePKLPlacement(db), requirePerm("academic.master.write"))
	admin.DELETE("/pkl/placements/:id", handler.AdminDeletePKLPlacement(db), requirePerm("academic.master.write"))
	admin.GET("/exam-periods", handler.AdminListExamPeriods(db), requirePerm("academic.master.read"))
	admin.POST("/exam-periods", handler.AdminCreateExamPeriod(db), requirePerm("academic.master.write"))
	admin.POST("/exam-cards/generate", handler.AdminGenerateExamCards(db), requirePerm("academic.master.write"))
	admin.POST("/exam-cards/override", handler.AdminGrantExamOverride(db), requirePerm("academic.master.write"))

	// Epic 7: e-Rapor SMK, P5 Sub-Elemen, PKL/DUDI V2, Rollover Wizard & Alumni Tracer Study (V2-027 & V2-029)
	serveEraporRollover := func(c echo.Context) error {
		return c.Render(http.StatusOK, "erapor_rollover.html", map[string]interface{}{"PageTitle": "e-Rapor SMK, Rollover & Alumni"})
	}
	admin.GET("/erapor", serveEraporRollover, requireAny("academic.erapor.sync", "academic.master.read", "academic.rollover.manage", "academic.alumni.read"))
	admin.GET("/rollover", serveEraporRollover, requirePerm("academic.rollover.manage"))
	admin.GET("/academic/learning-objectives", academicHandler.ListLearningObjectives, requireAny("academic.master.read", "academic.erapor.sync"))
	admin.POST("/academic/learning-objectives", academicHandler.CreateLearningObjective(false), requireAny("academic.master.write", "academic.erapor.sync"))
	admin.GET("/academic/assessment-plans", academicHandler.ListAssessmentPlans(false), requireAny("academic.master.read", "academic.erapor.sync"))
	admin.POST("/academic/assessment-plans", academicHandler.CreateAssessmentPlan(false), requireAny("academic.master.write", "academic.erapor.sync"))
	admin.GET("/academic/tp-scores/:assignment_id", academicHandler.GetTPMatrix(false), requireAny("academic.master.read", "academic.erapor.sync"))
	admin.POST("/academic/tp-scores/:assignment_id", academicHandler.SaveTPScores(false), requireAny("academic.master.write", "academic.erapor.sync"))
	admin.POST("/academic/erapor/describe/:assignment_id", academicHandler.GenerateDescriptions(false), requireAny("academic.master.write", "academic.erapor.sync"))
	admin.GET("/academic/erapor/export/:assignment_id", academicHandler.ExportEraporTemplateExcel(false), requireAny("academic.master.read", "academic.erapor.sync"))
	admin.POST("/academic/erapor/import/:assignment_id", academicHandler.ImportEraporLegerExcel(false), requireAny("academic.master.write", "academic.erapor.sync"))
	admin.POST("/academic/erapor/mappings", academicHandler.UpsertSyncMapping, requirePerm("academic.erapor.sync"))
	admin.GET("/academic/erapor/logs", academicHandler.ListSyncLogs, requireAny("academic.master.read", "academic.erapor.sync"))
	admin.GET("/p5-sub-elements", academicHandler.ListP5SubElements, requirePerm("academic.master.read"))
	admin.POST("/p5-sub-elements", academicHandler.CreateP5SubElement, requirePerm("academic.master.write"))
	admin.POST("/p5-sub-elements/scores", academicHandler.SaveP5SubElementScores, requirePerm("academic.master.write"))
	admin.GET("/pkl/v2/industries", academicHandler.ListPKLIndustries, requirePerm("academic.master.read"))
	admin.POST("/pkl/v2/industries", academicHandler.CreatePKLIndustry, requirePerm("academic.master.write"))
	admin.GET("/pkl/v2/placements", academicHandler.ListPKLPlacements(false), requirePerm("academic.master.read"))
	admin.POST("/pkl/v2/placements/:id/grade", academicHandler.GradePKLPlacementDual(false), requirePerm("academic.master.write"))
	admin.POST("/academic/grade-targets", academicHandler.UpsertGradeTarget, requirePerm("academic.master.write"))
	admin.GET("/academic/external-assessments", academicHandler.ListExternalAssessments, requirePerm("academic.master.read"))
	admin.POST("/academic/external-assessments", academicHandler.CreateExternalAssessment, requirePerm("academic.master.write"))

	admin.GET("/academic/rollover/preflight", academicHandler.GetRolloverPreflight, requirePerm("academic.rollover.manage"))
	admin.POST("/academic/rollover/execute", academicHandler.ExecuteRollover, requirePerm("academic.rollover.manage"))
	admin.GET("/academic/rollover/logs", academicHandler.ListRolloverLogs, requirePerm("academic.rollover.manage"))
	admin.GET("/alumni", academicHandler.ListAlumni, requirePerm("academic.alumni.read"))
	admin.POST("/alumni", academicHandler.UpsertAlumniProfile, requirePerm("academic.alumni.write"))
	admin.GET("/alumni/stats", academicHandler.GetTracerStats, requirePerm("academic.alumni.read"))

	// Epic 7: NIBA Central BI, Early Warning Radar & AI Q&A Analyst (V2-030)
	admin.GET("/central", centralHandler.Page, requirePerm("central.bi.read"))
	admin.GET("/central/kpis", centralHandler.GetKPIs, requirePerm("central.bi.read"))
	admin.GET("/central/risk-radar", centralHandler.ListRiskRadar, requirePerm("central.bi.read"))
	admin.POST("/central/snapshots/recompute", centralHandler.RecomputeRiskRadar, requirePerm("central.bi.recompute"))
	admin.POST("/central/ai-ask", centralHandler.AskAIAnalyst, requirePerm("central.ai.query"))

	// SIAKAD Phase 5: Keuangan / SPP & PPDB Online
	admin.GET("/finance", func(c echo.Context) error {
		return c.Render(http.StatusOK, "finance.html", map[string]interface{}{"PageTitle": "Keuangan & Tagihan SPP"})
	}, requirePerm("finance.invoices.read"))
	admin.GET("/finance/fee-types", handler.AdminListFeeTypes(db), requirePerm("finance.invoices.read"))
	admin.POST("/finance/fee-types", handler.AdminCreateFeeType(db), requirePerm("finance.invoices.write"))
	admin.PUT("/finance/fee-types/:id", handler.AdminUpdateFeeType(db), requirePerm("finance.invoices.write"))
	admin.DELETE("/finance/fee-types/:id", handler.AdminDeleteFeeType(db), requirePerm("finance.invoices.write"))
	admin.GET("/finance/tariffs", handler.AdminListFeeTariffs(db), requirePerm("finance.invoices.read"))
	admin.POST("/finance/tariffs", handler.AdminUpsertFeeTariff(db), requirePerm("finance.invoices.write"))
	admin.GET("/finance/discounts", handler.AdminListStudentDiscounts(db), requirePerm("finance.invoices.read"))
	admin.POST("/finance/discounts", handler.AdminCreateStudentDiscount(db), requirePerm("finance.invoices.write"))
	admin.DELETE("/finance/discounts/:id", handler.AdminDeleteStudentDiscount(db), requirePerm("finance.invoices.write"))
	admin.POST("/finance/invoices/preview", handler.AdminPreviewGenerateInvoices(db), requirePerm("finance.invoices.write"))
	admin.POST("/finance/invoices/generate", handler.AdminGenerateClassInvoices(db), requirePerm("finance.invoices.write"))
	admin.POST("/finance/invoices/reset/preview", financeHandler.PreviewInvoiceReset, requirePerm("finance.invoices.write"))
	admin.POST("/finance/invoices/reset", financeHandler.ResetInvoices, requirePerm("finance.invoices.write"))
	admin.GET("/finance/invoices", handler.AdminListInvoices(db), requirePerm("finance.invoices.read"))
	admin.GET("/finance/classes", handler.GetClassesJSON(db), requirePerm("finance.invoices.read"))
	admin.POST("/finance/payments", handler.AdminRecordPayment(db), requirePerm("finance.payments.write"))
	admin.POST("/finance/checkout", handler.AdminCheckoutPayments(db), requirePerm("finance.payments.write"))
	admin.GET("/finance/cashier/student/:student_id", handler.AdminGetCashierStudentSummary(db), requirePerm("finance.invoices.read"))
	admin.GET("/finance/cashier/shift/current", handler.AdminGetCurrentCashierShift(db), requirePerm("finance.invoices.read"))
	admin.POST("/finance/cashier/shift/open", handler.AdminOpenCashierShift(db), requirePerm("finance.payments.write"))
	admin.POST("/finance/cashier/shift/close", handler.AdminCloseCashierShift(db), requirePerm("finance.payments.write"))
	admin.GET("/finance/cashier/shifts", handler.AdminListCashierShifts(db), requireAny("finance.reports.read", "finance.payments.write"))
	admin.GET("/finance/cashier/shifts/:id/print", handler.PrintCashierShiftReport(db), requireAny("finance.reports.read", "finance.payments.write"))
	admin.GET("/finance/void-pin/status", handler.AdminGetVoidPinStatus(db), requireAny("finance.invoices.read", "finance.payments.write"))
	admin.POST("/finance/void-pin", handler.AdminSetVoidPin(db), requireAny("system.settings.manage", "finance.coa.manage", "finance.invoices.write"))
	admin.GET("/finance/transactions", handler.AdminListTransactions(db), requirePerm("finance.invoices.read"))
	admin.POST("/finance/transactions/:id/void", handler.AdminVoidTransaction(db), requirePerm("finance.payments.write"))
	admin.GET("/finance/receipt/:receipt_no", handler.PrintPaymentReceipt(db, false), requirePerm("finance.invoices.read"))
	admin.GET("/finance/spp-card", handler.AdminGetSPPControlCard(db), requirePerm("finance.invoices.read"))
	admin.GET("/finance/export-excel", handler.AdminExportFinanceExcel(db), requirePerm("finance.reports.read"))
	admin.POST("/finance/import-excel", handler.AdminImportPaymentsExcel(db), requirePerm("finance.payments.write"))
	admin.POST("/finance/invoices/:id/remind-wa", handler.AdminSendInvoiceWAReminder(db), requirePerm("finance.invoices.write"))
	admin.GET("/finance/savings", handler.AdminListSavingsAccounts(db), requirePerm("finance.savings.read"))
	admin.GET("/finance/savings/:student_id", handler.AdminGetStudentSavingsMutations(db), requirePerm("finance.savings.read"))
	admin.POST("/finance/savings/transaction", handler.AdminSavingsTransaction(db), requirePerm("finance.savings.write"))
	admin.GET("/finance/student/:student_id", handler.AdminStudentFinanceDetailPage(db), requirePerm("finance.invoices.read"))
	admin.GET("/finance/student/:student_id/json", handler.AdminGetStudentFinanceDetail(db), requirePerm("finance.invoices.read"))
	admin.GET("/finance/ledger", handler.AdminGetAccountingLedger(db), requirePerm("finance.reports.read"))
	admin.GET("/finance/activity-logs", handler.AdminListFinanceActivityLogs(db), requirePerm("finance.reports.read"))
	admin.GET("/finance/students", handler.AdminSearchFinanceStudents(db), requirePerm("finance.invoices.read"))
	admin.GET("/finance/dashboard", handler.AdminGetFinanceDashboard(db), requirePerm("finance.reports.read"))
	admin.POST("/finance/expenses", handler.AdminCreateExpense(db), requirePerm("finance.expenses.write"))
	admin.GET("/finance/coa", financeHandler.ListCOA, requireAny("finance.reports.read", "finance.coa.manage", "finance.budget.manage"))
	admin.POST("/finance/coa", financeHandler.UpsertCOA, requirePerm("finance.coa.manage"))
	admin.DELETE("/finance/coa/:code", financeHandler.DeleteCOA, requirePerm("finance.coa.manage"))
	admin.GET("/finance/budgets", financeHandler.ListBudgets, requireAny("finance.reports.read", "finance.budget.manage"))
	admin.POST("/finance/budgets", financeHandler.CreateBudget, requirePerm("finance.budget.manage"))
	admin.PUT("/finance/budgets/:id", financeHandler.UpdateBudget, requirePerm("finance.budget.manage"))
	admin.POST("/finance/budgets/:id/approve", financeHandler.ApproveBudget, requirePerm("finance.budget.manage"))
	admin.DELETE("/finance/budgets/:id", financeHandler.DeleteBudget, requirePerm("finance.budget.manage"))
	admin.GET("/finance/gateway/orders", financeHandler.ListGatewayOrders, requirePerm("finance.invoices.read"))
	admin.POST("/finance/gateway/orders", financeHandler.CreateGatewayOrder, requirePerm("finance.invoices.write"))
	admin.POST("/finance/gateway/orders/:order_ref/simulate-pay", financeHandler.SimulateSandboxPay, requirePerm("finance.payments.write"))

	admin.GET("/ppdb", func(c echo.Context) error {
		return c.Render(http.StatusOK, "ppdb_admin.html", map[string]interface{}{"PageTitle": "PPDB Online & Auto-Billing"})
	}, requirePerm("ppdb.applicants.read"))
	admin.GET("/ppdb/overview", admissionsHandler.GetOverview, requirePerm("ppdb.applicants.read"))
	admin.GET("/ppdb/references", admissionsHandler.ListReferences, requirePerm("ppdb.applicants.read"))
	admin.GET("/ppdb/classes", handler.GetClassesJSON(db), requirePerm("ppdb.applicants.read"))
	admin.POST("/ppdb/periods", handler.AdminCreatePPDBPeriod(db), requirePerm("ppdb.applicants.write"))
	admin.GET("/ppdb/quotas", admissionsHandler.ListQuotas, requireAny("ppdb.applicants.read", "ppdb.quotas.manage"))
	admin.POST("/ppdb/quotas", admissionsHandler.UpsertQuota, requirePerm("ppdb.quotas.manage"))
	admin.GET("/ppdb/applicants", admissionsHandler.ListApplicants, requirePerm("ppdb.applicants.read"))
	admin.GET("/ppdb/applicants/:id", admissionsHandler.GetApplicantDetail, requirePerm("ppdb.applicants.read"))
	admin.POST("/ppdb/applicants/:id/status", handler.AdminUpdatePPDBStatus(db), requirePerm("ppdb.applicants.write"))
	admin.POST("/ppdb/applicants/:id/stage", admissionsHandler.AdvanceStage, requirePerm("ppdb.applicants.write"))
	admin.POST("/ppdb/applicants/:id/generate-invoice", admissionsHandler.GenerateApplicantInvoice, requireAny("ppdb.quotas.manage", "finance.invoices.write"))
	admin.POST("/ppdb/applicants/:id/documents", admissionsHandler.AdminUploadDocument, requirePerm("ppdb.applicants.write"))
	admin.POST("/ppdb/documents/:doc_id/verify", admissionsHandler.VerifyDocument, requirePerm("ppdb.applicants.write"))
	admin.POST("/ppdb/applicants/:id/convert", admissionsHandler.ConvertApplicant, requirePerm("ppdb.applicants.write"))
	admin.GET("/ppdb/applicants/:id/offer-letter", admissionsHandler.RenderOfferLetter, requirePerm("ppdb.applicants.read"))

	// SIAKAD V2 Epic 6: Parents' Evening Booking & Broadcast Wizard
	admin.GET("/portal", func(c echo.Context) error {
		return c.Render(http.StatusOK, "portal_hub.html", map[string]interface{}{"PageTitle": "Parents' Evening & Broadcast Wizard"})
	}, requireAny("portal.booking.manage", "broadcast.campaigns.manage"))
	admin.GET("/portal/references", portalHandler.AdminListReferences, requireAny("portal.booking.manage", "broadcast.campaigns.manage"))
	admin.GET("/portal/booking/events", portalHandler.AdminListBookingEvents, requirePerm("portal.booking.manage"))
	admin.POST("/portal/booking/events", portalHandler.AdminCreateBookingEvent, requirePerm("portal.booking.manage"))
	admin.DELETE("/portal/booking/events/:id", portalHandler.AdminDeleteBookingEvent, requirePerm("portal.booking.manage"))
	admin.GET("/portal/booking/events/:id/slots", portalHandler.AdminListEventSlots, requirePerm("portal.booking.manage"))
	admin.POST("/portal/booking/events/:id/generate-slots", portalHandler.AdminGenerateEventSlots, requirePerm("portal.booking.manage"))
	admin.GET("/portal/broadcasts", portalHandler.AdminListBroadcasts, requirePerm("broadcast.campaigns.manage"))
	admin.GET("/portal/broadcasts/:id", portalHandler.AdminGetBroadcastDetail, requirePerm("broadcast.campaigns.manage"))
	admin.POST("/portal/broadcasts/preview", portalHandler.AdminPreviewBroadcast, requirePerm("broadcast.campaigns.manage"))
	admin.POST("/portal/broadcasts", portalHandler.AdminCreateBroadcast, requirePerm("broadcast.campaigns.manage"))

	// Attendance, Face Registration & Prayer
	admin.GET("/attendance", app.AttendancePageHandler, requirePerm("attendance.logs.read"))
	admin.GET("/attendance/staff-export", handler.ExportStaffAttendance(db), requirePerm("attendance.logs.read"))
	admin.GET("/attendance/daily", handler.GetDailyAttendance(db), requirePerm("attendance.logs.read"))
	admin.GET("/attendance/sheet", handler.GetClassAttendanceSheet(db), requirePerm("attendance.logs.read"))
	admin.GET("/leave-requests", handler.AdminGetLeaveRequests(db), requirePerm("attendance.logs.read"))
	admin.GET("/student/calendar", handler.GetStudentCalendar(db), requireAny("attendance.logs.read", "students.basic.read"))
	admin.GET("/staff/calendar", handler.GetStaffCalendar(db), requirePerm("attendance.logs.read"))
	admin.POST("/attendance/manual", app.ManualAttendanceHandler, requirePerm("attendance.logs.write"))
	admin.POST("/attendance/staff-manual", handler.ManualStaffAttendance(db), requirePerm("attendance.logs.write"))
	admin.POST("/attendance/bulk", handler.BulkAttendance(db), requirePerm("attendance.logs.write"))
	admin.POST("/leave-requests/:id/approve", handler.AdminApproveLeaveRequest(db), requirePerm("attendance.logs.write"))
	admin.POST("/leave-requests/:id/reject", handler.AdminRejectLeaveRequest(db), requirePerm("attendance.logs.write"))

	admin.GET("/face/register/:id", handler.FaceRegisterPage(db), requirePerm("attendance.logs.write"))
	admin.GET("/face/register-staff/:id", handler.StaffFaceRegisterPage(db), requirePerm("attendance.logs.write"))
	admin.POST("/face/register", handler.RegisterFace(db), requirePerm("attendance.logs.write"))
	admin.POST("/face/save-descriptor", handler.SaveFaceDescriptor(db), requirePerm("attendance.logs.write"))
	admin.GET("/face/status", handler.GetFaceStatus(db), requireAny("attendance.logs.read", "students.basic.read"))
	admin.GET("/faces", handler.ListFaces(db), requirePerm("attendance.logs.read"))
	admin.DELETE("/face/:student_id", handler.DeleteFace(db), requirePerm("attendance.logs.write"))
	admin.DELETE("/face/staff/:staff_id", handler.DeleteStaffFace(db), requirePerm("attendance.logs.write"))
	admin.POST("/face/verify", handler.VerifyFace(db), requirePerm("attendance.logs.read"))

	admin.GET("/prayer/attendance", handler.GetPrayerAttendance(db), requirePerm("attendance.prayer.manage"))
	admin.POST("/prayer/attendance", handler.BulkPrayerAttendance(db), requirePerm("attendance.prayer.manage"))
	admin.GET("/prayer/report", handler.PrayerReport(db), requirePerm("attendance.prayer.manage"))

	// Points & Character
	admin.GET("/points", app.PointsPageHandler, requirePerm("pastoral.points.read"))
	admin.GET("/point-rules", handler.GetPointRules(db), requirePerm("pastoral.points.read"))
	admin.POST("/point-rules/add", handler.AddPointRule(db), requirePerm("pastoral.points.write"))
	admin.DELETE("/point-rules/:id", handler.DeletePointRule(db), requirePerm("pastoral.points.write"))
	admin.GET("/points/student/:id", handler.GetStudentPointProfile(db), requirePerm("pastoral.points.read"))
	admin.POST("/points/transaction", handler.AddPointTransaction(db), requirePerm("pastoral.points.write"))
	admin.GET("/points/leaderboard", handler.GetLeaderboard(db), requirePerm("pastoral.points.read"))
	admin.GET("/points/history", handler.GetPointHistory(db), requirePerm("pastoral.points.read"))
	admin.DELETE("/points/log/:id", handler.DeletePointLog(db), requirePerm("pastoral.points.delete"))
	admin.POST("/points/reset/:id", handler.ResetStudentPoints(db), requirePerm("pastoral.points.delete"))
	admin.POST("/points/reset-bulk", handler.BulkResetPoints(db), requirePerm("pastoral.points.delete"))
	admin.POST("/points/adjust", handler.AdjustStudentPoints(db), requirePerm("pastoral.points.write"))
	admin.POST("/points/adjust-bulk", handler.BulkAdjustPoints(db), requirePerm("pastoral.points.write"))
	admin.GET("/points/student-profile", func(c echo.Context) error {
		return c.Render(http.StatusOK, "student_point_profile.html", map[string]interface{}{
			"PageTitle": "Profil Poin Siswa",
		})
	}, requirePerm("pastoral.points.read"))
	admin.GET("/point-rules-v2", handler.GetPointRulesV2(db), requirePerm("pastoral.points.read"))
	admin.POST("/point-claims", handler.SubmitPointClaim(db), requirePerm("pastoral.points.write"))
	admin.GET("/point-claims", handler.GetPointClaims(db), requirePerm("pastoral.points.read"))
	admin.POST("/point-claims/:id/approve", handler.ApprovePointClaim(db), requirePerm("pastoral.points.write"))
	admin.POST("/point-claims/:id/reject", handler.RejectPointClaim(db), requirePerm("pastoral.points.write"))
	admin.GET("/point-claims-page", func(c echo.Context) error {
		return c.Render(http.StatusOK, "point_claims.html", map[string]interface{}{
			"PageTitle": "Validasi Klaim Poin",
		})
	}, requirePerm("pastoral.points.read"))
	admin.GET("/point-rewards", handler.GetPointRewards(db), requirePerm("pastoral.points.read"))
	admin.POST("/point-rewards/add", handler.AddPointReward(db), requirePerm("pastoral.points.write"))
	admin.DELETE("/point-rewards/:id", handler.DeletePointReward(db), requirePerm("pastoral.points.write"))
	admin.POST("/points/redeem", handler.RedeemReward(db), requirePerm("pastoral.points.write"))
	admin.GET("/points/search-student", handler.SearchStudent(db), requirePerm("pastoral.points.read"))
	admin.GET("/qr-generate", handler.GenerateQR(db), requireAny("students.basic.read", "pastoral.points.read"))

	// Pastoral Picker Options & Wellbeing Manager (BK 3-Tier + AES-256-GCM + ACL) (V2-019)
	admin.GET("/pastoral/student-options", pastoralHandler.ListStudentOptions, requireAny(
		"wellbeing.general_note.read", "wellbeing.counseling.read", "wellbeing.safeguarding.read",
		"medical.records.read", "medical.emergency.read", "medical.exemption.read",
		"pastoral.disciplinary.read", "pastoral.register.read", "pastoral.extracurricular.read", "pastoral.tahfidz.read",
	))
	admin.GET("/wellbeing", pastoralHandler.WellbeingPage, requireAny("wellbeing.general_note.read", "wellbeing.counseling.read", "wellbeing.safeguarding.read"))
	admin.GET("/wellbeing/counselor-options", pastoralHandler.ListWellbeingUserOptions, requireAny("wellbeing.general_note.read", "wellbeing.counseling.read", "wellbeing.safeguarding.read"))
	admin.GET("/wellbeing/cases", pastoralHandler.ListWellbeingCases, requireAny("wellbeing.general_note.read", "wellbeing.counseling.read", "wellbeing.safeguarding.read"))
	admin.POST("/wellbeing/cases", pastoralHandler.CreateWellbeingCase, requireAny("wellbeing.general_note.write", "wellbeing.counseling.write", "wellbeing.safeguarding.write"))
	admin.GET("/wellbeing/cases/:id", pastoralHandler.GetWellbeingCaseDetail, requireAny("wellbeing.general_note.read", "wellbeing.counseling.read", "wellbeing.safeguarding.read"))
	admin.PUT("/wellbeing/cases/:id", pastoralHandler.UpdateWellbeingCase, requireAny("wellbeing.general_note.write", "wellbeing.counseling.write", "wellbeing.safeguarding.write"))
	admin.POST("/wellbeing/cases/:id/notes", pastoralHandler.AddWellbeingNote, requireAny("wellbeing.general_note.write", "wellbeing.counseling.write", "wellbeing.safeguarding.write"))
	admin.POST("/wellbeing/cases/:id/acl", pastoralHandler.GrantWellbeingCaseACL, requireAny("wellbeing.counseling.write", "wellbeing.safeguarding.write"))
	admin.DELETE("/wellbeing/cases/:id/acl/:user_id", pastoralHandler.RevokeWellbeingCaseACL, requireAny("wellbeing.counseling.write", "wellbeing.safeguarding.write"))

	// Medical Centre (UKS) & Izin PJOK/Bengkel (V2-020)
	admin.GET("/medical", pastoralHandler.MedicalPage, requireAny("medical.records.read", "medical.emergency.read", "medical.exemption.read"))
	admin.GET("/medical/profiles", pastoralHandler.ListMedicalProfiles, requirePerm("medical.records.read"))
	admin.GET("/medical/profiles/:student_id", pastoralHandler.GetMedicalProfile, requireAny("medical.records.read", "medical.emergency.read"))
	admin.PUT("/medical/profiles/:student_id", pastoralHandler.UpsertMedicalProfile, requirePerm("medical.records.write"))
	admin.GET("/medical/visits", pastoralHandler.ListUKSVisits, requirePerm("medical.records.read"))
	admin.POST("/medical/visits", pastoralHandler.CreateUKSVisit, requirePerm("medical.records.write"))
	admin.GET("/medical/exemptions", pastoralHandler.ListActivityExemptions, requireAny("medical.exemption.read", "medical.records.read", "medical.emergency.read"))
	admin.POST("/medical/exemptions", pastoralHandler.CreateActivityExemption, requireAny("medical.exemption.write", "medical.records.write"))
	admin.PUT("/medical/exemptions/:id/toggle", pastoralHandler.ToggleActivityExemption, requireAny("medical.exemption.write", "medical.records.write"))

	// Ekskul Berkuota, Kohort Khusus & Sanksi Formal (V2-021)
	admin.GET("/pastoral", pastoralHandler.PastoralAffairsPage, requireAny("pastoral.extracurricular.read", "pastoral.register.read", "pastoral.disciplinary.read"))
	admin.GET("/pastoral/extracurriculars", pastoralHandler.ListExtracurricularsWithQuota, requirePerm("pastoral.extracurricular.read"))
	admin.PUT("/pastoral/extracurriculars/:id/quota", pastoralHandler.UpdateExtracurricularQuota, requirePerm("pastoral.extracurricular.write"))
	admin.GET("/pastoral/extracurriculars/enrollments", pastoralHandler.ListExtracurricularEnrollments, requirePerm("pastoral.extracurricular.read"))
	admin.POST("/pastoral/extracurriculars/enroll", pastoralHandler.EnrollExtracurricular, requirePerm("pastoral.extracurricular.write"))
	admin.POST("/pastoral/extracurriculars/enrollments/:id/withdraw", pastoralHandler.WithdrawExtracurricular, requirePerm("pastoral.extracurricular.write"))
	admin.GET("/pastoral/extracurriculars/attendances", pastoralHandler.ListExtracurricularAttendances, requirePerm("pastoral.extracurricular.read"))
	admin.POST("/pastoral/extracurriculars/attendances", pastoralHandler.SaveExtracurricularAttendance, requirePerm("pastoral.extracurricular.write"))
	admin.GET("/pastoral/registers", pastoralHandler.ListCustomRegisters, requirePerm("pastoral.register.read"))
	admin.POST("/pastoral/registers", pastoralHandler.CreateCustomRegister, requirePerm("pastoral.register.write"))
	admin.PUT("/pastoral/registers/:id", pastoralHandler.UpdateCustomRegister, requirePerm("pastoral.register.write"))
	admin.GET("/pastoral/registers/:id/members", pastoralHandler.ListCustomRegisterMembers, requirePerm("pastoral.register.read"))
	admin.POST("/pastoral/registers/:id/members", pastoralHandler.AddCustomRegisterMember, requirePerm("pastoral.register.write"))
	admin.DELETE("/pastoral/registers/:id/members/:student_id", pastoralHandler.RemoveCustomRegisterMember, requirePerm("pastoral.register.write"))
	admin.GET("/pastoral/disciplinary", pastoralHandler.ListDisciplinaryActions, requirePerm("pastoral.disciplinary.read"))
	admin.POST("/pastoral/disciplinary", pastoralHandler.CreateDisciplinaryAction, requirePerm("pastoral.disciplinary.write"))
	admin.PUT("/pastoral/disciplinary/:id", pastoralHandler.UpdateDisciplinaryAction, requirePerm("pastoral.disciplinary.write"))
	admin.DELETE("/pastoral/disciplinary/:id", pastoralHandler.DeleteDisciplinaryAction, requirePerm("pastoral.disciplinary.write"))
	admin.POST("/pastoral/disciplinary/upload", pastoralHandler.UploadDisciplinaryFile, requirePerm("pastoral.disciplinary.write"))
	admin.PUT("/pastoral/disciplinary/:id/ack", pastoralHandler.AcknowledgeDisciplinaryAction, requirePerm("pastoral.disciplinary.write"))

	// Tahfidz & Mutabaah Yaumiyah (V2-022)
	admin.GET("/tahfidz", pastoralHandler.TahfidzPage, requirePerm("pastoral.tahfidz.read"))
	admin.GET("/tahfidz/logs", pastoralHandler.ListTahfidzLogs, requirePerm("pastoral.tahfidz.read"))
	admin.POST("/tahfidz/logs", pastoralHandler.CreateTahfidzLog, requirePerm("pastoral.tahfidz.write"))
	admin.DELETE("/tahfidz/logs/:id", pastoralHandler.DeleteTahfidzLog, requirePerm("pastoral.tahfidz.write"))
	admin.GET("/tahfidz/students/:student_id/summary", pastoralHandler.GetStudentTahfidzSummary, requirePerm("pastoral.tahfidz.read"))

	// Reports & Composite Scoring
	admin.GET("/reports", app.ReportsPageHandler, requirePerm("reports.general.read"))
	admin.GET("/report/daily", handler.DailyReport(db), requirePerm("reports.general.read"))
	admin.GET("/report/weekly", handler.WeeklyReport(db), requirePerm("reports.general.read"))
	admin.GET("/report/monthly", handler.MonthlyReport(db), requirePerm("reports.general.read"))
	admin.GET("/scoring/attendance-index", handler.CalculateAttendanceIndex(db), requirePerm("pastoral.points.read"))
	admin.POST("/scoring/achievement/submit", handler.SubmitAchievement(db), requirePerm("pastoral.points.write"))
	admin.POST("/scoring/achievement/approve", handler.ApproveAchievement(db), requirePerm("pastoral.points.write"))
	admin.GET("/scoring/achievement/pending", handler.GetPendingAchievements(db), requirePerm("pastoral.points.read"))
	admin.GET("/scoring/composite", handler.GetCompositeScores(db), requirePerm("pastoral.points.read"))
	admin.GET("/composite-scores/leaderboard", handler.GetCompositeScores(db), requirePerm("pastoral.points.read"))
	admin.POST("/composite-scores/recalculate-all", handler.RecalculateAllCompositeScores(db), requirePerm("pastoral.points.write"))
	e.GET("/api/composite-scores/leaderboard", handler.GetCompositeScores(db), appMiddleware.AdminAuth(db), requirePerm("pastoral.points.read"))
	e.POST("/api/composite-scores/recalculate-all", handler.RecalculateAllCompositeScores(db), appMiddleware.AdminAuth(db), requirePerm("pastoral.points.write"))
	admin.POST("/scoring/violation/record", handler.RecordViolation(db), requirePerm("pastoral.points.write"))
	admin.GET("/scoring/violation/list", handler.GetStudentViolations(db), requirePerm("pastoral.points.read"))
	admin.POST("/scoring/redemption/submit", handler.SubmitRedemption(db), requirePerm("pastoral.points.write"))
	admin.POST("/scoring/redemption/verify", handler.VerifyRedemption(db), requirePerm("pastoral.points.write"))
	admin.GET("/scoring/redemption/pending", handler.GetPendingRedemptions(db), requirePerm("pastoral.points.read"))

	// Dual-Track Point System V2
	admin.GET("/v2/achievement-rules", handler.GetAchievementRules(db), requirePerm("pastoral.points.read"))
	admin.GET("/v2/violation-rules", handler.GetViolationRules(db), requirePerm("pastoral.points.read"))
	admin.POST("/v2/achievement-rule/add", handler.AddAchievementRule(db), requirePerm("pastoral.points.write"))
	admin.POST("/v2/achievement-rule/update/:id", handler.UpdateAchievementRule(db), requirePerm("pastoral.points.write"))
	admin.DELETE("/v2/achievement-rule/:id", handler.DeleteAchievementRule(db), requirePerm("pastoral.points.write"))
	admin.POST("/v2/achievement-rule/toggle/:id", handler.ToggleAchievementRuleStatus(db), requirePerm("pastoral.points.write"))
	admin.POST("/v2/violation-rule/add", handler.AddViolationRule(db), requirePerm("pastoral.points.write"))
	admin.POST("/v2/violation-rule/update/:id", handler.UpdateViolationRule(db), requirePerm("pastoral.points.write"))
	admin.DELETE("/v2/violation-rule/:id", handler.DeleteViolationRule(db), requirePerm("pastoral.points.write"))
	admin.POST("/v2/violation-rule/toggle/:id", handler.ToggleViolationRuleStatus(db), requirePerm("pastoral.points.write"))
	admin.GET("/v2/achievement-rules/export", handler.ExportAchievementRules(db), requirePerm("pastoral.points.read"))
	admin.POST("/v2/achievement-rules/import", handler.ImportAchievementRules(db), requirePerm("pastoral.points.write"))
	admin.GET("/v2/violation-rules/export", handler.ExportViolationRules(db), requirePerm("pastoral.points.read"))
	admin.POST("/v2/violation-rules/import", handler.ImportViolationRules(db), requirePerm("pastoral.points.write"))
	admin.GET("/v2/student/:id/points", handler.GetStudentDualPointProfile(db), requirePerm("pastoral.points.read"))
	admin.GET("/v2/student-detail", func(c echo.Context) error {
		id := c.QueryParam("id")
		if id == "" {
			id = c.Param("id")
		}
		c.SetParamNames("id")
		c.SetParamValues(id)
		return handler.GetStudentDualPointProfile(db)(c)
	}, requirePerm("pastoral.points.read"))
	admin.POST("/v2/student/achievement", handler.AddAchievementPoint(db), requirePerm("pastoral.points.write"))
	admin.POST("/v2/student/violation", handler.AddViolationPoint(db), requirePerm("pastoral.points.write"))
	admin.DELETE("/v2/achievement/:id", handler.DeleteAchievementPoint(db), requirePerm("pastoral.points.delete"))
	admin.DELETE("/v2/violation/:id", handler.DeleteViolationPoint(db), requirePerm("pastoral.points.delete"))
	admin.GET("/v2/leaderboard", handler.GetDualPointLeaderboard(db), requirePerm("pastoral.points.read"))
	admin.GET("/v2/class-summary", handler.GetClassDualPointSummary(db), requirePerm("pastoral.points.read"))
	admin.GET("/v2/recent-activities", handler.GetDualPointRecentActivities(db), requirePerm("pastoral.points.read"))

	admin.GET("/dual-point/dashboard", func(c echo.Context) error { return c.Render(http.StatusOK, "admin_dual_point_dashboard.html", nil) }, requirePerm("pastoral.points.read"))
	admin.GET("/dual-point/input", func(c echo.Context) error { return c.Render(http.StatusOK, "admin_dual_point_input.html", nil) }, requirePerm("pastoral.points.write"))
	admin.GET("/dual-point/leaderboard", func(c echo.Context) error { return c.Render(http.StatusOK, "admin_dual_point_leaderboard.html", nil) }, requirePerm("pastoral.points.read"))
	admin.GET("/dual-point/reports", func(c echo.Context) error { return c.Render(http.StatusOK, "admin_dual_point_reports.html", nil) }, requirePerm("pastoral.points.read"))
	admin.GET("/dual-point/student/:id", func(c echo.Context) error {
		return c.Render(http.StatusOK, "admin_dual_point_student_detail.html", nil)
	}, requirePerm("pastoral.points.read"))
	admin.GET("/dual-point/rules", func(c echo.Context) error { return c.Render(http.StatusOK, "admin_dual_point_rules.html", nil) }, requirePerm("pastoral.points.read"))

	// English Daily Quest Admin
	admin.GET("/english/quest", handler.GetTodayEnglishQuest(db), requirePerm("reports.general.read"))
	admin.POST("/english/quest", handler.CreateEnglishQuest(db), requireAny("reports.general.read", "academic.master.write"))
	admin.GET("/english/submissions", handler.GetEnglishSubmissions(db), requirePerm("reports.general.read"))
	admin.POST("/english/submissions/:id/review", handler.ReviewEnglishSubmission(db), requireAny("reports.general.read", "academic.master.write"))
	admin.GET("/english/leaderboard", handler.GetEnglishLeaderboard(db), requirePerm("reports.general.read"))
	admin.GET("/english/progress", handler.GetEnglishProgressReport(db), requirePerm("reports.general.read"))

	// === SARPRAS (ASSET MANAGEMENT) ROUTES ===
	sarpras := admin.Group("/sarpras")
	sarpras.GET("", handler.SarprasPage(db), requirePerm("sarpras.assets.read"))
	sarpras.GET("/dashboard", handler.SarprasPage(db), requirePerm("sarpras.assets.read"))
	sarpras.GET("/categories", handler.SarprasPage(db), requirePerm("sarpras.assets.read"))
	sarpras.GET("/funding", handler.SarprasPage(db), requirePerm("sarpras.assets.read"))
	sarpras.GET("/locations", handler.SarprasPage(db), requirePerm("sarpras.assets.read"))
	sarpras.GET("/assets", handler.SarprasPage(db), requirePerm("sarpras.assets.read"))
	sarpras.GET("/asset/add", handler.SarprasPage(db), requirePerm("sarpras.assets.write"))
	sarpras.GET("/asset/:id", handler.SarprasPage(db), requirePerm("sarpras.assets.read"))
	sarpras.GET("/borrowings", handler.SarprasPage(db), requirePerm("sarpras.assets.read"))
	sarpras.GET("/maintenance", handler.SarprasPage(db), requirePerm("sarpras.assets.read"))

	sarprasAPI := sarpras.Group("/api")
	sarprasAPI.GET("/categories", handler.GetAssetCategories(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.POST("/category/add", handler.AddAssetCategory(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.POST("/category/update/:id", handler.UpdateAssetCategory(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.DELETE("/category/:id", handler.DeleteAssetCategory(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.GET("/funding-sources", handler.GetAssetFundingSources(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.POST("/funding-source/add", handler.AddAssetFundingSource(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.POST("/funding-source/update/:id", handler.UpdateAssetFundingSource(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.DELETE("/funding-source/:id", handler.DeleteAssetFundingSource(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.GET("/locations", handler.GetAssetLocations(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.POST("/location/add", handler.AddAssetLocation(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.POST("/location/update/:id", handler.UpdateAssetLocation(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.DELETE("/location/:id", handler.DeleteAssetLocation(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.GET("/assets", handler.GetAssets(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.GET("/asset/:id", handler.GetAssetByID(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.POST("/asset/add", handler.AddAsset(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.POST("/asset/update/:id", handler.UpdateAsset(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.DELETE("/asset/:id", handler.DeleteAsset(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.GET("/asset/:id/qr", handler.GenerateAssetQRCode(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.GET("/stats", handler.GetAssetStats(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.GET("/asset/export-excel", handler.ExportAssetsExcel(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.GET("/asset/template-excel", handler.DownloadAssetTemplateExcel(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.POST("/asset/import-excel", handler.ImportAssetsExcel(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.GET("/borrowings", handler.GetAssetBorrowings(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.POST("/borrowing/create", handler.CreateAssetBorrowing(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.POST("/borrowing/:id/approve", handler.ApproveAssetBorrowing(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.POST("/borrowing/:id/reject", handler.RejectAssetBorrowing(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.POST("/borrowing/:id/return", handler.ReturnAssetBorrowing(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.GET("/tickets", handler.GetMaintenanceTickets(db), requirePerm("sarpras.assets.read"))
	sarprasAPI.POST("/ticket/create", handler.CreateMaintenanceTicket(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.POST("/ticket/:id/update", handler.UpdateMaintenanceTicketStatus(db), requirePerm("sarpras.assets.write"))
	sarprasAPI.DELETE("/ticket/:id", handler.DeleteMaintenanceTicket(db), requirePerm("sarpras.assets.write"))

	// Public scan endpoint (for QR code scanning)
	e.GET("/sarpras/scan", handler.ScanAssetQRCode(db), handler.DeviceAuth(db))

	// --- OPERATOR ROUTES ---
	serveEmbedPage := func(path string) echo.HandlerFunc {
		return func(c echo.Context) error {
			data, err := fs.ReadFile(viewsFS, path)
			if err != nil {
				return c.String(http.StatusNotFound, "Page not found")
			}
			// Inject canonical version string into non-template static views without altering Go template braces in JS.
			data = bytes.ReplaceAll(data, []byte("__APP_VERSION__"), []byte(version.String()))
			return c.HTMLBlob(http.StatusOK, data)
		}
	}

	e.GET("/operator/login", serveEmbedPage("views/mobile/login.html"))
	e.POST("/api/operator/login", handler.OperatorLogin(db), appMiddleware.AuthRateLimiter())
	e.POST("/api/operator/logout", handler.OperatorLogout(db))

	operatorPages := e.Group("/operator")
	operatorPages.Use(handler.OperatorAuth(db))
	operatorPages.GET("/dashboard", serveEmbedPage("views/mobile/dashboard.html"))
	operatorPages.GET("/scan", serveEmbedPage("views/mobile/scan.html"))
	operatorPages.GET("/manual", serveEmbedPage("views/mobile/manual.html"))
	operatorPages.GET("/profile", serveEmbedPage("views/mobile/profile.html"))

	operatorAPI := e.Group("/api/operator")
	operatorAPI.Use(handler.OperatorAuth(db))
	operatorAPI.GET("/prayer-stats", handler.GetOperatorPrayerStats(db))
	operatorAPI.POST("/scan-qr", handler.ScanQR(db))
	operatorAPI.GET("/classes", handler.GetClasses(db))
	operatorAPI.GET("/recent-logs", handler.GetRecentPrayerLogs(db))
	operatorAPI.GET("/students", handler.GetPrayerAttendance(db))
	operatorAPI.POST("/prayer-attendance", handler.BulkPrayerAttendance(db))
	operatorAPI.GET("/profile", handler.GetOperatorProfile(db))
	operatorAPI.PUT("/profile", handler.UpdateOperatorProfile(db))
	operatorAPI.PUT("/password", handler.ChangeOperatorPassword(db))

	// --- GURU / TEACHER PORTAL ROUTES ---
	serveTeacherPage := func(name string) echo.HandlerFunc {
		return serveEmbedPage("views/teacher/" + name)
	}

	e.GET("/guru/login", func(c echo.Context) error {
		if cookie, err := c.Cookie(handler.TeacherSessionCookie); err == nil && cookie.Value != "" {
			var staffID int
			if db.QueryRow("SELECT staff_id FROM teacher_sessions WHERE token = ? AND expires_at > CURRENT_TIMESTAMP", cookie.Value).Scan(&staffID) == nil {
				return c.Redirect(http.StatusSeeOther, "/guru/dashboard")
			}
		}
		return serveTeacherPage("login.html")(c)
	})
	e.POST("/api/guru/login", handler.TeacherLogin(db), appMiddleware.AuthRateLimiter())
	e.GET("/guru/logout", handler.TeacherLogout(db))
	e.POST("/guru/logout", handler.TeacherLogout(db))
	e.POST("/api/guru/logout", handler.TeacherLogout(db))

	guruPages := e.Group("/guru", handler.TeacherAuth(db))
	guruPages.GET("", func(c echo.Context) error { return c.Redirect(http.StatusSeeOther, "/guru/dashboard") })
	guruPages.GET("/dashboard", serveTeacherPage("dashboard.html"))
	guruPages.GET("/class/:id", serveTeacherPage("class_detail.html"))
	guruPages.GET("/homeroom/report-card/print/:student_id", handler.PrintReportCardPage(db, false))

	guruAPI := e.Group("/api/guru", handler.TeacherAuth(db))
	guruAPI.GET("/profile", handler.GetTeacherProfile(db))
	guruAPI.GET("/leave-requests", hrHandler.TeacherListLeaveRequests)
	guruAPI.POST("/leave-requests", hrHandler.TeacherCreateLeaveRequest)
	guruAPI.GET("/cover-assignments", hrHandler.TeacherListCoverAssignments)
	guruAPI.GET("/homeroom-status", handler.GetTeacherHomeroomStatus(db))
	guruAPI.GET("/timetable", handler.GetTeacherTimetable(db))
	guruAPI.PUT("/password", handler.TeacherChangePassword(db))
	guruAPI.GET("/meetings/:assignment_id", handler.GetTeacherMeetings(db))
	guruAPI.POST("/meetings", handler.CreateTeacherMeeting(db))
	guruAPI.GET("/journals", handler.GetTeacherJournals(db))
	guruAPI.POST("/journals", handler.CreateTeacherJournal(db))
	guruAPI.PUT("/journals/:id", handler.UpdateTeacherJournal(db))
	guruAPI.POST("/journals/:id/submit", handler.SubmitTeacherJournal(db))
	guruAPI.GET("/calendar", handler.GetAcademicCalendar(db))
	guruAPI.GET("/meetings/:meeting_id/attendance", handler.GetMeetingAttendance(db))
	guruAPI.GET("/meetings/:meeting_id/discussions", handler.ListLMSDiscussions(db))
	guruAPI.POST("/discussions", handler.CreateLMSDiscussion(db))
	guruAPI.POST("/discussions/:id/comments", handler.CreateLMSDiscussionComment(db))
	guruAPI.POST("/discussions/:id/toggle", handler.ToggleLMSDiscussion(db))
	guruAPI.POST("/discussions/reactions", handler.ToggleLMSReaction(db))
	guruAPI.DELETE("/discussions/comments/:id", handler.DeleteLMSDiscussionComment(db))
	guruAPI.GET("/notifications", handler.GetTeacherNotifications(db))
	guruAPI.POST("/notifications/read-all", handler.MarkAllTeacherNotificationsRead(db))
	guruAPI.POST("/notifications/:id/read", handler.MarkTeacherNotificationRead(db))
	guruAPI.GET("/agenda", handler.GetUnifiedCalendar(db))
	guruAPI.GET("/question-bank", handler.GetQuestionBank(db))
	guruAPI.POST("/question-bank", handler.CreateBankQuestion(db))
	guruAPI.DELETE("/question-bank/:id", handler.DeleteBankQuestion(db))
	guruAPI.POST("/quizzes/from-bank", handler.AddBankQuestionToQuiz(db))
	guruAPI.GET("/assignments/:id/export-excel", handler.ExportAssignmentGradesExcel(db))
	guruAPI.GET("/meetings/:meeting_id/attendance/export-excel", handler.ExportMeetingAttendanceExcel(db))
	guruAPI.POST("/meetings/:meeting_id/attendance", handler.SaveMeetingAttendance(db))
	guruAPI.POST("/materials", handler.AddMeetingMaterial(db, storageService))
	guruAPI.DELETE("/materials/:id", handler.DeleteMeetingMaterial(db, storageService))
	guruAPI.POST("/assignments", handler.CreateMeetingAssignment(db))
	guruAPI.GET("/assignments/:id/submissions", handler.GetAssignmentSubmissions(db))
	guruAPI.POST("/submissions/grade", handler.GradeSubmission(db))
	guruAPI.GET("/gradebook/:assignment_id", handler.GetTeacherGradebook(db))
	guruAPI.GET("/gradebook/:assignment_id/export-excel", handler.ExportTeacherGradebookExcel(db))
	guruAPI.GET("/subject-grades/:assignment_id", handler.GetTeacherSubjectGrades(db))
	guruAPI.POST("/subject-grades/:assignment_id", handler.SaveTeacherSubjectGrades(db))
	guruAPI.POST("/subject-grades/:assignment_id/sync-lms", handler.SyncLMSGradesToSubjectGrades(db))
	guruAPI.GET("/extracurriculars", handler.AdminListExtracurriculars(db))
	guruAPI.GET("/extracurriculars/class/:class_id", handler.GetClassStudentExtracurriculars(db))
	guruAPI.POST("/extracurriculars/student", handler.SaveStudentExtracurricular(db))
	guruAPI.GET("/p5-projects", handler.AdminListP5Projects(db))
	guruAPI.GET("/p5-assessments", handler.GetClassP5Assessments(db))
	guruAPI.POST("/p5-assessments", handler.SaveClassP5Assessments(db))
	guruAPI.GET("/homeroom/class/:class_id", handler.GetHomeroomDashboardData(db))
	guruAPI.POST("/homeroom/class/:class_id/report-cards", handler.SaveHomeroomReportCards(db))
	guruAPI.POST("/homeroom/report-cards/:id/unpublish", handler.UnpublishHomeroomReportCard(db))
	guruAPI.GET("/homeroom/class/:class_id/leger-excel", handler.ExportHomeroomLegerExcel(db))
	guruAPI.GET("/pkl/mentorships", handler.GetTeacherPKLMentorships(db))
	guruAPI.POST("/pkl/placements/:id/grade", handler.GradePKLPlacement(db))
	guruAPI.POST("/pkl/journals/:id/approve", handler.ApprovePKLJournal(db))
	guruAPI.GET("/learning-objectives", academicHandler.ListLearningObjectives)
	guruAPI.POST("/learning-objectives", academicHandler.CreateLearningObjective(true))
	guruAPI.GET("/assessment-plans", academicHandler.ListAssessmentPlans(true))
	guruAPI.POST("/assessment-plans", academicHandler.CreateAssessmentPlan(true))
	guruAPI.GET("/tp-scores/:assignment_id", academicHandler.GetTPMatrix(true))
	guruAPI.POST("/tp-scores/:assignment_id", academicHandler.SaveTPScores(true))
	guruAPI.POST("/erapor/describe/:assignment_id", academicHandler.GenerateDescriptions(true))
	guruAPI.GET("/erapor/export/:assignment_id", academicHandler.ExportEraporTemplateExcel(true))
	guruAPI.POST("/erapor/import/:assignment_id", academicHandler.ImportEraporLegerExcel(true))
	guruAPI.GET("/p5-sub-elements", academicHandler.ListP5SubElements)
	guruAPI.POST("/p5-sub-elements/scores", academicHandler.SaveP5SubElementScores)
	guruAPI.GET("/pkl/v2/placements", academicHandler.ListPKLPlacements(true))
	guruAPI.POST("/pkl/v2/placements/:id/grade", academicHandler.GradePKLPlacementDual(true))
	guruAPI.POST("/quizzes", handler.CreateMeetingQuiz(db))
	guruAPI.GET("/quizzes/:id/questions", handler.GetQuizQuestions(db))
	guruAPI.POST("/quizzes/questions", handler.AddQuizQuestion(db))
	guruAPI.DELETE("/quizzes/questions/:id", handler.DeleteQuizQuestion(db))
	guruAPI.DELETE("/quizzes/:id", handler.DeleteMeetingQuiz(db))
	guruAPI.GET("/quizzes/:id/attempts", handler.GetQuizAttempts(db))
	guruAPI.GET("/tahfidz/students", pastoralHandler.ListStudentOptions)
	guruAPI.GET("/tahfidz/logs", pastoralHandler.ListTahfidzLogs)
	guruAPI.POST("/tahfidz/logs", pastoralHandler.TeacherCreateTahfidzLog)
	guruAPI.DELETE("/tahfidz/logs/:id", pastoralHandler.TeacherDeleteTahfidzLog)

	// --- STUDENT PORTAL ROUTES ---
	serveStudentPage := func(name string) echo.HandlerFunc {
		return serveEmbedPage("views/student/" + name)
	}

	e.GET("/student/login", func(c echo.Context) error {
		if cookie, err := c.Cookie(handler.StudentSessionCookie); err == nil && cookie.Value != "" {
			var sid string
			if db.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key = ?",
				"student_session_"+cookie.Value).Scan(&sid) == nil {
				return c.Redirect(http.StatusSeeOther, "/student/app")
			}
		}
		return serveStudentPage("login.html")(c)
	})
	e.POST("/api/student/login", handler.StudentLogin(db), appMiddleware.AuthRateLimiter())
	e.GET("/api/ppdb/active", handler.PublicGetActivePPDB(db))
	e.GET("/api/ppdb/options", admissionsHandler.PublicListOptions)
	e.POST("/api/ppdb/register", handler.PublicSubmitPPDB(db))
	e.GET("/api/ppdb/status", admissionsHandler.PublicCheckStatus)
	e.POST("/api/ppdb/documents", admissionsHandler.PublicUploadDocument)
	e.GET("/api/ppdb/gateway/orders", financeHandler.PublicListPPDBGatewayOrders)
	e.POST("/api/ppdb/gateway/orders", financeHandler.PublicCreatePPDBGatewayOrder)
	e.GET("/ppdb", func(c echo.Context) error {
		type majorOpt struct {
			ID   int
			Name string
		}
		var majors []majorOpt
		if rows, err := db.Query("SELECT id, name FROM majors ORDER BY name ASC"); err == nil {
			defer rows.Close()
			for rows.Next() {
				var m majorOpt
				if rows.Scan(&m.ID, &m.Name) == nil {
					majors = append(majors, m)
				}
			}
		}
		return c.Render(http.StatusOK, "ppdb.html", map[string]interface{}{"Majors": majors})
	})
	e.GET("/api/exam-verify/:token", handler.VerifyExamCardQR(db))
	e.POST("/api/student/logout", handler.StudentLogout(db))

	// --- REVERSE OTP & MAGIC LINK AUTHENTICATION ROUTES ---
	e.POST("/api/auth/magic-request", handler.RequestMagicLogin(db), appMiddleware.AuthRateLimiter())
	e.GET("/api/auth/magic-status", handler.CheckMagicStatus(db), appMiddleware.AuthRateLimiter())
	e.GET("/auth/magic", handler.ConsumeMagicLink(db), appMiddleware.AuthRateLimiter())
	e.POST("/api/webhook/whatsapp", handler.HandleWhatsAppWebhook(db), appMiddleware.AuthRateLimiter())
	e.POST("/api/webhook/onesender", handler.HandleWhatsAppWebhook(db), appMiddleware.AuthRateLimiter())
	e.POST("/api/webhook/payment", financeHandler.HandlePaymentWebhook)
	e.POST("/api/webhook/payment/:provider", financeHandler.HandlePaymentWebhook)

	// Parent Portal Standalone & Multi-Child APIs
	serveParentPage := func(name string) echo.HandlerFunc {
		return serveEmbedPage("views/parent/" + name)
	}
	e.GET("/parent", func(c echo.Context) error { return c.Redirect(http.StatusSeeOther, "/parent/app") })
	e.GET("/parent/login", func(c echo.Context) error {
		if ck, err := c.Cookie(v2Portal.ParentSessionCookie); err == nil && ck.Value != "" {
			if _, sErr := portalHandler.Service().ResolveSession(c.Request().Context(), ck.Value); sErr == nil {
				return c.Redirect(http.StatusSeeOther, "/parent/app")
			}
		}
		return serveParentPage("login.html")(c)
	})
	e.POST("/api/parent/login", portalHandler.Login, appMiddleware.AuthRateLimiter())
	e.POST("/api/parent/logout", portalHandler.Logout)
	e.GET("/api/parent/info", portalHandler.GetParentInfo)

	parentPages := e.Group("/parent", portalHandler.RequireParentAuth)
	parentPages.GET("/app", serveParentPage("app.html"))

	parentAPI := e.Group("/api/parent", portalHandler.RequireParentAuth)
	parentAPI.POST("/switch-child", portalHandler.SwitchActiveChild)
	parentAPI.GET("/overview", portalHandler.GetOverview)
	parentAPI.PUT("/pin", portalHandler.ChangePIN)
	parentAPI.POST("/gateway/orders", portalHandler.CreateGatewayOrder)
	parentAPI.GET("/bookings", portalHandler.ParentListBookings)
	parentAPI.POST("/bookings/slots/:slot_id/book", portalHandler.ParentBookSlot)
	parentAPI.POST("/bookings/slots/:slot_id/cancel", portalHandler.ParentCancelSlot)

	// Weather API (public, proxied from backend to hide API key)
	e.GET("/api/weather/current", handler.WeatherCurrent())
	e.GET("/api/weather/forecast", handler.WeatherForecast())

	studentPages := e.Group("/student")
	studentPages.Use(handler.StudentAuth(db))
	studentPages.GET("", func(c echo.Context) error { return c.Redirect(http.StatusSeeOther, "/student/app") })
	studentPages.GET("/app", serveStudentPage("app.html"))
	studentPages.GET("/dashboard", serveStudentPage("app.html"))
	studentPages.GET("/presensi", serveStudentPage("app.html"))
	studentPages.GET("/qr", serveStudentPage("app.html"))
	studentPages.GET("/profil", serveStudentPage("app.html"))
	studentPages.GET("/belajar", serveStudentPage("app.html"))
	studentPages.GET("/lms", serveStudentPage("app.html"))
	studentPages.GET("/keuangan", serveStudentPage("app.html"))
	studentPages.GET("/akademik", serveStudentPage("app.html"))
	studentPages.GET("/pkl", serveStudentPage("app.html"))
	studentPages.GET("/ekskul", serveStudentPage("app.html"))
	studentPages.GET("/alumni", serveStudentPage("app.html"))
	studentPages.GET("/muslim-corner", serveStudentPage("muslim_corner.html"))
	studentPages.GET("/report-card/print", handler.PrintReportCardPage(db, true))
	studentPages.GET("/exam-card/print", handler.PrintStudentExamCard(db))
	studentPages.GET("/finance/receipt/:receipt_no", handler.PrintPaymentReceipt(db, true))

	activeStudentOnly := handler.RequireActiveStudent()
	studentAPI := e.Group("/api/student")
	studentAPI.Use(handler.StudentAuth(db))
	studentAPI.GET("/dashboard", handler.GetStudentDashboard(db))
	studentAPI.GET("/report-cards", handler.GetStudentPublishedReportCards(db))
	studentAPI.GET("/academic-highlights", studentPortalHandler.GetAcademicHighlights)
	studentAPI.GET("/extracurriculars", studentPortalHandler.GetExtracurriculars)
	studentAPI.POST("/extracurriculars/enroll", studentPortalHandler.EnrollExtracurricular, activeStudentOnly)
	studentAPI.GET("/points/v2", studentPortalHandler.GetPointsV2)
	studentAPI.GET("/medical-safety", studentPortalHandler.GetMedicalSafety)
	studentAPI.GET("/pkl", handler.GetStudentPKL(db))
	studentAPI.POST("/pkl/journals", handler.CreateStudentPKLJournal(db), activeStudentOnly)
	studentAPI.GET("/invoices", handler.GetStudentInvoices(db))
	studentAPI.GET("/finance/gateway/orders", financeHandler.StudentListGatewayOrders)
	studentAPI.POST("/finance/gateway/orders", financeHandler.StudentCreateGatewayOrder)
	studentAPI.GET("/savings", handler.GetStudentSavings(db))
	studentAPI.GET("/exam-card/status", handler.GetStudentExamCardStatus(db))
	studentAPI.GET("/profile", studentPortalHandler.GetProfile)
	studentAPI.PUT("/profile", handler.UpdateStudentPortalProfile(db))
	studentAPI.GET("/buku-induk/request", handler.GetStudentBukuIndukRequest(db))
	studentAPI.POST("/buku-induk/request", handler.SubmitStudentBukuIndukRequest(db), activeStudentOnly)
	studentAPI.POST("/photo", handler.UploadStudentPhoto(db))
	studentAPI.PUT("/pin", handler.ChangeStudentPIN(db))
	studentAPI.GET("/qrcard", handler.GetMyQRCard(db))
	studentAPI.GET("/calendar", handler.GetMyCalendar(db))
	studentAPI.GET("/points", handler.GetMyPoints(db))
	studentAPI.GET("/claim-rules", handler.GetStudentClaimRules(db))
	studentAPI.GET("/claims", handler.GetMyClaimsHistory(db))
	studentAPI.POST("/claims", handler.SubmitStudentClaim(db), activeStudentOnly)
	studentAPI.POST("/announcement/:id/read", handler.MarkAnnouncementRead(db))
	studentAPI.POST("/announcements/read-all", handler.MarkAllAnnouncementsRead(db))
	studentAPI.GET("/doa", handler.GetDailyPrayers())
	// Muslim Corner (Ahmad Sanusi Open API proxy)
	studentAPI.GET("/muslim/status", handler.GetMuslimStatus())
	studentAPI.GET("/muslim/doa/kategori", handler.GetMuslimDoaCategories())
	studentAPI.GET("/muslim/doa/kategori/:slug", handler.GetMuslimDoaByCategory())
	studentAPI.GET("/muslim/doa/search", handler.SearchMuslimDoa())
	studentAPI.GET("/muslim/doa/:id", handler.GetMuslimDoaDetail())
	studentAPI.GET("/muslim/quran/daily", handler.GetMuslimQuranDaily())
	studentAPI.GET("/muslim/quran/surah", handler.GetMuslimQuranSurahs())
	studentAPI.GET("/muslim/quran/surah/:id/ayat", handler.GetMuslimQuranSurahAyahs())
	studentAPI.GET("/muslim/quran/surah/:id/audio", handler.GetMuslimQuranSurahAudio())
	studentAPI.GET("/muslim/hadits/daily", handler.GetMuslimHaditsDaily())
	studentAPI.GET("/muslim/sholat", handler.GetMuslimPrayerSchedule())
	studentAPI.GET("/muslim/sholat/bulan", handler.GetMuslimPrayerMonth())
	studentAPI.GET("/muslim/kiblat", handler.GetMuslimQibla())
	studentAPI.GET("/muslim/kalender", handler.GetMuslimCalendarToday())
	studentAPI.GET("/muslim/puasa", handler.GetMuslimFastingSchedule())
	studentAPI.GET("/tahfidz", pastoralHandler.StudentGetMyTahfidz)
	studentAPI.GET("/leave-requests", handler.GetStudentLeaveRequests(db), activeStudentOnly)
	studentAPI.POST("/leave-requests", handler.SubmitStudentLeaveRequest(db, storageService), activeStudentOnly)
	studentAPI.DELETE("/leave-requests/:id", handler.CancelStudentLeaveRequest(db, storageService), activeStudentOnly)
	studentAPI.GET("/alumni-tracer", academicHandler.StudentGetAlumniTracer)
	studentAPI.PUT("/alumni-tracer", academicHandler.StudentUpdateAlumniTracer)

	// LMS Student Courses & Assignments
	studentAPI.GET("/courses", handler.GetStudentCourses(db))
	studentAPI.GET("/grades", handler.GetStudentGrades(db))
	studentAPI.GET("/timetable", handler.GetStudentTimetable(db))
	studentAPI.GET("/courses/:assignment_id", handler.GetStudentCourseDetail(db))
	studentAPI.GET("/meetings/:meeting_id/discussions", handler.ListLMSDiscussions(db))
	studentAPI.POST("/discussions", handler.CreateLMSDiscussion(db), activeStudentOnly)
	studentAPI.POST("/discussions/:id/comments", handler.CreateLMSDiscussionComment(db), activeStudentOnly)
	studentAPI.POST("/discussions/reactions", handler.ToggleLMSReaction(db), activeStudentOnly)
	studentAPI.DELETE("/discussions/comments/:id", handler.DeleteLMSDiscussionComment(db), activeStudentOnly)
	studentAPI.GET("/notifications", handler.GetStudentNotifications(db))
	studentAPI.POST("/notifications/read-all", handler.MarkAllStudentNotificationsRead(db))
	studentAPI.POST("/notifications/:id/read", handler.MarkStudentNotificationRead(db))
	studentAPI.GET("/agenda", handler.GetStudentAgenda(db))
	studentAPI.POST("/assignments/submit", handler.SubmitStudentAssignment(db, storageService), activeStudentOnly)
	studentAPI.GET("/quizzes/:id", handler.GetStudentQuiz(db), activeStudentOnly)
	studentAPI.POST("/quizzes/submit", handler.SubmitStudentQuiz(db), activeStudentOnly)

	// --- ENGLISH DAILY QUEST ROUTES ---
	studentPages.GET("/english", serveStudentPage("app.html"))
	studentAPI.GET("/english/quest", handler.GetMyEnglishQuest(db))
	studentAPI.POST("/english/submit", handler.SubmitEnglishQuest(db), activeStudentOnly)
	studentAPI.GET("/english/profile", handler.GetMyEnglishProfile(db))
	studentAPI.GET("/english/leaderboard", handler.GetEnglishLeaderboard(db))
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// serveEmbeddedStaticFile serves a single static asset, preferring the file on disk
// and falling back to viewsFS when deployed as a standalone binary.
func serveEmbeddedStaticFile(viewsFS fs.FS, embedPath, diskPath, contentType string) echo.HandlerFunc {
	return func(c echo.Context) error {
		if c.Request().Method != http.MethodGet && c.Request().Method != http.MethodHead {
			return echo.ErrMethodNotAllowed
		}
		if diskPath != "" {
			if f, err := os.Open(diskPath); err == nil {
				defer f.Close()
				if info, statErr := f.Stat(); statErr == nil && info.Mode().IsRegular() {
					return serveAssetReader(c, filepath.Base(diskPath), contentType, info.ModTime(), f)
				}
			}
		}
		data, err := fs.ReadFile(viewsFS, embedPath)
		if err != nil {
			return echo.ErrNotFound
		}
		return serveAssetReader(c, path.Base(embedPath), contentType, time.Time{}, bytes.NewReader(data))
	}
}

// serveEmbeddedStaticDir serves static files under an asset prefix from disk first,
// falling back to embedded assets in viewsFS when disk files are absent.
func serveEmbeddedStaticDir(viewsFS fs.FS, embedPrefix, diskDir string) echo.HandlerFunc {
	cleanPrefix := strings.TrimSuffix(embedPrefix, "/")
	return func(c echo.Context) error {
		if c.Request().Method != http.MethodGet && c.Request().Method != http.MethodHead {
			return echo.ErrMethodNotAllowed
		}
		rel := strings.TrimPrefix(c.Param("*"), "/")
		if !isSafeAssetRelPath(rel) {
			return echo.ErrNotFound
		}
		contentType := mime.TypeByExtension(strings.ToLower(path.Ext(rel)))
		if diskDir != "" {
			if root, err := os.OpenRoot(diskDir); err == nil {
				defer root.Close()
				if f, openErr := root.Open(filepath.FromSlash(rel)); openErr == nil {
					defer f.Close()
					if info, statErr := f.Stat(); statErr == nil && info.Mode().IsRegular() {
						return serveAssetReader(c, path.Base(rel), contentType, info.ModTime(), f)
					}
				}
			}
		}
		embedPath := path.Join(cleanPrefix, rel)
		data, err := fs.ReadFile(viewsFS, embedPath)
		if err != nil {
			return echo.ErrNotFound
		}
		return serveAssetReader(c, path.Base(rel), contentType, time.Time{}, bytes.NewReader(data))
	}
}

func isSafeAssetRelPath(rel string) bool {
	if rel == "" || rel == "." || strings.ContainsRune(rel, '\\') || strings.ContainsRune(rel, '\x00') {
		return false
	}
	if !fs.ValidPath(rel) {
		return false
	}
	return filepath.IsLocal(filepath.FromSlash(rel))
}

func serveAssetReader(c echo.Context, name, contentType string, modTime time.Time, rs io.ReadSeeker) error {
	h := c.Response().Header()
	h.Set("X-Content-Type-Options", "nosniff")
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "public, max-age=86400")
	}
	if contentType != "" {
		h.Set(echo.HeaderContentType, contentType)
	}
	http.ServeContent(c.Response(), c.Request(), name, modTime, rs)
	return nil
}
