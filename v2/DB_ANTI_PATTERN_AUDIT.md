# Audit Anti-Pattern Database & Panduan Optimasi Query (`nibasuperapps` v2)

Dokumen ini mencatat hasil audit praktik anti-pattern database pada kode `nibasuperapps` saat ini beserta standar wajib penulisan skema, tipe data, indexing, dan query di v2.

---

## 1. Pilihan Engine Database Terkunci: Dual-Engine SQLite + MySQL 8+

Berdasarkan keputusan arsitektur (**Opsi #1**) dan struktur `go.mod` / `internal/config/config.go`, `nibasuperapps` v2 **tetap menggunakan Dual-Engine SQLite + MySQL 8+**:

- **SQLite (`modernc.org/sqlite`, WAL Mode + `PRAGMA foreign_keys = ON`):** Untuk sekolah dengan server lokal/mini-PC (*zero-config*, single binary, backup file tunggal).
- **MySQL 8+ (`go-sql-driver/mysql`, `InnoDB`, `utf8mb4`):** Untuk deployment VPS/cloud dengan konkurensi tulis lebih tinggi.
- **Standarisasi Lintas Engine (Wajib Ditaati di v2):**
  1. **Uang (IDR):** Gunakan **`BIGINT`** (Rupiah bulat) di kedua engine agar presisi 100% dan bebas error pembulatan *floating-point*. *(Hindari `REAL`/`DOUBLE`; di MySQL bisa `BIGINT` atau `DECIMAL(15,2)`).*
  2. **Tanggal & Waktu:** Gunakan **`DATE`** (`YYYY-MM-DD`) dan **`DATETIME`** (ISO-8601 UTC) agar query filter range bersifat *SARGable* di SQLite maupun MySQL.
  3. **Migration Runner Terversi (`schema_migrations`):** Hentikan pola menjalankan ratusan query `CREATE TABLE` dan `INFORMATION_SCHEMA` ad-hoc di `internal/repository/db.go` setiap startup. Gunakan tabel `schema_migrations` sehingga tiap versi migrasi SQLite/MySQL hanya berjalan **satu kali** secara deterministik (sekaligus mengatasi perbedaan sintaks seperti `CREATE INDEX IF NOT EXISTS` yang tidak didukung MySQL 8).
  4. **Full-Text Search:** Prefix search (`LIKE 'kata%'`) untuk kode/NIS/invoice di kedua engine; **FTS5** (SQLite) / **`FULLTEXT` index** (MySQL) untuk pencarian nama/materi bila jumlah data sudah besar.

---

## 2. Temuan Anti-Pattern di Kode `nibasuperapps` Saat Ini & Solusinya

### A. Desain Skema & Struktur Data

| Anti-Pattern | Temuan Nyata di Kode v1 | Dampak | Solusi Wajib di v2 |
| :--- | :--- | :--- | :--- |
| **1. Daftar Nilai dalam 1 Kolom (*CSV/Packed String*)** | - `school_settings` menyimpan `work_days = "1,2,3,4,5"`<br>- `p5_projects.dimensions` menyimpan daftar dimensi sebagai teks gabungan. | Tidak bisa di-join, tidak bisa diindeks, dan rawan inkonsistensi format. | Gunakan **junction table** untuk semua relasi *many-to-many* (contoh: `payment_gateway_order_items`, `p5_project_dimensions`, `user_roles`, `custom_register_members`, `student_guardians`). |
| **2. *God Table*** | `students` mencampur identitas inti, data ortu (`parent_name`, `parent_phone`), `password`, `rfid_uid`, dan `class_id`. Jika ditambah seluruh kolom Dapodik & Buku Induk (60+ field), UKS, dan alumni akan membengkak drastis. | Membebani I/O saat query absensi harian/kiosk dan mencampur data publik vs sensitif. | Pecah menjadi entitas terfokus: `students` (inti ramping), `guardians` + `student_guardians` (Ayah/Ibu/Wali), `student_dapodik_profiles` (kependudukan & alamat), `student_registrations` (Buku Induk masuk/keluar), `student_periodic_records` (tinggi/berat/jarak per semester), `student_welfare_programs` (KIP/PIP), dan `student_medical_profiles` (UKS). |
| **3. Mengabaikan *Constraint & Foreign Key*** | - `attendance_logs` tidak punya FK ke `students` dan **tidak punya `staff_id`** (join staf di `staff_attendance.go` memakai `rfid_uid` atau `s.name = al.user_name`).<br>- `prayer_logs`, `student_points`, dan `lms_question_bank.staff_id` tanpa FK. | Data yatim (*orphaned records*), histori staf putus jika ganti nama/kartu, serta potensi saldo/nilai negatif. | Aktifkan `PRAGMA foreign_keys = ON` (SQLite), pasang `FOREIGN KEY`, `NOT NULL`, `UNIQUE`, dan `CHECK` (misal `CHECK (amount >= 0)`, `CHECK (semester IN (1, 2))`, `CHECK (sensitivity_tier IN (1, 2, 3))`). |
| **4. Tipe Data Asal-asalan (*Float Money* & *Text Date*)** | - Seluruh kolom uang di `db.go` (`student_invoices.amount`, `student_savings_accounts.balance`, `finance_journal_entries.debit/credit`) memakai `REAL` / `DOUBLE`.<br>- Tanggal (`due_date`, `birthday`, `start_date`, `expense_date`) memakai `TEXT` / `VARCHAR(20)`. | Risiko *floating-point rounding error* pada pembukuan keuangan serta error pengurutan/filter tanggal. | - **Uang (IDR):** Gunakan **`BIGINT` (satuan Rupiah bulat)** atau **`DECIMAL(15,2)`** — *dilarang keras* memakai `FLOAT`/`REAL`/`DOUBLE`.<br>- **Tanggal/Waktu:** Gunakan **`DATE`** untuk tanggal kalender dan **`DATETIME` / `TIMESTAMPTZ` (UTC ISO-8601)** untuk timestamp. |

---

### B. Penulisan Query, Indexing & N+1

| Anti-Pattern | Temuan Nyata di Kode v1 | Dampak | Solusi Wajib di v2 |
| :--- | :--- | :--- | :--- |
| **5. N+1 Query** | - `GetQuestionBank` (`lms_question_bank.go`): query opsi soal di dalam loop `for rows.Next()`.<br>- `AdminListGradingSchemes` (`siakad_phase2.go`): query per subject di dalam loop.<br>- `AdminGenerateClassInvoices` (`siakad_finance_pro.go`): panggil `resolveStudentDiscount()` per siswa dalam loop. | Eksekusi ratusan query ke DB per 1 request HTTP. | Gunakan **Batch Fetch (`WHERE id IN (...)`)** atau `JOIN` tunggal lalu kelompokkan dengan `map[int][]T` di Go. |
| **6. Query *Non-SARGable*** | - `siakad_finance_pro.go`: `WHERE DATE(pt.paid_at) >= ?`, `GROUP BY LOWER(method)`.<br>- `attendance.go` & `pages.go`: `strftime('%Y-%m', date) = ...`.<br>- `report.go` & `attendance_index.go`: `DATE(al.timestamp) BETWEEN ? AND ?`. | Membungkus kolom dengan fungsi memaksa DB melakukan *Full Table Scan* dan mengabaikan index. | Gunakan **Half-Open Range** pada kolom mentah:<br>`WHERE paid_at >= '2026-12-01 00:00:00' AND paid_at < '2027-01-01 00:00:00'`.<br>Normalisasi huruf kecil (`method`, `username`, `email`) sebelum disimpan agar `WHERE method = 'qris'` langsung kena index. |
| **7. Leading Wildcard (`LIKE '%kata%'`)** | `admin_search.go`, `point.go`, `asset_management.go`, `siakad_finance_pro.go` memakai `LIKE '%...%'` untuk pencarian siswa, tagihan, dan aset. | Index B-Tree standar tidak terpakai saat diawali `%`. | - Kode/NIS/NIP/Nomor Invoice: gunakan prefix search (`LIKE 'kata%'`).<br>- Nama/Judul Materi: gunakan **SQLite FTS5**, **MySQL FULLTEXT**, atau **PostgreSQL GIN Trigram (`pg_trgm`)**. |
| **8. `SELECT *` & Index Tidak Terukur** | Penambahan index acak atau lupa index komposit pada filter + sort. | Memboroskan memori & memperlambat operasi `INSERT/UPDATE`. | Selalu tulis nama kolom eksplisit. Pasang **Composite Index** berdasarkan pola query (`(student_id, date)`, `(status, due_date)`, `(academic_year, semester, class_id)`), lalu verifikasi dengan `EXPLAIN QUERY PLAN` / `EXPLAIN ANALYZE`. |

---

### C. Keamanan, Transaksi & Operasional

| Anti-Pattern | Temuan Nyata di Kode v1 | Dampak | Solusi Wajib di v2 |
| :--- | :--- | :--- | :--- |
| **9. Operasi Batch Tanpa Transaksi** | `AdminGenerateClassInvoices` (`siakad_finance_pro.go`) melakukan ratusan `INSERT` ke `student_invoices` secara terpisah tanpa `BEGIN ... COMMIT`. | Sangat lambat di SQLite (ratusan *disk sync*) & berisiko pembuatan tagihan separuh jadi jika server mati. | Wajib bungkus operasi multi-baris dan multi-tabel dalam `tx, err := db.Begin()` + `defer tx.Rollback()` + `tx.Commit()`. |
| **10. Tidak Ada *Keyset Pagination*** | `AdminSearchFinanceStudents` hardcode `LIMIT 500`, `AdminGetAccountingLedger` hardcode `LIMIT 300`, `AdminListFinanceActivityLogs` hardcode `LIMIT 200` tanpa kursor halaman berikutnya. | Data di atas baris ke-300/500 tidak pernah bisa diakses, atau jika dinaikkan akan memicu OOM. | Terapkan **Keyset (Cursor) Pagination** (`WHERE id < ? ORDER BY id DESC LIMIT 50`) untuk tabel transaksi panjang (`attendance_logs`, `finance_journal_entries`, `unified_audit_logs`, `whatsapp_logs`). |
| **11. SQL Injection Guard** | Sebagian besar query sudah memakai `?` (*prepared statement*), namun builder query dinamis harus terus dijaga agar tidak menyisipkan input user ke nama kolom `ORDER BY` atau `WHERE`. | Risiko SQL Injection jika ada sorting/filter dinamis. | Gunakan *allowlist map* ketat untuk sorting (`sortColumns[req.Sort]`) dan tetap 100% *parameterized* untuk semua nilai. |
