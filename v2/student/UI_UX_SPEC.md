# Spesifikasi UI/UX — Portal Siswa & Alumni v3.1 (`views/student/`)

> **Acuan Desain Wajib:** [`../../AGENTS.md`](../../AGENTS.md) (Bagian 4 Pedoman Portal Siswa) & [`../../REDESIGN.md`](../../REDESIGN.md).  
> **Target File:** `views/student/app.html` dan `views/student/login.html`.

---

## 1. Standar Layout, Palet & Kontras

1. **Mobile-First & Desktop Centering:**
   - Seluruh tampilan berada di dalam `div.mobile-container > main#main-content`.
   - Perbarui `.mobile-container` di `views/student/app.html:81-91` dari `max-width: 414px` menjadi `max-width: 480px` agar sesuai pedoman `AGENTS.md` dan memberi ruang bernapas yang nyaman untuk tabel nilai/tagihan.
   - Pastikan **tidak pernah** ada penutup `</div>` berlebih yang memotong `main#main-content` atau menendang section view keluar dari `.mobile-container`.
2. **Palet Warna Electric Violet FinTech + Neutral Surface:**
   - **Hero Header & Kartu Gerbang:** `linear-gradient(135deg, #1A0B2E 0%, #2E1065 60%, #4C1D95 100%)` dengan teks kontras tinggi (`text-white`, `text-purple-200`, `text-purple-300`).
   - **Light Mode Surface:** Canvas luar lembut violet-slate, container `#FAFAFC`, kartu `#FFFFFF` dengan border `#E2E8F0` / `zinc-200`.
   - **Dark Mode Surface (`STD-013`):**
     - Aktifkan Tailwind `darkMode: 'class'` (atau atribut `[data-theme="dark"]` + class `.dark` di `<html>` agar selaras dengan panel admin dan `localStorage.getItem('theme')`).
     - Canvas luar: `dark:bg-[#09090b]`, container: `dark:bg-zinc-950`, kartu: `dark:bg-zinc-900 dark:border-zinc-800`, teks utama `dark:text-zinc-100`, teks sekunder `dark:text-zinc-400`.
     - **Pengecualian Tegas:** Kartu Hero Presensi dan Header Gradient **selalu mempertahankan** gradient gelap + `text-white` baik pada Light Mode maupun Dark Mode (`renderTodayAttendance(today)` dilarang mengubah warna jam menjadi gelap).

---

## 2. DOM IDs & Fungsi JS Kritis yang Wajib Tetap Utuh

Mengacu pada `AGENTS.md`, elemen berikut terhubung ke interceptor & skrip inti dan **dilarang dihapus atau diubah ID-nya**:
- **Presensi Gerbang Hero:** `#todayDateBadge`, `#todayInStatus`, `#todayInTime`, `#todayInLabel`, `#todayOutTime`, `#todayOutLabel`, `#holidayNoteHome`
- **Doa Harian:** `#doaModal` + `openDoaModal()`
- **Notifikasi & Poin:** `#notifDot`, `#infoNotifDot`, `#notifikasiList`, `#studentLmsNotifications`, `#poinBalance`, `#poinPancawaluya`, `#violationBadge`, `#poinViolation`, `#poinTahunAjaran`, `#poinHistoryList`
- **Container & Navigasi:** `.mobile-container`, `main#main-content`, fungsi `switchTab(tabName)` serta tombol `#nav-home`, `#nav-presensi`, `#nav-qr`, `#nav-english`, `#nav-profil` (jika slot nav ke-4 dialihkan atau diperluas, jaga kompabilitas panggilan JS/test terhadap `switchTab`).
- **Global CSRF Interceptor:** Skrip interceptor `window.fetch` di `<head>` (`views/student/app.html:41-68`) wajib tetap aktif di paling atas.

---

## 3. Arsitektur Informasi & Navigasi Baru

### Masalah Sebelumnya
Fitur inti SIAKAD (Rapor, Kartu Ujian, Keuangan/Tabungan, PKL) tersembunyi di modal kecil dalam tab **Profil**, sementara tombol *Semua Menu* hanya memunculkan `alert('Menu Lainnya: Fitur dalam pengembangan')`.

### Rancangan Navigasi v3.1 (5 Bottom Nav + Hub Layanan)
1. **Bottom Navigation Bar (`5 Slot`):**
   - `Beranda` (`#nav-home` $\rightarrow$ `#view-home`)
   - `Presensi` (`#nav-presensi` $\rightarrow$ `#view-presensi`) — Presensi bulanan, Izin/Sakit, Agenda Terpadu
   - `QR Saya` (`#nav-qr` $\rightarrow$ `#view-qr`) — Floating Center Action Button untuk Kartu QR & Kartu Medis Darurat cepat
   - `Akademik` / `Belajar` (`#nav-belajar` atau tetap pertahankan `#nav-english` + akses cepat dari Hub) — *Catatan kompatibilitas:* mempertahankan ID `#nav-english` di bottom nav atau menempatkan Hub **Belajar & Akademik** langsung di quick-grid Beranda paling atas + Bottom Sheet **Semua Layanan** (menggantikan `openAllMenuPopup()`). *Rekomendasi paling aman tanpa memutus kebiasaan pengguna:*
     - Bottom Nav: `Beranda` (`#nav-home`), `Presensi` (`#nav-presensi`), `QR` (`#nav-qr`), `Belajar` (atau `English`/`#nav-english`), `Profil` (`#nav-profil`), **ditambah** tombol grid **8 Menu Utama** di Beranda yang langsung membuka View Khusus (bukan modal sempit!).
2. **Grid Menu Utama di Beranda (8 Ikon Fungsional + Bottom Sheet "Semua Layanan"):**
   - **Belajar & Tugas** (`#view-belajar`)
   - **Rapor & Target Nilai** (`#view-akademik` — baru, menyatu atau bertab dengan `#view-belajar`)
   - **Keuangan & Bayar** (`#view-keuangan` — baru: Tagihan, Checkout VA/QRIS, Tabungan, Kwitansi)
   - **Poin & Prestasi** (`#view-poin` — dengan Dual-Point v2 + Ajukan Klaim)
   - **PKL & Jurnal** (`#view-pkl` — baru: PKL V2 + Jurnal Harian)
   - **Ekskul & Agenda** (`#view-ekskul` / terintegrasi Presensi & Layanan)
   - **Tahfidz & Doa** (`#view-tahfidz` + modal `#doaModal`)
   - **Semua Layanan (`openAllMenuPopup()` $\rightarrow$ Bottom Sheet Drawer):** Kartu Ujian, English Quest, Profil Medis/Dispensasi, Info Sekolah, Notifikasi.

---

## 4. Rancangan Layar Utama & Komponen Baru

### 4.1 Beranda (`#view-home`)
Urutan vertikal dari atas ke bawah:
1. **Header Profil Singkat & Lonceng Notifikasi** (termasuk badge unread gabungan Pengumuman + Broadcast + LMS). *Parent switcher legacy dihapus; bagi wali murid tersedia info mengarah ke `/parent/login`.*
2. **Hero Attendance Card (`-mt-7 relative z-20`)** — jam masuk/pulang gerbang + catatan hari libur.
3. **Banner Tagihan Mendesak (Kondisional):** Muncul hanya jika `unpaid_summary.unpaid_count > 0` — menampilkan total tunggakan Rupiah + tombol **"Bayar Online (VA/QRIS)"** menuju `#view-keuangan`.
4. **Ringkasan 3 Metrik Cepat:** Kehadiran Bulan Ini (%) · Poin Prestasi / Pelanggaran (`points_v2`) · Setoran Tahfidz / XP English.
5. **Quick Grid Layanan (8 Layanan + "Semua").**
6. **Widget Agenda Terdekat (`/api/student/agenda`):** Maksimal 3 item terdekat (Jadwal KBM / Ujian / Event Kalender).
7. **Pengumuman & Broadcast Terbaru** (dengan penanda status *Belum Dibaca* yang akurat).

### 4.2 Layanan Keuangan & Checkout Payment Gateway (`#view-keuangan`)
Memiliki 3 sub-tab bersih:
1. **Tagihan & Bayar Online:**
   - Checklist item tagihan yang ingin dibayar (`student_invoices` belum lunas), tampilkan rincian `gross_amount`, `discount_reason`/`discount_amount`, `paid_amount`, sisa tagihan.
   - **Drawer Checkout Gateway:** Pilih channel (`QRIS`, `VA BRI`, `VA BCA`, `VA Mandiri`, `E-Wallet`), lihat ringkasan nominal + `admin_fee` + `total_amount`, lalu tombol **"Buat Kode Pembayaran"**.
   - **Kartu Order Aktif:** Tampilkan `va_number` (dengan tombol *Salin*) / `payment_url` (QRIS), badge status (`pending` / `paid` / `expired`), hitung mundur `expires_at`, dan tombol *Muat Ulang Status*.
2. **Riwayat Order & Kwitansi:** Daftar `payment_gateway_orders` + daftar `payment_transactions` dengan tombol buka cetak kwitansi `/student/finance/receipt/:receipt_no`.
3. **Tabungan Siswa:** Saldo `student_savings_accounts` + 20 mutasi terakhir (`deposit`/`withdraw`).

### 4.3 Akademik, e-Rapor SMK V2 & PKL (`#view-belajar` & `#view-akademik`)
- **Sub-Tab Kursus LMS:** Tetap seperti sekarang (Materi, Tugas upload, Kuis timer, Diskusi Pertemuan).
- **Sub-Tab Rapor & Capaian TP (`/api/student/report-cards` + `/api/student/academic-highlights`):**
  - Filter Tahun Ajaran / Semester.
  - Kartu **Target Nilai vs Capaian (`student_grade_targets`)**: bar progres sederhana (`Baseline -> Saat Ini -> Target`).
  - Akordion per Mata Pelajaran: Nilai Akhir + Predikat + **Capaian Tertinggi (`highest_achievement_desc`)** & **Perlu Pendampingan (`lowest_achievement_desc`)** + daftar nilai per TP (`student_tp_scores`).
  - Kartu **P5 Sub-Elemen** dengan badge standar (`BB`, `MB`, `BSH`, `SB`).
  - Daftar **Sertifikat & Asesmen Eksternal** (UKK, BNSP, ANBK, TOEIC).
  - Tombol **Cetak Rapor Resmi** (`/student/report-card/print`) & cek status **Kartu Ujian** (`/api/student/exam-card/status`).
- **Sub-Tab / View PKL V2:**
  - Info Industri DUDI (`nama`, `kota`, `sektor`, `SK`), Instruktur DUDI + No. HP, Pembimbing Sekolah.
  - Breakdown Skor **DUDI (`dudi_score`)**, **Sekolah (`school_score`)**, **Nilai Akhir (`final_score`)**, serta badge Hadir/Sakit/Alpa selama PKL + `competency_desc`.
  - Form tambah & riwayat **Jurnal Harian PKL**.

### 4.4 Profil Dapodik 360°, Kartu Medis Aman & Pengaturan (`#view-profil`)
- **Kartu Identitas Dapodik (*Read-Only*):** Foto, Nama, NIS, **NISN**, Kelas & Jurusan, TTL, Alamat singkat, Daftar Wali terhubung, serta badge khusus bila terdaftar **KIP / PIP / KPS-PKH**.
- **Kartu Medis Darurat & Dispensasi Aktivitas:**
  - Golongan Darah + Rhesus, Alergi, Status Izin Obat UKS.
  - Badge **Dispensasi Aktif** (misal: *"Dispensasi PJOK s.d. 15 Des 2026"*). *(Tanpa catatan kunjungan UKS maupun catatan BK.)*
- **Aksi Akun:** Toggle **Dark Mode**, Ganti Foto Profil, Ganti PIN, Tautan ke Portal Orang Tua (`/parent/login`), dan Logout.

### 4.5 Mode Portal Alumni (`portal_mode === 'alumni'`)
Ketika siswa dengan `status = 'graduated'` / `'alumni'` berhasil login di `/student/login`:
- Bottom nav & tab siswa aktif (Presensi harian, Pengajuan Izin, LMS Tugas/Kuis, Klaim Poin) **disembunyikan**, diganti navigasi ringkas 3 menu:
  1. **Tracer Study (BMW):** Form status saat ini (`Bekerja`, `Kuliah`, `Wirausaha`, `Mencari Kerja`), Nama Perusahaan/Kampus, Jabatan/Prodi, Relevansi Jurusan SMK, No. HP aktif, dan Catatan (`GET/PUT /api/student/alumni-tracer`).
  2. **Arsip Dokumen:** Unduh/Cetak Rapor Semester Terbit + lihat daftar Sertifikat UKK/BNSP (`external_assessments`).
  3. **Riwayat Keuangan & Profil:** Cek kwitansi/tabungan/profil dasar + Ganti PIN + Logout.
