# Papan Progres Kanban — `nibasuperapps` v2 (360° School MIS)

**Aturan Papan (Sesuai [AGENTS.md](./AGENTS.md)):**
- **WIP Limit (`🚧 In Progress`):** Maksimal **2 tugas aktif** pada satu waktu agar kualitas terjaga.
- **Alur Kartu:** `🧊 Backlog` $\rightarrow$ `📋 Ready / Planned` *(sudah di-breakdown)* $\rightarrow$ `🚧 In Progress` $\rightarrow$ `🔍 Verification / QA` $\rightarrow$ `✅ Done`.
- **Target Rilis SemVer:**
  - **`v2.2.0` – `v2.4.0` (*Minor*):** Fondasi v2 & modul baru yang *backward-compatible* dengan v1.
  - **`v3.0.0` (*Major*):** Transisi penuh ke arsitektur 360° (RBAC wajib multi-user, pemisahan Portal Orang Tua, penghapusan endpoint/tabel legacy v1).

---

## 📊 Ringkasan Progres per Gelombang

| Gelombang / Epic | Target Versi | Total Tugas | Selesai | Status |
| :--- | :---: | :---: | :---: | :--- |
| **Epic 0: Riset, Audit & Blueprint Arsitektur** | `docs` | 4 | 4 | ✅ Selesai |
| **Epic 1: Fondasi Teknis, Versioned DB & Single Versioning** | `v2.2.0` | 3 | 3 | ✅ Selesai |
| **Epic 2: Multi-User RBAC, Audit UU PDP & Buku Induk Dapodik** | `v2.2.0` | 4 | 1 | 🚧 In Progress |
| **Epic 3: Perbaikan Anti-Pattern Query & Legacy Cleanup** | `v2.3.0` | 3 | 0 | 🧊 Backlog |
| **Epic 4: HR Staf, Cover Manager & Student Profile 360°** | `v2.4.0` | 3 | 0 | 🧊 Backlog |
| **Epic 5: Pastoral (BK 3-Tier, UKS, Ekskul, Kohort, Tahfidz)** | `v2.5.0` | 5 | 0 | 🧊 Backlog |
| **Epic 6: PPDB Auto-Billing, Payment Gateway & Parent Portal** | `v3.0.0` | 4 | 0 | 🧊 Backlog |
| **Epic 7: Standar e-Rapor SMK, Local Agent & NIBA Central BI** | `v3.0.0` | 4 | 0 | 🧊 Backlog |

---

## ✅ Done

| ID | Epic | Tugas | Hasil / Artefak | Tanggal |
| :--- | :--- | :--- | :--- | :---: |
| `V2-001` | Epic 0 | Audit mendalam `nibasuperapps` vs 7 Pilar iSAMS & identifikasi 9 nilai plus lokal | [ISAMS_AUDIT_MAPPING.md](./ISAMS_AUDIT_MAPPING.md) | 2026-12-05 |
| `V2-002` | Epic 0 | Simulasi alur data lintas modul, desain keamanan 4 lapis RBAC/UU PDP, & desain NIBA Central | [CROSS_MODULE_DATA_FLOW.md](./CROSS_MODULE_DATA_FLOW.md), [RBAC_AND_PRIVACY_DESIGN.md](./RBAC_AND_PRIVACY_DESIGN.md), [CENTRAL_BI_ANALYTICS.md](./CENTRAL_BI_ANALYTICS.md) | 2026-12-05 |
| `V2-003` | Epic 0 | Audit SQL anti-pattern & perancangan Skema Database v2 (SQLite+MySQL, Buku Induk Dapodik, e-Rapor SMK + Agent `8154`/`58154`) | [DB_ANTI_PATTERN_AUDIT.md](./DB_ANTI_PATTERN_AUDIT.md), [DB_SCHEMA_V2.md](./DB_SCHEMA_V2.md), [ERAPOR_SMK_SYNC_DESIGN.md](./ERAPOR_SMK_SYNC_DESIGN.md) | 2026-12-05 |
| `V2-004` | Epic 0 | Penyusunan Peta Jalan, Rencana Implementasi Modular, `AGENTS.md`, `KANBAN.md`, & `CHANGELOG.md` | [V2_STRATEGY_AND_ROADMAP.md](./V2_STRATEGY_AND_ROADMAP.md), [V2_IMPLEMENTATION_PLAN.md](./V2_IMPLEMENTATION_PLAN.md), [AGENTS.md](./AGENTS.md) | 2026-12-05 |
| `V2-005` | Epic 1 | Single Source of Truth Versioning (`version.go` + `internal/version` + `ldflags` di `router.go`, `config.go`, `sarpras_page.go`, `build.sh`, & templates) | [../internal/version/version.go](../internal/version/version.go), [../version.go](../version.go), [../build.sh](../build.sh) | 2026-12-05 |
| `V2-006` | Epic 1 | Versioned Migration Runner (`schema_migrations`, Dual-Engine SQLite & MySQL, DDL helpers) terintegrasi ke `InitDB()` | [../internal/database/migrator.go](../internal/database/migrator.go), [../internal/database/ddl.go](../internal/database/ddl.go), [../internal/repository/db.go](../internal/repository/db.go) | 2026-12-05 |
| `V2-007` | Epic 1 | Kerangka Paket Modular & Shared Helpers (`internal/modules/shared`: Keyset Pagination, Dual-Engine Dialect, Response DTO, & Atomic `WithTx`) | [../internal/modules/shared/dialect.go](../internal/modules/shared/dialect.go), [../internal/modules/shared/pagination.go](../internal/modules/shared/pagination.go), [../internal/modules/shared/response.go](../internal/modules/shared/response.go), [../internal/modules/shared/tx.go](../internal/modules/shared/tx.go) | 2026-12-05 |
| `V2-008` | Epic 2 | Migrasi `001_v2_iam_and_buku_induk` (Dual-Engine SQLite & MySQL: 17 tabel Domain A/B, `school_profile`, `school_work_days`, & ekspansi `students`/`attendance_logs`) | [../internal/database/migration_001.go](../internal/database/migration_001.go), [../internal/database/migrations.go](../internal/database/migrations.go), [../internal/database/migration_001_test.go](../internal/database/migration_001_test.go) | 2026-12-05 |

---

## 🔍 Verification / QA

*(Belum ada tugas yang sedang dalam tahap QA)*

---

## 🚧 In Progress *(WIP Limit: Maks 2)*

| ID | Epic | Tugas | Subtugas & Progress |
| :--- | :--- | :--- | :--- |
| `V2-009` | Epic 2 | **Idempotent Backfill Script (`001b_v2_iam_buku_induk_backfill`)** | 1) Seed 9 role standar (`superadmin`, `kepsek`, `kurikulum`, `kesiswaan`, `bk`, `uks`, `bendahara`, `sarpras`, `tu`) + `operator_sholat` & permission matrix<br>2) Migrasi admin `config.yaml` & `operators` ke `users` + `user_roles`<br>3) Ekstraksi `parent_phone`/`parent_name` ke `guardians`/`student_guardians` (deteksi saudara kandung)<br>4) Backfill `attendance_logs.staff_id` & `student_id`, `nis_siswa` $\rightarrow$ `nisn`, `birthday` $\rightarrow$ `birth_date`, `work_days` $\rightarrow$ `school_work_days`, & default `school_profile`<br>5) Tests idempotensi & zero data loss |

---

## 📋 Ready / Planned *(Sudah Siap Dikerjakan)*

| ID | Epic | Tugas | Breakdown Rencana Kerja | Dependensi |
| :--- | :--- | :--- | :--- | :---: |
| `V2-010` | Epic 2 | **Middleware `RequirePermission`, Multi-User Login, Control Panel User/Role & Test Isolasi `403`** | 1) Repository/Service/Handler `internal/modules/iam/` + `unified_audit_logs`<br>2) Middleware `RequirePermission` (`internal/middleware/rbac.go`) + `403.html`/JSON handler<br>3) Multi-user `Login`/`Logout`/`AdminAuth` (`user_sessions` + backward-compatible `config.yaml`)<br>4) Route protection di `internal/router/router.go` & UI Control Panel User/Role/Audit + Identitas Sekolah di `/admin/settings`<br>5) Integration test isolasi `403 Forbidden` antar peran | `V2-009` |
| `V2-011` | Epic 2 | **Backend API & UI Buku Induk Dapodik + Validator & Cetak Digital** | 1) Repository/Service/Validator/Handler `internal/modules/students/` (Kependudukan, Ayah/Ibu/Wali, Periodik, KIP/PIP, Registrasi, Feeder School)<br>2) Validator kelengkapan Dapodik (individual + batch) & Ekspor CSV<br>3) UI Tab Buku Induk di `/admin/student/:id`, panel validator di `/admin/academics`, & template cetak A4 `views/print/buku_induk.html`<br>4) Backward compatibility v1 + unit/integration/RBAC tests | `V2-009` |

---

## 🧊 Backlog

*(Seluruh kartu Epic 2 sedang dalam antrean eksekusi aktif di `Ready / Planned` & `In Progress`)*

### Epic 3 — Perbaikan Anti-Pattern & Konsolidasi Legacy (`v2.3.0`)
| ID | Tugas | Dependensi |
| :--- | :--- | :---: |
| `V2-012` | **Refactor Query Non-SARGable & N+1:** Ubah `DATE()`/`strftime()`/`LOWER()` menjadi half-open range di `siakad_finance_pro.go`, `attendance.go`, `report.go`, `pages.go`; hilangkan N+1 di `lms_question_bank.go` & `siakad_phase2.go`. | `V2-007` |
| `V2-013` | **Keyset Pagination & Batch Transactions:** Tambah cursor pagination pada log audit, jurnal keuangan, absensi, dan log WA; bungkus `AdminGenerateClassInvoices` dalam transaksi atomik. | `V2-007` |
| `V2-014` | **Konsolidasi Periode & Legacy Bridges:** Sinkronkan `semesters` ke `academic_years`, arahkan `PromoteStudents` ke `AdminProcessPromotion`, dan migrasi sisa saldo `student_points` ke Dual-Track V2. | `V2-009` |

### Epic 4 — HR Staf, Cover Manager & Student Profile 360° (`v2.4.0`)
| ID | Tugas | Dependensi |
| :--- | :--- | :---: |
| `V2-015` | **Migrasi `002_v2_hr_rooms_cover` & Standar Akademik/HR:** Buat `staff_hr_profiles` (GTK Dapodik + NIY/NRG), `staff_documents`, `staff_leave_requests`, `rooms` (sinkron `asset_locations`), `subject_departments`, `teacher_cover_assignments`, plus standarisasi `majors` (Spektrum SMK), `classes` (`grade_level` eksplisit), `subjects` (`rapor_sort_order`/`weekly_jp`), & `teacher_assignments` (*team teaching* + JP). | `V2-010` |
| `V2-016` | **Cover Manager (Guru Pengganti):** Deteksi slot mengajar guru cuti/izin, filter guru kosong serumpun, penugasan inval, & akses sementara isi jurnal/absensi di Portal Guru. | `V2-015` |
| `V2-017` | **Student Profile 360° + *7-Day Feed*:** Rombak `/admin/student/:id` dengan *Server-Side Data Projection* (mematuhi RBAC & menyembunyikan data BK/UKS dari akun Keuangan). | `V2-010`, `V2-011` |

### Epic 5 — Pastoral, Wellbeing 3-Tier, UKS, Ekskul & Islam Terpadu (`v2.5.0`)
| ID | Tugas | Dependensi |
| :--- | :--- | :---: |
| `V2-018` | **Migrasi `003_v2_pastoral_wellbeing_medical`:** Buat seluruh tabel Domain D (Wellbeing, Medical/UKS, Exemptions, Disciplinary Actions, Custom Registers, Ekskul Enrollments/Attendances, Tahfidz). | `V2-010` |
| `V2-019` | **Wellbeing Manager (BK 3-Tier + Enkripsi Tier 3 + ACL + Read Audit):** Workspace khusus Konselor BK dengan enkripsi AES-256-GCM dan `unified_audit_logs` setiap akses baca. | `V2-018` |
| `V2-020` | **Medical Centre (UKS) & Izin PJOK/Bengkel:** Rekam medis alergi/kronis, log kunjungan UKS + notif WA ortu, serta `student_activity_exemptions`. | `V2-018` |
| `V2-021` | **Ekskul Penuh, Kohort Khusus & Sanksi Formal:** Pendaftaran ekskul berkuota, absensi kegiatan ekskul, `custom_registers` (PIP/KIP/LKS), & SP1/SP2/SP3/Skorsing. | `V2-018` |
| `V2-022` | **Modul Tahfidz & Mutabaah Yaumiyah:** Input setoran ziyadah/murajaah/tasmi guru pembimbing & integrasi tampilan ke Portal Siswa/Ortu + Student Profile 360°. | `V2-018` |

### Epic 6 — PPDB Auto-Billing, Payment Gateway & Parent Portal (`v3.0.0`)
| ID | Tugas | Dependensi |
| :--- | :--- | :---: |
| `V2-023` | **Konversi Kolom Keuangan & Sarpras (`REAL`/`DOUBLE` $\rightarrow$ `BIGINT` Rupiah) + COA/RAB:** Migrasi aman tipe uang eksisting (`student_invoices`, `assets`, `asset_maintenance_tickets`), tautkan `finance_expense_id` Sarpras, serta `coa_accounts` & `department_budgets`. | `V2-013` |
| `V2-024` | **PPDB Pipeline, Kuota, Dokumen & Auto-Billing:** Tambah `ppdb_major_quotas`, `ppdb_documents` (verifikasi KK/Akta/SKL), *offer letter*, auto-invoice uang pangkal (`ppdb_applicant_id`), konversi atomik ke Buku Induk Dapodik, & diskon saudara kandung berbasis `student_guardians`. | `V2-011`, `V2-023` |
| `V2-025` | **Payment Gateway Lokal (`payment_gateway_orders` + `order_items`):** Checkout VA/QRIS untuk tagihan SPP & PPDB dengan webhook auto-reconcile ke jurnal akuntansi. | `V2-023` |
| `V2-026` | **Parent Portal Terpisah + *Parents' Evening Booking* + Broadcast Wizard:** UI khusus wali murid (multi-anak, bayar tagihan, pesan jadwal konsultasi rapor) + broadcast WA/Email terfilter. | `V2-010`, `V2-025` |

### Epic 7 — Standar e-Rapor SMK, Local Agent & NIBA Central BI (`v3.0.0`)
| ID | Tugas | Dependensi |
| :--- | :--- | :---: |
| `V2-027` | **Standar Penilaian e-Rapor SMK + P5 Sub-Elemen + PKL/DUDI:** Migrasi `004` (`learning_objectives`, `assessment_plans`, `student_tp_scores`, auto-deskripsi $\le$ 300 char, `erapor_sync_*`, perluasan `pkl_industries` & `pkl_placements` nilai DUDI+Sekolah) + *Smart Excel Template Filler* & *Leger Sync*. | `V2-014` |
| `V2-028` | **Local Operator Sync Agent (`cmd/erapor-agent`):** Binary `.exe` di laptop operator (Read-Only PostgreSQL `58154` + Auto-Import Web `8154`) agar guru cukup input 1x. | `V2-027` |
| `V2-029` | **End-of-Year Rollover Wizard & Alumni Tracer Study:** Penutupan tahun ajaran terpandu (kloning tarif/skema, arsip jadwal, peralihan kelas XII $\rightarrow$ `alumni_profiles`). | `V2-014`, `V2-027` |
| `V2-030` | **NIBA Central BI, Early Warning Radar & AI Q&A Analyst:** Snapshot `analytics_student_risk_snapshots`, dasbor pimpinan lintas departemen, & AI Q&A patuh RBAC berbasis `ai_settings.go`. | `V2-017`, `V2-019`, `V2-023` |
