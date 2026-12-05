# AI Agents & Engineering Constitution — `nibasuperapps` v2 (360° School MIS)

Dokumen ini adalah **konstitusi teknis wajib** bagi seluruh AI Coding Agent dan pengembang yang bekerja pada perombakan **SMK NIBA Super Apps v2**. Aturan di sini melengkapi [`../AGENTS.md`](../AGENTS.md) dan [`../REDESIGN.md`](../REDESIGN.md) (untuk standar UI shadcn/Tailwind & Mobile-First Portal Siswa).

> **Lingkup & Stack Terkunci:**
> - **Target Sekolah:** Sekolah / SMK Swasta Nasional & Islam Terpadu (*Single School*).
> - **Tolok Ukur:** iSAMS School MIS + Buku Induk Dapodik + Feeder e-Rapor SMK (`8154` / `58154`) + Keunggulan Lokal SMK Islam Terpadu.
> - **Backend & DB:** Go (Echo v4) + **Dual-Engine SQLite (WAL + `PRAGMA foreign_keys = ON`) & MySQL 8+ (`InnoDB`, `utf8mb4`)**.

---

## 1. Dokumen Referensi Wajib (Baca Sebelum Eksekusi)

Sebelum mengubah atau menambah modul di kode, agen **wajib** merujuk dokumen di folder `v2/`:
1. [DB_SCHEMA_V2.md](./DB_SCHEMA_V2.md) — Skema database resmi 7 domain + 6 tabel Buku Induk Dapodik + standar e-Rapor SMK.
2. [DB_ANTI_PATTERN_AUDIT.md](./DB_ANTI_PATTERN_AUDIT.md) — Daftar larangan SQL & query (*anti-patterns*).
3. [RBAC_AND_PRIVACY_DESIGN.md](./RBAC_AND_PRIVACY_DESIGN.md) — Arsitektur keamanan 4 lapis & kepatuhan UU PDP.
4. [V2_IMPLEMENTATION_PLAN.md](./V2_IMPLEMENTATION_PLAN.md) — Urutan migrasi berversi & struktur paket modular `internal/modules/`.
5. [KANBAN.md](./KANBAN.md) — Papan progres kerja aktif (*Single Source of Truth* status pekerjaan).

---

## 2. Alur Kerja Wajib: Plan-First & Kanban Tracking

Dilarang langsung menulis kode fitur sebelum melewati siklus berikut:

1. **Breakdown & Tulis Rencana Kerja Terlebih Dahulu:**
   - Setiap tugas baru wajib dipecah menjadi subtugas atomik berurutan:
     1) *Schema & Migrasi* (SQLite + MySQL),
     2) *Repository* (SQL SARGable, batch query, transaksi),
     3) *Service* (validasi bisnis, enkripsi, audit log),
     4) *Handler & Route* (RBAC middleware + CSRF + JSON/HTML),
     5) *UI / Template* (mengacu pada `../REDESIGN.md` + Dark Mode),
     6) *Tests* (unit + integration + RBAC isolation test).
   - Catat breakdown rencana tersebut di pesan atau pada kartu tugas terkait di [KANBAN.md](./KANBAN.md).
2. **Update Papan Kanban ([KANBAN.md](./KANBAN.md)):**
   - **Sebelum mulai coding:** Pindahkan kartu dari `Ready / Planned` ke `In Progress`. Patuhi **WIP Limit: maksimal 2 kartu `In Progress` secara bersamaan** agar fokus terjaga.
   - **Setelah coding & sebelum selesai:** Pindahkan ke `Verification / QA`, jalankan verifikasi lengkap.
   - **Setelah lulus seluruh cek:** Pindahkan ke `Done`, catat tanggal + commit/versi target, dan perbarui [CHANGELOG.md](./CHANGELOG.md) jika ada perubahan user-facing.

---

## 3. Prinsip Rekayasa Kode: Clean, Maintainable, DRY, & Safety

### A. Clean & Maintainable (Modular Architecture)
- **Pemisahan Tanggung Jawab (*Layered Architecture*):**
  - `Handler`: hanya parsing request, validasi input dasar, panggil `Service`, dan render HTTP response. **Dilarang menulis query SQL langsung di handler baru.**
  - `Service`: logika bisnis, orkestrasi lintas modul, manajemen transaksi `BEGIN...COMMIT`, dan pencatatan `unified_audit_logs`.
  - `Repository`: eksekusi SQL murni dengan kontrak interface yang jelas.
- **Dilarang Menumpuk File Raksasa:** Jangan menambah kode baru ke file monolitik lama (`main.go`, `siakad_finance_pro.go`, `db.go`). Tempatkan fitur v2 ke modul domain di `internal/modules/<domain>/`.
- **Fungsi Kecil & Fokus:** Jaga fungsi tetap pendek, *nesting* dangkal (gunakan *early return*), dan beri komentar ringkas pada bagian *why* (alasan bisnis/keamanan), bukan sekadar mengulang *what*.

### B. DRY (*Don't Repeat Yourself*)
- Gunakan helper bersama untuk:
  - **Dialect SQLite vs MySQL** (misal upsert, placeholder, auto-increment DDL di `internal/database/`).
  - **Keyset (Cursor) Pagination** (`PageRequest` / `PageResponse`).
  - **Permission & Scope Guard** (`RequirePermission`, `CheckWellbeingCaseAccess`).
  - **Audit Logging** (`AuditRecorder.Log(...)`).
- Jika dua blok kode di modul berbeda melakukan pola validasi atau query yang sama, ekstrak menjadi satu fungsi bersama di `internal/modules/shared/` atau `pkg/`.

### C. Safety First (Keamanan, Privasi UU PDP, & Stabilitas)
- **Fail-Closed RBAC:** Setiap route baru pada grup admin/staf/operator/guru/ortu **wajib** memiliki middleware otorisasi eksplisit (`RequirePermission(db, "...")`). Jika permission tidak ditemukan/tidak valid, wajib tolak dengan `403 Forbidden`.
- **Server-Side Data Projection:** Pada *Student Profile 360°* dan NIBA Central, filter data sensitif (`wellbeing_*`, `student_medical_profiles`, `uks_visit_logs`, `finance`) **di sisi server sebelum query/serialisasi JSON**—dilarang keras mengirim data sensitif ke HTML/JSON lalu hanya menyembunyikannya dengan CSS/JS.
- **Audit Trail & Enkripsi:** Setiap pembacaan (`VIEW_SENSITIVE`), pembuatan, perubahan, penghapusan, ekspor, atau penolakan akses (`ACCESS_DENIED`) pada data sensitif wajib tercatat di `unified_audit_logs`. Catatan Wellbeing Tier 3 wajib dienkripsi *at-rest*.
- **CSRF & Input Safety:** Semua request mutating (`POST`, `PUT`, `PATCH`, `DELETE`) dari web UI wajib melewati proteksi CSRF. Semua input teks wajib di-trim & divalidasi panjang/formatnya.

### D. Disiplin Database Anti-Pattern (Zero Tolerance)
Mengacu pada [DB_ANTI_PATTERN_AUDIT.md](./DB_ANTI_PATTERN_AUDIT.md):
1. **Dilarang `REAL` / `FLOAT` / `DOUBLE` untuk Uang:** Gunakan `BIGINT` (satuan Rupiah bulat).
2. **Dilarang Tanggal sebagai `TEXT`/`VARCHAR` Bebas:** Gunakan tipe `DATE` dan `DATETIME`.
3. **Dilarang Query *Non-SARGable*:** Jangan bungkus kolom terindeks dengan `DATE()`, `strftime()`, atau `LOWER()` di klausa `WHERE`/`JOIN`. Gunakan *half-open range* (`col >= ? AND col < ?`) dan normalisasi case sebelum simpan.
4. **Dilarang `SELECT *` & N+1 Query:** Selalu sebutkan kolom eksplisit; tarik relasi anak secara *batch* (`WHERE id IN (...)`) atau `JOIN`, bukan query di dalam loop `for rows.Next()`.
5. **Dilarang `LIKE '%kata%'` untuk Kode/NIS/Invoice:** Gunakan prefix `LIKE 'kata%'` untuk kode/identitas, dan FTS5 / `FULLTEXT` untuk pencarian nama panjang.
6. **Dilarang CSV Packing dalam Kolom:** Relasi *many-to-many* wajib memakai *junction table*.
7. **Wajib Transaksi Atomik & Keyset Pagination:** Operasi multi-langkah wajib dibungkus `tx.Begin() ... defer tx.Rollback() ... tx.Commit()`. Daftar log/transaksi panjang wajib mendukung *keyset pagination* (`WHERE id < ? ORDER BY id DESC LIMIT ?`).
8. **Wajib *Prepared Statements*:** Dilarang keras merangkai input user ke string SQL; kolom `ORDER BY` dinamis wajib melewati *allowlist map*.

---

## 4. Standar Manajemen Git & Versioning (Google / Microsoft / Netflix Model)

### A. Semantic Versioning 2.0.0 (`MAJOR.MINOR.PATCH[-PRERELEASE]`)
Seluruh rilis aplikasi mengikuti [SemVer 2.0.0](https://semver.org/) dengan aturan tegas pembeda **Major**, **Minor**, dan **Patch**:

| Jenis Update | Kapan Versi Dinaikkan? | Contoh Konkret di `nibasuperapps` |
| :--- | :--- | :--- |
| **`MAJOR` (`X.0.0`)**<br>*(cth: `2.x.x` $\rightarrow$ `3.0.0`)* | **Perubahan *Breaking* / Pergeseran Arsitektur Inti** yang mengubah kontrak autentikasi, skema data fundamental, atau menghentikan perilaku/API lama secara tidak kompatibel mundur. | - Penghentian total single-admin login `config.yaml` diganti wajib akun `users` RBAC.<br>- Penghapusan endpoint/tabel legacy (`PromoteStudents`, `student_points` lama).<br>- Perubahan kontrak API/skema DB inti yang mengharuskan migrasi *breaking* atau perubahan struktur JSON Portal/Kiosk. |
| **`MINOR` (`X.Y.0`)**<br>*(cth: `2.1.0` $\rightarrow$ `2.2.0`)* | **Penambahan Modul / Fitur Baru yang *Backward-Compatible*** (seluruh fitur & API eksisting tetap bekerja normal tanpa memaksa klien lama rusak). | - Penambahan `schema_migrations` + migrasi aditif + backfill `guardians` & Buku Induk (selama jalur lama tetap kompatibel).<br>- Penambahan modul baru: *Cover Manager*, *UKS*, *Wellbeing BK*, *Ekskul berkuota*, *Payment Gateway*, *Feeder e-Rapor SMK*.<br>- Ekspansi endpoint `/api/v2/*` baru tanpa memutus `/api/student/*` yang ada. |
| **`PATCH` (`X.Y.Z`)**<br>*(cth: `2.2.0` $\rightarrow$ `2.2.1`)* | **Perbaikan Bug, Tambalan Keamanan, atau Optimasi Performa** tanpa perubahan fitur/kontrak baru. | - Fix bug N+1 query di `GetQuestionBank`.<br>- Perbaikan query non-SARGable `DATE()` menjadi range index.<br>- Patch keamanan/CSRF, typo UI, atau perbaikan bug cetak PDF rapor. |
| **`PRE-RELEASE`**<br>*(cth: `v3.0.0-alpha.1`, `v3.0.0-beta.1`, `v3.0.0-rc.1`)* | **Tahap Uji Coba Terkontrol** (mengikuti pola *staged rollout* Netflix/Google). | - `-alpha.N`: Uji internal developer pada DB dummy.<br>- `-beta.N`: Uji coba (*staging*) dengan salinan DB produksi sekolah & operator.<br>- `-rc.N`: *Release Candidate* final sebelum tag produksi `vX.Y.Z`. |

> **Single Source of Truth Versi Aplikasi:**
> - Versi kanonik disimpan di [`../version.go`](../version.go) dan disinkronkan dengan **Git Annotated Tag** (`vX.Y.Z`) saat build melalui `-ldflags` di [`../build.sh`](../build.sh).
> - Dilarang meng-hardcode ulang string versi (`"2.1.0"`, `"v1.3.0"`) di `router.go`, `config.go`, atau file template—seluruh endpoint `/health`, `/api/version`, dan UI wajib membaca dari `version.go` / variabel inject build.

### B. Strategi Branching Git (Trunk + Release Integration)
Menggabungkan disiplin **Google/Microsoft Trunk-Based Development** dengan **Release Branching ala Netflix**:

```text
main (Production-Ready, Protected, Tagged vX.Y.Z)
 ▲
 │  (Merge dari release/vX.Y atau hotfix/* setelah lolos 100% QA)
 │
dev (Active Integration Branch — seluruh fitur v2 terverifikasi masuk ke sini)
 ▲
 ├── feat/v2-<domain>-<slug>    (Fitur/modul baru, misal: feat/v2-iam-rbac)
 ├── fix/<bug-slug>             (Perbaikan bug, misal: fix/sargable-finance-query)
 ├── refactor/<scope>           (Pemisahan modul/kode bersih tanpa ubah perilaku)
 └── docs/<topic>               (Dokumentasi & pembaruan v2/)

hotfix/vX.Y.Z-<slug>            (Cabang darurat dari `main` -> merge ke `main` + tag PATCH -> back-merge ke `dev`)
```

**Aturan Git Wajib:**
1. **Jangan pernah commit langsung ke `main`** untuk pekerjaan harian; seluruh pengembangan dikerjakan di branch `feat/*`, `fix/*`, `refactor/*` dari `dev`.
2. **Satu Branch = Satu Lingkup Jelas:** Kecil, mudah di-review, dan selalu terikat ke 1 ID kartu di [KANBAN.md](./KANBAN.md).
3. **Never Force-Push `main` atau `dev`** dan jangan pernah menyertakan file biner build (`*.exe`, `dist/`), file DB lokal (`database.db*`, `bell.db`), atau kredensial rahasia (`config.yaml`, `.env`) ke commit.

### C. Standar Pesan Commit (Conventional Commits 1.0.0)
Format wajib:
```text
<type>(<scope>): <ringkasan imperatif huruf kecil, maks 72 karakter>

[opsional body: jelaskan KENAPA perubahan dilakukan & referensi ID Kanban, misal Refs: V2-002]

[opsional footer: BREAKING CHANGE: <deskripsi perubahan tidak kompatibel>]
```

- **Tipe yang diizinkan:**
  - `feat`: fitur atau modul baru (*Minor bump*)
  - `fix`: perbaikan bug (*Patch bump*)
  - `sec`: tambalan keamanan / RBAC / UU PDP (*Patch atau Minor*)
  - `perf`: optimasi query / indexing / anti-N+1 (*Patch bump*)
  - `db`: file migrasi skema database baru (`schema_migrations`)
  - `refactor`: pembenahan struktur kode tanpa mengubah perilaku
  - `test`: penambahan/perbaikan unit & integration test
  - `docs`: pembaruan dokumentasi (`v2/`, `README.md`)
  - `chore` / `build` / `ci`: pembaruan build script, dependensi, tooling
- **Penanda *Breaking Change* (`MAJOR`):** Tambahkan `!` sebelum tanda titik dua (contoh: `feat(auth)!: require user_roles rbac for all admin endpoints`) atau footer `BREAKING CHANGE: ...`.

---

## 5. Definition of Done (Checklist Sebelum Menyelesaikan Tugas)

Sebuah kartu di [KANBAN.md](./KANBAN.md) baru boleh dipindah ke `✅ Done` jika seluruh syarat ini terpenuhi:
1. [ ] Kode mengikuti arsitektur modular (`Handler -> Service -> Repository`), DRY, dan bebas anti-pattern SQL.
2. [ ] Jika menyentuh database: migrasi berjalan mulus & idempoten pada **SQLite** maupun **MySQL** via `schema_migrations`.
3. [ ] Seluruh route baru terlindungi `RequirePermission` & tercatat di `unified_audit_logs` (jika menyentuh data sensitif).
4. [ ] Lolos pemeriksaan statis & kompilasi:
   ```powershell
   go vet ./...
   go build -o nul .
   ```
5. [ ] Lolos seluruh regression test lama + test baru untuk fitur v2:
   ```powershell
   go test ./tests/...
   ```
6. [ ] Status kartu di [KANBAN.md](./KANBAN.md) dan catatan rilis di [CHANGELOG.md](./CHANGELOG.md) sudah diperbarui.
