# Epic 8: Student Portal v3.1 (`v3.1.0`) — Dokumentasi Audit, Perencanaan & Desain Teknis

> **Lingkup:** Modernisasi & Sinkronisasi Penuh **Portal Siswa & Alumni** (`views/student/app.html`, `views/student/login.html`, `/api/student/*`) agar selaras dengan seluruh kapabilitas backend **SMK NIBA Super Apps v2/v3** (`v3.0.1`+).  
> **Target Rilis SemVer:** `v3.0.2` *(opsional patch Phase 0)* $\rightarrow$ **`v3.1.0`** *(Minor release backward-compatible penuh)*.  
> **Dokumen Induk Wajib:** [`../AGENTS.md`](../AGENTS.md), [`../../AGENTS.md`](../../AGENTS.md), [`../../REDESIGN.md`](../../REDESIGN.md), [`../RBAC_AND_PRIVACY_DESIGN.md`](../RBAC_AND_PRIVACY_DESIGN.md), [`../DB_ANTI_PATTERN_AUDIT.md`](../DB_ANTI_PATTERN_AUDIT.md).

---

## 🎯 Mengapa Perlu Pembaruan Portal Siswa di Versi 3?

Selama **Epic 1 s.d. Epic 7** (`v2.2.0` $\rightarrow$ `v3.0.1`), sistem backend **SMK NIBA Super Apps** berkembang pesat menjadi **360° School MIS** (Buku Induk Dapodik, Dual-Point v2, UKS & Dispensasi Medis, Ekskul Berkuota, Tahfidz, Payment Gateway VA/QRIS, Portal Orang Tua terpisah, Broadcast Portal, e-Rapor SMK + TP/P5 Sub-Elemen/Target Nilai/Asesmen Eksternal, PKL V2, dan Rollover + Alumni Tracer Study).

Namun hasil audit menunjukkan bahwa **Portal Siswa saat ini masih mewarisi arsitektur v1**, sehingga:
1. **Ada bug koneksi kritis:** Middleware `StudentAuth` menyimpan `student_id` sebagai `string`, sedangkan **11 handler SIAKAD & Alumni** membaca `c.Get("student_id").(int)` $\rightarrow$ fitur Rapor, Tagihan, Tabungan, PKL, Kartu Ujian, dan Alumni Tracer gagal pada sesi cookie siswa nyata.
2. **Fitur v2/v3 di backend belum terhubung ke UI siswa:** Payment Gateway (`VA`/`QRIS`), Agenda Terpadu (`/api/student/agenda`), Alumni Tracer Study (`/api/student/alumni-tracer`), Broadcast Portal untuk siswa, PKL V2 (skor DUDI/Sekolah), P5 Sub-Elemen, Target Nilai, Ekskul Berkuota, serta Profil Dapodik & Dispensasi PJOK/Bengkel belum tampil di UI siswa.
3. **Navigasi & UX masih terbatas:** Layanan SIAKAD penting tersembunyi di popup modal tab Profil, masih terdapat tombol placeholder `openAllMenuPopup()`, status baca pengumuman hanya simulasi *no-op*, parent switcher legacy tidak sinkron dengan `/parent/app`, serta belum mendukung Dark Mode.

---

## 📚 Daftar Dokumen dalam Folder `v2/student/`

| No | Dokumen | Tujuan & Isi Utama |
| :-: | :--- | :--- |
| 1 | [AUDIT_FINDINGS.md](./AUDIT_FINDINGS.md) | Hasil audit teknis menyeluruh: **6 bug kritis koneksi**, pemetaan seluruh **41 rute `/api/student/*`** di `router.go` vs UI `app.html`, gap modul v2/v3, serta temuan UI/UX & SQL anti-pattern. |
| 2 | [PLANNING.md](./PLANNING.md) | Peta kerja **Epic 8 (`STD-001` s.d. `STD-014`)** dalam 4 fase (`Phase 0` $\rightarrow$ `Phase 3`), prioritas, ketergantungan, *Definition of Done*, & strategi rilis SemVer. |
| 3 | [TECHNICAL_DESIGN.md](./TECHNICAL_DESIGN.md) | Arsitektur backend modular (`internal/modules/studentportal/`), perbaikan `StudentAuth`, kontrak JSON API baru/diperbarui, query SQL Dual-Engine SARGable, & batas privasi UU PDP (*Zero Wellbeing/UKS Leak*). |
| 4 | [UI_UX_SPEC.md](./UI_UX_SPEC.md) | Desain arsitektur informasi Mobile-First (`480px`, palet *Electric Violet* + Dark Mode), daftar **DOM ID wajib dijaga**, layar *Payment Checkout*, *Akademik & Rapor SMK*, *Profil 360°*, serta *Mode Alumni Terbatas*. |
| 5 | [QA_CHECKLIST.md](./QA_CHECKLIST.md) | Skenario test otomatis `tests/v3_student_portal_test.go` menggunakan cookie `student_session` nyata, uji isolasi privasi UU PDP, uji akses alumni, dan daftar UAT Browser Mobile + Dark Mode. |

---

## 🧭 Alur Kerja Eksekusi Singkat

Saat mulai mengerjakan **Epic 8**, pengembang / AI agent mengikuti alur kerja pada [`../AGENTS.md`](../AGENTS.md):
1. Baca [AUDIT_FINDINGS.md](./AUDIT_FINDINGS.md) dan [TECHNICAL_DESIGN.md](./TECHNICAL_DESIGN.md) untuk kontrak API & larangan privasi.
2. Ambil maksimal **2 tiket `In Progress`** secara paralel dari [PLANNING.md](./PLANNING.md) (dimulai wajib dari **Phase 0: `STD-001` s.d. `STD-003`**).
3. Kerjakan dengan urutan: **Perbaikan Auth/Helper $\rightarrow$ Repository/Service Dual-Engine $\rightarrow$ Handler/Route $\rightarrow$ UI/JS (`app.html`/`login.html`) $\rightarrow$ Tests**.
4. Validasi setiap fase memakai daftar pada [QA_CHECKLIST.md](./QA_CHECKLIST.md) (`go vet ./...`, `go build -o nul .`, `go test ./tests/...`, dan Browser UAT).
