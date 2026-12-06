# Changelog — `nibasuperapps`

Format mengikuti [Keep a Changelog](https://keepachangelog.com/id-ID/1.1.0/) dan [Semantic Versioning 2.0.0](https://semver.org/lang/id/).

---

## [Unreleased] — Persiapan v2.2.0 & Roadmap v3.0.0 (360° School MIS)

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

### Planned (`v2.4.0` – `v2.5.0` — Minor Releases)
- HR Staf, Jadwal Blok SMK (`rooms`, `week_cycle`), *Cover Manager* (Guru Pengganti), & *Student Profile 360°*.
- Modul Pastoral: *Wellbeing/BK* (3-Tier + enkripsi Tier 3), *UKS/Medical Centre*, Izin PJOK/Bengkel, Ekskul berkuota, *Custom Registers*, & *Tahfidz/Mutabaah*.

### Planned (`v3.0.0` — Major Architectural Release)
- **Breaking:** Pemberlakuan penuh multi-user RBAC wajib (menggantikan login admin tunggal) & penghapusan endpoint/tabel legacy v1 (`PromoteStudents`, `student_points` lama).
- Konversi tipe data keuangan ke `BIGINT` Rupiah + Integrasi Payment Gateway lokal (VA/QRIS auto-reconcile).
- Pemisahan *Parent Portal* khusus wali murid + *Parents' Evening Booking*.
- Standar Penilaian **e-Rapor SMK** + **Local Operator Sync Agent (`cmd/erapor-agent`)** untuk port `8154` / `58154`.
- **NIBA Central BI** (Early Warning Radar & AI Q&A Analyst).

---

## [2.1.0] — Baseline Produksi Saat Ini (SIAKAD, LMS & Redesign)

### Added (Berdasarkan Audit Repo & Git History)
- SIAKAD Phases 1–6: Tahun Ajaran, Wali Kelas, Rombel (`student_enrollments`), Skema Penilaian Kurikulum Merdeka (`grading_schemes`, P5, Rapor), PKL/DUDI, Keuangan Pro + Tabungan Siswa + Jurnal *Double-Entry*, PPDB Online, & Kartu Ujian Gatekeeper.
- Portal Guru (`/guru/*`) & LMS (Pertemuan, Materi, Tugas, Kuis/CBT, Bank Soal, Diskusi, Gradebook + Ekspor Excel).
- Redesain UI modern berbasis shadcn/ui (Admin, Sarpras KIB, Portal Siswa Mobile-First Electric Violet, Halaman 403/404).
- Integrasi WhatsApp Gateway (OneSender + Reverse-OTP Magic Link), Kiosk Face Recognition + RFID/QR, Sholat & Doa Harian, English Daily Quest + AI Generator, Virtual School, & Bel Sekolah TTS.
