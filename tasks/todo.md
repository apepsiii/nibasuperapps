# Task Breakdown: SIAKAD — SMK NIBA Super Apps

Gunakan file ini sebagai daftar kerja berurutan. Kerjakan satu task dalam satu sesi fokus, jalankan verifikasi, lalu centang sebelum lanjut ke task berikutnya.

---

## Phase 1: Core Akademik, Tahun Ajaran, Wali Kelas & Kenaikan Kelas

## Task 1: Manajemen Tahun Ajaran & Semester Aktif
**Description:** Menambahkan tabel `academic_years` (SQLite & MySQL) beserta API CRUD dan UI di halaman akademik admin untuk menentukan Tahun Ajaran dan Semester yang sedang aktif serta status penguncian nilai (`grading_locked`).

**Acceptance criteria:**
- [ ] Tabel `academic_years` tersedia di SQLite & MySQL dengan hanya 1 baris yang dapat berstatus `is_active = 1` dalam satu waktu.
- [ ] Admin dapat membuat, mengaktifkan, dan mengunci periode penilaian tahun ajaran melalui UI di `views/admin/academics.html`.
- [ ] Endpoint `GET /api/admin/academic-years` dan `POST /api/admin/academic-years/:id/activate` berjalan dengan validasi CSRF.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Buat tahun ajaran baru, aktifkan, dan pastikan tahun ajaran sebelumnya otomatis nonaktif.

**Dependencies:** None

**Files likely touched:**
- `internal/repository/db.go`
- `internal/models/academic.go`
- `internal/handler/siakad_academic_year.go`
- `internal/router/router.go`
- `views/admin/academics.html`

**Estimated scope:** Medium (5 files)

---

## Task 2: Penugasan Wali Kelas per Kelas & Tahun Ajaran
**Description:** Menambahkan tabel `homeroom_teachers` agar setiap kelas pada tahun ajaran/semester tertentu memiliki satu guru (`staff_id`) sebagai Wali Kelas tanpa mengubah struktur tabel `classes` yang sudah ada.

**Acceptance criteria:**
- [ ] Tabel `homeroom_teachers` (`class_id`, `staff_id`, `academic_year`, `semester`) unik per `(class_id, academic_year, semester)`.
- [ ] Admin dapat menetapkan atau mengganti wali kelas untuk setiap kelas di `views/admin/academics.html`.
- [ ] Endpoint `GET /api/teacher/homeroom-status` mengembalikan daftar kelas yang diampu guru yang sedang login.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Tetapkan guru A sebagai wali kelas X RPL 1 dan cek API status wali kelas.

**Dependencies:** Task 1

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_homeroom.go`
- `internal/router/router.go`
- `views/admin/academics.html`
- `tests/siakad_phase1_test.go`

**Estimated scope:** Medium (5 files)

---

## Task 3: Riwayat Rombel Siswa (`student_enrollments`) & Backfill
**Description:** Menambahkan tabel `student_enrollments` untuk mencatat riwayat penempatan kelas siswa per `(academic_year, semester)` serta melakukan backfill otomatis dari `students.class_id` yang sudah ada agar data historis tidak hilang.

**Acceptance criteria:**
- [ ] Tabel `student_enrollments` terbuat di SQLite & MySQL dengan constraint unik `(student_id, academic_year, semester)`.
- [ ] Fungsi migrasi otomatis melakukan backfill siswa `active` yang sudah memiliki `class_id` ke tahun ajaran aktif.
- [ ] Penambahan atau pemindahan kelas siswa di Admin otomatis menyinkronkan `student_enrollments` pada periode aktif.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Pastikan siswa lama langsung memiliki record di `student_enrollments` setelah startup.

**Dependencies:** Task 1

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/student.go`
- `internal/handler/siakad_enrollment.go`
- `tests/siakad_phase1_test.go`

**Estimated scope:** Medium (4 files)

---

## Task 4: Kenaikan Kelas, Tinggal Kelas, Mutasi & Kelulusan Massal
**Description:** Membangun endpoint dan UI wizard di Admin untuk memproses kenaikan kelas massal dari satu periode ke periode berikutnya (termasuk tinggal kelas, mutasi keluar, dan kelulusan/alumni).

**Acceptance criteria:**
- [ ] Admin dapat memilih kelas asal, periode tujuan, dan menandai status tiap siswa (`promoted`, `retained`, `graduated`, `transferred`).
- [ ] Proses dijalankan dalam transaksi database: memperbarui `students.class_id` / `students.status` dan membuat record baru di `student_enrollments`.
- [ ] Siswa berstatus `graduated` atau `transferred` tidak lagi muncul di absensi kelas aktif.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Simulasikan kenaikan 1 kelas dari Ganjil ke Genap/Tahun baru dan verifikasi riwayat kelas lama tetap utuh.

**Dependencies:** Task 3

**Files likely touched:**
- `internal/handler/siakad_enrollment.go`
- `internal/router/router.go`
- `views/admin/academics.html`
- `tests/siakad_phase1_test.go`

**Estimated scope:** Medium (4 files)

---

## Checkpoint: Phase 1 (Core Akademik)
- [ ] `go test ./tests/...` dan `go build -o nul .` lulus tanpa error
- [ ] Admin dapat mengatur tahun ajaran aktif, menetapkan wali kelas, dan memproses kenaikan kelas massal tanpa merusak data historis

---

## Phase 2: Penilaian Kurikulum Merdeka, Integrasi LMS, P5 & Ekskul

## Task 5: Skema Bobot Nilai & KKTP per Mata Pelajaran
**Description:** Menambahkan tabel `grading_schemes` untuk menyimpan bobot komponen nilai (`weight_lms`, `weight_practice`, `weight_sts`, `weight_sas`) dan nilai KKTP per `(subject_id, academic_year, semester)`.

**Acceptance criteria:**
- [ ] Tabel `grading_schemes` terbuat di SQLite & MySQL dengan validasi total bobot = 100%.
- [ ] Tersedia nilai default (mis. LMS 40%, Praktik 20%, STS 20%, SAS 20%, KKTP 75) jika mapel belum diatur khusus.
- [ ] Admin/Kurikulum dapat mengatur bobot dan KKTP melalui UI di `views/admin/academics.html`.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Simpan bobot dengan total bukan 100% dan pastikan ditolak dengan pesan error jelas.

**Dependencies:** Task 1

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_grading.go`
- `internal/router/router.go`
- `views/admin/academics.html`

**Estimated scope:** Medium (4 files)

---

## Task 6: Sinkronisasi `lms_gradebook` + Input Nilai Offline & Override
**Description:** Menambahkan tabel `subject_grades` serta endpoint & UI di Portal Guru (`views/teacher/class_detail.html`) untuk menarik nilai rata-rata dari `lms_gradebook`, menginput nilai Praktik/STS/SAS, menghitung `final_score` otomatis, serta mendukung *override* nilai akhir dan deskripsi capaian kompetensi.

**Acceptance criteria:**
- [ ] Tombol "Tarik Nilai LMS" mengisi `lms_score` siswa dari agregasi tugas & kuis di `lms_gradebook`.
- [ ] `final_score` terhitung otomatis sesuai `grading_schemes`, kecuali jika guru mencentang `is_overridden`.
- [ ] Guru dapat mengisi `competency_desc` dan mengubah status nilai menjadi `submitted`.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Tarik nilai LMS di satu kelas, isi STS/SAS, dan verifikasi kalkulasi nilai akhir akurat.

**Dependencies:** Task 5

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_grading.go`
- `internal/router/router.go`
- `views/teacher/class_detail.html`
- `tests/siakad_grading_test.go`

**Estimated scope:** Medium (5 files)

---

## Task 7: Manajemen Master & Penilaian Ekstrakurikuler
**Description:** Menambahkan tabel `extracurriculars` dan `student_extracurriculars` beserta API & UI bagi Admin/Wali Kelas untuk mengelola daftar ekskul dan menginput predikat/deskripsi ekskul siswa per semester.

**Acceptance criteria:**
- [ ] Admin dapat mengelola master ekstrakurikuler dan pembina (`staff_id`).
- [ ] Wali kelas/pembina dapat menginput nilai/predikat (`Sangat Baik`, `Baik`, `Cukup`) dan deskripsi ekskul per siswa.
- [ ] Satu siswa dapat mengikuti lebih dari satu ekstrakurikuler dalam satu semester.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Tambahkan 2 ekskul ke siswa dan pastikan tersimpan per semester aktif.

**Dependencies:** Task 1, Task 2

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_ekskul_p5.go`
- `internal/router/router.go`
- `views/admin/academics.html`

**Estimated scope:** Medium (4 files)

---

## Task 8: Manajemen Proyek P5 / Kokurikuler & Capaian Dimensi
**Description:** Menambahkan tabel `p5_projects` dan `p5_student_assessments` untuk mencatat tema proyek P5 Kurikulum Merdeka per tingkat/kelas beserta penilaian dimensi (BB, MB, BSH, SB) tiap siswa.

**Acceptance criteria:**
- [ ] Admin/Koordinator dapat membuat proyek P5 per `(academic_year, semester)` beserta daftar dimensinya.
- [ ] Guru/Wali Kelas dapat menginput capaian P5 (`BB`|`MB`|`BSH`|`SB`) dan catatan proses untuk setiap siswa.
- [ ] Data P5 tersedia untuk dirender pada halaman Rapor Kurikulum Merdeka.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Buat 1 proyek P5 dan isi penilaian untuk 1 kelas.

**Dependencies:** Task 1, Task 2

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_ekskul_p5.go`
- `internal/router/router.go`
- `views/teacher/dashboard.html`

**Estimated scope:** Medium (4 files)

---

## Checkpoint: Phase 2 (Penilaian & Kurikulum)
- [ ] `go test ./tests/...` dan `go build -o nul .` lulus
- [ ] Guru mapel dapat menarik nilai LMS, mengisi nilai praktik/STS/SAS, dan menyimpan nilai akhir serta deskripsi capaian

---

## Phase 3: Dashboard Wali Kelas, Rapor Digital, Cetak A4 & Leger Excel

## Task 9: Tab Wali Kelas di Portal Guru & Rekap Absensi Otomatis
**Description:** Menambahkan menu/tab khusus **Wali Kelas** di `views/teacher/dashboard.html` (muncul hanya jika guru tercatat di `homeroom_teachers`) yang menampilkan monitoring ketuntasan nilai seluruh mapel di kelasnya serta rekap otomatis ketidakhadiran (`Sakit`, `Izin`, `Alpa`) dari `attendance_logs` dan `student_leave_requests`.

**Acceptance criteria:**
- [ ] Tab Wali Kelas tampil otomatis bagi guru yang memiliki penugasan di `homeroom_teachers`.
- [ ] Menampilkan matriks status pengumpulan nilai (`draft`/`submitted`) dari semua mapel di kelas tersebut.
- [ ] Rekap `att_sakit`, `att_izin`, `att_alpa` terhitung otomatis dan tetap dapat disesuaikan oleh wali kelas.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Login sebagai guru wali kelas vs guru non-wali kelas dan pastikan visibilitas tab sesuai.

**Dependencies:** Task 2, Task 6

**Files likely touched:**
- `internal/handler/siakad_report_card.go`
- `internal/router/router.go`
- `views/teacher/dashboard.html`
- `tests/ui_sync_test.go`

**Estimated scope:** Medium (4 files)

---

## Task 10: Finalisasi & Publikasi Rapor oleh Wali Kelas
**Description:** Menambahkan tabel `report_cards` serta alur kerja Wali Kelas untuk mengisi catatan pembinaan, status kenaikan/kelulusan, melakukan finalisasi (`finalized`), dan memublikasikan rapor (`published`) agar dapat dilihat oleh siswa/orang tua.

**Acceptance criteria:**
- [ ] Tabel `report_cards` menyimpan `att_sakit`, `att_izin`, `att_alpa`, `homeroom_note`, `promotion_status`, dan `status` (`draft`|`finalized`|`published`).
- [ ] Wali kelas dapat memublikasikan rapor per siswa atau satu kelas sekaligus.
- [ ] Rapor berstatus `published` tidak dapat diubah tanpa di-unpublish terlebih dahulu.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Finalisasi dan publikasikan rapor 1 kelas, lalu verifikasi statusnya terkunci.

**Dependencies:** Task 7, Task 8, Task 9

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_report_card.go`
- `internal/router/router.go`
- `views/teacher/dashboard.html`

**Estimated scope:** Medium (4 files)

---

## Task 11: Halaman Cetak Rapor HTML A4 & Export Leger Excel
**Description:** Membuat template cetak HTML A4 (`views/print/report_card.html`) siap *Save as PDF* sesuai format Kurikulum Merdeka serta endpoint export **Leger Nilai Kelas** ke format `.xlsx` menggunakan `excelize/v2`.

**Acceptance criteria:**
- [ ] `GET /teacher/homeroom/report-card/print/:studentId` dan `/admin/report-card/print/:studentId` merender layout A4 bersih (`@media print` tanpa sidebar/topbar).
- [ ] Rapor memuat identitas siswa, nilai akhir & deskripsi per kelompok mapel, P5, ekskul, absensi, catatan wali kelas, dan blok TTD.
- [ ] `GET /teacher/homeroom/leger/export` menghasilkan file Excel berisi seluruh siswa dan nilai akhir semua mapel di kelas tersebut.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Buka Print Preview browser pada halaman rapor (A4) dan buka file Leger `.xlsx` di Excel/LibreOffice.

**Dependencies:** Task 10

**Files likely touched:**
- `internal/handler/siakad_report_card.go`
- `internal/router/router.go`
- `views/print/report_card.html`
- `tests/siakad_report_test.go`

**Estimated scope:** Medium (4 files)

---

## Task 12: Menu Rapor Digital di Portal Siswa & Orang Tua
**Description:** Menambahkan menu/section **Rapor Digital** di `views/student/app.html` agar siswa (dan orang tua) dapat melihat ringkasan nilai rapor semester yang sudah berstatus `published` serta mencetak salinan rapor.

**Acceptance criteria:**
- [ ] Endpoint `GET /api/student/report-cards` hanya mengembalikan rapor dengan `status = 'published'`.
- [ ] Rapor berstatus `draft` atau `finalized` tidak bocor ke API siswa.
- [ ] UI di `views/student/app.html` tetap berada di dalam `.mobile-container > main#main-content` dan mengikuti palet Electric Violet/dark mode.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Cek tampilan rapor di Portal Siswa pada viewport mobile (375px) dan desktop.

**Dependencies:** Task 10, Task 11

**Files likely touched:**
- `internal/handler/siakad_report_card.go`
- `internal/router/router.go`
- `views/student/app.html`
- `tests/siakad_report_test.go`

**Estimated scope:** Medium (4 files)

---

## Checkpoint: Phase 3 (Rapor End-to-End)
- [ ] `go test ./tests/...` dan `go build -o nul .` lulus
- [ ] Alur penuh Guru Mapel → Wali Kelas → Cetak A4 / Leger → Rapor tampil di Portal Siswa saat status `published`

---

## Phase 4: PKL / Prakerin SMK

## Task 13: Master DUDI & Penempatan PKL + Guru Pembimbing
**Description:** Menambahkan tabel `pkl_industries` dan `pkl_placements` beserta CRUD di Admin untuk mengelola daftar perusahaan/DUDI mitra, penempatan siswa, tanggal mulai/selesai, dan guru pembimbing (`mentor_staff_id`).

**Acceptance criteria:**
- [ ] Admin dapat menambah/mengedit data DUDI dan menempatkan siswa ke DUDI beserta pembimbingnya.
- [ ] Satu siswa hanya memiliki satu penempatan PKL aktif pada satu periode.
- [ ] Endpoint daftar bimbingan PKL tersedia untuk guru pembimbing di Portal Guru.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Buat 1 DUDI dan tempatkan 2 siswa dengan 1 guru pembimbing.

**Dependencies:** Task 1

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_pkl.go`
- `internal/router/router.go`
- `views/admin/academics.html`

**Estimated scope:** Medium (4 files)

---

## Task 14: Jurnal Harian PKL di Portal Siswa & Penilaian Pembimbing
**Description:** Menambahkan tabel `pkl_journals`, form pengisian jurnal PKL di `views/student/app.html`, serta halaman verifikasi jurnal & input `final_score`/`predicate` PKL oleh guru pembimbing di `views/teacher/dashboard.html`.

**Acceptance criteria:**
- [ ] Siswa yang memiliki `pkl_placements` aktif dapat mengisi jurnal kegiatan PKL beserta tanggal dan catatan.
- [ ] Guru pembimbing dapat melihat jurnal siswa bimbingannya dan memberikan nilai akhir serta keterangan PKL.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Siswa input jurnal PKL, lalu guru pembimbing menyetujui dan mengisi nilai PKL.

**Dependencies:** Task 13

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_pkl.go`
- `internal/router/router.go`
- `views/student/app.html`
- `views/teacher/dashboard.html`

**Estimated scope:** Medium (5 files)

---

## Task 15: Integrasi Nilai & Keterangan PKL ke Halaman Rapor SMK
**Description:** Menghubungkan data `pkl_placements` (nama DUDI, lama bulan, nilai, keterangan) ke generator Rapor Kurikulum Merdeka (`views/print/report_card.html` dan menu Rapor di `views/student/app.html`).

**Acceptance criteria:**
- [ ] Tabel PKL otomatis muncul pada halaman cetak Rapor A4 jika siswa memiliki penempatan PKL di tahun ajaran terkait.
- [ ] Informasi PKL juga tampil di tampilan Rapor Digital Portal Siswa.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Cetak rapor siswa PKL dan pastikan nama DUDI, durasi, serta nilai tampil benar.

**Dependencies:** Task 11, Task 14

**Files likely touched:**
- `internal/handler/siakad_report_card.go`
- `views/print/report_card.html`
- `views/student/app.html`

**Estimated scope:** Small (3 files)

---

## Checkpoint: Phase 4 (PKL SMK)
- [ ] `go test ./tests/...` dan `go build -o nul .` lulus
- [ ] Data PKL siswa tampil otomatis pada rapor siswa tingkat terkait

---

## Phase 5: Keuangan / SPP & PPDB Online

## Task 16: Master Jenis Tagihan & Generate Tagihan Massal
**Description:** Menambahkan tabel `fee_types` dan `student_invoices` beserta halaman Admin Keuangan untuk membuat jenis tagihan (SPP bulanan, gedung, ujian, praktik) dan men-generate tagihan massal per kelas/tingkat.

**Acceptance criteria:**
- [ ] Admin dapat membuat jenis tagihan dan generate tagihan ke seluruh siswa di kelas terpilih tanpa duplikasi periode (`student_id, fee_type_id, period`).
- [ ] Status tagihan otomatis `unpaid`, `partial`, atau `paid` berdasarkan `paid_amount` vs `amount`.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Generate SPP bulan tertentu untuk 1 kelas dan jalankan ulang untuk memastikan tidak terjadi duplikat.

**Dependencies:** Task 3

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_finance.go`
- `internal/router/router.go`
- `views/admin/finance.html`
- `views/admin/layout_sidebar.html`

**Estimated scope:** Medium (5 files)

---

## Task 17: Pencatatan Pembayaran SPP, Kwitansi & Pengingat WA
**Description:** Menambahkan tabel `fee_payments` untuk mencatat pembayaran (cicil/lunas), mencetak kwitansi HTML, menampilkan status tagihan di Portal Siswa, dan mengirim pengingat tunggakan via `internal/service/wa.go`.

**Acceptance criteria:**
- [ ] Pembayaran memperbarui `paid_amount` dan `status` di `student_invoices` dalam satu transaksi DB.
- [ ] Tersedia cetak kwitansi pembayaran dengan `receipt_no` unik.
- [ ] Tombol kirim pengingat WA mengirim pesan tagihan ke nomor `parent_phone` melalui `wa.go`.
- [ ] Siswa dapat melihat daftar tagihan dan riwayat pembayarannya di `views/student/app.html`.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Catat pembayaran cicilan, cek status berubah menjadi `partial`, lalu lunasi menjadi `paid`.

**Dependencies:** Task 16

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_finance.go`
- `internal/router/router.go`
- `views/admin/finance.html`
- `views/student/app.html`

**Estimated scope:** Medium (5 files)

---

## Task 18: Portal Pendaftaran PPDB Publik & Verifikasi Berkas
**Description:** Menambahkan tabel `ppdb_periods` dan `ppdb_applicants`, halaman pendaftaran publik (`/ppdb`), serta manajemen verifikasi berkas pendaftar di Panel Admin.

**Acceptance criteria:**
- [ ] Calon siswa dapat mendaftar melalui form publik (`/ppdb`) dengan memilih jurusan (`majors`) dan mengunggah berkas via `StorageService`.
- [ ] Setiap pendaftar mendapatkan nomor pendaftaran unik dan dapat mengecek status seleksinya secara publik.
- [ ] Admin dapat memverifikasi dan mengubah status pendaftar (`pending`, `verified`, `accepted`, `rejected`).

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Daftar lewat `/ppdb` dan verifikasi data muncul di daftar admin PPDB.

**Dependencies:** Task 1

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_ppdb.go`
- `internal/router/router.go`
- `views/ppdb.html`
- `views/admin/ppdb.html`

**Estimated scope:** Medium (5 files)

---

## Task 19: Seleksi PPDB & Konversi Otomatis ke Data Siswa
**Description:** Menambahkan fitur konversi massal pendaftar PPDB berstatus `accepted` menjadi record resmi di tabel `students` dan `student_enrollments` pada tahun ajaran/kelas tujuan.

**Acceptance criteria:**
- [ ] Konversi berjalan dalam transaksi DB dan mengisi `converted_student_id` pada `ppdb_applicants` untuk mencegah konversi ganda.
- [ ] Siswa hasil konversi otomatis aktif dan dapat langsung login ke Portal Siswa.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Konversi 1 pendaftar `accepted` ke kelas X dan pastikan tidak bisa dikonversi dua kali.

**Dependencies:** Task 3, Task 18

**Files likely touched:**
- `internal/handler/siakad_ppdb.go`
- `internal/router/router.go`
- `views/admin/ppdb.html`
- `tests/siakad_ppdb_test.go`

**Estimated scope:** Small (4 files)

---

## Checkpoint: Phase 5 (Keuangan & PPDB)
- [ ] `go test ./tests/...` dan `go build -o nul .` lulus
- [ ] Tagihan SPP, pembayaran, notifikasi WA, serta pendaftaran PPDB hingga menjadi siswa aktif berjalan mulus

---

## Phase 6: Cetak Kartu Ujian (Gate Nilai & Keuangan + Dispensasi + QR)

## Task 20: Skema Periode Ujian & Mesin Evaluasi Kelayakan
**Description:** Menambahkan tabel `exam_periods`, `exam_cards`, dan `exam_card_overrides` serta fungsi terpusat `EvaluateExamEligibility(db, studentID, examPeriodID)` yang mengevaluasi syarat keuangan (`student_invoices`), syarat nilai/tugas (`lms_gradebook` & `subject_grades`), dan dispensasi aktif.

**Acceptance criteria:**
- [ ] Fungsi `EvaluateExamEligibility` mengembalikan status `eligible` beserta rincian alasan (`finance_ok`, `unpaid_amount`, `grades_ok`, `missing_tasks`, `has_override`).
- [ ] Unit test mencakup 4 skenario: layak penuh, gagal keuangan, gagal nilai/tugas, dan lolos karena dispensasi.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Jalankan unit test `tests/siakad_exam_card_test.go` untuk seluruh skenario gate.

**Dependencies:** Task 6, Task 17

**Files likely touched:**
- `internal/repository/db.go`
- `internal/handler/siakad_exam_card.go`
- `tests/siakad_exam_card_test.go`

**Estimated scope:** Small (3 files)

---

## Task 21: Admin Generate Ruang/Nomor Peserta & Manajemen Dispensasi
**Description:** Membuat UI & endpoint Admin untuk membuat periode ujian (`exam_periods`), men-generate nomor peserta + ruang/kursi (`exam_cards`) secara massal, memonitor daftar siswa belum layak, dan memberikan dispensasi (`exam_card_overrides`).

**Acceptance criteria:**
- [ ] Admin dapat mengatur threshold kelayakan per periode ujian (`max_unpaid_amount`, `min_task_completion_pct`).
- [ ] Generator membuat `participant_number` dan `qr_token` unik untuk setiap siswa aktif.
- [ ] Admin/Bendahara dapat mencatat dispensasi (`bypass_finance` / `bypass_grades`) beserta alasan dan tanggal kedaluwarsa.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Generate kartu ujian untuk 1 kelas dan berikan dispensasi pada 1 siswa menunggak.

**Dependencies:** Task 20

**Files likely touched:**
- `internal/handler/siakad_exam_card.go`
- `internal/router/router.go`
- `views/admin/exam_cards.html`
- `views/admin/layout_sidebar.html`

**Estimated scope:** Medium (4 files)

---

## Task 22: Gate Kelayakan & Halaman Cetak Kartu Ujian A4 di Portal Siswa
**Description:** Menambahkan menu **Kartu Ujian** di `views/student/app.html` dengan checklist syarat real-time dan halaman cetak kartu A4 (`views/print/exam_card.html`) yang dijaga oleh validasi `EvaluateExamEligibility` di sisi server.

**Acceptance criteria:**
- [ ] Siswa melihat checklist transparan status keuangan dan nilai/tugas pada periode ujian aktif.
- [ ] Mengakses `GET /student/exam-card/print` saat `eligible == false` mengembalikan `403 Forbidden` (tidak bisa di-bypass lewat URL langsung).
- [ ] Saat `eligible == true`, halaman cetak menampilkan foto, NIS, kelas, nomor peserta, ruang/kursi, jadwal ringkas, dan QR Code.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Uji akses URL cetak saat belum layak (harus ditolak) dan setelah diberi dispensasi (harus bisa cetak).

**Dependencies:** Task 21

**Files likely touched:**
- `internal/handler/siakad_exam_card.go`
- `internal/router/router.go`
- `views/student/app.html`
- `views/print/exam_card.html`
- `tests/siakad_exam_card_test.go`

**Estimated scope:** Medium (5 files)

---

## Task 23: Verifikasi QR Token Kartu Ujian untuk Pengawas Ruang
**Description:** Menambahkan endpoint dan tampilan verifikasi ringan (`/exam-verify/:token` atau scanner di Portal Guru) agar pengawas ruang dapat memvalidasi keaslian Kartu Ujian siswa dari `qr_token`.

**Acceptance criteria:**
- [ ] Scan QR pada kartu menampilkan nama siswa, kelas, nomor peserta, ruang/kursi, serta status kelayakan ujian yang valid.
- [ ] Token acak/tidak terdaftar menampilkan status invalid yang jelas.

**Verification:**
- [ ] Tests pass: `go test ./tests/...`
- [ ] Build succeeds: `go build -o nul .`
- [ ] Manual check: Buka URL QR token valid dan token palsu untuk memastikan respons verifikasi akurat.

**Dependencies:** Task 22

**Files likely touched:**
- `internal/handler/siakad_exam_card.go`
- `internal/router/router.go`
- `views/exam_verify.html`

**Estimated scope:** Small (3 files)

---

## Checkpoint: Phase 6 (Complete SIAKAD)
- [ ] Seluruh test suite (`go test ./tests/...`) dan build (`go build -o nul .`) hijau
- [ ] Siswa dengan tunggakan atau tugas kurang tidak bisa bypass cetak kartu ujian lewat URL langsung; dispensasi membuka akses sesuai masa berlaku
