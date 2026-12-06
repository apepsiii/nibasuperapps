# SMK NIBA Super Apps (`nibasuperapps`) — v3.0.0

Platform **360° School Management Information System (MIS)** terpadu untuk **SMK Nasional & Islam Terpadu** berbasis Go (`Echo v4`) dan Dual-Engine Database (**SQLite WAL + Foreign Keys** & **MySQL 8+**), yang mengintegrasikan **IAM RBAC Granular & Kepatuhan UU PDP**, **Buku Induk Dapodik**, **e-Rapor SMK + Local Sync Agent (`cmd/erapor-agent`)**, **LMS & Portal Guru/Siswa/Wali Murid**, **Keuangan `BIGINT` & Payment Gateway Lokal**, **PPDB Auto-Billing**, **Pastoral (Wellbeing BK 3-Tier, UKS, Tahfidz)**, **HR & Cover Manager**, **Sarpras KIB**, serta **NIBA Central BI & AI Q&A Analyst**.

---

## Ringkasan Kapabilitas `v3.0.0`

### 1. Keamanan, Multi-User IAM RBAC & Kepatuhan UU PDP (`internal/modules/iam/`)
- **Multi-User & Granular RBAC:** Kontrol akses berbasis peran (`superadmin`, `kepsek`, `kurikulum`, `kesiswaan`, `bk`, `uks`, `bendahara`, `sarpras`, `tu`, `operator_sholat`) dan matriks permission per modul dengan middleware *fail-closed* `RequirePermission` / `RequireAnyPermission` (`403 Forbidden`).
- **Keamanan Autentikasi & Sesi:** Manajemen sesi DB (`user_sessions`, `teacher_sessions`, `parent_sessions`, `student_sessions`), proteksi CSRF (`X-CSRF-Token`), penolakan kredensial pabrik bawaan (`admin` / `admin123`), dan pencatatan jejak akses baca/tulis data sensitif (`unified_audit_logs`, `data_privacy_consents`) dengan *keyset pagination*.
- **Dual-Engine Versioned Migrations (`internal/database/`):** Runner deterministik (`schema_migrations`) dengan migrasi `001` s.d. `005b` (SQLite & MySQL 8+) dan kueri SARGable murni bebas *anti-pattern*.

### 2. Buku Induk Dapodik, Profil 360° & Kurikulum / e-Rapor SMK (`students`, `academic`, `hr`)
- **Buku Induk Dapodik & Profil Siswa 360° (`/admin/student/:id`):** Normalisasi biodata Dapodik (`student_dapodik_profiles`, `student_registrations`, `student_periodic_records`, `student_welfare_programs`), relasi wali & deteksi saudara kandung (`guardians`, `student_guardians`), validator kelengkapan Dapodik, ekspor CSV, dan cetak A4 (`views/print/buku_induk.html`). Tampilan tab menerapkan *server-side RBAC projection*.
- **HR Staf & Cover Manager (`/admin/hr`, `/admin/staff/:id`):** Manajemen kepegawaian GTK, dokumen kepegawaian, master ruang & rumpun mapel, cuti/izin staf, serta deteksi slot jadwal bentrok dan penugasan guru pengganti sementara (*Cover Teacher*) di Portal Guru.
- **Standar Penilaian e-Rapor SMK, P5 Sub-Elemen & PKL/DUDI (`/admin/erapor`, `/api/guru/*`):**
  - Tujuan Pembelajaran (`learning_objectives`), Rencana Penilaian Formatif/Sumatif (`assessment_plans`, `student_tp_scores`), generator **Auto-Deskripsi capaian tertinggi & perlu penguatan ($\le 300$ karakter)**.
  - Penilaian PKL/DUDI dual-penilai (70% pembimbing industri + 30% pembimbing sekolah), P5 sub-elemen (`BB/MB/BSH/SB`), *Smart Excel Template Filler*, & *Leger Import/Export* (`excelize/v2`).
- **Local Operator Sync Agent (`cmd/erapor-agent`):** Binary CLI untuk laptop operator guna menyinkronkan nilai secara *Hybrid* ke **e-Rapor SMK** lokal (klien *Read-Only* PostgreSQL v3 port `58154` + ekspor Excel / auto-upload Web port `8154` via `/api/erapor-agent/bundle` & `/api/erapor-agent/ack`).
- **End-of-Year Rollover Wizard & Alumni Tracer Study (`/admin/rollover`, `/admin/alumni`):** *Preflight readiness check* (publikasi rapor & pratinjau *carry-forward* saldo tunggakan/tabungan), penguncian nilai tahun lama, pengarsipan jadwal/plotting, kloning idempoten `fee_tariffs`/`grading_schemes`/`homeroom_teachers`, konversi kelas XII $\rightarrow$ `alumni_profiles`, & analitik BMW *Tracer Study*.

### 3. Keuangan `BIGINT`, Payment Gateway Lokal, PPDB & Sarpras (`finance`, `admissions`)
- **Keuangan Sekolah (`BIGINT` Rupiah), COA & RAB Departemen (`/admin/finance`):** Tagihan SPP terstruktur, kasir & cicilan, kartu kontrol SPP, tabungan siswa, jurnal akuntansi *double-entry*, master **Bagan Akun (COA)**, dan **RAB Departemen**.
- **Integrasi Biaya Sarpras KIB (`/admin/sarpras`):** Katalog aset KIB A–E, label QR, peminjaman, tiket perawatan, dan sinkronisasi biaya perolehan/perbaikan aset secara atomik ke `finance_expenses` + jurnal akuntansi.
- **Payment Gateway Lokal (VA & QRIS):** Pembuatan order pembayaran (`payment_gateway_orders` + `payment_gateway_order_items`), simulator sandbox lokal, dan webhook *fail-closed* HMAC-SHA256 / Callback Token idempoten anti-*double-credit*.
- **PPDB Pipeline & Auto-Billing (`/ppdb`, `/admin/ppdb`):** Manajemen kuota jurusan/gelombang, unggah & verifikasi dokumen anti-IDOR via `StorageService`, tagihan otomatis biaya formulir/daftar ulang (`BIGINT`) lengkap dengan diskon saudara kandung, cetak *Offer Letter*, serta konversi atomik pendaftar ke Buku Induk Dapodik.

### 4. Pastoral 360° (Wellbeing BK, UKS, Kohort, SP & Tahfidz) (`pastoral`)
- **Wellbeing Manager BK 3-Tier (`/admin/wellbeing`):** Pembinaan berjenjang Tier 1–3 dengan enkripsi at-rest **AES-256-GCM** pada catatan Tier 3, *Case-Level ACL*, serta isolasi total dari akun non-BK (termasuk Superadmin IT & Bendahara).
- **Medical Centre UKS (`/admin/medical`):** Profil alergi/riwayat medis, log kunjungan UKS dengan notifikasi WhatsApp orang tua, serta surat dispensasi PJOK/bengkel.
- **Ekskul Berkuota, Kohort Khusus, SP & Tahfidz (`/admin/pastoral`, `/admin/tahfidz`):** Pendaftaran ekskul anti-*overbook*, register KIP/Beasiswa/LKS, sanksi SP1–SP3, dan mutabaah/setoran hafalan Tahfidz di Portal Guru & Siswa.

### 5. LMS, Tiga Portal Terpisah & NIBA Central BI (`portal`, `central`)
- **Portal Guru KBM (`/guru/*`):** Login NIP, ruang pertemuan materi/video, presensi PJJ, tugas, kuis/CBT, leger, e-Rapor TP, PKL, dan pengajuan cuti/cover.
- **Portal Siswa Mobile-First (`/student/login`, `/student/app`):** Login NIS+PIN & Reverse-OTP/Magic Link WhatsApp, Kartu QR dinamis, Presensi Gerbang & Sholat, Ruang Belajar LMS, English Daily Quest (+ AI Generator), Doa Harian (`equran.id`), Poin & Tagihan/Gateway, dan bel sekolah TTS.
- **Parent Portal Terpisah (`/parent/login`, `/parent/app`) & Broadcast (`/admin/portal`):** Autentikasi khusus Wali Murid anti-IDOR dengan pengalih multi-anak, pemantauan kehadiran/rapor/tagihan, checkout VA/QRIS, **Parents' Evening Booking** anti-*double-book*, dan **Broadcast Wizard** terfilter.
- **NIBA Central BI, Early Warning Radar & AI Q&A Analyst (`/admin/central`):** Pemeringkatan skor risiko siswa (`analytics_student_risk_snapshots`) lintas modul, dasbor eksekutif dengan *server-side RBAC projection*, serta AI Q&A Analyst berbasis view analitik terkurasi (*zero arbitrary SQL*) + audit `AI_QUERY`.

---

## Tech Stack

| Layer | Teknologi |
|-------|-----------|
| Backend | Go 1.25+ + Echo v4 |
| Database | Dual-Engine: SQLite (`modernc.org/sqlite`, WAL + FK ON) / MySQL 8+ (`go-sql-driver/mysql`) |
| Frontend | Go `html/template` (embedded `viewsFS`), Tailwind CSS (shadcn UI tokens & Dark Mode), Lucide Icons |
| Spreadsheet & PDF | `excelize/v2` (`.xlsx` e-Rapor, Leger, Sarpras, Keuangan) & `gofpdf` |
| QR Code & Storage | `go-qrcode`, penyimpanan lokal (`public/uploads`) & S3/Cloudflare R2 (`StorageService`) |
| Integrasi Eksternal | OneSender WhatsApp API, OpenAI-compatible REST API (`ai_settings`), `cmd/erapor-agent`, `face_service` |

---

## Struktur Proyek

```text
nibasuperapps/
├── main.go                         # Entry point, embedded viewsFS, App & scheduler startup
├── version.go                      # Sinkronisasi metadata versi paket main <-> internal/version
├── build.sh                        # Script build & packaging deployment VPS Linux + ldflags versi
├── config.yaml                     # Konfigurasi server, database, auth, & weather
├── cmd/
│   ├── erapor-agent/               # Binary sync operator lokal (RO PostgreSQL 58154 + Web 8154)
│   └── importer/                   # Utilitas CLI impor data awal
├── internal/
│   ├── config/                     # Loader YAML & env overrides
│   ├── database/                   # Migrator terversi (001 s.d. 005b Dual-Engine SQLite/MySQL)
│   ├── middleware/                 # AdminAuth, CSRF, SecurityHeaders, RequirePermission (RBAC)
│   ├── models/                     # Model domain & DTO SIAKAD/LMS/Sarpras
│   ├── modules/                    # Arsitektur modular v2/v3 (Handler -> Service -> Repository)
│   │   ├── academic/               # e-Rapor SMK, P5 Sub-Elemen, PKL V2, Rollover Wizard & Alumni
│   │   ├── admissions/             # PPDB Pipeline, Kuota, Dokumen, Offer Letter & Konversi Dapodik
│   │   ├── central/                # NIBA Central BI, Early Warning Radar & AI Q&A Analyst RBAC
│   │   ├── finance/                # COA, RAB Departemen, Sarpras Cost Link & Payment Gateway
│   │   ├── hr/                     # HR Staf/GTK, Cuti, Ruangan, Rumpun & Cover Manager
│   │   ├── iam/                    # Multi-user auth, Role/Permission Matrix & Unified Audit Logs
│   │   ├── pastoral/               # Wellbeing BK 3-Tier (AES-256-GCM), UKS, Ekskul, Kohort, SP, Tahfidz
│   │   ├── portal/                 # Parent Portal (/parent/*), Evening Booking & Broadcast Wizard
│   │   ├── shared/                 # Dialect SQLite/MySQL, Keyset Pagination, Response DTO & WithTx
│   │   └── students/               # Buku Induk Dapodik, Feeder Schools & Student Profile 360°
│   ├── handler/                    # HTTP handlers SIAKAD, LMS, Kiosk, WA, AI Settings, Point & Portal
│   ├── repository/                 # Inisialisasi koneksi DB & pemanggilan RunDefaultMigrations
│   ├── router/                     # Definisi route publik, admin RBAC, guru, siswa, ortu & agent
│   ├── service/                    # StorageService (Local/S3) & WhatsAppService (OneSender)
│   └── version/                    # Single source of truth versi aplikasi (`3.0.0`)
├── pkg/                            # Helper onesender, pdf, qrcode, utils
├── public/assets/                  # Banners SVG LMS, audio bel, pasfoto & uploads
├── views/                          # Template HTML embedded (admin/, teacher/, parent/, student/, print/)
├── tests/                          # Suite tes integrasi, keamanan RBAC, anti-IDOR, migrasi & e-Rapor
└── v2/                             # Dokumentasi arsitektur v2/v3 (AGENTS.md, KANBAN.md, CHANGELOG.md, DDL)
```

---

## Instalasi & Menjalankan

### Prasyarat
- **Go 1.25+**
- **Python 3.8+** (opsional, hanya jika menjalankan microservice `face_service`)

### 1. Menjalankan Lokal

```powershell
git clone https://github.com/apepsiii/nibasuperapps.git
cd nibasuperapps

# Build & jalankan server utama
go build -o nibasuperapps.exe .
.\nibasuperapps.exe
```

Server utama berjalan di `http://localhost:8080` secara default (migrasi `001`–`005b` otomatis dijalankan saat startup).

### 2. Build Deployment VPS & Sync Agent Operator

```bash
# Deployment Linux (menggunakan ./build.sh dari bash/WSL/Linux)
./build.sh
```

```powershell
# Kompilasi binary Local Operator Sync Agent (Windows laptop operator e-Rapor SMK)
go build -o erapor-agent.exe ./cmd/erapor-agent
```

---

## Konfigurasi (`config.yaml`)

Saat pertama kali dijalankan, `config.yaml` otomatis dibuat bila belum ada. Sesuaikan struktur berikut:

```yaml
server:
  host: "0.0.0.0"
  port: "8080"
  domain: ""

database:
  driver: "sqlite"        # "sqlite" atau "mysql"
  path: "./database.db"   # khusus sqlite

auth:
  admin_user: "admin"
  admin_password: "GantiDenganPasswordKuatAnda"   # disarankan hash bcrypt
  cookie_name: "session_token"
  secret_key: "ganti-secret-key-acak-anda"
```

> **Catatan Keamanan `v3.0.0`:** Sistem menolak login panel admin apabila `auth.admin_password` masih memakai nilai bawaan pabrik (`admin123` atau string placeholder default). Ubah password pada `config.yaml` atau gunakan akun pengguna multi-role dari Control Panel RBAC (`/admin/settings`).

Untuk **MySQL 8+**:

```yaml
database:
  driver: "mysql"
  host: "localhost"
  port: "3306"
  name: "nibasuperapps"
  user: "root"
  password: "yourpassword"
```

---

## Rute Portal & Endpoint Utama

- **Publik & Kiosk:** `/`, `/login`, `/ppdb`, `/scan`, `/scan-face`, `/scan-sholat`, `/health`, `/api/version`, `/404`, `/403`
- **Panel Manajemen Admin (RBAC Granular):** `/admin`, `/admin/central` (NIBA Central BI), `/admin/academics`, `/admin/erapor` & `/admin/rollover` (e-Rapor SMK, Rollover & Alumni), `/admin/hr` (HR & Cover Manager), `/admin/student/:id` (Profil 360° & Buku Induk), `/admin/wellbeing`, `/admin/medical`, `/admin/pastoral`, `/admin/tahfidz`, `/admin/finance` (Tagihan, Kasir, Tabungan, COA/RAB, Gateway), `/admin/ppdb`, `/admin/portal` (Konsultasi & Broadcast), `/admin/sarpras`, `/admin/settings`
- **Portal Guru KBM:** `/guru/login`, `/guru/dashboard`, `/guru/class/:id`, dan `/api/guru/*`
- **Portal Siswa:** `/student/login`, `/student/app`, dan `/api/student/*`
- **Parent Portal Terpisah:** `/parent/login`, `/parent/app`, dan `/api/parent/*`
- **Bridge e-Rapor Sync Agent:** `GET /api/erapor-agent/bundle`, `POST /api/erapor-agent/ack` (header `X-Agent-Token`)
- **Payment Gateway Webhook:** `POST /api/webhook/payment/:provider`

---

## Pengujian & Verifikasi

```powershell
go vet ./...
go build -o nul .
go test -count=1 ./...
```

---

## Dokumentasi Lanjutan & Lisensi

- Panduan arsitektur, skema DDL Dual-Engine, matriks keamanan UU PDP, papan progres, dan riwayat perubahan tersedia di direktori [`v2/`](./v2/README.md) ([KANBAN.md](./v2/KANBAN.md), [CHANGELOG.md](./v2/CHANGELOG.md)).
- Lisensi: **MIT License** — bebas digunakan dan dimodifikasi.
