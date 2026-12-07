# Changelog — `nibasuperapps`

Format mengikuti [Keep a Changelog](https://keepachangelog.com/id-ID/1.1.0/) dan [Semantic Versioning 2.0.0](https://semver.org/lang/id/).

---

## [Unreleased]

*(Belum ada perubahan tertunda setelah `v3.1.0`)*

---

## [3.1.0] — 2026-12-07 (Epic 8: Student Portal v3.1 & Alumni Mode)

> Status: Seluruh 14 tiket Epic 8 (`STD-001` s.d. `STD-014`) selesai (`✅ Done` pada [KANBAN.md](./KANBAN.md)) setelah lolos pengujian SQLite, **MySQL 8.0.30 live**, dan **Browser UAT** Desktop/Mobile + Dark Mode + Alumni Mode. Versi kanonik di `internal/version/version.go` dinaikkan ke `3.1.0`.

### Added (`v3.1.0` — Epic 8 Phase 3: Dapodik 360°, Kartu Medis Aman UU PDP, Mode Alumni & Dark Mode)
- **Profil Dapodik 360° & Status PIP/KIP** (`STD-010`): `GET /api/student/profile` melalui `studentportal.Handler.GetProfile` memperkaya profil siswa dengan `nisn`, `major_name`, `portal_mode`, `dapodik_summary` (*read-only*), kontak wali (`phone_masked`), dan status KIP/PIP/KPS-PKH tanpa membocorkan `nik`, `no_kk`, maupun `pip_bank_account_no`; `PUT /api/student/profile` kini mencatat audit log `STUDENT_PROFILE_UPDATE` di `unified_audit_logs`.
- **Kartu Medis Darurat & Dispensasi Aktif Aman UU PDP** (`STD-011`): `GET /api/student/medical-safety` menyajikan golongan darah/rhesus, alergi, izin P3K obat UKS, dan `student_activity_exemptions` aktif dengan isolasi ketat (nol akses ke `wellbeing_*`, `uks_visit_logs`, dan `student_disciplinary_actions`).
- **Mode Portal Alumni (`graduated` / `alumni`)** (`STD-012`): `StudentLogin` mengizinkan akun berstatus `graduated`/`alumni`, menambahkan middleware `RequireActiveStudent` (menolak aksi siswa aktif dengan `403 Forbidden`), serta menambahkan `#view-alumni` (`/student/alumni`) untuk pengisian Tracer Study (BMW) dan akses arsip rapor/keuangan.
- **Dark Mode, Container `480px` & Badge Versi Footer Portal Siswa** (`STD-013`): mengaktifkan `darkMode: 'class'` + `localStorage.theme` (`data-theme`) serta lebar `480px` pada `views/student/app.html` dan `views/student/login.html`, menjaga kontras teks putih Hero Attendance Card, serta menambahkan badge versi kanonik dinamis (`__APP_VERSION__` $\rightarrow$ `version.String()` via `serveEmbedPage`) di footer Portal Siswa (`login.html` & `app.html` Beranda/Profil) melengkapi footer Admin (`layout_footer.html`).
- **Suite Uji Terpadu Phase 3** (`STD-014`): `TestV3Epic8_Phase3_Dapodik_UUPDP_And_AlumniMode` di `tests/v3_student_portal_test.go` memverifikasi masking PII, isolasi rahasia UU PDP, dan alur penuh Mode Alumni.

### Added (`v3.1.0` — Epic 8 Phase 2: Akademik e-Rapor V2, PKL V2, Ekskul Berkuota & Poin V2)
- **Paket Modular `internal/modules/studentportal/`** (`models.go`, `repository.go`, `service.go`, `handler.go` — Dual-Engine SQLite & MySQL, query SARGable anti-N+1 via batch `IN (...)`).
- **Endpoint & UI Akademik e-Rapor SMK V2** (`STD-007`): `GET /api/student/academic-highlights` + `#view-akademik` (rute `/student/akademik`) menampilkan nilai mapel & deskripsi capaian tertinggi/perlu penguatan, skor per Tujuan Pembelajaran (`student_tp_scores`), progres target nilai (`student_grade_targets`), capaian P5 Sub-Elemen (`BB`/`MB`/`BSH`/`SB`), asesmen eksternal UKK/BNSP/TOEIC, serta akses cetak rapor A4.
- **Upgrade PKL / DUDI V2** (`STD-008`): perluasan `models.PKLPlacement` & `GET /api/student/pkl` (`industry_sector`, `city`, `mou_number`, `sk_number`, `dudi_instructor_name`, `dudi_instructor_phone`, `dudi_score`, `school_score`, `att_present_days`, `att_sick_days`, `att_absent_days`, `competency_desc`) beserta layar khusus `#view-pkl` (`/student/pkl`) dan jurnal harian.
- **Ekstrakurikuler Berkuota & Breakdown Dual-Point V2** (`STD-009`): `GET /api/student/extracurriculars` (batch ringkasan presensi H/S/I/A + kuota), `POST /api/student/extracurriculars/enroll` (transaksi atomik terkunci anti-overbook saat `school_settings.allow_student_ekskul_enroll = 'true'`), `#view-ekskul` (`/student/ekskul`), serta `GET /api/student/points/v2` yang terintegrasi ke `#view-poin` (predikat prestasi, status pembinaan, & breakdown per kategori).

### Added (`v3.1.0` — Epic 8 Phase 1: Payment Gateway UI, Agenda Terpadu & Hub Layanan)
- **Ringkasan Tagihan, Agenda & Mode Portal di Dashboard** (`STD-004`, `STD-005`): `GET /api/student/dashboard` kini menyertakan `portal_mode` (`student` | `alumni`), `unpaid_summary` (`unpaid_count`, `total_unpaid_amount` bertipe `int64` Rupiah), serta `upcoming_agenda_count` (7 hari ke depan dari `academic_calendar_events` + `lms_meetings`), dan merender placeholder broadcast siswa (`{{nama}}`, `{{kelas}}`, `{{tunggakan}}`).
- **Checkout Payment Gateway & View Keuangan Siswa** (`STD-004`): `#view-keuangan` (plus rute `/student/keuangan`) dengan 3 sub-tab (*Tagihan & Bayar*, *Order & Kwitansi*, *Tabungan*), pemilihan multi-tagihan, pilihan channel (`QRIS`, `VA BRI`, `VA BCA`, `VA Mandiri`, `E-Wallet`), kartu kode pembayaran aktif + tombol salin VA, dan banner tagihan belum lunas di Beranda (`#homeUnpaidBanner`).
- **Widget Agenda 7 Hari & Pusat Notifikasi Bertab** (`STD-005`): `#homeAgendaCard` terhubung ke `GET /api/student/agenda`, dan `#view-notifikasi` dibagi menjadi 2 sub-tab (*Pengumuman* & *Aktivitas LMS*) dengan sinkronisasi badge unread gabungan (`#notifDot`, `#infoNotifDot`, `#notifSchoolBadge`, `#notifLmsBadge`) serta `markAllAsRead()` yang menandai kedua kanal.
- **Hub Layanan 8-Grid & Bottom Sheet Semua Layanan** (`STD-006`): mempromosikan akses langsung Keuangan, Kelas KBM, Rapor, PKL, Kehadiran, Poin, dan Tahfidz dari Beranda serta mengganti placeholder `alert` pada `openAllMenuPopup()` dengan Bottom Sheet `#allMenuSheet`.

### Added (`v3.1.0` — Epic 8 Phase 0: Stabilisasi Portal Siswa)
- **Migrasi `006_v3_student_portal`** (`internal/database/migration_006.go`, Dual-Engine SQLite & MySQL 8+): tabel `student_announcement_reads` dan `student_broadcast_reads` untuk status baca pengumuman & broadcast portal, serta DDL terpusat `point_rules`/`point_claims`.
- **Status baca pengumuman persisten & broadcast portal** (`STD-002`): `GET /api/student/dashboard` kini mengembalikan `id`, `is_read`, dan `source` (`announcement` | `broadcast`) pada tiap pengumuman, menyertakan pesan Broadcast Wizard (`channel = 'portal'`) yang ditujukan ke siswa, dan `POST /api/student/announcement/:id/read` (mendukung `?source=broadcast`) serta `POST /api/student/announcements/read-all` benar-benar menyimpan status baca per siswa (sebelumnya stub tanpa persistensi).
- **Ringkasan Dual-Point v2 di Beranda** (`STD-002`): `GET /api/student/dashboard` menambahkan objek `points_v2` (`achievement_points`, `violation_points`, `net_score`, `achievement_grade`, `violation_level`, `english_xp`) agar konsisten dengan tab Poin.
- **Tautan Portal Orang Tua / Wali** (`STD-003`): pintasan ke `/parent/login` pada halaman login siswa dan tab Profil.

### Fixed
- **Perbaikan Kompatibilitas MySQL 8.0.30 Live (`internal/repository/db.go`, `migration_audit.go`, `migration_semester_scores.go`, `internal/database/migration_003.go`):**
  - Membersihkan skema baseline MySQL `runMySQLMigrations` (urutan `operators` sebelum `operator_sessions`, menghapus `DEFAULT ''`/`DEFAULT '{}'` ilegal pada kolom `TEXT`, meng-quote kolom tercadang `` `condition` `` pada tabel `assets`, mengganti `INTEGER PRIMARY KEY AUTOINCREMENT` pada `student_faces` menjadi `INT PRIMARY KEY AUTO_INCREMENT`, serta memperbaiki `CREATE INDEX` non-standar MySQL).
  - Menambahkan jalur MySQL idempoten pada `MigrationAuditTrail` & `MigrationSemesterScores` memakai helper `database.CreateIndexIfNotExists` & `database.AddColumnIfNotExists`.
  - Memindahkan *check constraint* lintas kolom `CHECK (ayat_end >= ayat_start)` pada `student_tahfidz_logs` (`migration_003.go`) menjadi *table-level constraint* agar lolos MySQL 8 `Error 3813`.
- **Perbaikan Browser UAT Portal Siswa (`views/student/app.html`, `internal/handler/weather.go`):**
  - Menghindari breakage tanda kutip ganda inline HTML pada kartu pengumuman (`openNotifDetailByIndex`) dan tombol salin nomor VA gateway (`data-copy` / `this.dataset.copy`).
  - Memindahkan global modal & bottom sheet (`#notifDetailModal`, `#claimCameraModal`, `#allMenuSheet`) keluar dari stacking context `.view-section` (`z-[60]` di atas `<nav z-40>`), menambah clearance header & scroll bawah (`!pb-14`, `pb-32`, `overflow-x-hidden`), memusatkan toast (`max-w-[448px]`), serta memperbaiki kontras Dark Mode pada kartu pastel/gradien.
  - Menyembunyikan tile/tab khusus siswa aktif saat `portal_mode === 'alumni'` (Home grid, `#allMenuSheet`, `#view-profil`, & `#studentBottomNavGrid` `grid-cols-3`) serta mencegah request aktif seperti `/api/student/leave-requests` memicu `403`.
  - Mengembalikan `HTTP 200 {"configured": false}` pada `/api/weather/current` & `/api/weather/forecast` saat OpenWeather API key belum diisi agar tidak memunculkan noise `503` & `console.error`.
- **Perbaikan UI Notifikasi & Keamanan XSS di `views/student/app.html`**: menghapus pemanggilan ganda `loadStudentNotifications()` di `loadDashboard()`, menghapus override paksa `#notifDot` yang menyalakan kembali badge unread saat semua pengumuman sudah dibaca, memperbaiki pencocokan `(id, source)` pada `openNotifDetail()` agar pengumuman dan broadcast ber-ID sama tidak saling menimpa, serta menambahkan sanitasi `escStuHtml()`.
- **Bug #1 — Type mismatch `student_id` sesi siswa** (`STD-001`): middleware `StudentAuth` menyimpan ID sebagai `string` sedangkan 11 handler membaca `.(int)`, sehingga Rapor, Tagihan, Kwitansi, Tabungan, PKL, Kartu Ujian, dan Tracer Study Alumni selalu menerima ID `0` pada sesi nyata. Kini `StudentAuth` menyimpan `int` kanonik + `student_status`, dengan helper bersama `shared.StudentIDFromContext`; seluruh handler terkait dimigrasikan ke helper tersebut.
- **DDL ad-hoc di handler** (`STD-001`): `CREATE TABLE ... AUTOINCREMENT` milik `point_rules`/`point_claims` dikeluarkan dari `internal/handler/student_portal.go` ke migrasi berversi agar kompatibel dengan MySQL.
- Beranda siswa mengembalikan `404 Siswa tidak ditemukan` ketika `students.rfid_uid` bernilai `NULL`.

### Removed
- **Parent switcher legacy di Portal Siswa** (`STD-003`): `loadParentStatus()`/`switchChild()` serta modal pemilih anak dihapus dari `views/student/app.html` karena orang tua telah memiliki portal terpisah (`/parent/app`, Epic 6).

### Tests
- `tests/v3_student_portal_test.go`: integrasi melalui router lengkap dengan cookie `student_session` asli + CSRF, mencakup ke-11 endpoint SIAKAD/Alumni, persistensi & isolasi status baca, ringkasan `points_v2`, `unpaid_summary`, `upcoming_agenda_count`, `portal_mode`, checkout gateway VA/QRIS anti-IDOR, `/api/student/agenda`, `/api/student/notifications/read-all`, `academic-highlights`, PKL V2, ekskul concurrent anti-overbook, isolasi medis UU PDP, dan Mode Alumni.
- `tests/v3_mysql8_live_test.go` (`//go:build mysql_live`): verifikasi migrasi `001`–`006` + `AuditTrail` + `SemesterScores` & seluruh alur endpoint Epic 8 terhadap server MySQL 8.0.30 live.
- `internal/database/migration_006_test.go`: migrasi idempoten pada SQLite (jalur upgrade dari tabel v1) dan DDL Dual-Engine.

---

## [3.0.1] — 2026-12-06 (Documentation & Deployment Hardening)
### Changed & Added
- Pembaruan menyeluruh dokumentasi [README.md](../README.md) untuk rilis penuh `v3.0.0` (Epic 1–7, `cmd/erapor-agent`, Dual-Engine SQLite/MySQL 8+, dan rute portal/API).
- Penyempurnaan [config.example.yaml](../config.example.yaml) dengan `webhook_secret`, `wellbeing_encryption_key`, dan panduan hardening password produksi.
- Pembaruan [build.sh](../build.sh) untuk menyertakan `public/assets/banners`, `public/uploads/.gitkeep`, `config.example.yaml`, serta kompilasi `erapor-agent.exe` (`./cmd/erapor-agent`).

---

## [3.0.0] — 2026-12-06 (360° School MIS, IAM RBAC, BIGINT Finance, PPDB, Payment Gateway, Parent Portal, e-Rapor SMK & NIBA Central BI)

### Added (`v2.2.0` — Epic 1 Foundation on `feat/v2-foundation-migrator`)
- Pemusatan *Single Source of Truth* versi aplikasi melalui `internal/version/version.go` + sinkronisasi `version.go` & `-ldflags` (`router.go`, `config.go`, `sarpras_page.go`, `build.sh`, & template view).
- *Versioned Migration Runner* (`internal/database/migrator.go`, `ddl.go`, `migrations.go`) dengan tabel `schema_migrations` Dual-Engine (SQLite & MySQL 8+) terintegrasi ke `repository.InitDB()`.
- Kerangka paket modular `internal/modules/shared` (`dialect.go`, `pagination.go`, `response.go`, `tx.go`) untuk helper *Keyset Pagination*, Dual-Engine Dialect & SARGable date range, *Response DTO*, dan *Atomic Transaction* (`WithTx`).

### Added (`v2.2.0` — Epic 2: IAM, RBAC & Buku Induk Dapodik on `feat/v2-iam-buku-induk`)
- **Migrasi `001_v2_iam_and_buku_induk` & Backfill Idempoten `001b` (`internal/database/migration_001.go`, `backfill_001.go`):**
  - 17 tabel Domain A (IAM/RBAC, sesi DB `user_sessions`, `unified_audit_logs`, `data_privacy_consents`), Domain G (`school_profile`, `school_work_days`), & Domain B (`feeder_schools`, `guardians`, `student_guardians`, `student_dapodik_profiles`, `student_registrations`, `student_periodic_records`, `student_welfare_programs`), serta ekspansi `students` (`nisn`, `nik`, `gender`, `birth_place`, `birth_date`, `major_id`) dan `attendance_logs` (`staff_id`, `leave_request_id`, `note`).
  - Seed otomatis 9 peran standar sekolah + `operator_sholat`, matriks hak akses (termasuk dinding privasi ketat `wellbeing.*` & `medical.*`), migrasi akun lama (`admin` + `operators`), ekstraksi relasi orang tua & deteksi saudara kandung otomatis, serta sinkronisasi `attendance_logs.staff_id`/`student_id` dan `school_work_days`.
- **Multi-User Auth, Granular RBAC & Control Panel (`internal/modules/iam/`, `internal/middleware/rbac.go`, `views/admin/settings.html`):**
  - Login multi-user berbasis tabel `users` + `user_sessions` (tetap *backward-compatible* dengan admin `config.yaml`).
  - Middleware *fail-closed* `RequirePermission` / `RequireAnyPermission` pada seluruh grup `/admin/*` & `/api/ai/*` dengan pencatatan otomatis `ACCESS_DENIED` ke `unified_audit_logs` serta respons `403.html` vs JSON sesuai tipe request.
  - UI Control Panel Pengguna, Matriks Role/Permission, Log Audit Terpusat (*keyset pagination*), dan Identitas Resmi Sekolah + Hari Kerja 7 hari di `/admin/settings`, lengkap dengan test isolasi `403 Forbidden` (`tests/v2_rbac_isolation_test.go`).
- **Modul Buku Induk Dapodik, Validator & Cetak Digital (`internal/modules/students/`, `views/admin/student_detail.html`, `views/admin/academics.html`, `views/print/buku_induk.html`):**
  - Backend modular & transaksi atomik untuk Identitas Inti, Kependudukan & Alamat, Ayah/Ibu/Wali (+ deteksi saudara kandung dan sinkronisasi kolom legacy `parent_name`/`parent_phone`/`nis_siswa`/`birthday`), Registrasi Masuk/Keluar + Master Feeder Schools, Data Periodik semester, dan Program Kesejahteraan KIP/PIP.
  - Validator kelengkapan Dapodik individual & batch (*zero N+1*), ekspor CSV Buku Induk Dapodik, panel manajemen interaktif 6-tab di `/admin/student/:id`, validator massal di `/admin/academics`, lembar cetak A4 `views/print/buku_induk.html`, dan test integrasi + RBAC (`tests/v2_buku_induk_test.go`).

### Changed & Fixed (`v2.3.0` — Epic 3: Query Cleanup, Keyset Pagination & Legacy Consolidation on `refactor/v2-query-cleanup`)
- **Perbaikan Query *Non-SARGable* & N+1 (`V2-012`):**
  - Mengubah seluruh filter `DATE()`, `strftime()`, dan `LOWER()` pada `siakad_finance_pro.go`, `attendance.go`, `report.go`, `attendance_index.go`, `holiday.go`, `staff_attendance.go`, `student_portal.go`, `achievement_approval.go`, `audit_helper.go`, `english.go`, `prayer.go`, dan `siakad_phase3.go` menjadi *half-open range* (`>= ? AND < ?` via `shared.DateRangeStrings` / `shared.HalfOpenDateRange` / `shared.HalfOpenMonthRange`), normalisasi huruf kecil `method` pembayaran saat simpan & filter, pencocokan `leave_type` langsung tanpa `LOWER()`, serta perbaikan filter bulan pada agregasi `GetEnglishProgressReport`.
  - Menghilangkan query N+1 pada `GetQuestionBank` (`lms_question_bank.go`), `AdminListGradingSchemes` & `SyncLMSGradesToSubjectGrades` (`siakad_phase2.go`), dan resolusi diskon di `AdminGenerateClassInvoices` (`siakad_finance_pro.go`) melalui *batch fetch* & `JOIN`.
- **Keyset Pagination & Batch Atomic Transactions (`V2-013`):**
  - Menerapkan *keyset (cursor) pagination* berbasis `shared.PageRequest` / `shared.CursorCondition` / `shared.BuildKeysetPage` pada log audit (`iam.ListAuditLogs`, `AdminListFinanceActivityLogs`), jurnal & transaksi keuangan (`AdminGetAccountingLedger`, `AdminListTransactions`), presensi harian (`GetDailyAttendance`), dan log WhatsApp (`GetWhatsAppLogs`).
  - Membungkus `AdminGenerateClassInvoices` dan `SyncLMSGradesToSubjectGrades` ke dalam transaksi atomik `shared.WithTx`.
- **Konsolidasi Periode & Legacy Bridges (`V2-014`):**
  - Menambahkan migrasi terversi `001c_v2_period_and_points_consolidation` (Dual-Engine SQLite & MySQL) untuk sinkronisasi dua arah `semesters` <-> `academic_years`, penambahan & backfill `academic_year_id` pada `semesters`, `semester_scores`, `attendance_streaks`, `violation_redemptions`, `student_achievement_points`, dan `student_violation_points`, serta sinkronisasi live pada `AdminCreateAcademicYear` / `AdminActivateAcademicYear`.
  - Mengarahkan `PromoteStudents` (`student.go`) ke alur transaksi atomik `ProcessStudentPromotionTx` (`AdminProcessPromotion` di `siakad_phase1.go`) agar selalu mencatat riwayat `student_enrollments`.
  - Memigrasikan sisa saldo `student_points` ke tabel Dual-Track V2 (`student_achievement_points` / `student_violation_points`) secara idempoten (`recorded_by = 'legacy-migration-v2'`) tanpa memutus kompatibilitas portal v1.

### Added (`v2.4.0` — Epic 4: HR Staf, Cover Manager & Student Profile 360° on `feat/v2-hr-cover-profile360`)
- **Migrasi `002_v2_hr_rooms_cover` & `002b` Backfill (`V2-015`, `internal/database/migration_002.go`):**
  - 6 tabel baru Dual-Engine (SQLite & MySQL 8+): `staff_hr_profiles` (NUPTK, NIY/NIGK, NRG, PTK Type, TMT, JTM wajib), `staff_documents`, `staff_leave_requests`, `rooms` (tersinkron dari `asset_locations`), `subject_departments` (rumpun MGMP), dan `teacher_cover_assignments`.
  - Standarisasi aditif kolom pada `majors` (Spektrum Keahlian SMK), `classes` (`grade_level` eksplisit, `rombel_type`, `default_room_id`), `subjects` (`department_id`, `curriculum_group`, `rapor_sort_order`, `weekly_jp`), `teacher_assignments` (`teaching_role`, `weekly_jp`, `sk_mengajar_no`), dan `class_timetables` (`room_id`, `week_cycle`).
  - Seed otomatis 7 permission HR & Cover (`hr.staff.*`, `hr.leave.*`, `academic.cover.*`) untuk peran terkait serta backfill rumpun mapel, `rooms`, `grade_level`, dan `staff_hr_profiles`.
- **Modul HR Staf & Cover Manager (`V2-016`, `internal/modules/hr/`, `views/admin/hr_cover.html`, `views/admin/staff_detail.html`, Portal Guru):**
  - Manajemen profil HR GTK & dokumen kepegawaian pada `/admin/staff/:id` dan `/admin/hr`.
  - Alur pengajuan cuti/izin staf (`staff_leave_requests`, termasuk dari Portal Guru `/api/guru/leave-requests`) dengan persetujuan atomik yang otomatis mendeteksi slot `class_timetables` terdampak ke `teacher_cover_assignments` dan menyinkronkan `attendance_logs`.
  - Mesin rekomendasi kandidat guru pengganti yang memprioritaskan guru satu rumpun (`subject_departments`) tanpa bentrok jadwal mengajar, cuti, atau cover lain, lengkap dengan notifikasi guru dan audit log.
  - Hak akses sementara Portal Guru untuk guru pengganti (`teacher_kbm.go`, `teacher_journal.go`, `teacher_portal.go`, `views/teacher/dashboard.html`, `views/teacher/class_detail.html`) guna mengisi presensi KBM & jurnal mengajar kelas inval (tercatat di `unified_audit_logs`).
- **Student Profile 360° + *7-Day Feed* & *Server-Side Data Projection* (`V2-017`, `internal/modules/students/profile360.go`, `views/admin/student_detail.html`):**
  - Endpoint `GET /api/v2/students/:id/profile360` dan perombakan `/admin/student/:id` dengan proyeksi data ketat di sisi server sebelum query/serialisasi JSON maupun HTML (memisahkan domain Keuangan, Pastoral, Akademik, Buku Induk, Wellbeing BK, dan Medis UKS sesuai matriks RBAC, termasuk *7-Day Activity Feed* yang ikut terfilter per peran).
  - Pencatatan otomatis `VIEW_SENSITIVE` pada `unified_audit_logs` untuk akses profil sensitif, terverifikasi melalui `tests/v2_profile360_test.go` dan `tests/v2_hr_cover_test.go`.

### Added (`v2.5.0` — Epic 5: Pastoral, Wellbeing 3-Tier, UKS, Ekskul & Islam Terpadu on `feat/v2-pastoral-wellbeing-tahfidz`)
- **Migrasi `003_v2_pastoral_wellbeing_medical` & Backfill `003b` (`V2-018`, `internal/database/migration_003.go`):**
  - 12 tabel baru Dual-Engine (SQLite & MySQL 8+): `wellbeing_cases`, `wellbeing_notes`, `wellbeing_case_acl`, `student_medical_profiles`, `uks_visit_logs`, `student_activity_exemptions`, `student_disciplinary_actions`, `custom_registers`, `custom_register_members`, `extracurricular_enrollments`, `extracurricular_attendances`, dan `student_tahfidz_logs`, serta ekspansi kuota/jadwal `extracurriculars` dan indeks SARGable.
  - Seed otomatis 10 permission baru (`medical.exemption.*`, `pastoral.disciplinary.*`, `pastoral.register.*`, `pastoral.extracurricular.*`, `pastoral.tahfidz.*`) dengan tetap menjaga **0-akses** Superadmin IT & Bendahara pada `wellbeing.*` dan `medical.*`, plus 4 kohort bawaan (`KIP_PIP`, `BEASISWA`, `LKS`, `TAHFIDZ`).
- **Wellbeing Manager 3-Tier + AES-256-GCM + Case ACL (`V2-019`, `internal/modules/pastoral/`, `views/admin/wellbeing.html`):**
  - Enkripsi *at-rest* AES-256-GCM (`WELLBEING_ENCRYPTION_KEY` / `auth.wellbeing_encryption_key`) dengan perilaku *fail-closed* untuk seluruh catatan Tier 3 (Safeguarding).
  - Isolasi `CheckWellbeingCaseAccess` ketat per Tier & ACL kasus, penolakan `403` + pencatatan otomatis `VIEW_SENSITIVE`, `ACCESS_DENIED`, `GRANT_ACL`, dan `REVOKE_ACL` ke `unified_audit_logs`.
- **Medical Centre (UKS) & Izin PJOK/Bengkel (`V2-020`, `views/admin/medical.html`):**
  - Rekam medis golongan darah/alergi/kondisi kronis, log kunjungan UKS dengan opsi notifikasi WhatsApp otomatis ke orang tua/wali, serta manajemen dispensasi aktivitas fisik (`pjok`, `praktik_bengkel`, `upacara`, `all_physical`).
- **Ekskul Berkuota Anti-Overbook, Kohort Khusus & Sanksi Formal (`V2-021`, `views/admin/pastoral_affairs.html`):**
  - Pendaftaran ekstrakurikuler berkuota menggunakan penguncian baris transaksi atomik (`EnrollExtracurricular`), presensi kegiatan ekskul batch, manajemen kohort khusus, serta pencatatan sanksi formal SP1/SP2/SP3/Skorsing.
- **Modul Tahfidz & Mutabaah Yaumiyah + Integrasi Portal & Profile 360° (`V2-022`, `views/admin/tahfidz.html`, `views/student/app.html`, `internal/modules/students/profile360.go`, `views/admin/student_detail.html`):**
  - Pencatatan setoran `ziyadah`, `murajaah`, `tasmi`, dan `mutabaah` dari Admin maupun Portal Guru (`/api/guru/tahfidz/*`), tampilan progres pada Portal Siswa (`/api/student/tahfidz` & `#view-tahfidz`), serta proyeksi RBAC ketat seluruh domain baru pada Student Profile 360°.

### Changed & Added (`v3.0.0-alpha` — Epic 6 Selesai `V2-023` – `V2-026`: Keuangan BIGINT, PPDB, Payment Gateway & Parent Portal)
- **Migrasi `004_v2_finance_bigint_ppdb_parent` & `004b` Seed (`internal/database/migration_004.go`, `migrator.go`):**
  - Mendukung eksekusi table rebuild SQLite yang aman (`PRAGMA foreign_keys = OFF` per-koneksi + `PRAGMA foreign_key_check`) dan MySQL `MODIFY COLUMN` untuk mengonversi seluruh kolom nominal uang (`REAL`/`DOUBLE` $\rightarrow$ `BIGINT` Rupiah bulat dengan `CAST(ROUND(...) AS ...)`) pada tabel Keuangan (`fee_types`, `fee_tariffs`, `student_invoices`, `payment_transactions`, `fee_payments`, `student_savings_accounts`, `student_savings_transactions`, `finance_journal_entries`, `finance_expenses`, `exam_periods`) dan Sarpras (`assets`, `asset_maintenance_tickets`, `asset_disposals`), serta normalisasi kolom tanggal (`due_date`, `entry_date`, `expense_date`) menjadi tipe `DATE` SARGable.
  - Menyiapkan skema tabel Epic 6 (`coa_accounts`, `department_budgets`, `ppdb_major_quotas`, `ppdb_documents`, `payment_gateway_orders`, `payment_gateway_order_items`, `parent_booking_events`, `parent_booking_slots`, `broadcast_campaigns`, `broadcast_recipients`) serta seed COA awal (`1101`–`5103`) dan 5 permission granular baru.
- **Sarpras Cost Link + Modul COA & RAB Departemen (`internal/modules/finance/`, `asset_management.go`, `asset_borrowing.go`, `views/admin/finance.html`):**
  - Sinkronisasi atomik otomatis biaya pengadaan aset (`AddAsset`) dan perbaikan tiket maintenance (`UpdateMaintenanceTicketStatus`) ke `finance_expenses` + jurnal akuntansi *double-entry* melalui `finance_expense_id` secara idempoten.
  - CRUD Bagan Akun (COA) dan Anggaran/RAB Departemen beserta kalkulasi realisasi pengeluaran terproteksi RBAC (`finance.coa.manage`, `finance.budget.manage`) dan UI shadcn + Dark Mode di `/admin/finance`.
- **PPDB Pipeline, Kuota, Dokumen & Auto-Billing (`V2-024`, `internal/modules/admissions/`, `siakad_phase5.go`, `siakad_finance_pro.go`, `views/ppdb.html`, `views/admin/ppdb_admin.html`, `views/print/offer_letter.html`):**
  - Manajemen kuota jurusan per gelombang (`ppdb_major_quotas`) lengkap dengan penguncian kapasitas anti-*overbook* (`409 Conflict`) pada tahap `accepted` / `paid_rereg` / `enrolled`.
  - Unggah dokumen persyaratan PPDB via `StorageService` dengan validasi ekstensi & magic bytes MIME serta proteksi anti-IDOR (`reg_number` + `phone`), verifikasi dokumen oleh admin (`pending` / `valid` / `invalid`), dan pencatatan persetujuan UU PDP (`data_privacy_consents`).
  - Auto-invoice idempoten bertipe `BIGINT` Rupiah dengan `student_id = NULL` dan `ppdb_applicant_id` (biaya formulir saat registrasi & uang pangkal mengikuti tarif `fee_tariffs` jurusan saat `accepted`), deteksi otomatis saudara kandung via `guardians`/`student_guardians` untuk potongan PPDB & diskon SPP opsional, serta dukungan pelunasan di kasir sebelum konversi yang otomatis memajukan stage ke `paid_rereg`.
  - Halaman cetak *Offer Letter* (`views/print/offer_letter.html`), peningkatan UI publik `/ppdb` dan dashboard admin `/admin/ppdb` (tab Pendaftar, Manajemen Kuota & Tarif, Modal Detail/Dokumen/Tagihan/Konversi), serta konversi atomik ke Buku Induk Dapodik + `student_registrations` + `student_welfare_programs` + re-link invoice/pembayaran + `student_savings_accounts` + alergi `student_medical_profiles` + kohort `custom_register_members` + audit log (`tests/v2_ppdb_admissions_test.go`).
- **Payment Gateway Lokal (`V2-025`, `internal/modules/finance/gateway_*.go`, `internal/middleware/csrf.go`, `views/admin/finance.html`, `views/ppdb.html`):**
  - Pembuatan order pembayaran VA (BRI/BCA/Mandiri/BNI) & QRIS/e-Wallet (`payment_gateway_orders` + `payment_gateway_order_items` `BIGINT` Rupiah) untuk tagihan SPP siswa (anti-IDOR) dan tagihan PPDB (`reg_number` + `phone`).
  - Webhook *fail-closed* dengan verifikasi tanda tangan HMAC-SHA256 / Callback Token (`X-Webhook-Signature` / `X-Callback-Token`), klaim atomik idempoten anti-*double-credit*, pembaruan saldo `student_invoices`, pembuatan `payment_transactions` + `fee_payments`, transisi otomatis PPDB `accepted -> paid_rereg`, pencatatan jurnal *double-entry* (`1102`/`1103` vs `1201`) + audit log `PG_SETTLED`, serta tombol simulasi bayar `local_sandbox` (`tests/v2_payment_gateway_test.go`).
- **Parent Portal Terpisah, *Parents' Evening Booking* & Broadcast Wizard (`V2-026`, `internal/modules/portal/`, `views/parent/`, `views/admin/portal_hub.html`):**
  - Portal khusus wali murid (`/parent/login` & `/parent/app`) berbasis autentikasi `guardians.portal_pin_hash` + `parent_sessions`, pengalih multi-anak anti-IDOR (`403`), ringkasan presensi 30 hari, tagihan & checkout QRIS/VA terintegrasi `V2-025`, rapor terbit resmi, progres Tahfidz, dan inbox pengumuman sekolah.
  - Manajemen jadwal *Parents' Evening Booking* (`parent_booking_events` & `parent_booking_slots`) terproteksi RBAC (`portal.booking.manage`) lengkap dengan generator slot otomatis dan penguncian atomik *anti-double-book* (`409 Conflict`).
  - *Broadcast Wizard* terproteksi `broadcast.campaigns.manage` dengan preview target terfilter (`guardians`/`students`/`staff`, kelas, jurusan, kohort, `arrears_only`), rendering variabel template (`{{nama}}`, `{{siswa}}`, `{{kelas}}`, `{{tunggakan}}`), pencatatan penerima ternormalisasi (`broadcast_recipients`), serta audit trail (`tests/v2_parent_portal_booking_broadcast_test.go`).

### Added & Fixed (`v3.0.0-rc.1` — Epic 7: e-Rapor SMK, Local Agent, Rollover, Alumni & NIBA Central BI on `feat/v2-erapor-alumni-central`)
- **Perbaikan Stabilitas Goroutine WhatsApp (`internal/service/wa.go`):**
  - Menambahkan guard `err != nil || rows == nil` pada `WhatsAppService.GetSettings` untuk mencegah *nil pointer dereference panic* ketika notifikasi asinkron berjalan saat penutupan koneksi database.
- **Migrasi `005_v2_erapor_alumni_central` & Seed `005b` (`internal/database/migration_005.go`):**
  - 14 tabel baru Dual-Engine (SQLite & MySQL 8+) mencakup standar e-Rapor SMK (`learning_objectives`, `assessment_plans`, `assessment_plan_tps`, `student_tp_scores`, `student_grade_targets`, `p5_project_dimensions`, `p5_sub_elements`, `p5_student_sub_element_scores`, `external_assessments`, `erapor_sync_mappings`, `erapor_sync_logs`), Rollover & Tracer Study (`alumni_profiles`, `academic_rollover_logs`), serta NIBA Central (`analytics_student_risk_snapshots`).
  - Ekspansi aditif aman pada `subject_grades`, `pkl_industries`, `pkl_placements`, `class_timetables`, dan `teacher_assignments` beserta seed 7 permission Epic 7 (`academic.erapor.sync`, `academic.rollover.manage`, `academic.alumni.*`, `central.bi.*`, `central.ai.query`).
- **Standar e-Rapor SMK, P5 Sub-Elemen, PKL/DUDI & Local Sync Agent (`V2-027`, `V2-028`, `internal/modules/academic/`, `cmd/erapor-agent/`):**
  - Generator Auto-Deskripsi capaian tertinggi & perlu penguatan ($\le 300$ karakter) dari nilai TP, penilaian PKL dual-penilai (70% DUDI + 30% pembimbing sekolah), serta *Smart Excel Template Filler* & *Leger Importer* berbasis `excelize/v2`.
  - Binary operator lokal `cmd/erapor-agent` (*Hybrid Teknik A*: klien read-only PostgreSQL v3 wire port `58154` + upload Excel ke Web `8154`) yang terhubung ke bridge `/api/erapor-agent/bundle` & `/api/erapor-agent/ack`.
- **End-of-Year Rollover Wizard & Alumni Tracer Study (`V2-029`, `internal/modules/academic/rollover_*.go`, `views/admin/erapor_rollover.html`):**
  - Preflight check publikasi rapor & pratinjau saldo tunggakan/tabungan *carry-forward*, penguncian periode lama (`grading_locked = 1`), pengarsipan jadwal & plotting guru, kloning idempoten `fee_tariffs`/`grading_schemes`/`homeroom_teachers`, konversi kelas XII $\rightarrow$ `alumni_profiles`, serta statistik Tracer Study BMW & *keyset pagination*.
- **NIBA Central BI, Early Warning Radar & AI Q&A Analyst (`V2-030`, `internal/modules/central/`, `views/admin/central_bi.html`):**
  - Kalkulasi snapshot `analytics_student_risk_snapshots` ter-batch (SARGable, bebas N+1), dasbor eksekutif lintas modul dengan *server-side RBAC projection* (mencegah kebocoran metrik Wellbeing/Medical ke peran Keuangan), serta AI Q&A Analyst berbasis view terkurasi dengan audit log `AI_QUERY` (`tests/v2_epic7_erapor_rollover_central_test.go`).

### Fixed & Finalized (`v3.0.0` — UAT Browser Fixes, Legacy Deprecation Cleanup & Version Bump)
- **UAT Endpoint & Responsive UI Fixes:**
  - Menambahkan endpoint `GET /admin/majors/json` (`internal/handler/major.go` + `internal/router/router.go`) untuk memperbaiki `404 Not Found` pada pengisian dropdown Jurusan di `/admin/ppdb` tab Kuota Jurusan & Auto-Billing.
  - Memperbaiki overflow tombol `+ RAB` (`min-w-0` + `flex-shrink-0 whitespace-nowrap`) serta menjaga `whitespace-nowrap flex-shrink-0` pada `switchFinanceTab()` di `views/admin/finance.html`.
  - Memperbaiki truncation breadcrumb topbar (`views/admin/layout_topbar.html`) untuk breakpoint tablet `768px–1023px` (`lg:`/`xl:` controls) agar avatar & judul panjang tidak saling menabrak atau terpotong, serta strip tab di `views/admin/erapor_rollover.html`.
- **Version Bump & Legacy Audit (`v3.0.0`):**
  - Menaikkan `Version` tunggal di `internal/version/version.go` menjadi `3.0.0`.
  - Memberi penanda HTTP `Deprecation: true` + header successor `</admin/enrollments/promote>; rel="successor-version"` pada endpoint legacy `/admin/students/promote` (`PromoteStudents`) sambil mempertahankan jembatan atomik ke `ProcessStudentPromotionTx` dan kompatibilitas tabel historis `student_points` bagi portal & tes regresi.
  - Menegakkan penolakan kredensial pabrik default (`admin`/`admin123`) saat login panel manajemen (`internal/handler/auth.go`).

---

## [2.1.0] — Baseline Produksi Saat Ini (SIAKAD, LMS & Redesign)

### Added (Berdasarkan Audit Repo & Git History)
- SIAKAD Phases 1–6: Tahun Ajaran, Wali Kelas, Rombel (`student_enrollments`), Skema Penilaian Kurikulum Merdeka (`grading_schemes`, P5, Rapor), PKL/DUDI, Keuangan Pro + Tabungan Siswa + Jurnal *Double-Entry*, PPDB Online, & Kartu Ujian Gatekeeper.
- Portal Guru (`/guru/*`) & LMS (Pertemuan, Materi, Tugas, Kuis/CBT, Bank Soal, Diskusi, Gradebook + Ekspor Excel).
- Redesain UI modern berbasis shadcn/ui (Admin, Sarpras KIB, Portal Siswa Mobile-First Electric Violet, Halaman 403/404).
- Integrasi WhatsApp Gateway (OneSender + Reverse-OTP Magic Link), Kiosk Face Recognition + RFID/QR, Sholat & Doa Harian, English Daily Quest + AI Generator, Virtual School, & Bel Sekolah TTS.
