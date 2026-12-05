# Changelog — `nibasuperapps`

Format mengikuti [Keep a Changelog](https://keepachangelog.com/id-ID/1.1.0/) dan [Semantic Versioning 2.0.0](https://semver.org/lang/id/).

---

## [Unreleased] — Persiapan v2.2.0 & Roadmap v3.0.0 (360° School MIS)

### Added (`v2.2.0` — Epic 1 Foundation on `feat/v2-foundation-migrator`)
- Pemusatan *Single Source of Truth* versi aplikasi melalui `internal/version/version.go` + sinkronisasi `version.go` & `-ldflags` (`router.go`, `config.go`, `sarpras_page.go`, `build.sh`, & template view).
- *Versioned Migration Runner* (`internal/database/migrator.go`, `ddl.go`, `migrations.go`) dengan tabel `schema_migrations` Dual-Engine (SQLite & MySQL 8+) terintegrasi ke `repository.InitDB()`.
- Kerangka paket modular `internal/modules/shared` (`dialect.go`, `pagination.go`, `response.go`, `tx.go`) untuk helper *Keyset Pagination*, Dual-Engine Dialect & SARGable date range, *Response DTO*, dan *Atomic Transaction* (`WithTx`).

### Planned (`v2.2.0` — Epic 2: IAM, RBAC & Buku Induk Dapodik)
- Fondasi IAM Granular RBAC (`users`, `roles`, `permissions`, `unified_audit_logs`, `data_privacy_consents`).
- Normalisasi keluarga (`guardians`, `student_guardians`) & Buku Induk Siswa standar Dapodik (`student_dapodik_profiles`, `student_registrations`, `student_periodic_records`, `student_welfare_programs`).
- Penyelarasan `attendance_logs.staff_id` + backfill data lama.

### Planned (`v2.3.0` – `v2.5.0` — Minor Releases)
- Eliminasi query *non-SARGable* (`DATE()`, `strftime()`, `LOWER()`), perbaikan N+1 query, & *Keyset Pagination*.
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
