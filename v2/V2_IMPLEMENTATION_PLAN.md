# Rencana Implementasi & Refactoring Kode `nibasuperapps` v2

**Prinsip Kerja:** Seluruh perubahan v2 harus **backward-compatible** selama masa transisi dan tetap menjaga seluruh test suite eksisting (`go test ./tests/...` — 31 file test) lulus di setiap tahapan.

---

## 1. Strategi Merapikan Struktur Kode Go & Database

Saat ini logika inti tersebar di beberapa file berukuran sangat besar (`main.go` ~2.458 baris, `internal/repository/db.go` ~2.885 baris, `internal/handler/siakad_finance_pro.go` ~1.790 baris). Di v2, penambahan fitur baru dipisah ke struktur modular tanpa langsung mematahkan route v1:

```text
cmd/
└── erapor-agent/               # [BARU] Binary lokal (.exe) di laptop Operator untuk sync ke e-Rapor SMK (Port 8154 & 58154)

internal/
├── config/                     # Konfigurasi YAML/Env (tetap)
├── database/                   # [BARU] Migration runner terversi (SQLite & MySQL) + DB helpers
│   ├── migrator.go             # Tabel schema_migrations & eksekutor migrasi idempoten
│   └── migrations/             # File/DDL v2 per tahap (001_iam_buku_induk, 002_hr_cover, dst.)
├── middleware/                 # Auth, CSRF, SecurityHeaders + [BARU] RequirePermission(db, perm)
├── modules/                    # [BARU] Domain modular v2 (Handler -> Service -> Repository)
│   ├── iam/                    # Multi-user Auth, Roles, Permissions, Unified Audit Log, UU PDP Consents
│   ├── students/               # Profil 360°, Buku Induk Dapodik, Guardians, Custom Registers
│   ├── hr/                     # Staff HR Profiles, Documents, Staff Leave, Cover Manager
│   ├── pastoral/               # Wellbeing/BK (3-Tier + ACL), UKS/Medical, Exemptions, Disciplinary Actions
│   ├── academic/               # Rooms, Jadwal Blok, TP & Asesmen e-Rapor SMK, P5 Sub-Elemen, Ekskul, Tahfidz, Alumni
│   ├── admissions/             # Feeder Schools, PPDB Pipeline, Auto-Billing Hook
│   ├── finance/                # Payment Gateway (VA/QRIS + order_items), COA, RAB/Budget
│   ├── portal/                 # Parent Portal terpisah, Parents' Evening Booking, Broadcast
│   └── central/                # NIBA Central BI, Early Warning Radar, AI Q&A Reporting
└── handler/ & repository/      # Handler v1 eksisting (dirapikan bertahap & disambungkan ke v2)
```

---

## 2. Urutan Eksekusi Bertahap (*Incremental Rollout*)

### Tahap 0: Versioned Migration Runner & Baseline Test (`database/migrator.go`)
- Tambah tabel `schema_migrations (version VARCHAR(64) PRIMARY KEY, name VARCHAR(191), applied_at DATETIME)` untuk SQLite & MySQL.
- Jalankan setelah `RunMigrations(db)` eksisting di `internal/repository/db.go` agar instalasi baru maupun DB lama otomatis ter-upgrade secara deterministik tanpa error duplikat index di MySQL.

### Tahap 1: Fondasi Keamanan, Single ID, Profil Sekolah & Buku Induk Siswa Dapodik (Gelombang 1A)
- **Migrasi `001_v2_iam_and_buku_induk`:**
  - Buat `users`, `user_sessions`, `roles`, `permissions`, `role_permissions`, `user_roles`, `unified_audit_logs`, `data_privacy_consents`.
  - Buat `school_profile` (NPSN, NSS, akreditasi, kepala sekolah/kurikulum/bendahara untuk kop rapor/SKL/kwitansi).
  - Buat `feeder_schools`, `guardians`, `student_guardians`, `student_dapodik_profiles`, `student_registrations`, `student_periodic_records`, `student_welfare_programs`, `school_work_days`.
  - Lengkapi kolom inti `students` (`nisn`, `nik`, `nickname`, `gender`, `birth_place`, `birth_date`, `email`, `major_id`) dan tambah kolom `attendance_logs.staff_id` + composite index `(staff_id, date)` & `(student_id, date)`.
- **Backfill Otomatis (Idempoten):**
  - Seed 9 Role standar sekolah (`superadmin`, `kepsek`, `kurikulum`, `kesiswaan`, `bk`, `uks`, `bendahara`, `sarpras`, `tu`) + permission matrix.
  - Migrasikan akun admin dari `config.yaml` ke `users` (`superadmin`) dan baris `operators` ke `users` (`operator_sholat`), tetap jaga kompatibilitas login selama masa transisi.
  - Ekstrak `students.nis_siswa` $\rightarrow$ `students.nisn`, `students.birthday` $\rightarrow$ `students.birth_date`, serta pasangan `students.parent_phone` + `parent_name` ke `guardians` + `student_guardians` (otomatis mendeteksi saudara kandung).
  - Isi `attendance_logs.staff_id` & `student_id` yang masih NULL dari data lama.
- **Kode Go & UI:**
  - Aktifkan middleware `RequirePermission` di route `/admin/*` + halaman **Control Panel (Manajemen User & Role)** dan **Identitas Resmi Sekolah** di `/admin/settings`.
  - Perbarui `staff_attendance.go`, `pages.go`, dan `report.go` agar query presensi bersifat SARGable (`>= ? AND < ?`) dan join ketat via `staff_id`/`student_id`.

### Tahap 2: HR Staf, Spektrum SMK, Ruangan Terpadu, Cover Manager & Student Profile 360° (Gelombang 1B)
- **Migrasi `002_v2_hr_rooms_cover`:**
  - Buat `staff_hr_profiles` (NUPTK, NIY/NIGK, NRG, PTK Type, TMT, JTM wajib), `staff_documents`, `staff_leave_requests`, `rooms` (terhubung ke Sarpras `asset_locations`), `subject_departments`, `teacher_cover_assignments`.
  - Standarisasi `majors` (Spektrum Keahlian SMK), `classes` (`grade_level` eksplisit, `rombel_type`, `default_room_id`), `subjects` (`curriculum_group`, `rapor_sort_order`, `weekly_jp`, `parent_subject_id`), `teacher_assignments` (*Team Teaching* + `weekly_jp`), dan `class_timetables` (`room_id` & `week_cycle`).
- **Fitur:**
  - Halaman detail Staf HR & Pengajuan Cuti Guru $\rightarrow$ memicu **Cover Manager** (penugasan guru pengganti otomatis).
  - Rombak `/admin/student/:id` menjadi **Student Profile 360° + 7-Day Feed** dengan *Server-Side Data Projection* (mematuhi RBAC).

### Tahap 3: Pastoral (Wellbeing 3-Tier, UKS, Ekskul, Kohort & Tahfidz) (Gelombang 2A)
- **Migrasi `003_v2_pastoral_wellbeing_medical`:**
  - Buat `wellbeing_cases`, `wellbeing_notes`, `wellbeing_case_acl`, `student_medical_profiles`, `uks_visit_logs`, `student_activity_exemptions`, `student_disciplinary_actions`, `custom_registers`, `custom_register_members`, `extracurricular_enrollments`, `extracurricular_attendances`, `student_tahfidz_logs`.
- **Fitur:**
  - Workspace khusus **Guru BK** (enkripsi AES-256-GCM untuk catatan Tier 3 + audit log setiap pembacaan).
  - Workspace **UKS**, Izin Praktik/PJOK, Ekskul berkuota, Kohort PIP/Beasiswa, dan Log Tahfidz.

### Tahap 4: PPDB Pipeline, Payment Gateway, Portal Orang Tua, e-Rapor SMK & NIBA Central (Gelombang 2B & 3)
- **Migrasi `004_v2_admissions_finance_erapor_central`:**
  - Buat `ppdb_major_quotas`, `ppdb_documents`, `payment_gateway_orders`, `payment_gateway_order_items`, `coa_accounts`, `department_budgets`, `parent_booking_events`, `parent_booking_slots`, `broadcast_campaigns`, `broadcast_recipients`, `analytics_student_risk_snapshots`, `learning_objectives`, `assessment_plans`, `assessment_plan_tps`, `student_tp_scores`, `erapor_sync_mappings`, `erapor_sync_logs`, `p5_sub_elements`, `p5_student_sub_element_scores`, `student_grade_targets`, `p5_project_dimensions`, `external_assessments`, `alumni_profiles`.
  - Tambah field e-Rapor & industri pada `subject_grades` (`highest_achievement_desc`, `lowest_achievement_desc`, `erapor_sync_status`, `erapor_synced_at`), `pkl_industries` (`industry_sector`, `mou_number`, `quota_per_period`), dan `pkl_placements` (`sk_number`, `dudi_instructor_name`, `dudi_score`, `school_score`, `att_*_days`, `competency_desc`, `report_signatory`).
  - Konversi bertahap tabel keuangan & aset lama (`REAL`/`DOUBLE` $\rightarrow$ `BIGINT` Rupiah bulat) + tambah `finance_expense_id` pada `assets` & `asset_maintenance_tickets`.
- **Fitur:**
  - **Auto-Invoice PPDB** + **Payment Gateway (QRIS/VA auto-reconcile)** + **Diskon Saudara Kandung otomatis**.
  - **Standar Rapor & Feeder e-Rapor SMK:** Input TP, formatif/sumatif, auto-generate deskripsi capaian tertinggi/terendah ($\le$ 300 char), **Smart Excel Template Filler**, impor balik Leger e-Rapor, serta **Local Operator Sync Agent (`cmd/erapor-agent`)** untuk sinkron otomatis ke e-Rapor lokal (Port `8154` & `58154`).
  - **Parent Portal** terpisah (`/parent/app`) + *Parents' Evening Booking* + **Broadcast Wizard**.
  - **Validator & Ekspor Dapodik/EMIS** + **NIBA Central** (Early Warning Radar & AI Q&A Reporting).

---

## 3. Aturan Verifikasi Setiap Tahap

Setiap selesai 1 tahap migrasi/modul, wajib lolos:
1. `go vet ./...` dan `go build -o nul .` tanpa error.
2. `go test ./tests/...` — **seluruh test v1 tetap hijau**, ditambah unit & integration test baru untuk modul v2 (khususnya uji isolasi RBAC: memastikan akun Bendahara mendapat `403` saat mengakses endpoint Wellbeing/UKS, uji SARGable query, & uji konsistensi transaksi SQLite + MySQL).
