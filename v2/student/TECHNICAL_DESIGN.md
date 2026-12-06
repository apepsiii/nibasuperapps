# Spesifikasi Desain Teknis — Epic 8: Student Portal v3.1

> **Acuan Standar:** [`../AGENTS.md`](../AGENTS.md), [`../DB_ANTI_PATTERN_AUDIT.md`](../DB_ANTI_PATTERN_AUDIT.md), [`../RBAC_AND_PRIVACY_DESIGN.md`](../RBAC_AND_PRIVACY_DESIGN.md).  
> **Prinsip Utama:** Dual-Engine **SQLite** & **MySQL 8+**, *Layered Architecture* (`Handler -> Service -> Repository`), query **SARGable** tanpa N+1, `BIGINT` untuk seluruh nilai Rupiah, serta *Server-Side Privacy Projection* patuh UU PDP.

---

## 1. Struktur Paket Backend Modular

Untuk menghentikan penumpukan kode di file legacy `internal/handler/student_portal.go` (~863 baris), fitur baru Portal Siswa dipisah ke paket domain baru mengikuti pola `internal/modules/portal/` & `internal/modules/academic/`:

```text
internal/
├── database/
│   ├── migration_006.go                 # [BARU] 006_v3_student_portal (student_announcement_reads, DDL point_rules/point_claims Dual-Engine)
│   └── migrations.go                    # Daftarkan migration006StudentPortal()
├── modules/
│   ├── shared/
│   │   └── student_ctx.go               # [BARU] Helper kanonik StudentIDFromContext(c) & StudentStatusFromContext(c)
│   └── studentportal/                   # [BARU] Paket modular fitur Student Portal v3.1
│       ├── models.go                    # Request/Response DTO (Akademik V2, Ekskul, Medis Aman, Profil 360°, Dashboard V2)
│       ├── repository.go                # SQL SARGable & batch IN (...) kompatibel SQLite & MySQL via shared.Dialect
│       ├── service.go                   # Logika bisnis, proyeksi privasi UU PDP, & atomik enrollment ekskul
│       └── handler.go                   # Echo HTTP handlers (tanpa query SQL langsung)
└── handler/
    ├── student_portal.go                # Perbaikan StudentAuth, StudentLogin (izinkan graduated), & hubungkan ke service baru
    ├── siakad_phase3.go                 # Pakai shared.StudentIDFromContext(c)
    ├── siakad_phase4.go                 # Pakai shared.StudentIDFromContext(c) + perluas query PKL V2
    ├── siakad_phase6.go                 # Pakai shared.StudentIDFromContext(c)
    ├── siakad_finance_pro.go            # Pakai shared.StudentIDFromContext(c)
    └── siakad_savings.go                # Pakai shared.StudentIDFromContext(c)
```

---

## 2. Kontrak Autentikasi, Context & Session Scope

### 2.1 Normalisasi `student_id` (Fix Bug #1)
Saat ini `StudentAuth` (`internal/handler/student_portal.go:146-165`) menyimpan `c.Set("student_id", studentID)` sebagai `string`, sedangkan handler lama memakai `studentIDFromCtx(c) string` dan 11 handler SIAKAD/Rollover memakai `c.Get("student_id").(int)`.

**Solusi Dual-Safe (Backward-Compatible):**
1. Buat helper bersama `shared.StudentIDFromContext(c echo.Context) int`:
   ```go
   func StudentIDFromContext(c echo.Context) int {
       switch v := c.Get("student_id").(type) {
       case int:
           return v
       case int64:
           return int(v)
       case string:
           id, _ := strconv.Atoi(strings.TrimSpace(v))
           return id
       default:
           return 0
       }
   }
   ```
2. Di `StudentAuth`:
   - Parse `sidInt, err := strconv.Atoi(strings.TrimSpace(studentID))` dari query `student_sessions` JOIN `students` (`SELECT ss.student_id, ss.expires_at, COALESCE(s.status,'') FROM student_sessions ss JOIN students s ON s.id = ss.student_id WHERE ss.token = ?`).
   - Tolak jika `sidInt <= 0`.
   - Set **`c.Set("student_id", sidInt)`** sebagai `int` **dan** update helper legacy `studentIDFromCtx(c)` (`student_portal.go`) agar membaca `shared.StudentIDFromContext(c)` lalu memformat ke string (`strconv.Itoa`) bagi handler v1 yang masih mengharapkan `string`.
   - Tetap ganti seluruh 11 assertion `.(int)` di handler SIAKAD & `rollover_handler.go` agar memanggil `shared.StudentIDFromContext(c)` untuk konsistensi jangka panjang.

### 2.2 Status Siswa & Mode Alumni (`Bug #3`)
Status pada tabel `students` yang diizinkan masuk melalui `StudentLogin` (`internal/handler/student_portal.go:58-61`):
- **Siswa Aktif:** `""`, `"active"`, `"aktif"` $\rightarrow$ akses penuh Portal Siswa.
- **Alumni Lulusan:** `"graduated"`, `"alumni"` $\rightarrow$ login **diizinkan** dengan `c.Set("student_status", "graduated")`.
- **Status Lain (`inactive`, `mutasi`, `expelled`, `withdrawn`):** tetap ditolak dengan `403 Forbidden`.

**Middleware Guard `RequireActiveStudent`:**
Pasang middleware `RequireActiveStudent` pada grup endpoint siswa aktif (presensi harian/leave-requests, submit tugas/kuis LMS, jurnal PKL, pendaftaran ekskul, klaim poin, checkout tagihan baru bila kebijakan melarang alumni membuat order baru). Endpoint berikut tetap **terbuka untuk alumni (`graduated`)**:
- `GET /api/student/dashboard` *(mengembalikan flag `portal_mode: "alumni"` + ringkasan status kelulusan)*
- `GET/PUT /api/student/alumni-tracer`
- `GET /api/student/report-cards` & `/student/report-card/print` *(arsip rapor terbit)*
- `GET /api/student/academic-highlights` *(khusus arsip sertifikasi UKK/BNSP `external_assessments`)*
- `GET /api/student/invoices`, `/api/student/savings`, `/student/finance/receipt/:receipt_no` *(arsip & pelunasan tunggakan pasca-lulus)*
- `GET /api/student/profile` *(read-only profil & kontak)*, `PUT /api/student/pin`, `POST /api/student/logout`

---

## 3. Migrasi Database Dual-Engine (`006_v3_student_portal`)

Seluruh perubahan skema wajib didaftarkan di `internal/database/migrations.go` dengan DDL SQLite & MySQL (memakai helper `shared.Dialect`):

1. **Tabel `student_announcement_reads`** *(memperbaiki stub `MarkAnnouncementRead` & `MarkAllAnnouncementsRead`)*:
   - `student_id INT NOT NULL` (FK $\rightarrow$ `students(id) ON DELETE CASCADE`)
   - `announcement_id INT NOT NULL` (FK $\rightarrow$ `announcements(id) ON DELETE CASCADE`)
   - `read_at DATETIME DEFAULT CURRENT_TIMESTAMP`
   - `PRIMARY KEY (student_id, announcement_id)`
   - Index SARGable: `(student_id, read_at)`.
2. **Tabel `student_broadcast_reads`** *(atau perluasan status baca untuk `broadcast_recipients` `recipient_type='student'`)*:
   - Alternatif bersih tanpa menambah tabel terpisah: gunakan kolom/query pada `broadcast_recipients` untuk `recipient_type = 'student' AND recipient_id = ?` + tabel ringan `student_broadcast_reads (student_id, campaign_id, read_at, PRIMARY KEY (student_id, campaign_id))` agar query tidak mengunci row saat admin memantau status pengiriman.
3. **Konsolidasi `point_rules` & `point_claims`:**
   - Pindahkan `CREATE TABLE IF NOT EXISTS point_rules` dan `point_claims` yang saat ini tersebar di `internal/handler/student_portal.go:671-835` (memakai sintaks SQLite `AUTOINCREMENT`) ke `migration_006.go` menggunakan `d.AutoIncrementPK()` sehingga aman di MySQL 8+.

---

## 4. Spesifikasi Endpoint API Baru & Diperbarui

### 4.1 `GET /api/student/dashboard` *(Diperbarui, Backward-Compatible)*
Pertahankan seluruh key JSON eksisting (`student`, `today`, `points`, `month_stats`, `point_history`, `next_bell`, `announcements`), dan lengkapi:
- `portal_mode`: `"student"` | `"alumni"`
- `student.nisn`, `student.major_name`
- `points_v2`:
  ```json
  {
    "achievement_points": 85,
    "violation_points": 5,
    "net_score": 80,
    "achievement_grade": "Sangat Baik",
    "violation_level": "Aman",
    "english_xp": 420
  }
  ```
  *Query:* Hitung dari `student_achievement_points` (`deleted_at IS NULL`) dan `student_violation_points` (`deleted_at IS NULL`) untuk tahun ajaran aktif, ditambah `english_streaks.total_xp` (tidak lagi bergantung hanya pada legacy `student_points`).
- `announcements`: Sertakan **`id`**, **`is_read`**, dan sumber `source` (`"announcement"` | `"broadcast"`), diurutkan terbaru (`LIMIT 5`).
- `unpaid_summary`:
  ```json
  {
    "unpaid_count": 2,
    "total_unpaid_amount": 750000
  }
  ```
  *Tipe uang wajib `int64` (`BIGINT`), dihitung dengan `COALESCE(SUM(amount - paid_amount), 0)` dari `student_invoices` berstatus `!= 'paid'` dan `(amount - paid_amount) > 0`.*
- `upcoming_agenda_count`: jumlah event terdekat 7 hari ke depan dari `academic_calendar_events` + `lms_meetings`.

### 4.2 `GET /api/student/finance/gateway/orders` & `POST /api/student/finance/gateway/orders` *(Sudah Ada — Integrasi UI)*
Handler berada di `internal/modules/finance/gateway_handler.go:68-116` (`StudentListGatewayOrders`, `StudentCreateGatewayOrder`). Kontrak yang digunakan UI:
- **Create Checkout Request (`CreateGatewayOrderRequest` di `internal/modules/finance/models.go:57-63`):**
  ```json
  {
    "provider": "local_sandbox",
    "channel": "qris",
    "items": [
      { "invoice_id": 12, "amount": 350000 }
    ]
  }
  ```
  *(Note: handler menolak jika `payer_type != "" && payer_type != "student"` atau `payer_id > 0 && payer_id != studentID`, lalu mengisi `payer_type = "student"` dan `payer_id = studentID` otomatis di server — anti-IDOR.)*
- **List Orders (`GET /api/student/finance/gateway/orders?status=pending&cursor=0&limit=20`):** Memakai keyset pagination (`PageResponse[GatewayOrder]`) berisi `order_ref`, `channel`, `gross_amount`, `admin_fee`, `total_amount`, `va_number`, `payment_url`, `status`, `expires_at`, dan `items`.

### 4.3 `GET /api/student/pkl` *(Diperbarui ke Skema PKL V2)*
Perbarui `GetStudentPKL` (`internal/handler/siakad_phase4.go:223-264`) dan `models.PKLPlacement` agar query juga membaca kolom hasil `migration_005.go:242-262`:
- Dari `pkl_industries`: `industry_sector`, `city`, `mou_number`.
- Dari `pkl_placements`: `sk_number`, `dudi_instructor_name`, `dudi_instructor_phone`, `dudi_score`, `school_score`, `att_present_days`, `att_sick_days`, `att_absent_days`, `competency_desc`, `report_signatory`.
- Pertahankan seluruh field lama (`id`, `industry_id`, `industry_name`, `mentor_name`, `start_date`, `end_date`, `final_score`, `predicate`, `notes`, `journals`) agar UI lama tetap kompatibel.

### 4.4 `GET /api/student/academic-highlights` *(Baru)*
Query parameter opsional: `academic_year` & `semester` (default periode aktif). Mengembalikan proyeksi nilai akademik v2/v3 milik `studentID`:
1. **`subject_achievements`**: Dari `subject_grades sg JOIN teacher_assignments ta ... JOIN subjects sub ...`:
   - `subject_id`, `subject_name`, `final_score`, `competency_desc`, `highest_achievement_desc`, `lowest_achievement_desc`, `erapor_sync_status`
   - Dilampirkan hasil per TP via batch query `student_tp_scores` (`WHERE student_id = ?`) JOIN `learning_objectives` (anti-N+1).
2. **`grade_targets`**: Dari `student_grade_targets sgt JOIN subjects sub ...` (`baseline_score`, `target_score`, `current_score`, `gap`, `notes`).
3. **`p5_sub_elements`**: Dari `p5_student_sub_element_scores ps JOIN p5_sub_elements se ... JOIN p5_projects p ...`:
   - `project_title`, `dimension_code`, `element_name`, `sub_element_name`, `achievement_level` (`BB`|`MB`|`BSH`|`SB`), `notes`.
4. **`external_assessments`**: Dari `external_assessments`:
   - `assessment_type` (UKK/BNSP/ANBK/TOEIC), `title`, `organizer`, `score`, `predicate`, `certificate_no`, `assessed_at`.

### 4.5 `GET /api/student/extracurriculars` *(Baru)* & `POST /api/student/extracurriculars/enroll` *(Opsional)*
- **`GET /api/student/extracurriculars`**:
  - `enrolled`: ekskul siswa pada tahun ajaran aktif (`extracurricular_enrollments` JOIN `extracurriculars` LEFT JOIN `staff` pembina), termasuk ringkasan presensi (`present`, `sick`, `permission`, `absent`, `total_sessions`) dihitung melalui agregasi batch `GROUP BY extracurricular_id` di `extracurricular_attendances`.
  - `available`: daftar ekskul aktif (`is_active = 1`), `category`, `schedule_info`, `max_quota`, `current_enrolled` (hasil `LEFT JOIN (SELECT extracurricular_id, COUNT(*) ... GROUP BY ...)`), dan flag `can_self_enroll` dari pengaturan sekolah.
- **`POST /api/student/extracurriculars/enroll`** *(hanya jika `allow_student_ekskul_enroll = true` di pengaturan)*:
  - Dijalankan dalam transaksi atomik `shared.WithTx` dengan pemeriksaan `COUNT(*) < max_quota` + `UNIQUE(extracurricular_id, student_id, academic_year_id)` agar konsisten dengan modul Pastoral anti-overbook.

### 4.6 `GET /api/student/points/v2` *(Baru)*
Menyajikan profil Dual-Point v2 milik siswa yang login (`studentID` diambil dari session, **bukan** `c.Param("id")`) dengan struktur identik `point_v2.go`:
- `achievement_points`, `violation_points`, `achievement_grade`, `violation_level`
- `achievement_breakdown` (`GROUP BY ar.category`) & `violation_breakdown` (`GROUP BY vr.category`)
- `recent_achievements` & `recent_violations` (dengan paginasi/limit jelas).

### 4.7 `GET /api/student/profile` *(Diperbarui)* & `GET /api/student/medical-safety` *(Baru)*
- **Perluasan `GET /api/student/profile`** melalui `studentportal.Service`:
  - Data inti (`students` + `classes` + `majors`): `nis`, `nisn`, `name`, `nickname`, `gender`, `birth_place`, `birth_date`, `email`, `class_name`, `major_name`, `status`.
  - `dapodik_summary` (*read-only* dari `student_dapodik_profiles`): `religion`, `citizenship`, `address_street`, `rt`, `rw`, `kelurahan`, `kecamatan`, `city`, `province`, `postal_code`, `residence_type`, `transportation_mode`. *(Tidak mengembalikan `no_kk` / `nik` utuh jika tidak perlu — atau mask 6 digit tengah demi UU PDP.)*
  - `guardians` (*read-only* dari `student_guardians` JOIN `guardians`): `full_name`, `relationship`, `phone_masked` / `phone`, `is_primary_contact`, `is_billing_contact`.
  - `welfare_badge` (dari `student_welfare_programs`): boolean `has_kip`, `has_kps_pkh`, `is_pip_eligible`, `kip_name`, `pip_eligibility_reason` *(jangan tampilkan `pip_bank_account_no` penuh di API umum siswa tanpa kebutuhan pencairan)*.
- **Endpoint `GET /api/student/medical-safety`:**
  - `medical_card`: `blood_type`, `rhesus`, `allergies`, `medication_permission` (hanya info pertolongan pertama aman).
  - `active_exemptions`: daftar dari `student_activity_exemptions` (`exemption_scope`, `start_date`, `end_date`, `reason`, `is_active`) di mana `end_date >= today` atau riwayat 90 hari terakhir.

---

## 5. Matriks Keamanan, Privasi UU PDP & Disiplin Query

| Data / Tabel | Boleh ke Portal Siswa? | Aturan Proyeksi Server-Side |
| :--- | :---: | :--- |
| `wellbeing_cases`, `wellbeing_notes`, `wellbeing_case_acl` | ❌ **DILARANG KERAS** | Zero query, zero field JSON. Konseling/BK hanya untuk user BK ber-ACL di admin. |
| `uks_visit_logs` (keluhan/tanda vital/tindakan klinis) | ❌ **DILARANG** | Siswa cukup melihat status dispensasi hasil izin (`student_activity_exemptions`), bukan log klinis UKS internal. |
| `student_disciplinary_actions` (catatan internal) | ❌ **Terkunci** | Gunakan ringkasan poin pelanggaran di Dual-Point; surat SP formal diatur lewat alur orang tua/admin. |
| `student_medical_profiles` | ⚠️ **Proyeksi Terbatas** | Hanya `blood_type`, `rhesus`, `allergies`, `medication_permission` milik siswa bersangkutan. |
| `nik`, `no_kk`, `pip_bank_account_no` | ⚠️ **Masked** | Jangan kirim nomor lengkap dalam respons dashboard/profil bila tidak dibutuhkan. |

**Aturan Query Wajib (`DB_ANTI_PATTERN_AUDIT.md`):**
1. Gunakan *half-open date range* (`recorded_date >= ? AND recorded_date < ?`) alih-alih `DATE(col)` / `strftime()`.
2. Gunakan `SELECT` kolom eksplisit (zero `SELECT *`).
3. Seluruh paginasi riwayat panjang mendukung parameter `cursor` & `limit` (`shared.PageRequest` bila di-paginate).
4. Semua endpoint mutating (`POST`, `PUT`, `DELETE`) dari frontend wajib menyertakan header `X-CSRF-Token` (sudah ditangani interceptor `fetch` di `views/student/app.html:41-68`) dan memvalidasi `studentID` hanya dari session cookie (zero parameter `student_id` dari body/query).
