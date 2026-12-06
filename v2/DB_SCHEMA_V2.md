# Blueprint Skema Database `nibasuperapps` v2 (360° School MIS)

**Target Sistem:** Sekolah / SMK Swasta Nasional & Islam Terpadu (*Single School*)  
**Kompatibilitas Engine Terkunci:** **Dual-Engine SQLite** (WAL Mode + `PRAGMA foreign_keys = ON`) & **MySQL 8+** (`InnoDB`, `utf8mb4`)  
**Prinsip Utama:** *Single Source of Truth* (1 ID Siswa, 1 ID Staf, 1 ID Wali), Bebas Anti-Pattern (lihat [DB_ANTI_PATTERN_AUDIT.md](./DB_ANTI_PATTERN_AUDIT.md)), Relasi Foreign Key + `CHECK` Constraint Ketat, Tipe Uang Presisi (`BIGINT` Rupiah), dan Tipe Tanggal/Waktu Baku (`DATE` / `DATETIME`).

---

## 1. Peta Konsolidasi & Perbaikan Tabel Eksisting (Hasil Audit `db.go`)

Sebelum menambah tabel baru, v2 membenahi 7 utang teknis (*technical debt*) yang ditemukan pada skema v1 di `internal/repository/db.go` dan `internal/repository/migration_semester_scores.go`:

| Area | Kondisi v1 Saat Ini | Solusi di Skema v2 |
| :--- | :--- | :--- |
| **Periode Akademik Ganda** | Ada dua tabel terpisah: `academic_years` (SIAKAD/LMS/Finance) dan `semesters` (`semester_scores`, `attendance_streaks`, `violation_redemptions`). | Jadikan `academic_years` (per tahun + semester) sebagai sumber tunggal, tambahkan `academic_year_id` pada tabel skor/poin V2 agar sinkron. |
| **Join Presensi Tanpa FK** | `attendance_logs` hanya punya `student_id` (nullable) & `user_name` tanpa `staff_id`, sehingga laporan staf masih join lewat `rfid_uid` / `name`. | Tambah `staff_id` + indeks di `attendance_logs`, backfill data lama, dan wajibkan `student_id` / `staff_id` pada setiap pencatatan baru. |
| **Data Orang Tua Flat** | `parent_name` & `parent_phone` menempel di `students`; `parent.go` mencocokkan anak dari variasi string nomor HP. | Normalisasi ke tabel `guardians` dan tabel relasi `student_guardians` (Ayah/Ibu/Wali, hak asuh, flag pembayaran/sibling discount). |
| **Dualisme Kelas & Poin** | `PromoteStudents` hanya update `students.class_id`, sedangkan `AdminProcessPromotion` menulis `student_enrollments`. `student_points` lama masih ada di samping poin V2. | Wajibkan seluruh mutasi kelas lewat `student_enrollments` (dengan `students.class_id` sebagai cache kelas aktif), dan migrasikan sisa saldo poin lama ke poin V2. |
| **Auth Admin Tunggal** | Login admin masih 1 akun (`config.GetAdminUser()`); `operators` & `admin_roles` terpisah. | Satukan manajemen akun panel staf/admin ke tabel `users` + `roles` + `permissions` + `user_roles` (RBAC Granular). |
| **Jadwal & Ruangan** | `class_timetables.room` masih teks bebas; belum mendukung jadwal blok SMK. | Tambah tabel `rooms` (atau relasi ke `asset_locations`), `room_id`, dan kolom `week_cycle` (`ALL` \| `TEORI` \| `PRAKTIK` \| `A` \| `B`). |
| **Profil Staf & Siswa** | `staff` & `students` sangat minim (hanya `nis`, `nis_siswa`, `name`, `birthday`) dan belum standar Dapodik/Buku Induk maupun HR. | Pecah terstruktur (anti *God Table*): `students` (inti operasional ramping) + `student_dapodik_profiles` + `student_registrations` (Buku Induk masuk/keluar) + `student_periodic_records` (historis tinggi/berat/jarak per semester) + `student_welfare_programs` (KIP/PIP/PKH) + `staff_hr_profiles`. |

---

## 2. Diagram Relasi Inti (*Single Source of Truth*)

```mermaid
erDiagram
    users ||--o| staff : "akun login staf"
    users ||--o{ user_roles : "memiliki"
    roles ||--o{ user_roles : "diberikan ke"
    roles ||--o{ role_permissions : "memiliki"
    permissions ||--o{ role_permissions : "izin"

    students ||--o{ student_guardians : "diasuh"
    guardians ||--o{ student_guardians : "mengasuh"
    students ||--o| student_dapodik_profiles : "kependudukan & alamat"
    students ||--o| student_registrations : "buku induk masuk/keluar"
    students ||--o{ student_periodic_records : "periodik per semester"
    students ||--o| student_welfare_programs : "KIP/PIP/PKH"
    students ||--o{ student_enrollments : "riwayat rombel"
    academic_years ||--o{ student_enrollments : "periode"
    classes ||--o{ student_enrollments : "kelas"

    students ||--o{ wellbeing_cases : "konseling BK"
    wellbeing_cases ||--o{ wellbeing_notes : "catatan"
    wellbeing_cases ||--o{ wellbeing_case_acl : "privasi Tier 3"

    students ||--o| student_medical_profiles : "rekam medis UKS"
    students ||--o{ uks_visit_logs : "kunjungan UKS"
    students ||--o{ student_invoices : "tagihan"
    ppdb_applicants ||--o| students : "konversi aktif"
    ppdb_applicants ||--o{ student_invoices : "pre-billing daftar ulang"

    staff ||--o| staff_hr_profiles : "kepegawaian HR"
    staff ||--o{ teacher_assignments : "mengajar"
    teacher_assignments ||--o{ class_timetables : "jadwal"
    class_timetables ||--o{ teacher_cover_assignments : "guru pengganti"
```

---

## 3. Spesifikasi DDL Lengkap per Domain

> **Catatan Konvensi Dual-Engine & Anti-Pattern Guard:**
> - Pada implementasi migrasi, `INTEGER PRIMARY KEY AUTOINCREMENT` (SQLite) dipetakan ke `INT PRIMARY KEY AUTO_INCREMENT` (MySQL) atau `GENERATED ALWAYS AS IDENTITY` (PostgreSQL).
> - Kolom `UNIQUE` bertipe teks memakai `VARCHAR(191)` (aman untuk index `utf8mb4` MySQL).
> - **Uang (IDR):** Seluruh kolom nominal uang memakai **`BIGINT`** (Rupiah bulat, bebas *floating-point rounding error*) atau **`DECIMAL(15,2)`** — *tidak lagi memakai `REAL` / `DOUBLE`*.
> - **Tanggal & Waktu:** Tanggal kalender memakai **`DATE`** (`YYYY-MM-DD`); waktu kejadian memakai **`DATETIME`** (UTC ISO-8601) agar query range bersifat **SARGable** (`col >= ? AND col < ?`).
> - **Anti-CSV Packing:** Relasi many-to-many memakai *junction table* eksplisit (tidak menyimpan `"1,2,3"` dalam 1 kolom teks).

---

### Domain A: Identitas Terpadu, Granular RBAC & Audit (UU PDP)

```sql
-- 1. Akun pengguna sistem manajemen (Kepsek, Kurikulum, Kesiswaan, BK, Bendahara, Sarpras, TU, Operator)
CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    staff_id INTEGER NULL,
    username VARCHAR(100) NOT NULL UNIQUE,
    email VARCHAR(191) DEFAULT '',
    password_hash VARCHAR(255) NOT NULL,
    full_name VARCHAR(150) NOT NULL,
    is_active INTEGER NOT NULL DEFAULT 1,
    must_change_password INTEGER NOT NULL DEFAULT 0,
    last_login_at DATETIME NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS user_sessions (
    token VARCHAR(128) PRIMARY KEY,
    user_id INTEGER NOT NULL,
    ip_address VARCHAR(64) DEFAULT '',
    user_agent TEXT,
    expires_at DATETIME NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

-- 2. Master Role & Permission Matrix
CREATE TABLE IF NOT EXISTS roles (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code VARCHAR(60) NOT NULL UNIQUE, -- 'superadmin', 'kepsek', 'kurikulum', 'kesiswaan', 'bk', 'uks', 'bendahara', 'sarpras', 'tu', 'operator_sholat'
    name VARCHAR(120) NOT NULL,
    description TEXT,
    is_system INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS permissions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code VARCHAR(120) NOT NULL UNIQUE, -- '<modul>.<resource>.<aksi>', misal 'wellbeing.counseling.read'
    module VARCHAR(50) NOT NULL,       -- 'academic', 'pastoral', 'wellbeing', 'medical', 'ppdb', 'hr', 'finance', 'sarpras', 'central', 'system'
    description TEXT
);

CREATE TABLE IF NOT EXISTS role_permissions (
    role_id INTEGER NOT NULL,
    permission_id INTEGER NOT NULL,
    PRIMARY KEY (role_id, permission_id),
    FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE,
    FOREIGN KEY (permission_id) REFERENCES permissions(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS user_roles (
    user_id INTEGER NOT NULL,
    role_id INTEGER NOT NULL,
    PRIMARY KEY (user_id, role_id),
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE
);

-- 3. Unified Audit Trail (Mencatat Read Sensitif & Write Lintas Modul - UU PDP)
CREATE TABLE IF NOT EXISTS unified_audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    actor_type VARCHAR(30) NOT NULL,  -- 'user' | 'teacher' | 'guardian' | 'student' | 'system'
    actor_id INTEGER NOT NULL DEFAULT 0,
    actor_name VARCHAR(150) NOT NULL,
    action VARCHAR(50) NOT NULL,      -- 'VIEW_SENSITIVE', 'CREATE', 'UPDATE', 'DELETE', 'EXPORT', 'LOGIN_FAILED', 'ACCESS_DENIED'
    module VARCHAR(50) NOT NULL,
    entity_type VARCHAR(60) NOT NULL, -- 'wellbeing_case', 'medical_record', 'student_invoice', 'student', 'user_role'
    entity_id INTEGER NOT NULL DEFAULT 0,
    student_id INTEGER NULL,
    old_values_json TEXT,
    new_values_json TEXT,
    reason TEXT,
    ip_address VARCHAR(64) DEFAULT '',
    user_agent TEXT,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_audit_module_created ON unified_audit_logs(module, created_at);
CREATE INDEX IF NOT EXISTS idx_audit_student_created ON unified_audit_logs(student_id, created_at);

-- 4. Log Persetujuan Privasi & Pemrosesan Data (UU PDP)
CREATE TABLE IF NOT EXISTS data_privacy_consents (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    subject_type VARCHAR(20) NOT NULL CHECK (subject_type IN ('student', 'guardian', 'staff')),
    subject_id INTEGER NOT NULL,
    consent_type VARCHAR(60) NOT NULL, -- 'photo_publication', 'medical_handling', 'wa_notification', 'biometric_face'
    is_granted INTEGER NOT NULL DEFAULT 1 CHECK (is_granted IN (0, 1)),
    granted_by_name VARCHAR(150) DEFAULT '',
    source_channel VARCHAR(40) DEFAULT 'ppdb', -- 'ppdb' | 'parent_portal' | 'admin'
    granted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    revoked_at DATETIME NULL
);

CREATE INDEX IF NOT EXISTS idx_privacy_subject ON data_privacy_consents(subject_type, subject_id, consent_type);
```

---

### Domain B: Buku Induk Siswa Standar Dapodik, Wali (`guardians`) & HR Staf

> **Desain Anti-*God Table* untuk Data Siswa Dapodik:**
> Data siswa dipisah menjadi **1 tabel inti operasional** (`students` — tetap ramping untuk scanner RFID/Face/LMS) + **4 tabel standar Dapodik & Buku Induk** (`student_dapodik_profiles`, `student_registrations`, `student_periodic_records`, `student_welfare_programs`) + **tabel keluarga** (`guardians` & `student_guardians`).

```sql
-- 0. Penyempurnaan Tabel Inti `students` (Core Identity & Operational Hot Table)
-- Kolom eksisting di v1: id, rfid_uid, nis, nis_siswa, name, parent_phone, parent_name, class_id, photo, birthday, status, password, phone
-- Perubahan v1 -> v2 pada `students`:
--   - Standarisasi `nis` = NIPD/No Induk Sekolah; `nisn` VARCHAR(20) (backfill dari `nis_siswa`); `nik` VARCHAR(20)
--   - Tambah: nickname VARCHAR(80), gender VARCHAR(1) CHECK (gender IN ('L','P')), birth_place VARCHAR(100),
--             birth_date DATE (backfill dari `birthday`), email VARCHAR(191), major_id INTEGER NULL REFERENCES majors(id),
--             created_at DATETIME, updated_at DATETIME
--   - Status baku Buku Induk: 'active' | 'graduated' | 'transferred' | 'dropped_out' | 'suspended' | 'inactive'

-- 1. Normalisasi Data Orang Tua / Wali Standar Dapodik (Ayah Kandung, Ibu Kandung, Wali)
CREATE TABLE IF NOT EXISTS guardians (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    nik VARCHAR(20) DEFAULT '',
    full_name VARCHAR(150) NOT NULL,
    gender VARCHAR(1) NOT NULL DEFAULT 'L' CHECK (gender IN ('L', 'P')),
    birth_year INTEGER NULL CHECK (birth_year IS NULL OR (birth_year BETWEEN 1920 AND 2020)), -- Wajib Dapodik
    birth_date DATE NULL,
    life_status VARCHAR(30) NOT NULL DEFAULT 'Masih Hidup' CHECK (life_status IN ('Masih Hidup', 'Meninggal', 'Tidak Diketahui')),
    education_level VARCHAR(50) DEFAULT '',      -- 'Tidak Sekolah' | 'SD' | 'SMP' | 'SMA/SMK' | 'D1'-'D3' | 'D4/S1' | 'S2' | 'S3'
    occupation VARCHAR(120) DEFAULT '',          -- Pekerjaan baku Dapodik
    monthly_income_range VARCHAR(60) DEFAULT '', -- Rentang penghasilan Dapodik
    special_needs VARCHAR(80) NOT NULL DEFAULT 'Tidak', -- Berkebutuhan khusus
    phone VARCHAR(30) NOT NULL DEFAULT '',       -- Format standar 628xxx
    email VARCHAR(191) DEFAULT '',
    address TEXT,
    is_portal_active INTEGER NOT NULL DEFAULT 1 CHECK (is_portal_active IN (0, 1)),
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_guardians_phone ON guardians(phone);
CREATE INDEX IF NOT EXISTS idx_guardians_nik ON guardians(nik);

CREATE TABLE IF NOT EXISTS student_guardians (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    student_id INTEGER NOT NULL,
    guardian_id INTEGER NOT NULL,
    relationship VARCHAR(30) NOT NULL CHECK (relationship IN ('ayah_kandung', 'ibu_kandung', 'wali', 'ayah_tiri', 'ibu_tiri')),
    guardian_relation_detail VARCHAR(60) DEFAULT '', -- Jika wali: 'Kakek' | 'Nenek' | 'Paman' | 'Kakak' | dll.
    is_primary_contact INTEGER NOT NULL DEFAULT 0 CHECK (is_primary_contact IN (0, 1)),
    is_billing_contact INTEGER NOT NULL DEFAULT 0 CHECK (is_billing_contact IN (0, 1)),
    has_custody INTEGER NOT NULL DEFAULT 1 CHECK (has_custody IN (0, 1)),
    lives_with_student INTEGER NOT NULL DEFAULT 1 CHECK (lives_with_student IN (0, 1)),
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (guardian_id) REFERENCES guardians(id) ON DELETE CASCADE,
    UNIQUE (student_id, guardian_id, relationship)
);

-- 2. Data Kependudukan, Alamat Terstruktur & Domisili (Standar Dapodik Peserta Didik)
CREATE TABLE IF NOT EXISTS student_dapodik_profiles (
    student_id INTEGER PRIMARY KEY,
    no_kk VARCHAR(20) DEFAULT '',                -- Nomor Kartu Keluarga
    birth_cert_reg_no VARCHAR(80) DEFAULT '',    -- No. Registrasi Akta Lahir
    religion VARCHAR(30) NOT NULL DEFAULT 'Islam',
    citizenship VARCHAR(10) NOT NULL DEFAULT 'WNI' CHECK (citizenship IN ('WNI', 'WNA')),
    special_needs VARCHAR(100) NOT NULL DEFAULT 'Tidak',
    daily_language VARCHAR(60) DEFAULT 'Indonesia',
    child_order INTEGER NOT NULL DEFAULT 1 CHECK (child_order >= 1),
    siblings_count INTEGER NOT NULL DEFAULT 0 CHECK (siblings_count >= 0),
    -- Alamat Terstruktur Dapodik
    address_street TEXT,                         -- Jalan / Kampung / Blok
    rt VARCHAR(5) DEFAULT '',
    rw VARCHAR(5) DEFAULT '',
    hamlet VARCHAR(100) DEFAULT '',              -- Nama Dusun
    kelurahan VARCHAR(100) DEFAULT '',           -- Desa / Kelurahan
    kecamatan VARCHAR(100) DEFAULT '',
    city VARCHAR(100) DEFAULT '',                -- Kabupaten / Kota
    province VARCHAR(100) DEFAULT '',
    postal_code VARCHAR(10) DEFAULT '',
    latitude DECIMAL(10,7) NULL,
    longitude DECIMAL(10,7) NULL,
    -- Domisili & Transportasi
    residence_type VARCHAR(50) DEFAULT 'Bersama Orang Tua', -- 'Bersama Orang Tua' | 'Wali' | 'Kos' | 'Asrama' | 'Panti Asuhan' | 'Lainnya'
    transportation_mode VARCHAR(60) DEFAULT 'Kendaraan Pribadi',
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
);

-- 3. Data Registrasi Masuk & Keluar / Tamat (Buku Induk Awal & Akhir)
-- Catatan eksekusi migrasi: tabel `feeder_schools` (Domain E) dibuat lebih dulu sebelum tabel ini.
CREATE TABLE IF NOT EXISTS student_registrations (
    student_id INTEGER PRIMARY KEY,
    -- Bagian Masuk (Awal Buku Induk)
    registration_type VARCHAR(40) NOT NULL DEFAULT 'Siswa Baru' CHECK (registration_type IN ('Siswa Baru', 'Pindahan', 'Kembali Bersekolah')),
    enrollment_pathway VARCHAR(40) NOT NULL DEFAULT 'Reguler', -- 'Reguler' | 'Prestasi' | 'Afirmasi' | 'Mutasi' | 'Beasiswa'
    enrolled_date DATE NULL,                     -- Tanggal diterima / masuk sekolah
    entry_academic_year VARCHAR(30) DEFAULT '',
    entry_class_name VARCHAR(50) DEFAULT '',     -- Diterima di tingkat/kelas
    feeder_school_id INTEGER NULL,               -- FK ke feeder_schools (SMP/MTs asal)
    origin_school_name VARCHAR(150) DEFAULT '',  -- Fallback nama sekolah asal
    prev_exam_participant_no VARCHAR(60) DEFAULT '', -- No. Peserta UN / Asesmen SMP
    prev_diploma_no VARCHAR(80) DEFAULT '',      -- No. Seri Ijazah SMP/MTs
    prev_skhun_no VARCHAR(80) DEFAULT '',        -- No. Seri SKHUN sebelumnya
    prev_diploma_year INTEGER NULL,
    -- Bagian Keluar / Lulus (Akhir Buku Induk)
    exit_date DATE NULL,
    exit_reason VARCHAR(40) DEFAULT '' CHECK (exit_reason IN ('', 'Lulus', 'Mutasi', 'Dikeluarkan', 'Mengundurkan Diri', 'Putus Sekolah', 'Wafat')),
    exit_note TEXT,
    smk_diploma_no VARCHAR(80) DEFAULT '',       -- No. Seri Ijazah SMK
    smk_diploma_date DATE NULL,
    smk_skhun_no VARCHAR(80) DEFAULT '',         -- No. Transkrip / SKL
    destination_after_exit VARCHAR(200) DEFAULT '', -- Sekolah tujuan mutasi / perusahaan / kampus
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (feeder_school_id) REFERENCES feeder_schools(id) ON DELETE SET NULL
);

-- 4. Data Periodik Pertumbuhan & Jarak Siswa (Diisi per Semester di Dapodik)
CREATE TABLE IF NOT EXISTS student_periodic_records (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    student_id INTEGER NOT NULL,
    academic_year_id INTEGER NOT NULL,
    measured_date DATE NOT NULL,
    height_cm DECIMAL(5,1) NULL CHECK (height_cm IS NULL OR height_cm > 0),
    weight_kg DECIMAL(5,1) NULL CHECK (weight_kg IS NULL OR weight_kg > 0),
    head_circumference_cm DECIMAL(5,1) NULL,
    distance_to_school_km DECIMAL(6,2) NULL CHECK (distance_to_school_km IS NULL OR distance_to_school_km >= 0),
    travel_time_minutes INTEGER NULL CHECK (travel_time_minutes IS NULL OR travel_time_minutes >= 0),
    notes VARCHAR(255) DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
    UNIQUE (student_id, academic_year_id)
);

-- 5. Data Kesejahteraan & Bantuan Sosial (KPS/PKH, KIP, PIP & Rekening Pencairan)
CREATE TABLE IF NOT EXISTS student_welfare_programs (
    student_id INTEGER PRIMARY KEY,
    has_kps_pkh INTEGER NOT NULL DEFAULT 0 CHECK (has_kps_pkh IN (0, 1)),
    kps_pkh_number VARCHAR(60) DEFAULT '',
    has_kip INTEGER NOT NULL DEFAULT 0 CHECK (has_kip IN (0, 1)),
    kip_number VARCHAR(60) DEFAULT '',
    kip_name VARCHAR(150) DEFAULT '',
    is_pip_eligible INTEGER NOT NULL DEFAULT 0 CHECK (is_pip_eligible IN (0, 1)), -- Usulan layak PIP
    pip_eligibility_reason VARCHAR(150) DEFAULT '',
    pip_bank_name VARCHAR(80) DEFAULT '',
    pip_bank_account_no VARCHAR(60) DEFAULT '',
    pip_bank_account_holder VARCHAR(150) DEFAULT '',
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
);

-- 6. Ekstensi HR & Kepegawaian Staf (Standar GTK Dapodik & HR Yayasan)
CREATE TABLE IF NOT EXISTS staff_hr_profiles (
    staff_id INTEGER PRIMARY KEY,
    nik VARCHAR(30) DEFAULT '',
    nuptk VARCHAR(30) DEFAULT '',
    niy_nigk VARCHAR(40) DEFAULT '',             -- Nomor Induk Yayasan / Guru Khusus Swasta
    nrg VARCHAR(30) DEFAULT '',                  -- Nomor Registrasi Guru (bersertifikat)
    npwp VARCHAR(30) DEFAULT '',
    email VARCHAR(191) DEFAULT '',
    birth_place VARCHAR(100) DEFAULT '',
    birth_date DATE NULL,
    address TEXT,
    ptk_type VARCHAR(50) NOT NULL DEFAULT 'Guru Mapel', -- 'Guru Mapel' | 'Guru Produktif' | 'Guru BK' | 'Kepala Sekolah' | 'TU' | 'Pustakawan' | 'Laboran' | 'Petugas UKS'
    employment_status VARCHAR(40) NOT NULL DEFAULT 'GTY', -- 'PNS' | 'PPPK' | 'GTY' | 'GTT' | 'PTY' | 'Kontrak'
    job_title VARCHAR(100) DEFAULT '',
    department VARCHAR(80) DEFAULT '',           -- 'Kurikulum' | 'Kesiswaan' | 'RPL' | 'TU' | 'Keuangan'
    tmt_pengangkatan DATE NULL,                  -- Tanggal Mulai Tugas resmi yayasan/sekolah
    join_date DATE NULL,
    contract_end_date DATE NULL,
    base_teaching_hours INTEGER NOT NULL DEFAULT 24 CHECK (base_teaching_hours >= 0), -- Wajib JTM/minggu
    last_education VARCHAR(60) DEFAULT '',       -- 'S1' | 'S2' | 'D3' | 'SMK'
    major_education VARCHAR(120) DEFAULT '',
    is_certified_educator INTEGER NOT NULL DEFAULT 0 CHECK (is_certified_educator IN (0, 1)),
    bank_name VARCHAR(60) DEFAULT '',
    bank_account_no VARCHAR(60) DEFAULT '',
    emergency_contact_name VARCHAR(120) DEFAULT '',
    emergency_contact_phone VARCHAR(30) DEFAULT '',
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS staff_documents (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    staff_id INTEGER NOT NULL,
    doc_type VARCHAR(50) NOT NULL, -- 'sk_pengangkatan' | 'ijazah' | 'serdik' | 'ktp' | 'pelatihan'
    title VARCHAR(150) NOT NULL,
    doc_number VARCHAR(100) DEFAULT '',
    issue_date DATE NULL,
    expiry_date DATE NULL,
    file_url VARCHAR(500) DEFAULT '',
    file_key VARCHAR(500) DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS staff_leave_requests (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    staff_id INTEGER NOT NULL,
    leave_type VARCHAR(40) NOT NULL, -- 'sakit' | 'izin' | 'dinas_luar' | 'cuti' | 'pelatihan'
    start_date DATE NOT NULL,
    end_date DATE NOT NULL,
    reason TEXT NOT NULL,
    attachment_url VARCHAR(500) DEFAULT '',
    status VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    approved_by_user_id INTEGER NULL,
    approved_at DATETIME NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    CHECK (end_date >= start_date),
    FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE,
    FOREIGN KEY (approved_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_staff_leave_dates ON staff_leave_requests(staff_id, status, start_date);

-- 7. Penyelarasan Hari Kerja & Tabel Presensi Lama (Anti-CSV Packing)
-- Menggantikan string CSV "1,2,3,4,5" di school_settings
CREATE TABLE IF NOT EXISTS school_work_days (
    day_of_week INTEGER PRIMARY KEY CHECK (day_of_week BETWEEN 1 AND 7), -- 1=Senin..7=Minggu
    is_work_day INTEGER NOT NULL DEFAULT 1 CHECK (is_work_day IN (0, 1)),
    arrival_start VARCHAR(5) NOT NULL DEFAULT '06:00',
    arrival_end VARCHAR(5) NOT NULL DEFAULT '07:15',
    departure_start VARCHAR(5) NOT NULL DEFAULT '15:30',
    departure_end VARCHAR(5) NOT NULL DEFAULT '17:00'
);

-- 8. Identitas Resmi Sekolah (Standar NPSN Kemendikdasmen & Kop Dokumen Resmi)
CREATE TABLE IF NOT EXISTS school_profile (
    id INTEGER PRIMARY KEY CHECK (id = 1),       -- Singleton row untuk Single School
    npsn VARCHAR(16) NOT NULL DEFAULT '',        -- 8 digit NPSN resmi
    nss VARCHAR(30) DEFAULT '',
    school_name VARCHAR(180) NOT NULL,
    school_status VARCHAR(20) NOT NULL DEFAULT 'Swasta' CHECK (school_status IN ('Swasta', 'Negeri')),
    foundation_name VARCHAR(180) DEFAULT '',     -- Nama Yayasan penyelenggara
    accreditation_grade VARCHAR(5) DEFAULT 'A',
    accreditation_sk VARCHAR(100) DEFAULT '',
    npwp VARCHAR(40) DEFAULT '',
    address_street TEXT,
    kelurahan VARCHAR(100) DEFAULT '',
    kecamatan VARCHAR(100) DEFAULT '',
    city VARCHAR(100) DEFAULT '',
    province VARCHAR(100) DEFAULT '',
    postal_code VARCHAR(10) DEFAULT '',
    phone VARCHAR(30) DEFAULT '',
    email VARCHAR(191) DEFAULT '',
    website VARCHAR(191) DEFAULT '',
    logo_url VARCHAR(500) DEFAULT '',
    letterhead_url VARCHAR(500) DEFAULT '',
    headmaster_staff_id INTEGER NULL,
    waka_kurikulum_staff_id INTEGER NULL,
    treasurer_staff_id INTEGER NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (headmaster_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
    FOREIGN KEY (waka_kurikulum_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
    FOREIGN KEY (treasurer_staff_id) REFERENCES staff(id) ON DELETE SET NULL
);

-- Alterations pada DB Eksisting:
-- attendance_logs: tambah staff_id INTEGER NULL REFERENCES staff(id), leave_request_id INTEGER NULL, note TEXT
--                  + composite index (staff_id, date) dan (user_type, date)
-- prayer_logs: tambah academic_year_id INTEGER NULL REFERENCES academic_years(id)
```

---

### Domain C: Akademik, Kurikulum SMK, Ruangan, Cover Manager, e-Rapor & Alumni

```sql
-- 0. Standarisasi Tabel Akademik Inti (v1 -> v2)
-- Alter `majors` (Spektrum Keahlian SMK):
--   Tambah: code VARCHAR(20), bidang_keahlian VARCHAR(150), program_keahlian VARCHAR(150),
--           konsentrasi_keahlian VARCHAR(180), study_duration_years INTEGER DEFAULT 3,
--           head_of_program_staff_id INTEGER NULL REFERENCES staff(id), is_active INTEGER DEFAULT 1
-- Alter `classes` (Rombel - Menghilangkan tebak-tebakan prefix nama kelas!):
--   Tambah: grade_level VARCHAR(5) NOT NULL DEFAULT 'X' CHECK (grade_level IN ('X','XI','XII','XIII')),
--           rombel_type VARCHAR(30) DEFAULT 'reguler' ('reguler'|'unggulan_tahfidz'|'industri'),
--           default_room_id INTEGER NULL REFERENCES rooms(id), max_capacity INTEGER DEFAULT 36
-- Alter `subjects` (Struktur Kurikulum Merdeka & Urutan Rapor e-Rapor SMK):
--   Tambah: department_id INTEGER NULL REFERENCES subject_departments(id),
--           curriculum_group VARCHAR(30) DEFAULT 'kejuruan' ('umum'|'kejuruan'|'pilihan'|'mulok'|'pkl'),
--           rapor_sort_order INTEGER DEFAULT 99, weekly_jp INTEGER DEFAULT 2,
--           parent_subject_id INTEGER NULL REFERENCES subjects(id)
-- Alter `teacher_assignments` (Mendukung Team Teaching & SK Mengajar Dapodik):
--   Tambah: teaching_role VARCHAR(20) DEFAULT 'primary' ('primary'|'co_teacher'),
--           weekly_jp INTEGER DEFAULT 2, sk_mengajar_no VARCHAR(80)

-- 1. Master Ruangan Terpadu Kelas / Lab / Bengkel (Terhubung ke Sarpras `asset_locations`)
CREATE TABLE IF NOT EXISTS rooms (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code VARCHAR(30) NOT NULL UNIQUE,
    name VARCHAR(120) NOT NULL,        -- 'R. Teori 101', 'Lab RPL 1', 'Bengkel TKRO'
    room_type VARCHAR(40) NOT NULL DEFAULT 'classroom', -- 'classroom' | 'lab' | 'workshop' | 'hall'
    capacity INTEGER NOT NULL DEFAULT 36,
    asset_location_id INTEGER NULL,    -- Single master ruangan: sinkron dengan Sarpras `asset_locations`
    is_schedulable INTEGER NOT NULL DEFAULT 1 CHECK (is_schedulable IN (0, 1)),
    is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
    FOREIGN KEY (asset_location_id) REFERENCES asset_locations(id) ON DELETE SET NULL
);

-- Alter class_timetables (v1 -> v2):
-- Tambah: room_id INTEGER NULL, week_cycle VARCHAR(20) NOT NULL DEFAULT 'ALL' ('ALL'|'TEORI'|'PRAKTIK'|'A'|'B')

-- 2. Rumpun Mata Pelajaran / Departemen (MGMP Internal)
CREATE TABLE IF NOT EXISTS subject_departments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code VARCHAR(30) NOT NULL UNIQUE,
    name VARCHAR(120) NOT NULL,        -- 'Normatif-Adaptif', 'Produktif RPL', 'Keagamaan'
    head_staff_id INTEGER NULL,
    FOREIGN KEY (head_staff_id) REFERENCES staff(id) ON DELETE SET NULL
);

-- 3. Cover Manager (Penugasan Guru Pengganti / Inval)
CREATE TABLE IF NOT EXISTS teacher_cover_assignments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    cover_date DATE NOT NULL,
    timetable_id INTEGER NOT NULL,
    absent_staff_id INTEGER NOT NULL,
    substitute_staff_id INTEGER NULL,
    staff_leave_id INTEGER NULL,
    status VARCHAR(30) NOT NULL DEFAULT 'needed' CHECK (status IN ('needed', 'assigned', 'completed', 'cancelled')),
    instruction_note TEXT,                        -- Tugas/materi titipan dari guru yang berhalangan
    assigned_by_user_id INTEGER NULL,
    notified_at DATETIME NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (timetable_id) REFERENCES class_timetables(id) ON DELETE CASCADE,
    FOREIGN KEY (absent_staff_id) REFERENCES staff(id) ON DELETE CASCADE,
    FOREIGN KEY (substitute_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
    FOREIGN KEY (staff_leave_id) REFERENCES staff_leave_requests(id) ON DELETE SET NULL,
    FOREIGN KEY (assigned_by_user_id) REFERENCES users(id) ON DELETE SET NULL,
    UNIQUE (cover_date, timetable_id)
);

CREATE INDEX IF NOT EXISTS idx_cover_date_sub ON teacher_cover_assignments(cover_date, substitute_staff_id, status);

-- 4. Target & Baseline Nilai (Tracking Manager)
CREATE TABLE IF NOT EXISTS student_grade_targets (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    student_id INTEGER NOT NULL,
    subject_id INTEGER NOT NULL,
    academic_year_id INTEGER NOT NULL,
    baseline_score DECIMAL(5,2) NOT NULL DEFAULT 0 CHECK (baseline_score BETWEEN 0 AND 100),
    target_score DECIMAL(5,2) NOT NULL DEFAULT 75 CHECK (target_score BETWEEN 0 AND 100),
    notes TEXT,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (subject_id) REFERENCES subjects(id) ON DELETE CASCADE,
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
    UNIQUE (student_id, subject_id, academic_year_id)
);

-- 5. Normalisasi Dimensi P5 (Menggantikan string CSV di p5_projects.dimensions)
CREATE TABLE IF NOT EXISTS p5_project_dimensions (
    project_id INTEGER NOT NULL,
    dimension_code VARCHAR(60) NOT NULL, -- 'beriman' | 'mandiri' | 'gotong_royong' | 'bernalar_kritis' | 'kreatif' | 'kebhinekaan'
    PRIMARY KEY (project_id, dimension_code),
    FOREIGN KEY (project_id) REFERENCES p5_projects(id) ON DELETE CASCADE
);

-- 6. Asesmen Eksternal (UKK, ANBK, TOEIC, Sertifikasi BNSP/Industri)
CREATE TABLE IF NOT EXISTS external_assessments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    student_id INTEGER NOT NULL,
    academic_year_id INTEGER NOT NULL,
    assessment_type VARCHAR(60) NOT NULL, -- 'UKK' | 'ANBK' | 'TOEIC' | 'LSP_BNSP' | 'TRYOUT'
    title VARCHAR(150) NOT NULL,
    organizer VARCHAR(150) DEFAULT '',    -- Nama LSP / Industri / Kemdikbud
    score DECIMAL(6,2) NOT NULL DEFAULT 0,
    predicate VARCHAR(60) DEFAULT '',     -- 'Kompeten' | 'Sangat Kompeten' | 'B1'
    certificate_no VARCHAR(100) DEFAULT '',
    assessed_at DATE NULL,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE
);

-- 7. Alumni & Tracer Study SMK (Bekerja / Wirausaha / Kuliah)
CREATE TABLE IF NOT EXISTS alumni_profiles (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    student_id INTEGER NOT NULL UNIQUE,
    graduation_year INTEGER NOT NULL,
    major_id INTEGER NULL,
    current_activity VARCHAR(40) NOT NULL DEFAULT 'unknown' CHECK (current_activity IN ('working', 'studying', 'entrepreneur', 'seeking', 'unknown')),
    institution_or_company VARCHAR(200) DEFAULT '',
    position_or_major VARCHAR(150) DEFAULT '',
    is_relevant_to_major INTEGER NOT NULL DEFAULT 1 CHECK (is_relevant_to_major IN (0, 1)),
    contact_phone VARCHAR(30) DEFAULT '',
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE SET NULL
);

-- 8. Standar Penilaian e-Rapor SMK (Tujuan Pembelajaran, Formatif/Sumatif, Deskripsi Capaian, & Feeder Sync)
CREATE TABLE IF NOT EXISTS learning_objectives (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    subject_id INTEGER NOT NULL,
    academic_year_id INTEGER NOT NULL,
    grade_level VARCHAR(10) NOT NULL CHECK (grade_level IN ('X', 'XI', 'XII')),
    phase VARCHAR(5) NOT NULL DEFAULT 'E' CHECK (phase IN ('E', 'F')),
    element_name VARCHAR(150) DEFAULT '', -- Elemen CP pada struktur Kurikulum Merdeka SMK
    tp_code VARCHAR(30) DEFAULT '',
    description TEXT NOT NULL,            -- Kalimat TP untuk dirakit otomatis menjadi deskripsi capaian e-Rapor (<=300 char)
    erapor_tp_uuid VARCHAR(64) DEFAULT '',
    created_by_staff_id INTEGER NULL,
    is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
    FOREIGN KEY (subject_id) REFERENCES subjects(id) ON DELETE CASCADE,
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
    FOREIGN KEY (created_by_staff_id) REFERENCES staff(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS assessment_plans (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    assignment_id INTEGER NOT NULL,
    academic_year_id INTEGER NOT NULL,
    assessment_category VARCHAR(40) NOT NULL CHECK (assessment_category IN ('formatif', 'sumatif_lingkup_materi', 'sumatif_akhir_semester')),
    title VARCHAR(150) NOT NULL,
    weight DECIMAL(5,2) NOT NULL DEFAULT 1.00 CHECK (weight > 0),
    lms_assignment_id INTEGER NULL,       -- Opsional: tarik skor otomatis dari tugas/kuis LMS
    is_included_in_erapor INTEGER NOT NULL DEFAULT 1 CHECK (is_included_in_erapor IN (0, 1)),
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (assignment_id) REFERENCES teacher_assignments(id) ON DELETE CASCADE,
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
    FOREIGN KEY (lms_assignment_id) REFERENCES lms_assignments(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS assessment_plan_tps (
    assessment_plan_id INTEGER NOT NULL,
    tp_id INTEGER NOT NULL,
    PRIMARY KEY (assessment_plan_id, tp_id),
    FOREIGN KEY (assessment_plan_id) REFERENCES assessment_plans(id) ON DELETE CASCADE,
    FOREIGN KEY (tp_id) REFERENCES learning_objectives(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS student_tp_scores (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    student_id INTEGER NOT NULL,
    assessment_plan_id INTEGER NOT NULL,
    tp_id INTEGER NOT NULL,
    score DECIMAL(5,2) NOT NULL DEFAULT 0 CHECK (score BETWEEN 0 AND 100),
    is_achieved INTEGER NOT NULL DEFAULT 1 CHECK (is_achieved IN (0, 1)),
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (assessment_plan_id) REFERENCES assessment_plans(id) ON DELETE CASCADE,
    FOREIGN KEY (tp_id) REFERENCES learning_objectives(id) ON DELETE CASCADE,
    UNIQUE (student_id, assessment_plan_id, tp_id)
);

-- Alter subject_grades (v1 -> v2 untuk e-Rapor SMK):
-- Tambah: highest_achievement_desc TEXT (Deskripsi Capaian Tertinggi <= 300 char),
--         lowest_achievement_desc TEXT (Deskripsi Capaian Perlu Peningkatan <= 300 char),
--         erapor_sync_status VARCHAR(20) DEFAULT 'draft' ('draft'|'ready_export'|'synced'),
--         erapor_synced_at DATETIME NULL

-- 9. Mapping & Log Sinkronisasi e-Rapor SMK Resmi
CREATE TABLE IF NOT EXISTS erapor_sync_mappings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    entity_type VARCHAR(30) NOT NULL CHECK (entity_type IN ('student', 'staff', 'class', 'subject', 'assignment', 'tp', 'p5_project')),
    local_id INTEGER NOT NULL,
    erapor_uuid VARCHAR(80) NOT NULL DEFAULT '',
    erapor_token VARCHAR(191) NOT NULL DEFAULT '', -- Token pembelajaran dari template import Excel e-Rapor SMK
    last_synced_at DATETIME NULL,
    UNIQUE (entity_type, local_id)
);

CREATE TABLE IF NOT EXISTS erapor_sync_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    sync_direction VARCHAR(20) NOT NULL CHECK (sync_direction IN ('export_to_erapor', 'import_from_erapor')),
    sync_method VARCHAR(30) NOT NULL CHECK (sync_method IN ('excel_template_fill', 'local_agent_hybrid', 'leger_import', 'postgres_bridge')),
    assignment_id INTEGER NULL,
    academic_year_id INTEGER NOT NULL,
    affected_rows INTEGER NOT NULL DEFAULT 0,
    status VARCHAR(20) NOT NULL DEFAULT 'success' CHECK (status IN ('success', 'partial', 'failed')),
    notes TEXT,
    performed_by_user_id INTEGER NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
    FOREIGN KEY (performed_by_user_id) REFERENCES users(id)
);

-- 10. Ekstensi P5 & Mapel PKL/DUDI Sesuai Standar e-Rapor SMK
-- Alter `pkl_industries` (v1 -> v2):
--   Tambah: industry_sector VARCHAR(120), city VARCHAR(100), mou_number VARCHAR(100),
--           mou_start_date DATE NULL, mou_end_date DATE NULL, quota_per_period INTEGER DEFAULT 0, is_active INTEGER DEFAULT 1
-- Alter `pkl_placements` (v1 -> v2 untuk e-Rapor SMK & Penilaian Industri):
--   Tambah: sk_number VARCHAR(100), dudi_instructor_name VARCHAR(150), dudi_instructor_phone VARCHAR(30),
--           dudi_score DECIMAL(5,2) DEFAULT 0, school_score DECIMAL(5,2) DEFAULT 0,
--           att_present_days INTEGER DEFAULT 0, att_sick_days INTEGER DEFAULT 0, att_absent_days INTEGER DEFAULT 0,
--           competency_desc TEXT, report_signatory VARCHAR(20) DEFAULT 'kepsek' ('kepsek'|'dudi')
CREATE TABLE IF NOT EXISTS p5_sub_elements (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id INTEGER NOT NULL,
    dimension_code VARCHAR(60) NOT NULL,
    element_name VARCHAR(150) NOT NULL,
    sub_element_name TEXT NOT NULL,
    FOREIGN KEY (project_id) REFERENCES p5_projects(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS p5_student_sub_element_scores (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    sub_element_id INTEGER NOT NULL,
    student_id INTEGER NOT NULL,
    achievement_level VARCHAR(10) NOT NULL DEFAULT 'BSH' CHECK (achievement_level IN ('BB', 'MB', 'BSH', 'SB')),
    notes TEXT,
    FOREIGN KEY (sub_element_id) REFERENCES p5_sub_elements(id) ON DELETE CASCADE,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    UNIQUE (sub_element_id, student_id)
);
```

---

### Domain D: Pastoral, Wellbeing/BK (3-Tier), UKS, Ekskul Penuh & Islam Terpadu

```sql
-- 1. Wellbeing & Konseling BK (Privasi 3-Tier + ACL Kasus)
CREATE TABLE IF NOT EXISTS wellbeing_cases (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    case_code VARCHAR(40) NOT NULL UNIQUE,
    student_id INTEGER NOT NULL,
    category VARCHAR(50) NOT NULL,        -- 'academic_stress' | 'attendance' | 'family' | 'bullying' | 'safeguarding' | 'career'
    sensitivity_tier INTEGER NOT NULL DEFAULT 2 CHECK (sensitivity_tier IN (1, 2, 3)), -- 1=General, 2=Counseling, 3=Safeguarding
    status VARCHAR(30) NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'monitoring', 'referred', 'closed')),
    opened_by_user_id INTEGER NOT NULL,
    lead_counselor_user_id INTEGER NULL,
    summary_neutral VARCHAR(255) DEFAULT '',     -- Ringkasan aman non-sensitif
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (opened_by_user_id) REFERENCES users(id),
    FOREIGN KEY (lead_counselor_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_wellbeing_student_status ON wellbeing_cases(student_id, status, sensitivity_tier);

CREATE TABLE IF NOT EXISTS wellbeing_notes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    case_id INTEGER NOT NULL,
    author_user_id INTEGER NOT NULL,
    note_type VARCHAR(30) NOT NULL DEFAULT 'counseling', -- 'counseling' | 'home_visit' | 'parent_call' | 'observation'
    note_body TEXT NOT NULL,              -- Dienkripsi AES-256-GCM pada aplikasi untuk Tier 3
    follow_up_action TEXT,
    is_encrypted INTEGER NOT NULL DEFAULT 0 CHECK (is_encrypted IN (0, 1)),
    recorded_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (case_id) REFERENCES wellbeing_cases(id) ON DELETE CASCADE,
    FOREIGN KEY (author_user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS wellbeing_case_acl (
    case_id INTEGER NOT NULL,
    user_id INTEGER NOT NULL,
    access_level VARCHAR(20) NOT NULL DEFAULT 'read' CHECK (access_level IN ('read', 'write')),
    granted_by_user_id INTEGER NOT NULL,
    granted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (case_id, user_id),
    FOREIGN KEY (case_id) REFERENCES wellbeing_cases(id) ON DELETE CASCADE,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    FOREIGN KEY (granted_by_user_id) REFERENCES users(id)
);

-- 2. Medical Centre (UKS & Rekam Medis)
CREATE TABLE IF NOT EXISTS student_medical_profiles (
    student_id INTEGER PRIMARY KEY,
    blood_type VARCHAR(5) DEFAULT '' CHECK (blood_type IN ('', 'A', 'B', 'AB', 'O')),
    rhesus VARCHAR(5) DEFAULT '' CHECK (rhesus IN ('', '+', '-')),
    allergies TEXT,
    chronic_conditions TEXT,
    immunization_notes TEXT,
    medication_permission INTEGER NOT NULL DEFAULT 1 CHECK (medication_permission IN (0, 1)),
    emergency_notes TEXT,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS uks_visit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    student_id INTEGER NOT NULL,
    visited_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    complaints TEXT NOT NULL,
    vital_signs TEXT,                     -- JSON suhu, tensi
    treatment_given TEXT,
    outcome VARCHAR(40) NOT NULL DEFAULT 'returned_to_class' CHECK (outcome IN ('returned_to_class', 'rest_at_uks', 'sent_home', 'hospital_referral')),
    notified_parent INTEGER NOT NULL DEFAULT 0 CHECK (notified_parent IN (0, 1)),
    handled_by_user_id INTEGER NOT NULL,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (handled_by_user_id) REFERENCES users(id)
);

CREATE INDEX IF NOT EXISTS idx_uks_visit_student_date ON uks_visit_logs(student_id, visited_at);

-- 3. Izin Medis PJOK & Praktik Bengkel (Adaptasi Off-Games Manager)
CREATE TABLE IF NOT EXISTS student_activity_exemptions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    student_id INTEGER NOT NULL,
    exemption_scope VARCHAR(40) NOT NULL CHECK (exemption_scope IN ('pjok', 'praktik_bengkel', 'upacara', 'all_physical')),
    start_date DATE NOT NULL,
    end_date DATE NOT NULL,
    reason TEXT NOT NULL,
    medical_note_url VARCHAR(500) DEFAULT '',
    issued_by_user_id INTEGER NOT NULL,
    is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    CHECK (end_date >= start_date),
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (issued_by_user_id) REFERENCES users(id)
);

-- 4. Exclusions & Sanksi Formal (SP1/SP2/SP3, Skorsing, Mutasi, Pengeluaran)
CREATE TABLE IF NOT EXISTS student_disciplinary_actions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    student_id INTEGER NOT NULL,
    action_type VARCHAR(40) NOT NULL CHECK (action_type IN ('sp1', 'sp2', 'sp3', 'suspension', 'expulsion', 'withdrawal')),
    letter_number VARCHAR(80) DEFAULT '',
    start_date DATE NOT NULL,
    end_date DATE NULL,
    reason TEXT NOT NULL,
    attachment_url VARCHAR(500) DEFAULT '',
    parent_acknowledged INTEGER NOT NULL DEFAULT 0 CHECK (parent_acknowledged IN (0, 1)),
    issued_by_user_id INTEGER NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (issued_by_user_id) REFERENCES users(id)
);

-- 5. Custom Student Registers (Kohort Khusus: PIP/KIP, Beasiswa, Tahfidz, LKS)
CREATE TABLE IF NOT EXISTS custom_registers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code VARCHAR(50) NOT NULL UNIQUE,
    name VARCHAR(120) NOT NULL,
    category VARCHAR(50) NOT NULL DEFAULT 'general',
    description TEXT,
    is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1))
);

CREATE TABLE IF NOT EXISTS custom_register_members (
    register_id INTEGER NOT NULL,
    student_id INTEGER NOT NULL,
    academic_year_id INTEGER NOT NULL,
    notes TEXT,
    added_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (register_id, student_id, academic_year_id),
    FOREIGN KEY (register_id) REFERENCES custom_registers(id) ON DELETE CASCADE,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE
);

-- 6. Ekstrakurikuler Penuh (Kuota, Pendaftaran, & Absensi Kegiatan)
CREATE TABLE IF NOT EXISTS extracurricular_enrollments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    extracurricular_id INTEGER NOT NULL,
    student_id INTEGER NOT NULL,
    academic_year_id INTEGER NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'withdrawn')),
    enrolled_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (extracurricular_id) REFERENCES extracurriculars(id) ON DELETE CASCADE,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
    UNIQUE (extracurricular_id, student_id, academic_year_id)
);

CREATE TABLE IF NOT EXISTS extracurricular_attendances (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    extracurricular_id INTEGER NOT NULL,
    session_date DATE NOT NULL,
    student_id INTEGER NOT NULL,
    status VARCHAR(5) NOT NULL DEFAULT 'H' CHECK (status IN ('H', 'S', 'I', 'A')),
    notes VARCHAR(255) DEFAULT '',
    marked_by_staff_id INTEGER NULL,
    FOREIGN KEY (extracurricular_id) REFERENCES extracurriculars(id) ON DELETE CASCADE,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (marked_by_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
    UNIQUE (extracurricular_id, session_date, student_id)
);

-- 7. Modul Islam Terpadu: Tahfidz & Mutabaah Yaumiyah
CREATE TABLE IF NOT EXISTS student_tahfidz_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    student_id INTEGER NOT NULL,
    recorded_date DATE NOT NULL,
    surah_name VARCHAR(80) NOT NULL,
    ayat_start INTEGER NOT NULL CHECK (ayat_start > 0),
    ayat_end INTEGER NOT NULL CHECK (ayat_end >= ayat_start),
    juz INTEGER NOT NULL DEFAULT 30 CHECK (juz BETWEEN 1 AND 30),
    submission_type VARCHAR(20) NOT NULL DEFAULT 'ziyadah' CHECK (submission_type IN ('ziyadah', 'murajaah', 'tasmi')),
    quality_grade VARCHAR(20) DEFAULT 'Lancar',
    notes TEXT,
    mentor_staff_id INTEGER NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (mentor_staff_id) REFERENCES staff(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_tahfidz_student_date ON student_tahfidz_logs(student_id, recorded_date);
```

---

### Domain E: PPDB Pipeline & Feeder Schools

```sql
-- 1. Direktori Sekolah Asal (SMP/MTs Mitra)
CREATE TABLE IF NOT EXISTS feeder_schools (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    npsn VARCHAR(20) DEFAULT '',
    name VARCHAR(150) NOT NULL,
    school_type VARCHAR(20) DEFAULT 'SMP', -- 'SMP' | 'MTs' | 'PKBM'
    city VARCHAR(100) DEFAULT '',
    is_partner INTEGER NOT NULL DEFAULT 0,
    pic_name VARCHAR(120) DEFAULT '',
    pic_phone VARCHAR(30) DEFAULT ''
);

-- 2. Kuota Jurusan & Dokumen Persyaratan PPDB
CREATE TABLE IF NOT EXISTS ppdb_major_quotas (
    period_id INTEGER NOT NULL,
    major_id INTEGER NOT NULL,
    quota INTEGER NOT NULL DEFAULT 36 CHECK (quota >= 0),
    wave_number INTEGER NOT NULL DEFAULT 1,
    registration_fee_type_id INTEGER NULL,
    reregistration_fee_type_id INTEGER NULL,
    PRIMARY KEY (period_id, major_id, wave_number),
    FOREIGN KEY (period_id) REFERENCES ppdb_periods(id) ON DELETE CASCADE,
    FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE CASCADE,
    FOREIGN KEY (registration_fee_type_id) REFERENCES fee_types(id) ON DELETE SET NULL,
    FOREIGN KEY (reregistration_fee_type_id) REFERENCES fee_types(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS ppdb_documents (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    applicant_id INTEGER NOT NULL,
    doc_type VARCHAR(40) NOT NULL CHECK (doc_type IN ('kk', 'akta_lahir', 'ijazah_skl', 'rapor_smp', 'pas_foto', 'kip_pkh', 'bukti_bayar', 'lainnya')),
    file_url VARCHAR(500) NOT NULL,
    file_key VARCHAR(500) DEFAULT '',
    verification_status VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (verification_status IN ('pending', 'valid', 'invalid')),
    rejection_note VARCHAR(255) DEFAULT '',
    verified_by_user_id INTEGER NULL,
    verified_at DATETIME NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (applicant_id) REFERENCES ppdb_applicants(id) ON DELETE CASCADE,
    FOREIGN KEY (verified_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

-- Alter ppdb_applicants (v1 -> v2):
-- Tambah: stage VARCHAR(30) ('enquiry'|'registered'|'tested'|'accepted'|'paid_rereg'|'enrolled'|'rejected'),
--         wave_number INTEGER DEFAULT 1, feeder_school_id INTEGER NULL REFERENCES feeder_schools(id),
--         guardian_name VARCHAR(150), guardian_phone VARCHAR(30), medical_allergies TEXT,
--         has_sibling_student_id INTEGER NULL REFERENCES students(id), referrer_label VARCHAR(120),
--         test_schedule DATETIME NULL, test_score DECIMAL(5,2) DEFAULT 0, offer_letter_no VARCHAR(60)
```

---

### Domain F: Keuangan, Sarpras Cost Link, Payment Gateway Lokal & Akuntansi/RAB

```sql
-- 1. Order Pembayaran Online (Midtrans / Xendit / Tripay - Auto Reconcile via Webhook)
-- Catatan: Nominal uang memakai BIGINT (Rupiah bulat) agar bebas pembulatan float.
-- Relasi invoice dipisah ke tabel junction `payment_gateway_order_items` (Anti-CSV/JSON packing).
CREATE TABLE IF NOT EXISTS payment_gateway_orders (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    order_ref VARCHAR(80) NOT NULL UNIQUE,
    provider VARCHAR(30) NOT NULL CHECK (provider IN ('midtrans', 'xendit', 'tripay')),
    payer_type VARCHAR(20) NOT NULL CHECK (payer_type IN ('student', 'ppdb_applicant')),
    payer_id INTEGER NOT NULL,
    gross_amount BIGINT NOT NULL CHECK (gross_amount >= 0),
    admin_fee BIGINT NOT NULL DEFAULT 0 CHECK (admin_fee >= 0),
    total_amount BIGINT NOT NULL CHECK (total_amount >= 0),
    channel VARCHAR(40) DEFAULT '',       -- 'qris' | 'va_bri' | 'va_bca' | 'va_mandiri' | 'ewallet'
    payment_url VARCHAR(500) DEFAULT '',
    va_number VARCHAR(80) DEFAULT '',
    status VARCHAR(30) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid', 'expired', 'failed')),
    paid_at DATETIME NULL,
    raw_webhook_json TEXT,
    transaction_id INTEGER NULL,          -- Link ke payment_transactions setelah auto-reconcile
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    expires_at DATETIME NULL,
    FOREIGN KEY (transaction_id) REFERENCES payment_transactions(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS payment_gateway_order_items (
    order_id INTEGER NOT NULL,
    invoice_id INTEGER NOT NULL,
    allocated_amount BIGINT NOT NULL CHECK (allocated_amount > 0),
    PRIMARY KEY (order_id, invoice_id),
    FOREIGN KEY (order_id) REFERENCES payment_gateway_orders(id) ON DELETE CASCADE,
    FOREIGN KEY (invoice_id) REFERENCES student_invoices(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_pg_orders_status ON payment_gateway_orders(status, expires_at);

-- Alter student_invoices, fee_types, fee_tariffs, payment_transactions, fee_payments, finance_journal_entries, assets, asset_maintenance_tickets (v1 -> v2):
-- 1) Konversi bertahap kolom nominal uang dari REAL/DOUBLE ke BIGINT (Rupiah) termasuk `assets.purchase_price`, `asset_maintenance_tickets.cost`, `asset_disposals.book_value`/`disposal_value`.
-- 2) Tambah `ppdb_applicant_id INTEGER NULL REFERENCES ppdb_applicants(id)` pada `student_invoices`.
-- 3) Tambah `finance_expense_id INTEGER NULL REFERENCES finance_expenses(id)` pada `asset_maintenance_tickets` & `assets` (sinkron biaya Sarpras -> Kas Bendahara).
-- 4) Ubah kolom due_date, entry_date, expense_date menjadi tipe DATE agar query range SARGable.

-- 2. Master Bagan Akun (COA) & Anggaran/RAB Departemen
CREATE TABLE IF NOT EXISTS coa_accounts (
    code VARCHAR(20) PRIMARY KEY,         -- '1101' Kas, '1102' Bank BSI, '4101' Pendapatan SPP, '5101' Beban Operasional
    name VARCHAR(120) NOT NULL,
    account_type VARCHAR(20) NOT NULL CHECK (account_type IN ('asset', 'liability', 'equity', 'revenue', 'expense')),
    parent_code VARCHAR(20) NULL,
    is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1))
);

CREATE TABLE IF NOT EXISTS department_budgets (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    academic_year_id INTEGER NOT NULL,
    department VARCHAR(80) NOT NULL,      -- 'RPL' | 'Sarpras' | 'Kesiswaan' | 'Kurikulum'
    account_code VARCHAR(20) NOT NULL,
    title VARCHAR(150) NOT NULL,
    planned_amount BIGINT NOT NULL DEFAULT 0 CHECK (planned_amount >= 0),
    approved_by_user_id INTEGER NULL,
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
    FOREIGN KEY (account_code) REFERENCES coa_accounts(code),
    FOREIGN KEY (approved_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);
```

---

### Domain G: Portal Orang Tua, Broadcast & NIBA Central (BI)

```sql
-- 1. Parents' Evening / Jadwal Konsultasi Wali Kelas & Pengambilan Rapor
CREATE TABLE IF NOT EXISTS parent_booking_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    academic_year_id INTEGER NOT NULL,
    title VARCHAR(150) NOT NULL,          -- 'Pengambilan Rapor STS Ganjil'
    event_date DATE NOT NULL,
    slot_duration_minutes INTEGER NOT NULL DEFAULT 15 CHECK (slot_duration_minutes > 0),
    is_published INTEGER NOT NULL DEFAULT 1 CHECK (is_published IN (0, 1)),
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS parent_booking_slots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id INTEGER NOT NULL,
    staff_id INTEGER NOT NULL,            -- Wali kelas / Guru BK
    class_id INTEGER NULL,
    start_time VARCHAR(5) NOT NULL,
    end_time VARCHAR(5) NOT NULL,
    guardian_id INTEGER NULL,
    student_id INTEGER NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'available' CHECK (status IN ('available', 'booked', 'cancelled')),
    notes TEXT,
    booked_at DATETIME NULL,
    FOREIGN KEY (event_id) REFERENCES parent_booking_events(id) ON DELETE CASCADE,
    FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE,
    FOREIGN KEY (class_id) REFERENCES classes(id) ON DELETE SET NULL,
    FOREIGN KEY (guardian_id) REFERENCES guardians(id) ON DELETE SET NULL,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE SET NULL
);

-- 2. Broadcast Wizard (WA / Email Terfilter + Log Penerima Ternormalisasi)
CREATE TABLE IF NOT EXISTS broadcast_campaigns (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title VARCHAR(150) NOT NULL,
    channel VARCHAR(20) NOT NULL DEFAULT 'whatsapp' CHECK (channel IN ('whatsapp', 'email', 'portal')),
    audience_filter_json TEXT NOT NULL,   -- Snapshot kriteria filter saat kampanye dibuat
    message_template TEXT NOT NULL,
    total_targets INTEGER NOT NULL DEFAULT 0,
    sent_count INTEGER NOT NULL DEFAULT 0,
    status VARCHAR(20) NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'sending', 'completed', 'cancelled')),
    created_by_user_id INTEGER NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (created_by_user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS broadcast_recipients (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    campaign_id INTEGER NOT NULL,
    recipient_type VARCHAR(20) NOT NULL CHECK (recipient_type IN ('guardian', 'student', 'staff')),
    recipient_id INTEGER NOT NULL,
    target_address VARCHAR(191) NOT NULL, -- Nomor WA atau email tujuan
    status VARCHAR(20) NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sent', 'failed')),
    error_message TEXT,
    sent_at DATETIME NULL,
    FOREIGN KEY (campaign_id) REFERENCES broadcast_campaigns(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_broadcast_recipients_status ON broadcast_recipients(campaign_id, status);

-- 3. NIBA Central: Snapshot Skor Risiko Dini Siswa (Early Warning Radar)
CREATE TABLE IF NOT EXISTS analytics_student_risk_snapshots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    snapshot_date DATE NOT NULL,
    academic_year_id INTEGER NOT NULL,
    student_id INTEGER NOT NULL,
    attendance_rate_30d DECIMAL(5,2) NOT NULL DEFAULT 100.00,
    unexplained_absence_count INTEGER NOT NULL DEFAULT 0,
    below_kktp_subject_count INTEGER NOT NULL DEFAULT 0,
    missing_lms_task_count INTEGER NOT NULL DEFAULT 0,
    violation_points_sem INTEGER NOT NULL DEFAULT 0,
    has_active_wellbeing_case INTEGER NOT NULL DEFAULT 0 CHECK (has_active_wellbeing_case IN (0, 1)),
    unpaid_invoice_amount BIGINT NOT NULL DEFAULT 0 CHECK (unpaid_invoice_amount >= 0),
    risk_score DECIMAL(5,2) NOT NULL DEFAULT 0 CHECK (risk_score BETWEEN 0 AND 100),
    risk_level VARCHAR(20) NOT NULL DEFAULT 'low' CHECK (risk_level IN ('low', 'medium', 'high', 'critical')),
    FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    UNIQUE (snapshot_date, student_id)
);

CREATE INDEX IF NOT EXISTS idx_risk_snapshot_level ON analytics_student_risk_snapshots(snapshot_date, risk_level);
```

---

## 4. Rencana Migrasi Aman dari Database v1 ke v2 (*Zero Data Loss*)

Agar sistem produksi sekolah tetap berjalan mulus saat migrasi dari `database.db` (SQLite) atau MySQL v1 ke v2:

1. **Tahap 0 — Versioned Migration Runner (`schema_migrations`):** Buat tabel pencatat versi migrasi (`internal/database/migrator.go`) agar setiap migrasi DDL berjalan sekali secara deterministik di SQLite maupun MySQL.
2. **Tahap 1 — Additive Schema Expansion:** Jalankan pembuatan tabel baru (`users`, `roles`, `permissions`, `guardians`, `student_dapodik_profiles`, `student_registrations`, `student_periodic_records`, `student_welfare_programs`, `wellbeing_*`, dll.) + `ALTER TABLE` penambahan kolom opsional (`attendance_logs.staff_id`, `students.nisn`, `students.birth_date`, `class_timetables.room_id`, `class_timetables.week_cycle`) tanpa menghapus kolom lama terlebih dahulu.
3. **Tahap 2 — Script Backfill Otomatis (Idempoten):**
   - **Admin & Staf:** Buat akun `superadmin` awal di `users` dari akun eksisting + migrasikan baris tabel `operators` ke `users` dengan role `operator_sholat`.
   - **Buku Induk & Wali (`guardians`):** Salin `students.nis_siswa` $\rightarrow$ `students.nisn`, `students.birthday` $\rightarrow$ `students.birth_date`, lalu tarik pasangan unik `parent_phone` + `parent_name` dari `students` ke `guardians` dan hubungkan lewat `student_guardians` (otomatis mendeteksi saudara kandung).
   - **Presensi (`attendance_logs`):** Isi `attendance_logs.student_id` berdasarkan `rfid_uid` $\rightarrow$ `students.id`, dan `attendance_logs.staff_id` berdasarkan `rfid_uid` / `user_name` $\rightarrow$ `staff.id`.
   - **Periode & Hari Kerja:** Sinkronkan `semesters` lama ke `academic_years` dan pindahkan CSV `work_days` ke `school_work_days`.
4. **Tahap 3 — Dual-Read / Write Switch & Konversi Tipe Data Keuangan:** Perbarui handler Go agar menulis ID & SARGable date secara ketat, serta konversi bertahap kolom uang v1 (`REAL`/`DOUBLE` $\rightarrow$ `BIGINT` Rupiah bulat).
5. **Tahap 4 — Deprecate Legacy Paths:** Nonaktifkan endpoint duplikat (`PromoteStudents` di `student.go` diarahkan ke `AdminProcessPromotion`; matikan `student_points` lama setelah saldo dipindah ke V2).
