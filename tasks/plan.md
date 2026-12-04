# Implementation Plan: SIAKAD — SMK NIBA Super Apps

## Overview
Membangun Sistem Informasi Akademik (SIAKAD) SMK berbasis Kurikulum Merdeka secara bertahap dan terintegrasi di dalam codebase `nibasuperapps` (Go/Echo, SQLite & MySQL dual-dialect, Go `html/template` dengan Tailwind CSS gaya shadcn UI). Sistem ini memanfaatkan fondasi yang sudah ada (`majors`, `classes`, `students`, `staff`, `subjects`, `teacher_assignments`, `class_timetables`, `lms_gradebook`, `attendance_logs`, `student_leave_requests`, dan `wa.go`) dan mengembangkannya dengan manajemen Tahun Ajaran & Rombel, peran Wali Kelas, penilaian Kurikulum Merdeka hybrid (LMS + offline), Rapor A4 & Leger Excel, PKL/Prakerin, Keuangan/SPP, PPDB Online, serta Cetak Kartu Ujian dengan gate kelayakan nilai dan keuangan.

## Architecture Decisions
- **Kurikulum Merdeka:** Rapor menggunakan 1 nilai akhir per mata pelajaran, deskripsi capaian kompetensi, proyek P5/Kokurikuler, ekstrakurikuler, PKL (SMK), ketidakhadiran, dan catatan wali kelas.
- **Penilaian Hybrid:** Nilai akhir mapel menggabungkan rata-rata dari `lms_gradebook` + input komponen offline (Praktik Kejuruan, STS, SAS) berdasarkan bobot `grading_schemes`, dengan opsi *override* manual oleh guru.
- **Integrasi Portal:** Fitur Wali Kelas ditambahkan sebagai tab/menu di Portal Guru (`views/teacher/dashboard.html`) jika guru ditugaskan pada `homeroom_teachers`; siswa dan orang tua melihat rapor digital di `views/student/app.html` setelah status rapor `published`.
- **Cetak Dokumen:** Rapor, Transkrip, dan Kartu Ujian menggunakan halaman HTML A4 khusus (`@media print` siap *Save as PDF*) agar tidak menambah dependensi binary PDF eksternal; Leger nilai menggunakan `excelize/v2`.
- **Dual-Dialect DB:** Setiap tabel baru di `internal/repository/db.go` wajib memiliki definisi SQLite dan MySQL.
- **UI & Security Compliance:** Mengacu pada `AGENTS.md` & `REDESIGN.md` (shadcn Zinc/Slate + Dark Mode, CSRF token via `window.getCsrfToken()`, tanpa mengubah ID DOM yang sudah terikat ke JS eksisting).

## Dependency Graph
```text
Phase 1 (Tahun Ajaran, Wali Kelas, Student Enrollments, Kenaikan Kelas)
   │
   ├──► Phase 2 (Bobot Nilai, Integrasi LMS Gradebook, Input Nilai Offline, P5 & Ekskul)
   │       │
   │       ├──► Phase 3 (Dashboard Wali Kelas, Rapor Digital, Cetak A4 & Leger Excel)
   │       │
   │       └──► Phase 4 (PKL / Prakerin SMK ──► terhubung ke Rapor Phase 3)
   │
   ├──► Phase 5A (Keuangan / SPP & Tagihan + Reminder WA)
   │       │
   │       └──► Phase 6 (Cetak Kartu Ujian: Gate Nilai dari Phase 2 + Gate Keuangan dari Phase 5A)
   │
   └──► Phase 5B (PPDB Online ──► konversi ke students & student_enrollments Phase 1)
```

## Task List

### Phase 1: Core Akademik, Tahun Ajaran, Wali Kelas & Kenaikan Kelas
- [ ] Task 1: Manajemen Tahun Ajaran & Semester Aktif (`academic_years`)
- [ ] Task 2: Penugasan Wali Kelas (`homeroom_teachers`) per Kelas & Tahun Ajaran
- [ ] Task 3: Riwayat Rombel Siswa (`student_enrollments`) & Backfill Siswa Aktif
- [ ] Task 4: Fitur Kenaikan Kelas, Tinggal Kelas, Mutasi & Kelulusan Massal

### Checkpoint: Phase 1 (Core Akademik)
- [ ] `go test ./tests/...` dan `go build -o nul .` lulus tanpa error
- [ ] Admin dapat mengatur tahun ajaran aktif, menetapkan wali kelas, dan memproses kenaikan kelas massal tanpa merusak data historis

### Phase 2: Penilaian Kurikulum Merdeka, Integrasi LMS, P5 & Ekskul
- [ ] Task 5: Skema Bobot Nilai & KKTP per Mata Pelajaran (`grading_schemes`)
- [ ] Task 6: Sinkronisasi `lms_gradebook` + Input Nilai Offline & Override (`subject_grades`)
- [ ] Task 7: Manajemen Master & Penilaian Ekstrakurikuler (`extracurriculars`)
- [ ] Task 8: Manajemen Proyek P5 / Kokurikuler & Capaian Dimensi (`p5_projects`)

### Checkpoint: Phase 2 (Penilaian & Kurikulum)
- [ ] `go test ./tests/...` dan `go build -o nul .` lulus
- [ ] Guru mapel dapat menarik nilai LMS, mengisi nilai praktik/STS/SAS, dan menyimpan nilai akhir serta deskripsi capaian

### Phase 3: Dashboard Wali Kelas, Rapor Digital, Cetak A4 & Leger Excel
- [ ] Task 9: Tab Wali Kelas di Portal Guru & Rekap Absensi Kelas Otomatis
- [ ] Task 10: Finalisasi & Publikasi Rapor (`report_cards`) oleh Wali Kelas
- [ ] Task 11: Halaman Cetak Rapor HTML A4 & Export Leger Excel (`excelize/v2`)
- [ ] Task 12: Menu Rapor Digital di Portal Siswa & Orang Tua

### Checkpoint: Phase 3 (Rapor End-to-End)
- [ ] `go test ./tests/...` dan `go build -o nul .` lulus
- [ ] Alur penuh Guru Mapel → Wali Kelas → Cetak A4 / Leger → Rapor tampil di Portal Siswa saat status `published`

### Phase 4: PKL / Prakerin SMK
- [ ] Task 13: Master DUDI & Penempatan PKL + Guru Pembimbing (`pkl_industries`, `pkl_placements`)
- [ ] Task 14: Jurnal Harian PKL di Portal Siswa & Penilaian PKL oleh Pembimbing
- [ ] Task 15: Integrasi Nilai & Keterangan PKL ke Halaman Cetak Rapor SMK

### Checkpoint: Phase 4 (PKL SMK)
- [ ] `go test ./tests/...` dan `go build -o nul .` lulus
- [ ] Data PKL siswa tampil otomatis pada rapor siswa tingkat terkait

### Phase 5: Keuangan / SPP & PPDB Online
- [ ] Task 16: Master Jenis Tagihan & Generate Tagihan Massal (`fee_types`, `student_invoices`)
- [ ] Task 17: Pencatatan Pembayaran SPP, Kwitansi & Pengingat Tunggakan WA (`fee_payments`)
- [ ] Task 18: Portal Pendaftaran PPDB Publik & Verifikasi Berkas (`ppdb_periods`, `ppdb_applicants`)
- [ ] Task 19: Seleksi PPDB & Konversi Otomatis ke Data Siswa (`students` + `student_enrollments`)

### Checkpoint: Phase 5 (Keuangan & PPDB)
- [ ] `go test ./tests/...` dan `go build -o nul .` lulus
- [ ] Tagihan SPP, pembayaran, notifikasi WA, serta pendaftaran PPDB hingga menjadi siswa aktif berjalan mulus

### Phase 6: Cetak Kartu Ujian (Gate Nilai & Keuangan + Dispensasi + QR)
- [ ] Task 20: Skema Periode Ujian, Nomor Peserta & Mesin Evaluasi Kelayakan (`EvaluateExamEligibility`)
- [ ] Task 21: Admin Generate Ruang/Nomor Peserta & Manajemen Dispensasi (`exam_card_overrides`)
- [ ] Task 22: Gate Kelayakan & Halaman Cetak Kartu Ujian A4 di Portal Siswa
- [ ] Task 23: Verifikasi QR Token Kartu Ujian untuk Pengawas Ruang

### Checkpoint: Phase 6 (Complete SIAKAD)
- [ ] Seluruh test suite (`go test ./tests/...`) dan build (`go build -o nul .`) hijau
- [ ] Siswa dengan tunggakan atau tugas kurang tidak bisa bypass cetak kartu ujian lewat URL langsung; dispensasi membuka akses sesuai masa berlaku

## Risks and Mitigations
| Risk | Impact | Mitigation |
| :--- | :--- | :--- |
| Ketidaksesuaian skema SQLite vs MySQL pada migrasi baru | High | Selalu tulis DDL untuk kedua blok di `internal/repository/db.go` dan uji lewat unit test helper. |
| Perubahan pada `views/admin/academics.html`, `views/teacher/dashboard.html`, atau `views/student/app.html` merusak JS eksisting | High | Patuhi `AGENTS.md`: jangan mengubah ID DOM eksisting, tambahkan tab/section baru secara modular, dan jalankan `tests/ui_sync_test.go`. |
| Siswa mem-bypass gate Kartu Ujian lewat URL cetak langsung | High | Validasi `EvaluateExamEligibility` wajib dijalankan di server pada endpoint cetak (`/student/exam-card/print`), bukan hanya di UI. |
| Data kelas lama siswa hilang saat naik kelas | Medium | Gunakan `student_enrollments` per `(academic_year, semester)` agar `report_cards` dan `subject_grades` tetap merujuk ke kelas historis. |
