# Audit & Pemetaan Arsitektur `nibasuperapps` vs iSAMS School MIS

**Tanggal Audit:** 2026-12-05  
**Tolok Ukur Utama:** Arsitektur [iSAMS School MIS (by IRIS)](https://www.isams.com/platform/mis/modules/)  
**Basis Kode Diaudit:** `nibasuperapps` (`internal/router/router.go`, `internal/models/`, `internal/handler/`, `internal/repository/db.go`, `views/`)  
**Keputusan Arsitektur Terkunci:** **Target #1 (Single School: SMK Swasta Nasional & Islam Terpadu)** • **Dual-Engine SQLite + MySQL 8+** • **Buku Induk Standar Dapodik** • **Feeder Standar e-Rapor SMK** *(lihat detail teknis di [DB_SCHEMA_V2.md](./DB_SCHEMA_V2.md), [DB_ANTI_PATTERN_AUDIT.md](./DB_ANTI_PATTERN_AUDIT.md), dan [ERAPOR_SMK_SYNC_DESIGN.md](./ERAPOR_SMK_SYNC_DESIGN.md))*.

---

## 1. Ringkasan Eksekutif

`nibasuperapps` sudah memiliki fondasi operasional yang sangat kaya untuk LMS, Presensi Biometrik/RFID/QR, Poin Siswa V2, Keuangan/SPP & Tabungan, Sarpras, PPDB dasar, dan fitur khas SMK (PKL/DUDI). Namun, untuk mencapai standar **360° School Management Information System (MIS)** setara **iSAMS**, masih terdapat kesenjangan struktural di beberapa area krusial—terutama pada **RBAC Multi-Admin**, **HR/Kepegawaian**, **Wellbeing/BK & UKS (Medical Centre)**, **Cover Manager (Guru Pengganti)**, **Portal Orang Tua terpisah**, serta **Student Profile 360°**.

| Pilar Utama (Tolok Ukur iSAMS) | Status Umum | Estimasi Kesiapan | Ringkasan Kondisi |
| :--- | :---: | :---: | :--- |
| **1. Akademik (*Academic*)** | 🟡 Parsial | ~60% | LMS, Gradebook, Kurikulum Merdeka (P5), Rapor, & Kartu Ujian sudah ada. Belum ada *Cover Manager*, jadwal multi-minggu, dan *Target Grade Tracking*. |
| **2. Kesiswaan & Kesejahteraan (*Pastoral*)** | 🟡 Parsial | ~35% | Sistem Poin Dual-Track V2 sangat kuat. Belum ada *Wellbeing/BK*, *Medical Centre (UKS)*, *Exclusions*, *Off-Games*, dan *Custom Student Registers*. |
| **3. Penerimaan Siswa Baru (*Admissions*)** | 🟡 Parsial | ~40% | PPDB online & konversi ke siswa sudah ada. Belum ada *pipeline* seleksi bertahap, *offer letter*, *Agent/Feeder School*, dan *auto-billing* PPDB. |
| **4. Administrasi & SDM (*Administration*)** | 🟡 Parsial | ~40% | Presensi siswa & kenaikan kelas kuat. *HR Manager* masih sangat dasar, profil siswa belum 360°, dan belum ada ekspor Dapodik/sensus. |
| **5. Keuangan (*Finance*)** | 🟡 Parsial | ~65% | Tagihan SPP, tarif, diskon, cicilan, tabungan, pengeluaran, & jurnal *double-entry* dasar ada. Belum ada *Payment Gateway online* & Akuntansi/RAB penuh. |
| **6. Komunikasi & Portal (*Communication*)** | 🟡 Parsial | ~55% | Portal Siswa & Portal Guru kuat. Portal Orang Tua masih memakai UI siswa, belum ada *Parents' Evening Booking* & *Email/Broadcast Wizard* terfilter. |
| **7. Sistem & Pelatihan (*System & Training*)** | 🔴 Terbatas | ~15% | Login admin masih akun tunggal (`config.GetAdminUser()`), RBAC granular per sub-modul belum aktif penuh, belum ada pusat pelatihan (*iUniversity*). |
| **8. Nilai Plus `nibasuperapps`** | 🌟 Unggul | — | Memiliki 9 kelompok fitur lokal & SMK yang tidak tersedia bawaan di iSAMS. |

---

## 2. Audit Detail per Pilar & Sub-Modul iSAMS

### Pilar 1: Akademik (*Academic*)
*Mengelola seluruh siklus kegiatan belajar-mengajar, jadwal, penilaian, ujian, dan pelaporan nilai.*

| Sub-Modul iSAMS | Status | Implementasi Saat Ini di `nibasuperapps` | Gap / Kekurangan Terhadap Standar iSAMS |
| :--- | :---: | :--- | :--- |
| **Teaching Manager** | 🟡 Ada Sebagian | Master Jurusan (`majors`), Kelas (`classes`), Mata Pelajaran (`subjects` dengan kategori `muatan_nasional`, `muatan_kejuruan`, `muatan_lokal` di `internal/handler/lms_admin.go`), serta penugasan guru (`teacher_assignments`). | - Belum ada struktur departemen/rumpun mapel (MGMP).<br>- Belum mendukung *teaching sets* lintas kelas (misal kelas peminatan/agama gabungan).<br>- Alokasi ruang kelas di jadwal masih berupa teks bebas, belum terikat master ruangan. |
| **Curriculum Manager** | 🟡 Ada Sebagian | Periode `academic_years` (termasuk `grading_locked`), skema bobot `grading_schemes` per mapel (bobot LMS, Praktik, STS, SAS = 100%, serta `KKTP` di `internal/handler/siakad_phase2.go`), dan proyek P5 (`p5_projects`). | - Belum mendukung beberapa kerangka kurikulum sekaligus dalam satu sistem.<br>- Belum ada sistem kredit (SKS) dan perhitungan IPK/GPA otomatis. |
| **Timetable Manager** | 🟡 Ada Sebagian | Jadwal mingguan (`class_timetables` di `internal/handler/timetable.go`) lengkap dengan deteksi bentrok kelas dan bentrok guru (`checkTimetableConflict`). | - Belum ada deteksi bentrok ruangan.<br>- Belum mendukung siklus jadwal multi-minggu (Minggu A / Minggu B / jadwal blok praktik SMK).<br>- Belum ada impor jadwal dari aplikasi pihak ketiga (aSc Timetables / FET). |
| **Cover Manager** | ❌ Belum Ada | Baru ada pencatatan kehadiran/izin staf secara manual (`internal/handler/staff_attendance.go`). | - Pengajuan izin/sakit guru yang otomatis memetakan jam mengajar hari tersebut.<br>- Rekomendasi & penugasan guru pengganti (*inval/cover*) berdasarkan jam kosong dan kualifikasi mapel + notifikasi otomatis. |
| **Gradebooks & Tracking Manager** | 🟡 Ada Sebagian | Buku nilai LMS (`internal/handler/lms_gradebook.go`: agregasi tugas, kuis/CBT, kehadiran pertemuan + ekspor Excel) dan Nilai Mapel Resmi (`subject_grades` + `SyncLMSGradesToSubjectGrades`). | - Belum ada nilai target/baseline per siswa.<br>- Belum ada analisis tren pencapaian siswa lintas waktu dan deteksi dini siswa di bawah KKTP yang butuh bimbingan ekstra. |
| **Homework Manager** | ✅ Sudah Ada | Modul LMS lengkap (`lms_meetings`, `lms_materials`, `lms_assignments`, `lms_submissions` di `internal/handler/lms_materials_assignments.go`): lampiran file via `StorageService` (lokal/S3/R2), link, teks, *due date*, flag `is_late`, penilaian, feedback, forum diskusi (`lms_discussions`), & absensi pertemuan (`lms_attendances`). | — *(Sudah setara dan fungsional).* |
| **Internal & External Exams Manager** | 🟡 Ada Sebagian | Kuis/CBT per pertemuan (`lms_quizzes`, `lms_quiz_questions`, `lms_quiz_attempts` di `internal/handler/lms_quiz.go`), Bank Soal (`lms_question_bank` di `internal/handler/lms_question_bank.go`), serta Periode & Kartu Ujian (`exam_periods`, `exam_cards`, `exam_card_overrides` di `internal/handler/siakad_phase6.go`). | - Belum ada manajemen ujian eksternal (ANBK, UKK, TKA, sertifikasi industri).<br>- Belum ada penjadwalan sesi ujian per mapel, denah tempat duduk (*seating plan*) visual, dan *access arrangements* (akomodasi khusus ujian).<br>- CBT masih menempel per pertemuan LMS, belum ada mode ujian sekolah terpusat. |
| **School Reporting** | ✅ Sudah Ada | Dashboard Wali Kelas (`GetHomeroomDashboardData` di `internal/handler/siakad_phase3.go`), pantau progres nilai guru mapel, rekap sakit/izin/alpa, catatan wali kelas, status kenaikan kelas (`promotion_status`), alur `draft/finalized/published`, cetak rapor (`views/print/report_card.html`), & ekspor Leger Excel. | - Belum ada template builder multi-format rapor (tengah semester vs akhir tahun).<br>- Belum ada kolom komentar terpisah Kepala Sekolah dan verifikasi tanda tangan digital berjenjang. |

---

### Pilar 2: Kesiswaan & Kesejahteraan (*Pastoral*)
*Berfokus pada pendampingan non-akademik, kedisiplinan, kesehatan, dan profil menyeluruh siswa.*

| Sub-Modul iSAMS | Status | Implementasi Saat Ini di `nibasuperapps` | Gap / Kekurangan Terhadap Standar iSAMS |
| :--- | :---: | :--- | :--- |
| **Student Profiles (360°)** | 🟡 Ada Sebagian | `StudentProfile` (`internal/handler/pages.go` -> `views/admin/student_detail.html`) menampilkan biodata dasar, poin, QR card, dan statistik presensi bulan berjalan. Detail keuangan terpisah di `/admin/finance/student/:student_id`. | - Belum menjadi dasbor tunggal 360° yang menarik data nilai akademik, rapor, riwayat kelas, PKL, ekskul, keuangan, konseling BK, dan rekam medis UKS dalam satu layar.<br>- Belum ada fitur **7-Day Feed** kronologis aktivitas siswa. |
| **Wellbeing Manager (BK & Safeguarding)** | ❌ Belum Ada | Tidak ada tabel atau modul konseling/perlindungan anak. | - Catatan isu kesejahteraan emosional, sesi konseling BK, dan *home visit*.<br>- Kronologi kejadian, pihak terlibat, tindak lanjut kasus, serta kontrol privasi akses berlapis (*confidential*). |
| **Reward & Conduct / Discipline Manager** | ✅ Sudah Ada | Sangat kuat melalui Dual-Track Point V2 (`student_achievement_points`, `student_violation_points`, `achievement_rules`, `violation_rules`), pengajuan klaim poin siswa (`point_claims`), penebusan pelanggaran (`violation_redemptions`), katalog reward (`point_rewards`), & audit log (`point_audit_log`). | - Belum ada penjadwalan otomatis sesi sanksi/detensi/pembinaan tatap muka.<br>- Belum ada generator & eskalasi otomatis Surat Peringatan (SP1/SP2/SP3) ke orang tua. |
| **Exclusions Manager** | ❌ Belum Ada | Di tabel `students`, status hanya berupa string `status` (`active`/`inactive`) melalui `UpdateStudentStatus`. | - Dokumentasi resmi riwayat skorsing sementara, mutasi keluar, dan pengeluaran permanen beserta kronologi, surat keputusan, dan jejak audit regulasi. |
| **Medical Centre (UKS)** | ❌ Belum Ada | Belum tersedia. | - Rekam medis siswa (golongan darah, alergi, kondisi kronis, imunisasi, izin obat).<br>- Log kunjungan harian siswa ke UKS dan catatan tindakan medis/rujukan. |
| **Off Games Manager** | ❌ Belum Ada | Belum tersedia. | - Daftar terpusat siswa yang mendapat pengecualian medis atau izin tidak mengikuti kelas olahraga (PJOK) / praktik bengkel beserta durasi berlakunya. |
| **Activities Manager (Ekskul)** | 🟡 Ada Sebagian | Master `extracurriculars` dan pencatatan predikat rapor `student_extracurriculars` (`internal/handler/siakad_phase2.go`). | - Pendaftaran pilihan ekskul/klub mandiri oleh siswa atau orang tua.<br>- Pembagian kelompok berdasar kuota, jadwal latihan, absensi kegiatan ekskul, dan manajemen karyawisata. |
| **Student Registers** | ❌ Belum Ada | Belum tersedia. | - Pembuatan daftar kelompok siswa kustom tanpa batas (misal: penerima PIP/beasiswa, siswa asrama, kebutuhan khusus, tim lomba LKS). |

---

### Pilar 3: Penerimaan Siswa Baru (*Admissions*)
*Mengelola alur calon siswa dari tahap minat awal hingga resmi menjadi siswa aktif.*

| Sub-Modul iSAMS | Status | Implementasi Saat Ini di `nibasuperapps` | Gap / Kekurangan Terhadap Standar iSAMS |
| :--- | :---: | :--- | :--- |
| **Admissions Manager (PPDB)** | 🟡 Ada Sebagian | Periode PPDB (`ppdb_periods`), form pendaftaran publik (`views/ppdb.html`, `PublicSubmitPPDB`), cek status registrasi (`PublicCheckPPDBStatus`), ubah status (`pending/verified/accepted/rejected`), dan konversi ke `students` + `student_enrollments` (`AdminConvertPPDBToStudent` di `internal/handler/siakad_phase5.go`). | - Belum ada formulir *online enquiry* (prospek awal) terpisah.<br>- Belum ada penjadwalan tes masuk, wawancara, dan tur sekolah.<br>- Belum ada generator *offer letter* (surat pengumuman diterima), integrasi otomatis tagihan uang pangkal ke `student_invoices`, serta notifikasi WA/email otomatis tiap perubahan status. |
| **Agent Manager** | ❌ Belum Ada | Belum tersedia. | - Basis data mitra/agen perekrutan (misal guru, alumni, atau sekolah mitra pembawa pendaftar) beserta pelacakan calon siswa dan perhitungan komisi/insentif. |
| **Other Schools Manager** | 🟡 Sangat Minim | Hanya berupa kolom teks bebas `origin_school` pada tabel `ppdb_applicants`. | - Direktori terstruktur sekolah asal (*feeder schools* SMP/MTs) untuk analitik asal pendaftar.<br>- Direktori sekolah lanjutan / kampus / perusahaan tujuan alumni (*tracer study*). |

---

### Pilar 4: Administrasi & SDM (*Administration*)
*Pusat pengelolaan data induk institusi, presensi, kepegawaian, dan kepatuhan regulasi.*

| Sub-Modul iSAMS | Status | Implementasi Saat Ini di `nibasuperapps` | Gap / Kekurangan Terhadap Standar iSAMS |
| :--- | :---: | :--- | :--- |
| **Student & School Manager** | 🟡 Ada Sebagian | Data induk siswa (`students`: RFID, NIS, NISN, nama, parent_name, parent_phone, class_id, photo, birthday, status), kenaikan kelas (`PromoteStudents`, `AdminProcessPromotion`), tahun ajaran, kelas, jurusan, & `school_settings`. | - Data demografi siswa belum lengkap (NIK, No KK, alamat terstruktur, data Ayah/Ibu/Wali terpisah, status hak asuh).<br>- Belum ada struktur multi-gedung/kampus dan manajemen data alumni jangka panjang. |
| **Registration Manager (Presensi)** | ✅ Sudah Ada | Presensi gerbang harian (`attendance_logs` via RFID, QR, Face Recognition, Manual), pengajuan izin siswa (`student_leave_requests` + upload bukti), hari libur (`holidays`), dan presensi per pertemuan mapel di LMS (`lms_attendances`). | - Belum ada dasbor cepat *Unexplained Absence* terpadu yang menyandingkan absensi gerbang pagi dengan absensi jam pelajaran pertama serta tindak lanjut konfirmasinya. |
| **HR Manager (Kepegawaian)** | 🔴 Sangat Dasar | Tabel `staff` (`internal/handler/staff.go`) hanya menyimpan `rfid_uid`, `nip`, `name`, `phone`, `role`, `gender`, ditambah `staff_faces` dan log presensi staf (`internal/handler/staff_attendance.go`). | - Data induk pegawai lengkap (NUPTK, status GTY/GTT/PNS/PPPK, kontrak kerja, jabatan struktural, kualifikasi pendidikan).<br>- Manajemen dokumen kepegawaian (SK, ijazah, sertifikat), pengajuan cuti/izin pegawai, riwayat pelatihan (PKB), dan modul *Payroll* (penggajian). |
| **Census Manager & Data Protection** | ❌ Belum Ada | Belum tersedia. | - Ekspor/sinkronisasi data sesuai format sensus pendidikan pemerintah (Dapodik / EMIS).<br>- Pengelolaan *consent register* (persetujuan privasi orang tua/siswa) dan log permintaan akses/perubahan data. |

---

### Pilar 5: Keuangan (*Finance*)
*Mengintegrasikan penagihan uang sekolah langsung dengan sistem pembukuan akuntansi.*

| Sub-Modul iSAMS | Status | Implementasi Saat Ini di `nibasuperapps` | Gap / Kekurangan Terhadap Standar iSAMS |
| :--- | :---: | :--- | :--- |
| **Fee Billing Manager** | ✅ Sudah Ada | Lengkap di `internal/handler/siakad_finance_pro.go`: `fee_types` (monthly/semester/annual/event, `allow_partial`), `fee_tariffs` (per tahun ajaran, tingkat X/XI/XII, jurusan), `student_fee_discounts` (beasiswa/potongan), generate tagihan massal (`AdminGenerateClassInvoices`), kartu kontrol SPP, *void* transaksi, pengingat WA (`AdminSendInvoiceWAReminder`), & cetak kwitansi (`views/print/receipt.html`). | - Belum ada perhitungan otomatis diskon saudara kandung (*sibling discount*).<br>- Belum terhubung otomatis dengan tagihan dari PPDB, kegiatan ekskul, atau asrama.<br>- Belum mendukung multi-mata uang / multi-entitas unit yayasan. |
| **iFinance (Akuntansi Cloud)** | 🟡 Ada Dasar | Sudah memiliki buku besar *double-entry* (`finance_journal_entries`), pencatatan pengeluaran (`finance_expenses`), dashboard arus kas (`AdminGetFinanceDashboard`), & log aktivitas (`finance_activity_logs`). | - Bagan Akun (COA) masih hardcoded di fungsi handler, belum dapat dikustomisasi.<br>- Belum ada pengelolaan anggaran/RAB per departemen/jurusan, utang-piutang vendor, rekonsiliasi bank otomatis, dan laporan keuangan akuntansi standar (Neraca, Laba Rugi/Aktivitas) maupun konsolidasi multi-sekolah. |
| **iSAMS Payments (Online)** | ❌ Belum Ada | Siswa dapat melihat daftar tagihan via `GET /api/student/invoices`, tetapi pembayaran masih dicatat admin secara manual (`cash`, `transfer`, `qris`). | - Integrasi *Payment Gateway* (Virtual Account, QRIS dinamis, e-wallet via Midtrans/Xendit/Tripay) agar orang tua bisa membayar langsung dari portal dan tagihan lunas otomatis via *webhook*. |

---

### Pilar 6: Komunikasi & Portal (*Communication*)
*Menjembatani interaksi dan distribusi informasi antara sekolah, guru, siswa, dan orang tua.*

| Sub-Modul iSAMS | Status | Implementasi Saat Ini di `nibasuperapps` | Gap / Kekurangan Terhadap Standar iSAMS |
| :--- | :---: | :--- | :--- |
| **Parent & Student Portal Manager** | 🟡 Ada Sebagian | Portal Siswa (`views/student/app.html`) sudah sangat lengkap. Untuk Orang Tua, sudah ada `parent_sessions` dan fitur pindah anak (`internal/handler/parent.go`), namun orang tua **masih menggunakan UI Portal Siswa yang sama**. | - Belum ada Portal Orang Tua tersendiri dengan antarmuka, ringkasan eksekutif, dan otorisasi khusus wali murid.<br>- Belum ada fitur pemesanan jadwal pertemuan orang tua–guru (*Parents' Evening Booking* / konsultasi rapor). |
| **Teacher Portal (`iTeacher`)** | ✅ Sudah Ada | Portal Guru (`views/teacher/dashboard.html` & `views/teacher/class_detail.html`) lengkap untuk jadwal, jurnal KBM, absensi kelas, LMS, bank soal, buku nilai, dashboard wali kelas, & bimbingan PKL. | - Belum ada aksi cepat dari portal guru untuk menginput poin prestasi/pelanggaran siswa langsung saat KBM atau melihat kontak darurat/medis siswa. |
| **Calendar, News & Daily Bulletin** | 🟡 Ada Sebagian | Kalender akademik terpadu (`academic_calendar_events` + unified agenda) dan pengumuman (`announcements`). | - Belum ada *Daily Bulletin* interaktif berkategori dan portal berita internal sekolah.<br>- Belum ada ekspor/sinkronisasi feed kalender (`.ics` / Google Calendar). |
| **SMS Gateway & Email Wizard** | 🟡 Jalur Alternatif | Menggunakan **WhatsApp Gateway** (`internal/handler/wa.go`, `wa_handler.go`) untuk notifikasi presensi & pengingat tagihan SPP. | - Belum ada *Broadcast Wizard* terfilter (kirim pesan massal berdasarkan filter kelas, jurusan, ekskul, atau status tunggakan) lintas kanal (Email + WhatsApp) dengan template kustom. |

---

### Pilar 7: Sistem & Pelatihan (*System & Training*)
*Mengatur infrastruktur teknis, keamanan akses, dan pengembangan kompetensi pengguna.*

| Sub-Modul iSAMS | Status | Implementasi Saat Ini di `nibasuperapps` | Gap / Kekurangan Terhadap Standar iSAMS |
| :--- | :---: | :--- | :--- |
| **Control Panel (RBAC, Audit & Kustomisasi)** | 🔴 Sangat Terbatas | `Login` (`internal/handler/auth.go`) masih mengecek satu akun admin tunggal dari `config.GetAdminUser()`. Helper `CheckAdminRole` (`internal/handler/audit_helper.go`) dan tabel `admin_roles` baru digunakan di 2 endpoint (`internal/handler/point_v2.go`). Audit log terpisah (`point_audit_log`, `finance_activity_logs`). | - Belum ada manajemen akun multi-admin/multi-staf dengan **Granular RBAC** per modul dan aksi (Kepala Sekolah, Wakasek Kurikulum, Wakasek Kesiswaan, BK, Bendahara, Sarpras, TU).<br>- Belum ada *Unified Audit Log* untuk seluruh sistem.<br>- Belum ada kustomisasi menu/terminologi dan manajemen API Key eksternal untuk integrasi pihak ketiga. |
| **iUniversity (Training)** | ❌ Belum Ada | Belum tersedia. | - Portal panduan penggunaan interaktif / pusat bantuan dalam aplikasi dan materi *onboarding* bagi guru maupun staf baru. |

---

## 3. Nilai Plus & Keunggulan Unik `nibasuperapps` (Tidak Ada di Standar iSAMS)

Fitur-fitur berikut sudah dibangun di `nibasuperapps` dan menjadi **keunggulan kompetitif** sekolah yang tidak dimiliki secara bawaan oleh iSAMS:

1. **Kiosk Presensi Biometrik Wajah & Bel Sekolah Otomatis (TTS):**
   - Kiosk QR & RFID (`views/scan.html`) dan **Face Recognition** siswa maupun staf (`views/attendance_face.html`, `internal/handler/face.go`).
   - Penjadwalan bel sekolah & pengumuman suara otomatis berbasis Google TTS (`schedules`, `audio_files`, `internal/handler/announcement.go`).
2. **Pembinaan Ibadah & Karakter Islami:**
   - Scan & rekap presensi sholat berjamaah (`views/scan_prayer.html`, `internal/handler/prayer.go`), Doa Harian & Dzikir (`internal/handler/doa.go`), serta aplikasi mobile operator khusus presensi sholat (`views/mobile/*`).
3. **Gamifikasi Bahasa Inggris Berbasis AI (*English Daily Quest*):**
   - Latihan bahasa Inggris harian dengan XP, streak, badge, leaderboard, serta generator quest otomatis berbasis AI (`english.go`, `ai_quest.go`, `ai_settings.go`).
4. **Manajemen PKL / Prakerin (Khusus SMK):**
   - Pengelolaan mitra industri/DUDI (`pkl_industries`), penempatan & guru pembimbing (`pkl_placements`), penilaian PKL, serta jurnal harian PKL siswa yang disetujui pembimbing (`pkl_journals` di `internal/handler/siakad_phase4.go`).
5. **Tabungan Siswa Terintegrasi Kas Sekolah:**
   - Rekening tabungan siswa (`student_savings_accounts`, `student_savings_transactions` di `internal/handler/siakad_savings.go`) yang mutasinya terhubung langsung ke laporan arus kas keuangan sekolah.
6. **Manajemen Sarpras & Aset Lengkap:**
   - Inventaris aset, sumber dana, lokasi, label QR aset, peminjaman aset (`asset_borrowings`), tiket pemeliharaan (`asset_maintenance_tickets`), pergerakan aset, penghapusan (*disposal*), dan *stock opname* (`internal/handler/sarpras_page.go`, `asset_management.go`, `asset_borrowing.go`).
7. **WhatsApp Reverse-OTP / Magic Link & Notifikasi WA:**
   - Login tanpa kata sandi melalui WhatsApp (`internal/handler/magic_auth.go`) serta notifikasi presensi gerbang dan tagihan SPP otomatis via WhatsApp (`wa.go`).
8. **Virtual School Simulation & Digital Signage:**
   - Simulasi peta aktivitas siswa & guru per ruangan secara *real-time* (`internal/handler/virtual_school.go`) serta media papan pengumuman digital (`running_texts`, `signage_media`).
9. **Gatekeeper Kartu Ujian Otomatis:**
   - Validasi otomatis kelayakan ujian berbasis batas tunggakan keuangan dan persentase ketuntasan tugas LMS lengkap dengan fitur dispensasi/override admin (`internal/handler/siakad_phase6.go`).

---

## 4. Rekomendasi Peta Jalan Perombakan (v2 Roadmap)

*(Rencana teknis lengkap & urutan migrasi SQL tersedia di [V2_STRATEGY_AND_ROADMAP.md](./V2_STRATEGY_AND_ROADMAP.md) dan [V2_IMPLEMENTATION_PLAN.md](./V2_IMPLEMENTATION_PLAN.md)).*

1. **Gelombang 1 — Fondasi Keamanan, Single ID & Buku Induk Dapodik:**
   - Implementasi **Versioned Migration Runner (`schema_migrations`)** untuk SQLite + MySQL serta perbaikan *SQL anti-patterns* (uang `BIGINT`, tanggal `DATE`/`DATETIME`, query SARGable, FK ketat).
   - **Multi-User & Granular RBAC** + *Unified Audit Log* (UU PDP) + Normalisasi **`guardians`** & **Buku Induk Standar Dapodik** (`student_dapodik_profiles`, `student_registrations`, `student_periodic_records`, `student_welfare_programs`).
   - Perluasan **Profil Siswa 360°** (+ *7-Day Feed*), **Profil HR Staf**, dan **Cover Manager (Guru Pengganti)**.
2. **Gelombang 2 — Penutupan Gap Operasional Harian Sekolah (Pastoral & Islam Terpadu):**
   - Penambahan modul **Wellbeing & BK (3-Tier + ACL)**, **Medical Centre (UKS)**, **Exclusions/SP**, **Izin PJOK/Praktik Bengkel**, dan **Custom Registers (PIP/Beasiswa/Tahfidz/LKS)**.
   - Penambahan **Manajemen Ekstrakurikuler Penuh** (kuota + absensi kegiatan) dan **Log Tahfidz & Mutabaah**.
3. **Gelombang 3 — Otomatisasi Ekosistem, Standar e-Rapor SMK & NIBA Central:**
   - Pemisahan **Portal Orang Tua** dari UI Siswa + *Parents' Evening Booking* + **Broadcast Wizard**.
   - **PPDB Pipeline** (seleksi $\rightarrow$ auto-invoice uang pangkal $\rightarrow$ konversi siswa) + **Payment Gateway Lokal (VA/QRIS auto-reconcile)** + **Diskon Saudara Kandung**.
   - **Standar Rapor e-Rapor SMK + Local Operator Sync Agent (`8154` / `58154`)**, **Validator/Ekspor Dapodik**, dan **NIBA Central** (Early Warning Radar + AI Q&A Reporting).
