# Checklist Verifikasi & QA — Epic 8: Student Portal v3.1

> **Prinsip:** Tidak ada tiket yang boleh dipindahkan ke `Done` sebelum lolos **Static Check + Integration Tests dengan Sesi Cookie Nyata + Uji Privasi UU PDP + Browser UAT**.

---

## 1. Gerbang Kualitas Wajib (*Mandatory Build & Static Checks*)

Setiap selesai 1 fase (`Phase 0` – `Phase 3`), wajib menjalankan dan meluluskan:
```powershell
go vet ./...
go build -o nul .
go test ./tests/...
go test ./internal/database/... ./internal/modules/studentportal/...
```

---

## 2. Skenario Pengujian Otomatis (`tests/v3_student_portal_test.go`)

Berbeda dari test v1 yang menyuntik `c.Set("student_id", int(id))` secara manual, seluruh test baru pada `v3_student_portal_test.go` **wajib mengeksekusi login nyata (`POST /api/student/login`) atau `StudentAuth` middleware menggunakan cookie `student_session`** agar bug tipe `string` vs `int` mustahil terulang.

### Checklist Skenario Integration Test:
1. **Regresi 11 Endpoint SIAKAD via Real `student_session` Cookie (`STD-001`):**
   - `GET /api/student/invoices` $\rightarrow$ `200 OK`, hanya mengembalikan tagihan milik siswa tersebut.
   - `GET /student/finance/receipt/:receipt_no` $\rightarrow$ `200 OK` (milik sendiri) & `403`/`404` (milik siswa lain — anti-IDOR).
   - `GET /api/student/savings` $\rightarrow$ `200 OK`, saldo & mutasi sesuai siswa login.
   - `GET /api/student/report-cards` & `GET /student/report-card/print` $\rightarrow$ `200 OK` untuk rapor `published`.
   - `GET /api/student/exam-card/status` & `GET /student/exam-card/print` $\rightarrow$ `200 OK` / `403` sesuai kelayakan nyata siswa.
   - `GET /api/student/pkl` & `POST /api/student/pkl/journals` $\rightarrow$ mengembalikan kolom PKL V2 (`dudi_score`, `school_score`, `dudi_instructor_name`, `att_*_days`, `competency_desc`) dan sukses menyimpan jurnal.
   - `GET /api/student/finance/gateway/orders` & `POST /api/student/finance/gateway/orders` $\rightarrow$ sukses membuat order + menolak spoof `payer_id` siswa lain (`403 Forbidden`).

2. **Persistensi Pengumuman, Broadcast & Dual-Point Dashboard (`STD-002`):**
   - `GET /api/student/dashboard` mengembalikan `announcements` dengan `id > 0` dan `is_read == false`, plus pesan `broadcast_campaigns` (`target_group = 'students'`, `channel = 'portal'`).
   - `POST /api/student/announcement/:id/read` mengubah `is_read` menjadi `true` secara persisten pada pemanggilan `GET /api/student/dashboard` berikutnya.
   - `GET /api/student/dashboard` menyertakan `points_v2` konsisten dengan tabel `student_achievement_points` dan `student_violation_points`.

3. **Akademik V2, Ekskul Berkuota & Dual-Point V2 (`STD-007` – `STD-009`):**
   - `GET /api/student/academic-highlights` mengembalikan `highest_achievement_desc`, `student_tp_scores`, `student_grade_targets`, `p5_sub_elements`, dan `external_assessments`.
   - `GET /api/student/extracurriculars` menampilkan ekskul diikuti + rekap presensi ekskul; jika *self-enroll* aktif, uji **concurrent enrollment pada kuota sisa 1** memastikan maksimal 1 siswa masuk (anti-overbook).
   - `GET /api/student/points/v2` mengembalikan predikat dan breakdown kategori milik siswa login.

4. **Isolasi Privasi UU PDP (`STD-010` – `STD-011`) — CRITICAL SECURITY TEST:**
   - Seed kasus `wellbeing_cases` + `wellbeing_notes` (Tier 1 & Tier 3 terenkripsi) dan `uks_visit_logs` (keluhan/vital/diagnosa) dan `student_medical_profiles` + `student_activity_exemptions` untuk siswa X.
   - Panggil seluruh endpoint profil/medis/dashboard siswa X (`GET /api/student/dashboard`, `/api/student/profile`, `/api/student/medical-safety`, `/api/student/academic-highlights`).
   - **Assertion Wajib:** Body JSON dari seluruh endpoint tersebut **tidak boleh mengandung** string rahasia kasus wellbeing, catatan BK, keluhan/tindakan `uks_visit_logs`, maupun catatan sanksi internal. Hanya `blood_type`, `rhesus`, `allergies`, `medication_permission`, dan `active_exemptions` yang boleh muncul di `/api/student/medical-safety`.

5. **Mode Alumni & Akses Terbatas (`STD-012`):**
   - Siswa dengan status `graduated` dapat login via `POST /api/student/login` $\rightarrow$ `200 OK` (`portal_mode = "alumni"`).
   - Siswa `graduated` bisa memanggil `GET /api/student/alumni-tracer` & `PUT /api/student/alumni-tracer` dan tersimpan ke `alumni_profiles`.
   - Siswa `graduated` **ditolak (`403 Forbidden`)** saat memanggil endpoint aksi siswa aktif (`POST /api/student/leave-requests`, `POST /api/student/assignments/submit`, `POST /api/student/quizzes/submit`, `POST /api/student/pkl/journals`, `POST /api/student/claims`).
   - Siswa berstatus `inactive` / `mutasi` / `expelled` tetap **ditolak (`403 Forbidden`)** pada `POST /api/student/login`.

6. **Parity Dual-Engine (`MySQL` DDL Check):**
   - Pastikan `migration006StudentPortal()` memiliki `SQLite` & `MySQL` DDL valid, berjalan idempoten saat `RunMigrations` dipanggil berulang, dan tidak ada `CREATE TABLE ... AUTOINCREMENT` di luar package `database`.

---

## 3. Daftar Uji UAT Browser (Mobile & Desktop)

Lakukan uji visual + fungsional di browser nyata setelah build binary terbaru (`go run main.go`):

| No | Area Uji | Langkah Verifikasi | Kriteria Lulus |
| :-: | :--- | :--- | :--- |
| 1 | **Viewport & Layout** | Uji `/student/app` di `375x812` (Mobile) dan `1280x800` (Desktop) | Container `480px` rapi di tengah pada desktop, 0 horizontal scroll, bottom nav tetap menempel rapi. |
| 2 | **Hero Attendance Card** | Cek jam masuk/pulang gerbang di Light & Dark Mode | Teks jam tetap `text-white` kontras tinggi di atas gradient `#1A0B2E -> #4C1D95`. |
| 3 | **Dark Mode Toggle** | Aktifkan Dark Mode di Profil $\rightarrow$ reload halaman | Preferensi tersimpan di `localStorage`, seluruh kartu/modal/tabel terbaca jelas tanpa teks gelap di atas gelap. |
| 4 | **Checkout VA / QRIS** | Buka Keuangan $\rightarrow$ pilih tagihan $\rightarrow$ buat order VA/QRIS | Nomor VA / QRIS muncul, order masuk riwayat, tombol salin bekerja, 0 error CSRF. |
| 5 | **Notifikasi & Agenda** | Klik pengumuman lalu refresh browser; cek widget Agenda Beranda | Status baca pengumuman tetap bertahan setelah refresh; agenda KBM + kalender tampil rapi. |
| 6 | **Akademik V2 & PKL V2** | Buka tab Rapor/Akademik & tab PKL | Target nilai, TP tertinggi/terendah, P5 sub-elemen, UKK/sertifikat, & skor DUDI/Sekolah PKL tampil utuh. |
| 7 | **Mode Alumni** | Login memakai NIS alumni (`status = 'graduated'`) | Hanya menu Alumni Tracer, Arsip Rapor/Sertifikat & Profil yang tampil; isi & simpan Tracer Study berhasil. |
| 8 | **Console & Network** | Pantau DevTools sepanjang navigasi semua tab | **0 error JS console**, **0 HTTP `500`**, dan **0 request `/api/parent/*` gagal** di Portal Siswa. |
