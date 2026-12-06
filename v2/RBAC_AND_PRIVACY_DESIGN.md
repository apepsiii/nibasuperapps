# Desain Hak Akses (Granular RBAC) & Privasi Berlapis (`nibasuperapps` v2)

Dokumen ini merancang arsitektur kontrol akses dan perlindungan privasi data sensitif (mengikuti standar **Control Panel & Wellbeing Manager iSAMS**) untuk menjawab kebutuhan pemisahan peran di sekolah—contoh kasus utama: **bagaimana sistem memastikan Staf Keuangan (Bendahara) tidak dapat melihat catatan konseling di Wellbeing Manager (BK)**, bahkan pada halaman **Student Profile 360°** yang sama.

---

## 1. Masalah pada Arsitektur Saat Ini (`nibasuperapps` v1/v2.1)

Berdasarkan audit kode saat ini:
1. **Single Admin Account:** `Login` di `internal/handler/auth.go` hanya mengautentikasi satu username dari `config.GetAdminUser()`.
2. **Proteksi Route Belum Granular:** Middleware `appMiddleware.AdminAuth()` di `internal/router/router.go` mengizinkan semua sesi admin mengakses seluruh route di grup `/admin/*` (Keuangan, Akademik, Poin, PPDB, Pengaturan, Backup DB).
3. **RBAC Parsial:** Tabel `admin_roles` dan helper `CheckAdminRole` (`internal/handler/audit_helper.go`) baru memeriksa 3 role statis (`superadmin`, `kepala_sekolah`, `admin`) dan hanya dipanggil di 2 titik pada `internal/handler/point_v2.go`.

---

## 2. Arsitektur Keamanan 4 Lapis (*Defense-in-Depth*)

Agar pemisahan privasi benar-benar kedap (bukan sekadar menyembunyikan tombol di UI), sistem v2 menerapkan 4 lapis proteksi di backend Go:

```mermaid
flowchart TD
    Req["HTTP Request + Session Cookie"] --> L1["Lapis 1: Middleware RBAC Granular<br/>RequirePermission('wellbeing.case.read')"]
    L1 -->|Tidak punya izin| Deny["403 Forbidden (views/403.html / JSON)"]
    L1 -->|Punya izin| L2["Lapis 2: Row-Level & Sensitivity Scope<br/>Tier 1/2/3 + Case ACL"]
    L2 --> L3["Lapis 3: Server-Side Data Projection<br/>Filter Tab & Field di Student Profile 360°"]
    L3 --> L4["Lapis 4: Read/Write Audit Log<br/>Catat siapa membaca kasus apa & kapan"]
```

### Lapis 1: Granular RBAC (Role $\rightarrow$ Permission Matrix)
Setiap staf/admin memiliki akun pengguna sendiri yang terikat ke satu atau beberapa **Role**, dan setiap Role memiliki kumpulan **Permission** dengan pola `<modul>.<resource>.<aksi>`.

**Contoh Matriks Perizinan Antar-Staf:**

| Permission Key | Superadmin / IT | Kepala Sekolah | Staf Keuangan (Bendahara) | Guru BK / Konselor | Wali Kelas | Guru Mapel |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: |
| `students.basic.read` *(Nama, NIS, Kelas)* | ✅ | ✅ | ✅ | ✅ | ✅ *(Kelasnya)* | ✅ *(Ajarnya)* |
| `finance.invoices.read/write` | ⚙️ *Config only* | 👁️ *Read-only* | ✅ | ❌ | ❌ | ❌ |
| `finance.savings.write` | ❌ | 👁️ *Read-only* | ✅ | ❌ | ❌ | ❌ |
| `wellbeing.general_note.read/write` *(Tier 1)* | ❌ | ✅ | ❌ | ✅ | ✅ *(Kelasnya)* | ❌ |
| `wellbeing.counseling.read/write` *(Tier 2)* | ❌ | 👁️ *Ringkasan* | ❌ | ✅ | ❌ | ❌ |
| `wellbeing.safeguarding.read/write` *(Tier 3)* | ❌ *(Zero-access)* | ⚠️ *Hanya jika di-ACL* | ❌ | ✅ *(DSL / Assigned)* | ❌ | ❌ |
| `medical.records.read/write` *(UKS)* | ❌ | 👁️ *Ringkasan* | ❌ | 👁️ *Alergi/Darurat* | 👁️ *Alergi/Darurat* | 👁️ *Alergi/Darurat* |
| `system.rbac.manage` | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ |

> **Prinsip Kunci:** Staf Keuangan memiliki `students.basic.read` + `finance.*`, tetapi **tidak memiliki** `wellbeing.*` maupun `medical.*`. Jika akun Staf Keuangan menembak langsung `GET /api/v2/wellbeing/cases?student_id=15`, middleware `RequirePermission("wellbeing.general_note.read")` langsung memutus di gerbang pertama dengan `HTTP 403 Forbidden`.

### Lapis 2: *Sensitivity Tiers* & *Case-Level ACL* (Privasi Berlapis di Wellbeing)
Di dalam modul Wellbeing/BK itu sendiri, tidak semua catatan punya sensitivitas sama:
1. **Tier 1 (`general_pastoral`):** Catatan pembinaan ringan (misal motivasi belajar, penyesuaian kelas). Bisa dibaca **Guru BK**, **Wali Kelas siswa tersebut**, dan **Wakasek Kesiswaan**.
2. **Tier 2 (`counseling_private`):** Catatan sesi konseling pribadi siswa (masalah keluarga, kesehatan mental). Hanya bisa dibaca **Guru BK** dan **Kepala Sekolah** (Wali Kelas hanya melihat indikator *"Dalam Pendampingan BK"* tanpa isi catatan).
3. **Tier 3 (`safeguarding_restricted`):** Kasus perlindungan anak (*bullying* berat, kekerasan, pelecehan, risiko bunuh diri).
   - Menggunakan **Access Control List per Kasus (`wellbeing_case_acl`)**. Hanya Konselor penanggung jawab dan pihak yang secara eksplisit ditambahkan ke kasus itu yang bisa membaca.
   - **Proteksi terhadap Admin IT:** Bahkan peran `superadmin` (Admin IT) secara default **tidak diberi permission `wellbeing.safeguarding.read`**. Superadmin hanya mengelola akun dan sistem, bukan membaca rahasia konseling siswa.

### Lapis 3: *Server-Side Data Projection* di Student Profile 360°
Saat **Student Profile 360°** dibuka pada endpoint `/admin/student/:id` atau `/api/v2/students/:id/profile360`:
- Backend mengevaluasi daftar permission user yang sedang login **sebelum** menjalankan query atau menyusun DTO response.
- **Jika pemanggil = Staf Keuangan:**
  - Server hanya meng-query `students` + `student_invoices` + `payment_transactions` + `student_savings_accounts`.
  - Query ke `wellbeing_cases`, `wellbeing_notes`, `student_medical_profiles`, dan `uks_visit_logs` **tidak pernah dieksekusi**, dan bagian JSON `wellbeing` serta `medical` bernilai `null`/dihilangkan.
  - Template HTML hanya merender tab yang diizinkan (tidak ada data sensitif yang "disembunyikan pakai CSS `display:none`", karena data memang tidak pernah dikirim ke browser).
- **Jika pemanggil = Guru BK:**
  - Tab Keuangan tidak ditampilkan/hanya status ringkas kelayakan ujian (jika relevan), sementara tab `Wellbeing` dan `Medical` terbuka sesuai Tier & ACL-nya.

### Lapis 4: Enkripsi Kolom Sensitif & *Read-Access Audit Log*
1. **Audit Log Pembacaan (*Read Audit*):** Selain mencatat `CREATE/UPDATE/DELETE`, setiap kali seseorang **membuka** detail catatan Wellbeing Tier 2/3 atau Rekam Medis UKS, sistem mencatat ke `unified_audit_logs` (`actor_type`, `actor_id`, `actor_name`, `student_id`, `entity_id`, `action = 'VIEW_SENSITIVE'`, `ip_address`, `created_at`).
2. **Enkripsi *At-Rest* (Opsional untuk Tier 3):** Kolom `note_body` (dengan flag `is_encrypted = 1`) pada `wellbeing_notes` dapat dienkripsi dengan AES-256-GCM menggunakan *master key* di environment server, sehingga file backup SQLite (`AdminBackupDatabase`) tidak bisa dibaca langsung secara mentah.

---

## 3. Rancangan Skema Database Baru (Tersinkronisasi dengan `DB_SCHEMA_V2.md`)

> **Single Source of Truth DDL:** Definisi lengkap lintas-engine (**SQLite + MySQL 8+**, termasuk `CHECK` constraint, indeks komposit, dan tipe `VARCHAR(191)`) berada pada [DB_SCHEMA_V2.md](./DB_SCHEMA_V2.md) (Domain A & Domain D). Berikut ringkasan tabel inti keamanannya:

```sql
-- 1. Akun pengguna panel manajemen (menggantikan single-admin di config.yaml)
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

-- 2. Master Role & Permission
CREATE TABLE IF NOT EXISTS roles (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code VARCHAR(60) NOT NULL UNIQUE,      -- e.g. 'superadmin', 'bendahara', 'bk', 'uks', 'wali_kelas'
    name VARCHAR(120) NOT NULL,
    description TEXT,
    is_system INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS permissions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code VARCHAR(120) NOT NULL UNIQUE,     -- e.g. 'wellbeing.counseling.read', 'finance.invoices.write'
    module VARCHAR(50) NOT NULL,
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

-- 3. Wellbeing Cases dengan Tier Kerahasiaan & Case-level ACL
CREATE TABLE IF NOT EXISTS wellbeing_cases (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    case_code VARCHAR(40) NOT NULL UNIQUE,
    student_id INTEGER NOT NULL,
    category VARCHAR(50) NOT NULL,
    sensitivity_tier INTEGER NOT NULL DEFAULT 2 CHECK (sensitivity_tier IN (1, 2, 3)),
    status VARCHAR(30) NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'monitoring', 'referred', 'closed')),
    opened_by_user_id INTEGER NOT NULL,
    lead_counselor_user_id INTEGER NULL,
    summary_neutral VARCHAR(255) DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
    FOREIGN KEY (opened_by_user_id) REFERENCES users(id),
    FOREIGN KEY (lead_counselor_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS wellbeing_notes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    case_id INTEGER NOT NULL,
    author_user_id INTEGER NOT NULL,
    note_type VARCHAR(30) NOT NULL DEFAULT 'counseling',
    note_body TEXT NOT NULL,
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

-- 4. Unified Audit Trail (Read Sensitif, Write Lintas Modul, & Kepatuhan UU PDP)
-- Lihat definisi penuh `unified_audit_logs` dan `data_privacy_consents` di DB_SCHEMA_V2.md Domain A.
```

---

## 4. Contoh Implementasi Middleware di Go (Echo v4)

```go
// RequirePermission memeriksa apakah user pada sesi saat ini memiliki izin tertentu.
func RequirePermission(db *sql.DB, permCode string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			userID, ok := c.Get("user_id").(int)
			if !ok || userID <= 0 {
				return echo.NewHTTPError(http.StatusForbidden, "Sesi tidak memiliki identitas pengguna")
			}

			var allowed int
			err := db.QueryRow(`
				SELECT COUNT(*)
				FROM user_roles ur
				JOIN role_permissions rp ON rp.role_id = ur.role_id
				JOIN permissions p ON p.id = rp.permission_id
				WHERE ur.user_id = ? AND p.code = ?
			`, userID, permCode).Scan(&allowed)

			if err != nil || allowed == 0 {
				// Opsional: catat percobaan akses ditolak ke unified_audit_logs (action = 'ACCESS_DENIED')
				return echo.NewHTTPError(http.StatusForbidden, "Anda tidak memiliki hak akses ke modul ini")
			}
			return next(c)
		}
	}
}
```

**Penerapan pada `internal/router/router.go`:**
- `financeGroup := admin.Group("/finance", appMiddleware.RequirePermission(db, "finance.invoices.read"))`
- `wellbeingGroup := admin.Group("/wellbeing", appMiddleware.RequirePermission(db, "wellbeing.general_note.read"))`
- Dengan pola ini, staf keuangan yang mencoba mengakses `/admin/wellbeing` akan langsung diarahkan ke halaman `403.html` (yang sudah sesuai standar di `e.HTTPErrorHandler`), dan request API akan mendapat JSON `403 Forbidden`.
