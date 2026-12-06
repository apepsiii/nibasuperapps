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
| **Epic 2: Multi-User RBAC, Audit UU PDP & Buku Induk Dapodik** | `v2.2.0` | 4 | 4 | ✅ Selesai |
| **Epic 3: Perbaikan Anti-Pattern Query & Legacy Cleanup** | `v2.3.0` | 3 | 3 | ✅ Selesai |
| **Epic 4: HR Staf, Cover Manager & Student Profile 360°** | `v2.4.0` | 3 | 3 | ✅ Selesai |
| **Epic 5: Pastoral (BK 3-Tier, UKS, Ekskul, Kohort, Tahfidz)** | `v2.5.0` | 5 | 5 | ✅ Selesai |
| **Epic 6: PPDB Auto-Billing, Payment Gateway & Parent Portal** | `v3.0.0` | 4 | 2 | 🚧 In Progress |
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
| `V2-009` | Epic 2 | Idempotent Backfill Script (`001b_v2_iam_buku_induk_backfill`: 9 role + `operator_sholat` & permission matrix, migrasi admin & `operators` ke `users`, ekstraksi `guardians` & saudara kandung, `attendance_logs.staff_id`/`student_id`, `nisn`, `birth_date`, `school_work_days`, `school_profile`) | [../internal/database/backfill_001.go](../internal/database/backfill_001.go), [../internal/database/backfill_001_test.go](../internal/database/backfill_001_test.go) | 2026-12-05 |
| `V2-010` | Epic 2 | Middleware `RequirePermission`, Multi-User Login (`users` + `user_sessions`), Control Panel Manajemen User/Role + Identitas Sekolah (`/admin/settings`), & Test Isolasi `403 Forbidden` | [../internal/middleware/rbac.go](../internal/middleware/rbac.go), [../internal/modules/iam/](../internal/modules/iam/), [../views/admin/settings.html](../views/admin/settings.html), [../tests/v2_rbac_isolation_test.go](../tests/v2_rbac_isolation_test.go) | 2026-12-06 |
| `V2-011` | Epic 2 | Backend API & UI Buku Induk Dapodik (Kependudukan, Ayah/Ibu/Wali, Saudara Kandung, Registrasi, Periodik, KIP/PIP, Feeder Schools), Validator Kelengkapan + Ekspor CSV, & Cetak Buku Induk Digital A4 | [../internal/modules/students/](../internal/modules/students/), [../views/admin/student_detail.html](../views/admin/student_detail.html), [../views/admin/academics.html](../views/admin/academics.html), [../views/print/buku_induk.html](../views/print/buku_induk.html), [../tests/v2_buku_induk_test.go](../tests/v2_buku_induk_test.go) | 2026-12-06 |
| `V2-012` | Epic 3 | Refactor Query Non-SARGable & N+1 (`siakad_finance_pro.go`, `attendance.go`, `report.go`, `attendance_index.go`, `holiday.go`, `staff_attendance.go`, `student_portal.go`, `achievement_approval.go`, `audit_helper.go`, `english.go`, `prayer.go`, `siakad_phase3.go`, `lms_question_bank.go`, `siakad_phase2.go`) | [../internal/handler/siakad_finance_pro.go](../internal/handler/siakad_finance_pro.go), [../internal/handler/attendance.go](../internal/handler/attendance.go), [../internal/handler/report.go](../internal/handler/report.go), [../internal/handler/english.go](../internal/handler/english.go), [../internal/handler/prayer.go](../internal/handler/prayer.go), [../internal/handler/lms_question_bank.go](../internal/handler/lms_question_bank.go), [../internal/handler/siakad_phase2.go](../internal/handler/siakad_phase2.go), [../tests/v2_query_cleanup_test.go](../tests/v2_query_cleanup_test.go) | 2026-12-06 |
| `V2-013` | Epic 3 | Keyset Pagination (`shared.PageRequest` pada log audit, jurnal keuangan, absensi harian, & log WA) + Atomic Batch Tx (`AdminGenerateClassInvoices` & `SyncLMSGradesToSubjectGrades`) | [../internal/handler/siakad_finance_pro.go](../internal/handler/siakad_finance_pro.go), [../internal/handler/attendance.go](../internal/handler/attendance.go), [../internal/handler/wa.go](../internal/handler/wa.go), [../views/admin.html](../views/admin.html), [../tests/v2_query_cleanup_test.go](../tests/v2_query_cleanup_test.go) | 2026-12-06 |
| `V2-014` | Epic 3 | Konsolidasi Periode & Legacy Bridges (Migrasi `001c_v2_period_and_points_consolidation`: sinkronisasi `semesters` <-> `academic_years` + `academic_year_id`, bridge `PromoteStudents` -> `ProcessStudentPromotionTx`/`AdminProcessPromotion`, & migrasi idempoten sisa saldo `student_points` ke Dual-Track V2) | [../internal/database/migration_001c.go](../internal/database/migration_001c.go), [../internal/database/migration_001c_test.go](../internal/database/migration_001c_test.go), [../internal/handler/siakad_phase1.go](../internal/handler/siakad_phase1.go), [../internal/handler/student.go](../internal/handler/student.go), [../internal/handler/point_v2.go](../internal/handler/point_v2.go), [../tests/v2_query_cleanup_test.go](../tests/v2_query_cleanup_test.go) | 2026-12-06 |
| `V2-015` | Epic 4 | Migrasi `002_v2_hr_rooms_cover` & `002b` Backfill (Dual-Engine SQLite & MySQL: `staff_hr_profiles`, `staff_documents`, `staff_leave_requests`, `rooms` sinkron `asset_locations`, `subject_departments`, `teacher_cover_assignments`, standarisasi `majors`, `classes`, `subjects`, `teacher_assignments`, `class_timetables`, serta seed permission HR/Cover) | [../internal/database/migration_002.go](../internal/database/migration_002.go), [../internal/database/migrations.go](../internal/database/migrations.go), [../internal/database/migration_002_test.go](../internal/database/migration_002_test.go) | 2026-12-06 |
| `V2-016` | Epic 4 | Modul HR Staf & Cover Manager (Guru Pengganti): profil HR GTK/NIY/NRG, dokumen staf, pengajuan & persetujuan izin/cuti, deteksi slot terdampak otomatis, filter guru kosong serumpun, penugasan inval anti-bentrok, UI `/admin/hr` + `/admin/staff/:id` + Portal Guru (izin & akses sementara isi jurnal/presensi kelas inval tercatat di `unified_audit_logs` + RBAC) | [../internal/modules/hr/](../internal/modules/hr/), [../internal/handler/teacher_portal.go](../internal/handler/teacher_portal.go), [../internal/handler/teacher_kbm.go](../internal/handler/teacher_kbm.go), [../internal/handler/teacher_journal.go](../internal/handler/teacher_journal.go), [../views/admin/hr_cover.html](../views/admin/hr_cover.html), [../views/admin/staff_detail.html](../views/admin/staff_detail.html), [../views/teacher/dashboard.html](../views/teacher/dashboard.html), [../views/teacher/class_detail.html](../views/teacher/class_detail.html), [../tests/v2_hr_cover_test.go](../tests/v2_hr_cover_test.go) | 2026-12-06 |
| `V2-017` | Epic 4 | Student Profile 360° + *7-Day Feed* dengan *Server-Side Data Projection* (proyeksi ketat berdasarkan matriks RBAC sebelum query/serialisasi JSON & HTML, pemisahan domain Keuangan/Pastoral/Wellbeing/Medical, pencatatan `VIEW_SENSITIVE` di `unified_audit_logs`, serta redesain UI `/admin/student/:id` & endpoint `/api/v2/students/:id/profile360`) | [../internal/modules/students/profile360.go](../internal/modules/students/profile360.go), [../internal/modules/students/handler.go](../internal/modules/students/handler.go), [../views/admin/student_detail.html](../views/admin/student_detail.html), [../tests/v2_profile360_test.go](../tests/v2_profile360_test.go) | 2026-12-06 |
| `V2-018` | Epic 5 | Migrasi `003_v2_pastoral_wellbeing_medical` & Backfill `003b` (Dual-Engine SQLite & MySQL: 12 tabel Domain D, ekspansi kuota `extracurriculars`, indeks SARGable, seed 10 permission pastoral/medis/tahfidz sambil menjaga 0-akses Superadmin/Bendahara, & 4 kohort dasar) | [../internal/database/migration_003.go](../internal/database/migration_003.go), [../internal/database/migrations.go](../internal/database/migrations.go), [../internal/database/migration_003_test.go](../internal/database/migration_003_test.go) | 2026-12-06 |
| `V2-019` | Epic 5 | Wellbeing Manager (BK 3-Tier + Enkripsi AES-256-GCM Tier 3 fail-closed + `CheckWellbeingCaseAccess` Case ACL + Audit `VIEW_SENSITIVE`/`ACCESS_DENIED` + UI `/admin/wellbeing`) | [../internal/modules/pastoral/crypto.go](../internal/modules/pastoral/crypto.go), [../internal/modules/pastoral/wellbeing_repo.go](../internal/modules/pastoral/wellbeing_repo.go), [../internal/modules/pastoral/wellbeing_service.go](../internal/modules/pastoral/wellbeing_service.go), [../views/admin/wellbeing.html](../views/admin/wellbeing.html), [../tests/v2_pastoral_wellbeing_test.go](../tests/v2_pastoral_wellbeing_test.go) | 2026-12-06 |
| `V2-020` | Epic 5 | Medical Centre (UKS) & Izin PJOK/Bengkel (`student_medical_profiles`, `uks_visit_logs` + notif WA ortu, `student_activity_exemptions`, audit `VIEW_SENSITIVE`, & UI `/admin/medical`) | [../internal/modules/pastoral/medical_repo.go](../internal/modules/pastoral/medical_repo.go), [../internal/modules/pastoral/medical_service.go](../internal/modules/pastoral/medical_service.go), [../internal/modules/pastoral/handler_medical.go](../internal/modules/pastoral/handler_medical.go), [../views/admin/medical.html](../views/admin/medical.html), [../tests/v2_medical_affairs_tahfidz_test.go](../tests/v2_medical_affairs_tahfidz_test.go) | 2026-12-06 |
| `V2-021` | Epic 5 | Ekskul Berkuota Anti-Overbook (atomik konkurensi + presensi), Kohort Khusus (`custom_registers`), & Sanksi Formal (`student_disciplinary_actions` SP1–SP3/Skorsing) + UI `/admin/pastoral` | [../internal/modules/pastoral/student_affairs_repo.go](../internal/modules/pastoral/student_affairs_repo.go), [../internal/modules/pastoral/student_affairs_service.go](../internal/modules/pastoral/student_affairs_service.go), [../internal/modules/pastoral/handler_affairs.go](../internal/modules/pastoral/handler_affairs.go), [../views/admin/pastoral_affairs.html](../views/admin/pastoral_affairs.html), [../tests/v2_medical_affairs_tahfidz_test.go](../tests/v2_medical_affairs_tahfidz_test.go) | 2026-12-06 |
| `V2-022` | Epic 5 | Modul Tahfidz & Mutabaah Yaumiyah (`student_tahfidz_logs`: ziyadah/murajaah/tasmi/mutabaah) + Portal Guru (`/api/guru/tahfidz/*`), Portal Siswa (`/api/student/tahfidz` + `view-tahfidz`), & Integrasi Student Profile 360° RBAC-Projected | [../internal/modules/pastoral/tahfidz_repo.go](../internal/modules/pastoral/tahfidz_repo.go), [../internal/modules/pastoral/tahfidz_service.go](../internal/modules/pastoral/tahfidz_service.go), [../internal/modules/students/profile360.go](../internal/modules/students/profile360.go), [../views/student/app.html](../views/student/app.html), [../views/admin/student_detail.html](../views/admin/student_detail.html), [../tests/v2_medical_affairs_tahfidz_test.go](../tests/v2_medical_affairs_tahfidz_test.go) | 2026-12-06 |
| `V2-023` | Epic 6 | Migrasi `004_v2_finance_bigint_ppdb_parent` & `004b` Seed (Dual-Engine SQLite rebuild + MySQL ALTER: konversi `REAL`/`DOUBLE` $\rightarrow$ `BIGINT` Rupiah & `DATE` di Keuangan & Sarpras, `finance_expense_id` cost link otomatis aset/perawatan ke `finance_expenses` + jurnal akuntansi, `coa_accounts` & `department_budgets`, serta UI COA/RAB shadcn Dark Mode) | [../internal/database/migration_004.go](../internal/database/migration_004.go), [../internal/database/migration_004_test.go](../internal/database/migration_004_test.go), [../internal/modules/finance/](../internal/modules/finance/), [../internal/handler/siakad_finance_pro.go](../internal/handler/siakad_finance_pro.go), [../internal/handler/asset_management.go](../internal/handler/asset_management.go), [../internal/handler/asset_borrowing.go](../internal/handler/asset_borrowing.go), [../views/admin/finance.html](../views/admin/finance.html), [../tests/v2_finance_coa_sarpras_test.go](../tests/v2_finance_coa_sarpras_test.go) | 2026-12-06 |
| `V2-024` | Epic 6 | PPDB Pipeline, Kuota Jurusan/Gelombang (`ppdb_major_quotas`), Dokumen & Verifikasi Anti-IDOR (`ppdb_documents`), Auto-Billing Uang Formulir & Daftar Ulang (`BIGINT` + `ppdb_applicant_id`), Diskon Saudara Kandung via `student_guardians`, *Offer Letter*, Pelunasan Kasir Sebelum Konversi, & Konversi Atomik ke Buku Induk Dapodik + UKS + Kohort KIP + Tabungan | [../internal/modules/admissions/](../internal/modules/admissions/), [../internal/handler/siakad_phase5.go](../internal/handler/siakad_phase5.go), [../internal/handler/siakad_finance_pro.go](../internal/handler/siakad_finance_pro.go), [../internal/router/router.go](../internal/router/router.go), [../views/ppdb.html](../views/ppdb.html), [../views/admin/ppdb_admin.html](../views/admin/ppdb_admin.html), [../views/print/offer_letter.html](../views/print/offer_letter.html), [../tests/v2_ppdb_admissions_test.go](../tests/v2_ppdb_admissions_test.go) | 2026-12-06 |

---

## 🔍 Verification / QA

*(Belum ada tugas yang sedang dalam tahap QA)*

---

## 🚧 In Progress *(WIP Limit: Maks 2)*

*(Tidak ada tugas aktif — siap melanjutkan ke `V2-025` Payment Gateway Lokal)*

---

## 📋 Ready / Planned *(Sudah Siap Dikerjakan)*

*(Menunggu jadwal eksekusi berikutnya)*

---

## 🧊 Backlog

### Epic 6 — PPDB Auto-Billing, Payment Gateway & Parent Portal (`v3.0.0`)
| ID | Tugas | Dependensi |
| :--- | :--- | :---: |
| `V2-025` | **Payment Gateway Lokal (`payment_gateway_orders` + `order_items`):** Checkout VA/QRIS untuk tagihan SPP & PPDB dengan webhook auto-reconcile ke jurnal akuntansi. | `V2-023` |
| `V2-026` | **Parent Portal Terpisah + *Parents' Evening Booking* + Broadcast Wizard:** UI khusus wali murid (multi-anak, bayar tagihan, pesan jadwal konsultasi rapor) + broadcast WA/Email terfilter. | `V2-010`, `V2-025` |

### Epic 7 — Standar e-Rapor SMK, Local Agent & NIBA Central BI (`v3.0.0`)
| ID | Tugas | Dependensi |
| :--- | :--- | :---: |
| `V2-027` | **Standar Penilaian e-Rapor SMK + P5 Sub-Elemen + PKL/DUDI:** Migrasi `004` (`learning_objectives`, `assessment_plans`, `student_tp_scores`, auto-deskripsi $\le$ 300 char, `erapor_sync_*`, perluasan `pkl_industries` & `pkl_placements` nilai DUDI+Sekolah) + *Smart Excel Template Filler* & *Leger Sync*. | `V2-014` |
| `V2-028` | **Local Operator Sync Agent (`cmd/erapor-agent`):** Binary `.exe` di laptop operator (Read-Only PostgreSQL `58154` + Auto-Import Web `8154`) agar guru cukup input 1x. | `V2-027` |
| `V2-029` | **End-of-Year Rollover Wizard & Alumni Tracer Study:** Penutupan tahun ajaran terpandu (kloning tarif/skema, arsip jadwal, peralihan kelas XII $\rightarrow$ `alumni_profiles`). | `V2-014`, `V2-027` |
| `V2-030` | **NIBA Central BI, Early Warning Radar & AI Q&A Analyst:** Snapshot `analytics_student_risk_snapshots`, dasbor pimpinan lintas departemen, & AI Q&A patuh RBAC berbasis `ai_settings.go`. | `V2-017`, `V2-019`, `V2-023` |
