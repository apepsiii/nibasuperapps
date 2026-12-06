# Perencanaan & Peta Kerja — Epic 8: Student Portal v3.1 (`v3.1.0`)

> **Konvensi Kerja:** Mengikuti [`../AGENTS.md`](../AGENTS.md) (**Plan-First**, arsitektur modular `Handler -> Service -> Repository`, WIP Limit maksimal **2 tugas `In Progress`**, Dual-Engine SQLite + MySQL, dan *Server-Side Privacy Projection* UU PDP).  
> **Versi Target:**
> - **Phase 0** dapat dirilis cepat sebagai patch **`v3.0.2`** *(hotfix koneksi)* atau langsung digabung ke **`v3.1.0`**.
> - **Phase 1 – Phase 3** dirilis sebagai **`v3.1.0`** *(Minor release backward-compatible penuh terhadap API & DOM IDs v3.0.x)*.

---

## 1. Ringkasan Fase Eksekusi

| Fase | Fokus Utama | Paket Tugas | Estimasi Risiko | Target |
| :---: | :--- | :--- | :---: | :---: |
| **Phase 0** | Stabilisasi & Perbaikan 6 Bug Kritis Koneksi Backend | `STD-001` – `STD-003` | 🔴 Tinggi *(blocker saat ini)* | `v3.0.2` / Awal `v3.1.0` |
| **Phase 1** | Payment Gateway Checkout (VA/QRIS), Agenda Terpadu, Pusat Notifikasi & Hub Layanan | `STD-004` – `STD-006` | 🟡 Menengah | `v3.1.0` |
| **Phase 2** | e-Rapor SMK V2 (TP, Target Nilai, P5 Sub-Elemen, UKK/Eksternal), PKL V2 & Ekskul | `STD-007` – `STD-009` | 🟡 Menengah | `v3.1.0` |
| **Phase 3** | Profil Dapodik 360°, Kartu Medis Aman, Mode Alumni Tracer, & Dark Mode UI Polish | `STD-010` – `STD-014` | 🟢 Rendah–Menengah | `v3.1.0` |

---

## 2. Daftar Tugas & Rincian Kerja (*Work Breakdown*)

### Phase 0 — Stabilisasi & Perbaikan Bug Koneksi Kritis (Wajib Dikerjakan Pertama)

#### `STD-001`: Normalisasi Context `student_id` & Perbaikan 11 Handler SIAKAD/Alumni
- **Scope:**
  - Buat helper kanonik bersama (misal `shared.StudentIDFromContext(c echo.Context) int` dan/atau perbarui `StudentAuth` agar menyimpan `int` sekaligus tetap kompatibel dengan `studentIDFromCtx` string bila ada handler v1 yang memakainya).
  - Perbaiki seluruh 11 handler yang masih memakai `c.Get("student_id").(int)`:
    - `siakad_finance_pro.go` (`PrintPaymentReceipt`, `GetStudentInvoices`)
    - `siakad_phase3.go` (`PrintReportCardPage`, `GetStudentPublishedReportCards`)
    - `siakad_phase4.go` (`GetStudentPKL`, `CreateStudentPKLJournal`)
    - `siakad_phase6.go` (`GetStudentExamCardStatus`, `PrintStudentExamCard`)
    - `siakad_savings.go` (`GetStudentSavings`)
    - `rollover_handler.go` (`StudentGetAlumniTracer`, `StudentUpdateAlumniTracer`)
  - Pindahkan DDL ad-hoc `point_rules`/`point_claims` keluar dari runtime HTTP handler `student_portal.go` ke migrasi/init terstruktur agar Dual-Engine MySQL tidak crash.
- **Definition of Done:** Semua 11 endpoint diuji lewat HTTP request dengan cookie `student_session` asli (melewati `StudentAuth`) dan mengembalikan `200 OK` / payload milik siswa tersebut.

#### `STD-002`: Sinkronisasi Pengumuman (`announcement_reads`), Broadcast Siswa & Ringkasan Poin V2 Dashboard
- **Scope:**
  - Tambah tabel Dual-Engine `student_announcement_reads` via migrasi `006_v3_student_portal` (`student_id`, `announcement_id`, `read_at`) sehingga `MarkAnnouncementRead` & `MarkAllAnnouncementsRead` benar-benar persisten (bukan stub).
  - Perbarui query `announcements` pada `GetStudentDashboard` agar mengembalikan `id`, `title`, `message`, `created_at`, `is_read`, serta sertakan pesan dari `broadcast_recipients` (`recipient_type = 'student'`, `channel = 'portal'`).
  - Perbarui ringkasan poin di `GetStudentDashboard` (`total_points`, `achievement_points`, `violation_points`, `point_history`) agar membaca Dual-Point v2 (`student_achievement_points` & `student_violation_points`) + XP English + sisa legacy secara konsisten dengan tab Poin.
- **Definition of Done:** Buka detail pengumuman $\rightarrow$ reload halaman $\rightarrow$ pengumuman tetap berstatus *Sudah Dibaca*; poin di Beranda dan tab Poin selalu sama.

#### `STD-003`: Pembersihan Parent Switcher Legacy di Portal Siswa
- **Scope:**
  - Hapus logic `loadParentStatus()` / `switchChild()` yang mencampuri `parent_sessions` dari `views/student/app.html`, karena orang tua sudah memiliki portal khusus `/parent/login` & `/parent/app` (Epic 6).
  - Tambahkan tautan/informasi sopan di halaman login (`views/student/login.html`) dan Profil (`views/student/app.html`) menuju `/parent/login` ("Masuk sebagai Orang Tua / Wali").
- **Definition of Done:** Tidak ada error console/request yang bergantung pada `/api/parent/*` di `/student/app`.

---

### Phase 1 — Keuangan Payment Gateway, Agenda Beranda & Hub Layanan

#### `STD-004`: Checkout Payment Gateway (VA / QRIS) di Portal Siswa
- **Scope:**
  - Hubungkan UI Keuangan siswa ke `GET /api/student/finance/gateway/orders` dan `POST /api/student/finance/gateway/orders` yang sudah tersedia di backend ([gateway_handler.go](file:///c:/laragon/www/nibasuperapps/internal/modules/finance/gateway_handler.go)).
  - Sediakan mode pilih satu atau banyak tagihan belum lunas $\rightarrow$ pilih channel (`qris`, `va_bri`, `va_bca`, `va_mandiri`, `ewallet`) $\rightarrow$ tampilkan ringkasan tagihan, admin fee, kode VA / `payment_url`, batas waktu `expires_at`, dan daftar riwayat order.
  - Tambah kartu **Status Tagihan Aktif** ringkas di Beranda (`#view-home`) jika terdapat tunggakan belum lunas.
- **Definition of Done:** Siswa dapat membuat order pembayaran gateway, melihat instruksi VA/QRIS, dan order otomatis berstatus `paid` saat disimulasikan/disetel webhook.

#### `STD-005`: Agenda Terpadu Beranda (`/api/student/agenda`) & Pusat Notifikasi Bertab
- **Scope:**
  - Hubungkan `GET /api/student/agenda` ([calendar_unified.go](file:///c:/laragon/www/nibasuperapps/internal/handler/calendar_unified.go#L74)) ke widget **Agenda 7 Hari ke Depan** di Beranda & tampilan kalender.
  - Satukan **Pengumuman & Broadcast Sekolah** dengan **Notifikasi LMS** (`/api/student/notifications`) ke dalam `#view-notifikasi` menggunakan 2 sub-tab yang rapi dengan badge unread gabungan yang akurat.
- **Definition of Done:** Siswa melihat pertemuan KBM terjadwal, agenda kalender akademik, dan broadcast sekolah di satu alur yang jelas.

#### `STD-006`: Restrukturisasi Navigasi & Penghapusan Placeholder `openAllMenuPopup()`
- **Scope:**
  - Keluarkan fitur **Keuangan**, **Rapor & Akademik**, **Kartu Ujian**, **PKL**, **Ekskul**, dan **Tahfidz** dari popup tersembunyi di `Profil` menjadi **Hub Layanan / Akademik** yang mudah dijangkau dari Beranda & Bottom Nav.
  - Ganti fungsi placeholder `openAllMenuPopup()` (`alert('Menu Lainnya: Fitur dalam pengembangan')`) dengan **Bottom Sheet / Drawer "Semua Layanan"** berisi seluruh modul siswa aktif.
- **Definition of Done:** Nol tombol dengan teks "dalam pengembangan" atau popup modal tersembunyi tanpa navigasi jelas.

---

### Phase 2 — Kurikulum Merdeka v2/v3, PKL V2, Ekskul & Poin V2

#### `STD-007`: Paket Backend Modular `internal/modules/studentportal/` & Endpoint Akademik V2 (`academic-highlights`)
- **Scope:**
  - Buat paket modular `internal/modules/studentportal/` (`models.go`, `repository.go`, `service.go`, `handler.go`) sesuai arsitektur bersih `v2/AGENTS.md` (SQL SARGable, batch `IN (...)` anti-N+1, Dual-Engine SQLite/MySQL).
  - Sediakan `GET /api/student/academic-highlights?academic_year=&semester=` yang mengembalikan:
    - Rekap e-Rapor per mapel (`highest_achievement_desc`, `lowest_achievement_desc`, `erapor_sync_status`) + detail capaian TP (`student_tp_scores` joined `learning_objectives`).
    - Target & Baseline Nilai siswa (`student_grade_targets`) disandingkan dengan nilai saat ini.
    - Rincian P5 berbasis Sub-Elemen (`p5_sub_elements` + `p5_student_sub_element_scores`: `BB`, `MB`, `BSH`, `SB`).
    - Daftar Asesmen Eksternal & Sertifikasi UKK/BNSP/TOEIC (`external_assessments`).
  - Rancang UI tab **Akademik & Rapor** pada Portal Siswa untuk merender seluruh data di atas.
- **Definition of Done:** Siswa bisa memantau progres nilai terhadap target, deskripsi TP tertinggi/terendah, sub-elemen P5, serta arsip sertifikat eksternal.

#### `STD-008`: Upgrade Endpoint & UI PKL / DUDI V2
- **Scope:**
  - Perbarui `GetStudentPKL` ([siakad_phase4.go](file:///c:/laragon/www/nibasuperapps/internal/handler/siakad_phase4.go#L222-L264)) untuk menyertakan field V2 (`sk_number`, `dudi_instructor_name`, `dudi_instructor_phone`, `dudi_score`, `school_score`, `att_present_days`, `att_sick_days`, `att_absent_days`, `competency_desc`, plus `city` & `industry_sector` dari `pkl_industries`).
  - Perbarui tampilan PKL di Portal Siswa agar menampilkan info DUDI & instruktur, ringkasan nilai DUDI vs Sekolah, rekap kehadiran PKL, serta jurnal harian PKL.
- **Definition of Done:** Nilai & presensi PKL V2 tampil akurat sesuai data input admin/pembimbing di `migration_005`.

#### `STD-009`: Modul Ekstrakurikuler Berkuota & Breakdown Poin V2
- **Scope:**
  - Tambah `GET /api/student/extracurriculars` (dan opsional `POST /api/student/extracurriculars/enroll` dengan flag konfigurasi sekolah & kontrol kuota atomik agar tidak *overbook*) beserta riwayat presensi ekskul (`extracurricular_attendances`).
  - Tambah `GET /api/student/points/v2` untuk merender **Predikat Prestasi (`AchievementGrade`)**, **Tingkat Poin Pelanggaran (`ViolationLevel`)**, dan *breakdown* per kategori (`achievement_rules`, `violation_rules`).
- **Definition of Done:** Siswa melihat ekskul aktif, jadwal pembina, persentase kehadiran ekskul, dan rincian Dual-Point v2.

---

### Phase 3 — Profil Dapodik 360°, Kartu Medis Aman, Mode Alumni & UI Polish

#### `STD-010`: Profil Dapodik 360° & Status Program Kesejahteraan (PIP/KIP)
- **Scope:**
  - Perkaya `GET /api/student/profile` melalui `studentportal.Service` untuk menyajikan data terverifikasi secara *read-only*: `nisn`, `gender`, `birth_place`, `birth_date`, jurusan (`majors.name`), alamat ringkas (`student_dapodik_profiles`), daftar nama/hubungan kontak wali (`student_guardians`), serta badge status **KIP/PIP** (`student_welfare_programs` tanpa membocorkan nomor rekening sensitif jika dibatasi, cukup status kelayakan/kepesertaan + nama program).
  - Evaluasi field edit di `PUT /api/student/profile`: batasi perubahan siswa hanya ke field kontak pribadi yang diizinkan atau catat perubahan ke `unified_audit_logs`.
- **Definition of Done:** Data Dapodik di Portal Siswa sinkron dengan Buku Induk Admin.

#### `STD-011`: Kartu Medis Darurat & Dispensasi Aktivitas Aktif (UKS Aman UU PDP)
- **Scope:**
  - Tambah proyeksi aman pada profil siswa (`GET /api/student/medical-safety`):
    - **Yang Boleh Tampil:** Golongan darah & rhesus, alergi/kondisi darurat penting (`blood_type`, `rhesus`, `allergies`, `medication_permission` dari `student_medical_profiles`), dan **Surat Dispensasi Aktif** (`student_activity_exemptions` untuk `pjok`, `praktik_bengkel`, `upacara`, `all_physical` yang masih berlaku/riwayat aktif).
    - **Dilarang Keras Tampil (UU PDP):** Seluruh `wellbeing_cases`, `wellbeing_notes`, `wellbeing_case_acl`, `uks_visit_logs`, dan catatan sanksi internal.
- **Definition of Done:** Ada integration test RBAC/Privasi yang memverifikasi tidak ada satu pun byte data BK/Wellbeing atau log kunjungan UKS bocor ke respons API siswa.

#### `STD-012`: Mode Portal Alumni (`status = 'graduated'`) & UI Tracer Study
- **Scope:**
  - Izinkan siswa berstatus `'graduated'` login di `StudentLogin` ([student_portal.go](file:///c:/laragon/www/nibasuperapps/internal/handler/student_portal.go#L58-L61)), simpan `student_status` di context `StudentAuth`.
  - Buat middleware/guard `RequireActiveStudent` untuk fitur siswa aktif (LMS kuis/tugas, pengajuan izin presensi harian, jurnal PKL aktif, ekskul aktif) sehingga akun `graduated` diarahkan ke **Mode Alumni**:
    - Tab utama khusus **Tracer Study (BMW)** (`GET/PUT /api/student/alumni-tracer`: Bekerja, Kuliah, Wirausaha, Mencari Kerja, relevansi jurusan).
    - Akses arsip baca-saja ke **Rapor Terbit**, **Sertifikat/Asesmen Eksternal (UKK/BNSP)**, dan **Riwayat Pembayaran/Tabungan** bila diperlukan.
- **Definition of Done:** Alumni bisa login dari `/student/login`, mengisi formulir Tracer Study hingga tersimpan ke `alumni_profiles`, dan terblokir mengakses aksi siswa aktif.

#### `STD-013`: Dark Mode, `.mobile-container` `480px` & Penyempurnaan UI Sesuai `REDESIGN.md`
- **Scope:**
  - Tambah dukungan Dark Mode menyeluruh (`data-theme="dark"` di `localStorage` + utilitas `dark:` Tailwind) di `views/student/app.html` dan `views/student/login.html`.
  - Sesuaikan `.mobile-container` ke `max-width: 480px` serta pastikan **seluruh DOM IDs kritikal** (`#todayDateBadge`, `#todayInStatus`, `#todayInTime`, `#todayInLabel`, `#todayOutTime`, `#todayOutLabel`, `#holidayNoteHome`, `#doaModal`) tetap utuh & kontras `text-white` di Hero Attendance Card tetap terjaga.
- **Definition of Done:** Tampilan Light & Dark mode rapi di viewport `375px`, `480px`, dan desktop `1280px` tanpa *overflow* horizontal.

#### `STD-014`: Suite Pengujian Otomatis (`v3_student_portal_test.go`) & UAT Browser Lengkap
- **Scope:** Menulis integration test real cookie `student_session` + uji Dual-Engine + uji UU PDP + UAT browser mobile/desktop sesuai [QA_CHECKLIST.md](./QA_CHECKLIST.md), lalu perbarui `v2/KANBAN.md` dan `v2/CHANGELOG.md` saat rilis.

---

## 3. Matriks Ketergantungan Antar-Tiket

```text
Phase 0: [STD-001] ──┬──► [STD-004 Payment Gateway UI]
                     ├──► [STD-007 Academic Highlights / e-Rapor V2]
                     ├──► [STD-008 PKL V2]
                     └──► [STD-012 Alumni Mode] ◄── (butuh StudentLogin + Tracer fix)

[STD-002 Pengumuman & Poin V2] ──► [STD-005 Agenda & Notifikasi Terpadu]
[STD-003 Hapus Switcher] ──► [STD-006 Hub Layanan] ──► [STD-013 Dark Mode & UI Polish]
```

> **Catatan Pengelolaan Kanban:** Sebelum mulai coding tiket pertama, daftarkan `STD-001` s.d. `STD-014` ke blok roadmap aktif di [`../KANBAN.md`](../KANBAN.md) dan jaga maksimal **2 kartu `In Progress`**.
