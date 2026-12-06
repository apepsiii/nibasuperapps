# Audit Teknis Portal Siswa — `nibasuperapps` (`v3.0.1`)

> **Tanggal Audit:** 2026-12-06  
> **Objek Audit:** `views/student/app.html`, `views/student/login.html`, `internal/handler/student_portal.go`, `internal/router/router.go`, serta seluruh handler SIAKAD/LMS/Pastoral/Finance/Academic yang melayani siswa.  
> **Status:** Terverifikasi langsung terhadap kode sumber `dev` pasca-rilis `v3.0.1`.

---

## 1. Temuan Kritis: Bug Koneksi Backend ↔ Frontend (Prioritas P0)

### Bug #1 — Type Mismatch `c.Set("student_id", string)` vs `c.Get("student_id").(int)` di 11 Handler
- **Lokasi Sumber:** `internal/handler/student_portal.go` (`StudentAuth`, baris `146-165`).
  - `StudentAuth` men-scan `student_id` dari tabel `student_sessions` ke `var studentID string` lalu memanggil `c.Set("student_id", studentID)`.
- **Lokasi Dampak (11 Handler):** Handler berikut melakukan *type assertion* langsung `c.Get("student_id").(int)`, yang selalu bernilai `0` saat dipanggil melalui sesi cookie siswa nyata:
  1. `PrintPaymentReceipt` — `internal/handler/siakad_finance_pro.go:1059` (`/student/finance/receipt/:receipt_no`)
  2. `GetStudentInvoices` — `internal/handler/siakad_finance_pro.go:1352` (`GET /api/student/invoices`)
  3. `PrintReportCardPage` — `internal/handler/siakad_phase3.go:361` (`/student/report-card/print`)
  4. `GetStudentPublishedReportCards` — `internal/handler/siakad_phase3.go:470` (`GET /api/student/report-cards`)
  5. `GetStudentPKL` — `internal/handler/siakad_phase4.go:225` (`GET /api/student/pkl`)
  6. `CreateStudentPKLJournal` — `internal/handler/siakad_phase4.go:269` (`POST /api/student/pkl/journals`)
  7. `GetStudentExamCardStatus` — `internal/handler/siakad_phase6.go:280` (`GET /api/student/exam-card/status`)
  8. `PrintStudentExamCard` — `internal/handler/siakad_phase6.go:299` (`/student/exam-card/print`)
  9. `GetStudentSavings` — `internal/handler/siakad_savings.go:177` (`GET /api/student/savings`)
  10. `StudentGetAlumniTracer` — `internal/modules/academic/rollover_handler.go:79` (`GET /api/student/alumni-tracer`)
  11. `StudentUpdateAlumniTracer` — `internal/modules/academic/rollover_handler.go:94` (`PUT /api/student/alumni-tracer`)
- **Mengapa Tidak Tertangkap Unit Test Sebelumnya?**  
  Test SIAKAD (`siakad_phase3_test.go`, `siakad_phase4_test.go`, `siakad_phase6_test.go`) men-set `c.Set("student_id", int(studID))` secara langsung di mock Echo context tanpa melewati middleware `StudentAuth`.
- **Kontras yang Sudah Aman:** `studentIDFromContext` di `internal/modules/finance/gateway_handler.go:54-65` dan `StudentGetMyTahfidz` di `internal/modules/pastoral/handler_tahfidz.go:102-109` sudah memakai `type switch` (`int`, `int64`, `string`).

### Bug #2 — Parent Child-Switcher Legacy di `views/student/app.html` Tidak Selaras dengan Epic 6
- **Lokasi:** `views/student/app.html:2183` (`loadParentStatus` -> `GET /api/parent/info`), `views/student/app.html:2259-2268` (`switchChild` -> `POST /api/parent/switch-child` lalu `loadDashboard()`).
- **Kondisi Backend:** Sejak Epic 6, wali murid memiliki portal terpisah (`/parent/login` & `/parent/app`) dengan cookie `parent_session` (`internal/modules/portal/handler.go:141-185`).
- **Dampak:**
  - Ketika siswa login lewat `/student/login`, tidak ada `parent_session` $\rightarrow$ `/api/parent/info` selalu mengembalikan `{"is_parent": false}`.
  - Mekanisme *switcher* hanya men-sync `student_sessions` apabila cookie `student_session` kebetulan ikut tersimpan bersamaan dengan `parent_session`. Keberadaan switcher di `views/student/app.html` merupakan sisa arsitektur pra-Epic 6 yang membingungkan batas sesi Siswa vs Orang Tua.

### Bug #3 — Akun Alumni (`status = 'graduated'`) Diblokir Login, Padahal `Alumni Tracer` Berada di `studentAPI`
- **Lokasi:** `internal/handler/student_portal.go:58-61` (`StudentLogin`) vs `internal/router/router.go:1102-1103` (`GET/PUT /api/student/alumni-tracer`) & `internal/modules/academic/rollover_service.go:98-119`.
- **Dampak:** Rollover Wizard mengubah `students.status` lulusan menjadi `'graduated'`, dan `GetStudentAlumniTracer` hanya memberi akses `eligible = true` untuk `status == "graduated"`. Namun `StudentLogin` menolak semua status selain `"active"` / `"aktif"` dengan `403 Forbidden`, sehingga alumni tidak pernah bisa login untuk mengisi Tracer Study. Selain itu, UI `views/student/app.html` juga belum memanggil `/api/student/alumni-tracer`.

### Bug #4 — Status Baca Pengumuman (`announcements`) Merupakan Stub & Kehilangan `id`
- **Lokasi:**
  - `internal/handler/student_portal.go:393-405`: Query `SELECT title, message, created_at FROM announcements ORDER BY created_at DESC LIMIT 3` **tidak mengambil `id` maupun status `is_read`**.
  - `internal/handler/student_portal.go:849-863`: `MarkAnnouncementRead` dan `MarkAllAnnouncementsRead` hanyalah stub yang mengembalikan `{"message": "ok"}` tanpa menulis status baca ke database.
  - `views/student/app.html:3248-3338`: `renderNotifikasiList()` memeriksa `a.is_read === true` dan `openNotifDetail()` mengirim `POST /api/student/announcement/${a.id}/read` — di mana `a.id` bernilai `undefined` dan status baca hilang setiap kali halaman di-reload.
- **Temuan Tambahan Terkait Notifikasi:** Admin kini memiliki **Broadcast Wizard** (`broadcast_campaigns` + `broadcast_recipients` di `internal/modules/portal/service.go:1115-1179`) yang mendukung `target_group = 'students'` dan `channel = 'portal'`, namun belum ada query/endpoint di Portal Siswa yang menampilkan pesan broadcast tersebut.

### Bug #5 — Ringkasan Poin Beranda (`GetStudentDashboard`) Belum Sinkron dengan Dual-Point v2
- **Lokasi:** `internal/handler/student_portal.go:300-375` (`GetStudentDashboard`).
- **Kondisi:** `totalPoints` dan `pointHistory` di Beranda hanya membaca tabel legacy `student_points` + `english_streaks.total_xp`, belum menyertakan akumulasi dari tabel Dual-Point v2 (`student_achievement_points` dan `student_violation_points`). Rincian Dual-Point baru terlihat ketika siswa membuka tab Poin (`/api/student/points`), serta Portal Siswa belum mempunyai breakdown kategori ala `point_v2.go`.

### Bug #6 — `GetStudentPKL` Belum Menampilkan Atribut Penilaian & Absensi PKL V2 (Epic 7)
- **Lokasi:** `internal/handler/siakad_phase4.go:230-238` vs `internal/database/migration_005.go:251-262`.
- **Dampak:** Kolom PKL V2 (`sk_number`, `dudi_instructor_name`, `dudi_instructor_phone`, `dudi_score`, `school_score`, `att_present_days`, `att_sick_days`, `att_absent_days`, `competency_desc`) yang diisi oleh admin/pembimbing belum ditampilkan di Portal Siswa.

---

## 2. Peta Lengkap Rute `/api/student/*` (`router.go`) vs Pemakaian di UI (`app.html`)

Dari pemeriksaan seluruh rute grup `studentAPI` (`internal/router/router.go:1074-1128`) dan halaman print siswa (`1061-1071`) terhadap seluruh `fetch(...)` & link di `views/student/app.html`:

| Kategori | Rute Backend (`router.go`) | Status Pemakaian di `app.html` | Keterangan Audit |
| :--- | :--- | :--- | :--- |
| **Core & Profil** | `GET /api/student/dashboard` | ✅ Dipakai (`app.html:2548`) | `announcements` tanpa `id`/`is_read`; poin beranda belum v2 |
| | `GET/PUT /api/student/profile` | ✅ Dipakai (`app.html:3653, 3709`) | Masih kolom legacy `students`; belum baca Dapodik/Wali/KIP/Medis |
| | `POST /api/student/photo`, `PUT /api/student/pin` | ✅ Dipakai (`app.html:3567, 3599`) | Berjalan normal |
| | `GET /api/student/qrcard` | ✅ Dipakai (`app.html:3502`) | Berjalan normal |
| **Presensi & Agenda** | `GET /api/student/calendar` | ✅ Dipakai (`app.html:3379`) | Hanya kalender absensi harian |
| | `GET /api/student/agenda` | ❌ **Belum dipakai UI** | Endpoint `GetStudentAgenda` sudah siap (`calendar_unified.go:74`) |
| | `GET/POST/DELETE /api/student/leave-requests` | ✅ Dipakai (`app.html:4845, 4893, 4920`) | Berjalan normal via `studentIDFromCtx` |
| **Poin & Klaim** | `GET /api/student/points`, `/claim-rules`, `/claims` | ✅ Dipakai (`app.html:2957-3114`) | Belum memakai breakdown kategori dual-point v2 |
| **Notifikasi** | `POST /api/student/announcement/:id/read`, `/read-all` | ⚠️ Stub backend (`student_portal.go:850-862`) | `id` dari dashboard `undefined`; tidak persist di DB |
| | `GET/POST /api/student/notifications` | ✅ Dipakai (`app.html:3224, 3231`) | Terpisah kanal dari pengumuman sekolah & broadcast portal |
| **Keagamaan** | `GET /api/student/doa` | ✅ Dipakai (`app.html:3776`) | Berjalan normal |
| | `GET /api/student/tahfidz` | ✅ Dipakai (`app.html:2360`) | Berjalan normal (`handler_tahfidz.go:104` handle `int` & `string`) |
| **LMS & Bahasa** | `GET /api/student/courses`, `/courses/:id`, `/grades`, `/timetable` | ✅ Dipakai (`app.html:4249-4953`) | `/grades` hanya nilai formatif LMS (bukan e-Rapor TP/Target) |
| | Discussions, assignments submit, quizzes | ✅ Dipakai (`app.html:4596-4795`) | Berjalan normal |
| | `GET/POST /api/student/english/*` (quest, submit, profile, leaderboard) | ✅ Dipakai (`app.html:3958-4178`) | Berjalan normal |
| **SIAKAD** | `GET /api/student/report-cards`, `/student/report-card/print` | ❌ **Rusak oleh Bug #1** | `c.Get("student_id").(int)` gagal pada sesi siswa nyata |
| | `GET /api/student/exam-card/status`, `/student/exam-card/print` | ❌ **Rusak oleh Bug #1** | `c.Get("student_id").(int)` gagal pada sesi siswa nyata |
| | `GET /api/student/invoices`, `/student/finance/receipt/:receipt_no`, `/savings` | ❌ **Rusak oleh Bug #1** | `c.Get("student_id").(int)` gagal pada sesi siswa nyata |
| | `GET/POST /api/student/finance/gateway/orders` | ❌ **Belum dipakai UI** | Backend VA/QRIS sudah aman (`gateway_handler.go`), UI belum ada |
| | `GET /api/student/pkl`, `POST /api/student/pkl/journals` | ❌ **Rusak oleh Bug #1 & Skema V1** | Gagal assert `int` + belum baca kolom PKL V2 (`migration_005`) |
| **Alumni** | `GET/PUT /api/student/alumni-tracer` | ❌ **Rusak oleh Bug #1 & Bug #3 + Belum ada UI** | Alumni diblokir login + handler assert `int` + UI belum dibuat |

---

## 3. Audit Kesenjangan Fitur v2/v3 & UI/UX / Anti-Pattern

1. **Modul v2/v3 di Backend yang Belum Punya Pintu di Portal Siswa:**
   - **Pembayaran Online VA/QRIS** (`payment_gateway_orders` + `payment_gateway_order_items`).
   - **e-Rapor SMK V2 & Tracking Akademik:** `subject_grades.highest_achievement_desc` & `lowest_achievement_desc`, `student_grade_targets` (target vs capaian nilai), `p5_sub_elements` + `p5_student_sub_element_scores`, dan `external_assessments` (UKK, ANBK, TOEIC, sertifikasi LSP/BNSP).
   - **Ekstrakurikuler Berkuota & Presensi Ekskul** (`extracurriculars`, `extracurricular_enrollments`, `extracurricular_attendances` di `migration_003.go`).
   - **Profil Medis Darurat & Dispensasi Medis PJOK/Bengkel** (`student_medical_profiles` bagian non-klinis seperti golongan darah/alergi + `student_activity_exemptions` di `migration_003.go`). *Catatan UU PDP: `wellbeing_*`, `uks_visit_logs`, dan catatan internal konseling tetap **wajib diblokir**.*
   - **Buku Induk Terverifikasi & Program KIP/PIP** (`student_dapodik_profiles`, `guardians`/`student_guardians`, `student_welfare_programs` di `migration_001.go`).
   - **Broadcast Portal Siswa** (`broadcast_campaigns` dengan `target_group = 'students'` dan `channel = 'portal'`).

2. **Temuan UI/UX & Kode Legacy:**
   - **Menu SIAKAD tersembunyi:** Rapor, Kartu Ujian, Keuangan, dan PKL hanya diakses lewat 4 modal `openSiakadFeature()` di bawah tab **Profil** (`app.html:5015-5140`).
   - **Placeholder aktif:** `openAllMenuPopup()` di `app.html:3217-3218` masih memanggil `alert('Menu Lainnya: Fitur dalam pengembangan')`.
   - **Belum ada Dark Mode:** Pencarian `dark:` dan `prefers-color-scheme` di `views/student/app.html` & `views/student/login.html` menghasilkan 0 class dark mode UI (bertentangan dengan standar `AGENTS.md` / `REDESIGN.md`).
   - **Lebar Container:** `.mobile-container` di `app.html:83` memakai `max-width: 414px` (sedangkan standar pedoman `AGENTS.md` menyebut `480px`).
   - **Anti-Pattern SQL di Handler v1:** `student_portal.go` (`GetStudentClaimRules`, `GetMyClaimsHistory`, `SubmitStudentClaim` baris `671-835`) masih memanggil `CREATE TABLE IF NOT EXISTS ... INTEGER PRIMARY KEY AUTOINCREMENT` di dalam HTTP handler (tidak kompatibel Dual-Engine MySQL dan tidak melalui `schema_migrations`).
