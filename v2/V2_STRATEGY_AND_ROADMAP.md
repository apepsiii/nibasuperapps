# Strategi & Peta Jalan Pengembangan `nibasuperapps` v2 (Terverifikasi terhadap Kode)

Dokumen ini mensintesis **4 Pilar Strategi Menuju Standar iSAMS** dan memvalidasinya langsung terhadap kondisi nyata kode `nibasuperapps` saat ini (`main.go`, `internal/handler/`, `internal/repository/db.go`), sehingga pengembangan v2 tidak mengulang fitur yang sudah ada, melainkan membenahi fondasi data dan menutup celah strategis.

---

## Pilar 1: Pembenahan Arsitektur Data & Inti Sistem (*Single Source of Truth*)

### 1.1 Sentralisasi ID Induk (*Single Student & Staff ID*)
**Temuan Audit Kode Saat Ini (Utang Teknis yang Harus Dibereskan):**
- **Join Presensi Tidak Konsisten:** Di `internal/handler/pages.go` (`StudentProfile`), query `attendance_logs` masih memakai `WHERE (student_id = ? OR rfid_uid = ?)`. Di `internal/handler/staff_attendance.go` (`ExportStaffAttendance`), join ke tabel `staff` bahkan masih memakai `ON ((s.rfid_uid != '' AND s.rfid_uid = al.rfid_uid) OR s.name = al.user_name)`. Jika staf atau siswa ganti nama/ganti kartu RFID, histori absensi berisiko terputus.
- **Dualisme Penempatan Kelas (`students.class_id` vs `student_enrollments`):** Endpoint legacy `PromoteStudents` (`internal/handler/student.go`) hanya melakukan `UPDATE students SET class_id = ?` tanpa menulis ke tabel historis `student_enrollments`, sedangkan `AdminProcessPromotion` (`internal/handler/siakad_phase1.go`) sudah menulis ke keduanya.
- **Dualisme Sistem Poin:** Masih ada data poin legacy (`student_points`) berdampingan dengan sistem V2 (`student_achievement_points`, `student_violation_points`).
- **Identitas Orang Tua Belum Ternormalisasi:** Data orang tua saat ini menempel sebagai teks (`parent_name`, `parent_phone`) di tabel `students`, lalu `parent.go` mencocokkan anak dengan memformat variasi nomor HP (`62...`, `08...`, `+62...`).

**Aksi Perombakan v2:**
1. Wajibkan `student_id` / `staff_id` sebagai *Foreign Key* utama di seluruh tabel transaksi (`attendance_logs.staff_id`, `prayer_logs`, `student_invoices`, dll.) dan lakukan *backfill* data lama.
2. Terapkan arsitektur **Buku Induk Dapodik Anti-*God Table*** ([DB_SCHEMA_V2.md](./DB_SCHEMA_V2.md)): `students` tetap ramping sebagai inti operasional, dilengkapi `guardians` + `student_guardians` (Ayah/Ibu/Wali), `student_dapodik_profiles`, `student_registrations`, `student_periodic_records`, dan `student_welfare_programs`.
3. Terapkan disiplin bebas SQL anti-pattern ([DB_ANTI_PATTERN_AUDIT.md](./DB_ANTI_PATTERN_AUDIT.md)): Dual-Engine **SQLite + MySQL 8+** dengan migrasi berversi (`schema_migrations`), tipe uang `BIGINT` Rupiah (bukan `REAL`/`DOUBLE`), tipe `DATE`/`DATETIME` dengan query *SARGable*, batch query anti-N+1, dan *keyset pagination*.
4. Pensiunkan endpoint legacy (`PromoteStudents`, `student_points` lama) agar seluruh alur hanya melewati *Single Source of Truth* (`student_enrollments` dan Dual-Track Point V2).

### 1.2 Mesin Hak Akses Granular (RBAC) & UU PDP
*(Detail teknis lengkap di [RBAC_AND_PRIVACY_DESIGN.md](./RBAC_AND_PRIVACY_DESIGN.md))*
- Ganti login admin tunggal (`internal/handler/auth.go`) menjadi **Multi-User Staff/Admin Auth** dengan matriks permission `<modul>.<resource>.<aksi>`.
- Terapkan **Sensitivity Tiers** pada modul Wellbeing/BK & UKS (Tier 1–3) + *Case-Level ACL* + *Server-Side Projection* di Student Profile 360°.
- Terapkan **Unified Audit Trail** (mencatat *read & write* data sensitif) dan **Consent Register / Data Privacy Log** sesuai kepatuhan **UU PDP (Pelindungan Data Pribadi)** di Indonesia.

---

## Pilar 2: Prioritas Pengembangan Bertahap (Tersinkronisasi dengan Kondisi Eksisting)

### Fase 1: Siklus Inti Operasional (Admisi $\rightarrow$ Akademik $\rightarrow$ Keuangan)
| Inisiatif Strategis | Status Saat Ini | Target Pekerjaan di v2 |
| :--- | :--- | :--- |
| **Automasi PPDB ke Siswa Aktif** | 🟡 *Sudah ada fondasi* (`AdminConvertPPDBToStudent` di `siakad_phase5.go` sudah insert `students` + `student_enrollments`). | Tambah tahap *enquiry*, jadwal seleksi/tes, cetak *Offer Letter*, notifikasi WA otomatis, dan konversi atomik termasuk salin data wali & catatan medis awal. |
| **Auto-Billing SPP & Diskon** | 🟡 *Sebagian* (`siakad_finance_pro.go` punya tarif, diskon persen/nominal, & generate invoice manual per kelas). | Buat **Auto-Billing Hook** saat konversi PPDB (uang pangkal) & saat aktivasi semester baru (SPP), plus aturan otomatis **diskon saudara kandung** berbasis `student_guardians`. |
| **Jadwal & Presensi Terpadu** | 🟡 *Sebagian* (`class_timetables` cek bentrok kelas/guru; `lms_attendances` mencatat absen pertemuan). | Tambah deteksi bentrok ruangan, sinkronisasi otomatis ke *Unexplained Absence* harian (gerbang vs jam ke-1), serta **Cover Manager** (guru pengganti). |

### Fase 2: Kedalaman Akademik & Kesiswaan (*Pastoral*)
| Inisiatif Strategis | Status Saat Ini | Target Pekerjaan di v2 |
| :--- | :--- | :--- |
| **Buku Nilai & Rapor Standar e-Rapor SMK** | 🟡 *Kurikulum Merdeka dasar berjalan* (`grading_schemes`, `subject_grades`, P5, `report_cards`). | Selaraskan ke standar **e-Rapor SMK Kurikulum Merdeka** ([ERAPOR_SMK_SYNC_DESIGN.md](./ERAPOR_SMK_SYNC_DESIGN.md)): TP (`learning_objectives`), Formatif/Sumatif (`assessment_plans`), auto-deskripsi capaian tertinggi & terendah ($\le$ 300 char), sub-elemen P5, rapor PKL, serta *Target/Baseline Grade Tracking*. |
| **Profil 360° Siswa & Buku Induk Digital** | 🟡 *Dasar* (`StudentProfile` di `pages.go` baru tampilkan biodata, poin, & absen bulan ini). | Satukan dalam 1 layar: Biodata & Buku Induk Dapodik, Akademik/Rapor, Presensi, Poin, PKL, Ekskul, Tahfidz, Keuangan, **Wellbeing/BK (terkunci RBAC)**, **UKS/Medical**, & **7-Day Feed**. |
| **Cover Manager (Guru Pengganti)** | ❌ *Belum ada* | Fitur guru izin/cuti (`staff_leave_requests`) $\rightarrow$ deteksi slot `class_timetables` hari itu $\rightarrow$ rekomendasi guru pengganti kosong & serumpun (`teacher_cover_assignments`) $\rightarrow$ akses sementara isi jurnal KBM & absensi. |
| **Modul Pastoral Baru (Gap iSAMS)** | ❌ *Belum ada* | Bangun **Wellbeing Manager (BK 3-Tier)**, **Medical Centre (UKS)**, **Exclusions/SP (`student_disciplinary_actions`)**, **Izin PJOK/Bengkel (`student_activity_exemptions`)**, dan **Kohort Khusus (`custom_registers`)**. |

### Fase 3: Ekosistem Portal & Analitik Pimpinan
| Inisiatif Strategis | Status Saat Ini | Target Pekerjaan di v2 |
| :--- | :--- | :--- |
| **Portal Mandiri Orang Tua & Siswa** | 🟡 *Portal Siswa matang; Ortu masih menumpang* (`views/student/app.html` & `parent.go`). | Pisahkan **Parent Portal** khusus wali murid (pantau multi-anak, presensi real-time, rapor PDF, tagihan & bayar online, izin anak, serta **Parents' Evening Booking**). |
| **Dasbor Eksekutif (*NIBA Central*)** | 🔴 *Masih siloed* (`report.go`, `AdminLMSAnalytics`, `AdminGetFinanceDashboard`). | Bangun **NIBA Central** ([CENTRAL_BI_ANALYTICS.md](./CENTRAL_BI_ANALYTICS.md)): korelasi lintas modul, *Early Warning Radar*, *Drill-Down*, & **AI Q&A Reporting** berbasis `ai_settings.go`. |

---

## Pilar 3: Kesiapan Integrasi & Lokalisasi (Keunggulan Kompetitif Lokal)

| Integrasi / Lokalisasi | Status Saat Ini | Rencana Implementasi v2 |
| :--- | :--- | :--- |
| **Payment Gateway Lokal (VA/QRIS/E-Wallet)** | ❌ *Manual* (`cash/transfer/qris` dicatat admin). | Integrasikan Midtrans / Xendit / Tripay dengan *webhook auto-reconcile* yang otomatis melunaskan `student_invoices` dan mencatat `finance_journal_entries`. |
| **Sinkronisasi Dapodik & e-Rapor SMK** | ❌ *Belum ada* | Sediakan *Data Validator* Buku Induk (NISN, NIK, KK, NUPTK) + ekspor Dapodik/EMIS, serta **Local Operator Sync Agent (`cmd/erapor-agent`)** di laptop operator untuk sinkronisasi otomatis ke **e-Rapor SMK (Web Port `8154` + PostgreSQL Port `58154`)** agar guru cukup input 1x. |
| **Komunikasi & LMS Eksternal** | ✅ *WA Gateway aktif* (`wa.go`, OneSender, Reverse-OTP). | Pertahankan keunggulan WhatsApp Gateway (tambah **Broadcast Wizard** terfilter & Email Wizard), serta buka **REST API & Webhook Terkelola** (Google Workspace / Microsoft 365 SSO). |
| **Keunggulan Unik Bawaan `nibasuperapps`** | ✅ *Sudah berjalan* | Pertahankan & integrasikan ke arsitektur 360°: **Face Recognition**, **Bel Sekolah TTS**, **Presensi Sholat & Doa**, **AI English Quest**, **PKL/DUDI SMK**, **Tabungan Siswa**, **Sarpras KIB**, **Virtual School**, & **Exam Gatekeeper**. |

---

## Pilar 4: Fitur Siklus Tahunan (*End-of-Year Rollover*)

**Status Saat Ini:**
- `AdminProcessPromotion` (`internal/handler/siakad_phase1.go`) **sudah** menangani kenaikan kelas (`promoted`), tinggal kelas (`retained`), kelulusan (`graduated`), dan mutasi (`transferred`) dengan menjaga histori `student_enrollments` per `academic_year` & `semester`.

**Penyempurnaan Rollover di v2:**
1. **Wizard Tutup Tahun Ajaran Terpadu (1-Klik Terpandu):**
   - Kunci penilaian tahun lama (`academic_years.grading_locked = 1`) & pastikan seluruh `report_cards` sudah berstatus `published`.
   - Proses kenaikan kelas massal (misal X $\rightarrow$ XI, XI $\rightarrow$ XII, XII $\rightarrow$ **Alumni / Tracer Study**).
   - **Arsip & Kloning Konfigurasi:** Arsipkan `class_timetables` dan `teacher_assignments` tahun lalu secara read-only, sambil menawarkan kloning struktur `fee_tariffs`, `grading_schemes`, dan `homeroom_teachers` ke tahun ajaran baru.
   - **Carry-Forward Saldo Keuangan:** Pastikan tunggakan tahun lalu (`student_invoices` belum lunas) dan saldo `student_savings_accounts` tetap terbawa akurat ke tahun ajaran baru tanpa ter-reset.

---

## Keputusan Arsitektur Terkunci (*Locked Scope* — 2026-12-05)

**Target Pasar Utama:** **#1 — Sekolah / SMK Swasta Nasional & Islam Terpadu (*Single School*)**  
**Engine Database Terkunci:** **Opsi #1 — Dual-Engine SQLite (WAL + FK ON) & MySQL 8+**  
**Standar Data Siswa & Rapor:** **Buku Induk Standar Dapodik** + **Feeder Standar e-Rapor SMK Kurikulum Merdeka (Sync Agent Port `8154` & `58154`)**

Dengan mengunci target ini, arsitektur `nibasuperapps` v2 menjadi lebih ramping, cepat, dan tajam untuk kebutuhan nyata sekolah di Indonesia (tanpa *over-engineering* fitur sekolah internasional atau yayasan multi-cabang):

### A. Yang Disederhanakan / Tidak Dipaksakan
- **Single-School (Tanpa *Multi-Tenant*):** Tidak perlu `tenant_id` / `school_unit_id` di seluruh tabel maupun fitur *Central Manage* lintas cabang. Performa SQLite/MySQL tetap ringan dan sederhana di-deploy oleh tim IT sekolah.
- **Single Currency (`IDR`) & Fokus Kurikulum Nasional:** Tidak perlu logika multi-mata uang atau mesin GPA/SKS ala sistem US/IB. Fokus penuh pada **Kurikulum Merdeka SMK** (Fase E/F, P5, KKTP, PKL, UKK) + kompatibilitas arsip K-13.
- **Adaptasi Istilah & Sub-Modul iSAMS ke Konteks Lokal:**
  - `Agent Manager` (komisi agen luar negeri) $\rightarrow$ **Referensi PPDB & Sekolah Asal** (SMP/MTs mitra).
  - `Off-Games Manager` $\rightarrow$ **Izin Medis PJOK & Praktik Bengkel**.
  - `Student Registers` $\rightarrow$ **Kohort Khusus Lokal** (Penerima PIP/KIP, Beasiswa Yayasan, Yatim/Piatu, Kelas Unggulan/Tahfidz, Tim Lomba LKS, Siswa Pantauan BK).
  - `Census Manager` $\rightarrow$ **Validator & Ekspor Dapodik / EMIS** (validasi NIK, KK, NISN, NUPTK).

### B. Pilar Nilai Plus Khusus SMK & Islam Terpadu yang Diperkuat
- **Karakter & Keagamaan Terpadu:** Integrasi Presensi Sholat Berjamaah (`prayer_logs`), Doa/Dzikir (`doa.go`), dan kesiapan perluasan ke **Mutabaah Yaumiyah / Capaian Tahfidz** di dalam *Student Profile 360°* dan Rapor Karakter.
- **Vokasi SMK:** Kesiapan *Jadwal Blok* (minggu teori vs minggu praktik bengkel/industri), Manajemen PKL/DUDI (`pkl_industries`, `pkl_placements`, `pkl_journals`), & catatan Uji Kompetensi Keahlian (UKK)/sertifikasi industri.
- **Keuangan Sekolah Swasta:** Auto-invoice PPDB, diskon saudara kandung (`student_guardians`), cicilan SPP, **Tabungan Siswa**, Pembayaran QRIS/VA otomatis, & Pengingat WhatsApp.
- **Keamanan & Privasi UU PDP:** Multi-User Granular RBAC (Kepsek, Kurikulum, Kesiswaan, BK, UKS, Bendahara, Sarpras, Wali Kelas, TU), Wellbeing 3-tier, dan Audit Trail terpadu.
