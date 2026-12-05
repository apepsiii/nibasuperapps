# Arsitektur Standar e-Rapor SMK & Sinkronisasi Dua Arah (`nibasuperapps` v2)

Dokumen ini merancang keselarasan modul rapor `nibasuperapps` dengan standar resmi **e-Rapor SMK Kurikulum Merdeka (v7/v8 Kemendikdasmen)** agar `nibasuperapps` berfungsi sebagai **Feeder Buku Nilai Harian & Rapor** yang dapat di-upload dan disinkronkan dua arah dengan aplikasi e-Rapor SMK resmi sekolah.

---

## 1. Mengapa Strategi Ini Tepat (dan Realitas Teknis e-Rapor SMK)

1. **Masalah yang Diselesaikan:** Guru sehari-hari mengajar, memberi tugas/kuis LMS, dan menilai praktik serta PKL di `nibasuperapps`. Tanpa standar e-Rapor SMK, di akhir semester guru harus menyalin nilai dan mengetik ulang deskripsi capaian ke aplikasi e-Rapor SMK satu per satu.
2. **Kendala Teknis Aplikasi e-Rapor SMK Resmi:**
   - **Format Import Excel Terkunci Token:** Template Excel import e-Rapor SMK tidak bisa dibuat sembarangan dari nol; file `.xlsx` harus diunduh per mata pelajaran/kelas dari aplikasi e-Rapor karena menyimpan **token / ID pembelajaran tersembunyi** dan mengunci validasi ke **NISN**.
   - **Perbedaan Database:** e-Rapor SMK resmi berbasis PHP/Laravel + **PostgreSQL** dengan skema yang dapat berubah setiap rilis patch versi (v7 $\rightarrow$ v8 $\rightarrow$ dst.), serta menarik referensi rombel/siswa/mapel langsung dari **Dapodik**.

---

## 2. Penyelarasan Struktur Penilaian `nibasuperapps` dengan e-Rapor SMK

Saat ini (`siakad_phase2.go`), tabel `subject_grades` baru menyimpan 4 angka datar (`lms_score`, `practice_score`, `sts_score`, `sas_score`) dan 1 kolom `competency_desc`. Di v2, skema diselaraskan ke model **Kurikulum Merdeka e-Rapor SMK** (`DB_SCHEMA_V2.md` Domain C):

1. **Tujuan Pembelajaran (`learning_objectives`):**
   - Berelasi ke `subject_id`, `grade_level` (`X/XI/XII`), `phase` (`E/F`), dan `element_name` (Elemen CP).
2. **Perencanaan Asesmen (`assessment_plans` & `assessment_plan_tps`):**
   - Mengelompokkan asesmen ke `formatif`, `sumatif_lingkup_materi`, dan `sumatif_akhir_semester` (yang bisa ditarik otomatis dari nilai tugas/kuis LMS `lms_assignments`), terhubung ke TP terkait.
3. **Nilai per TP & Auto-Deskripsi 2 Sisi (`student_tp_scores` & `subject_grades`):**
   - Menghasilkan nilai akhir skala `0..100` sekaligus menyusun otomatis **dua narasi standar e-Rapor Kurikulum Merdeka**:
     - `highest_achievement_desc`: *"Menunjukkan penguasaan yang baik dalam [TP skor tertinggi]..."* ($\le$ 300 karakter).
     - `lowest_achievement_desc`: *"Perlu bimbingan lebih lanjut dalam [TP skor terendah]..."* ($\le$ 300 karakter).
4. **Penyelarasan P5 & Mapel PKL:**
   - **P5:** Penilaian berbasis Dimensi $\rightarrow$ Elemen $\rightarrow$ Sub-elemen (`BB` / `MB` / `BSH` / `SB`) + *auto-generated description*.
   - **PKL (Mapel Tersendiri di Kurikulum Merdeka SMK):** Dilengkapi nomor SK penugasan, data DUDI & instruktur, nilai berbasis elemen kompetensi PKL, serta pilihan penandatangan rapor PKL (Kepala Sekolah / Instruktur DUDI).

---

## 3. Arsitektur Sinkronisasi Dua Arah (2 Jalur)

```mermaid
flowchart LR
    NIBA["nibasuperapps v2<br/>(LMS + TP + Formatif/Sumatif + PKL)"]
    TPL["Template Kosong e-Rapor SMK<br/>(Upload Guru, Berisi Token & NISN)"]
    INJ["Smart Excel Template Filler<br/>(excelize di Go)"]
    ERAPOR["e-Rapor SMK Resmi<br/>(Server Lokal / VPS)"]
    LEGER["Export Leger / Nilai Akhir<br/>e-Rapor SMK (.xlsx)"]

    NIBA --> INJ
    TPL --> INJ
    INJ -->|"File .xlsx Terisi Nilai & Deskripsi<br/>(Token & Struktur Utuh)"| ERAPOR
    ERAPOR -->|"Impor Balik Nilai Final Resmi"| LEGER
    LEGER -->|"Sync Status = 'synced'"| NIBA
```

### Jalur 1 — Wajib & Paling Aman: *Smart Excel Template Filler* + *Leger Sync* (100% Anti-Rusak Saat Update Versi e-Rapor)
1. **Arah Kirim (`nibasuperapps` $\rightarrow$ e-Rapor SMK):**
   - Guru mengunduh file format import `.xlsx` kosong dari menu *Download Format Import* di e-Rapor SMK (yang sudah memuat *token* resmi dan daftar siswa dari Dapodik).
   - Guru mengunggah template kosong tersebut ke menu **Ekspor e-Rapor SMK** di Portal Guru `nibasuperapps`.
   - Backend Go (memanfaatkan library `excelize/v2` yang sudah ada di `go.mod`) membaca baris **NISN**, membaca kolom TP / Sumatif / Nilai Akhir / Deskripsi Tertinggi & Terendah, **mengisi angkanya & deskripsinya secara otomatis tanpa mengubah posisi kolom atau token**, lalu mengunduhkan file `.xlsx` yang siap langsung di-import ke e-Rapor SMK!
   - *(Token & mapping pembelajaran juga disimpan ke `erapor_sync_mappings` untuk jejak sinkronisasi).*
2. **Arah Tarik (`e-Rapor SMK` $\rightarrow$ `nibasuperapps`):**
   - Setelah wali kelas memfinalisasi & mencetak rapor resmi di e-Rapor SMK (jika ada penyesuaian terakhir di e-Rapor), operator/wali kelas mengunggah file **Export Leger / Nilai Akhir e-Rapor SMK** ke `nibasuperapps`.
   - Sistem mencocokkan **NISN** + **Kode/Nama Mapel**, memperbarui nilai final resmi di `subject_grades`, menandai `erapor_sync_status = 'synced'`, dan mencatat log ke `erapor_sync_logs`. Hasilnya: angka rapor di **Portal Siswa/Orang Tua** dan **Buku Induk Digital** `nibasuperapps` 100% identik dengan rapor cetak resmi pemerintah.

### Jalur 2 — Opsi Tambahan (*Optional Power Feature*): *Direct PostgreSQL Bridge*
- Jika server e-Rapor SMK sekolah berada di jaringan/VPS yang sama dan mengizinkan koneksi *read/write* terbatas ke database PostgreSQL e-Rapor:
  - `nibasuperapps` menyediakan konektor opsional menggunakan `erapor_sync_mappings` (`erapor_uuid` untuk siswa, pembelajaran, dan TP) untuk menyinkronkan nilai langsung tanpa unggah Excel.
  - **Catatan Operasional:** Jalur 1 tetap menjadi jalur utama yang paling direkomendasikan karena tidak rentan pecah ketika Direktorat SMK merilis pembaruan patch struktur tabel e-Rapor.

---

## 4. Arsitektur "Guru Input 1x, Operator Tinggal Klik Sinkron" (Laptop Lokal Port `8154` & `58154`)

Pada kenyataan operasional SMK, **e-Rapor SMK berjalan di laptop lokal operator Dapodik (Windows)** pada port web **`8154`** dan PostgreSQL **`58154`**, sedangkan `nibasuperapps` berjalan di server/VPS sekolah.

Karena server VPS tidak dapat (dan tidak aman) menembus `localhost:58154` laptop operator, pola koneksinya dibalik menggunakan **Local Operator Sync Agent** (1 file binary `.exe` Go ringan yang dijalankan Operator di laptop yang sama dengan e-Rapor SMK):

```mermaid
flowchart LR
    GURU["Guru (Input 1x di nibasuperapps)"] --> API["nibasuperapps Server API<br/>(/api/v2/erapor/sync-bundle)"]
    API -->|"HTTPS Pull (API Token)"| AGENT["NIBA e-Rapor Sync Agent (.exe)<br/>di Laptop Operator"]
    AGENT -->|"1. Read-Only Mapping (NISN/Rombel/Leger)<br/>localhost:58154"| PG["PostgreSQL e-Rapor SMK<br/>(Port 58154)"]
    AGENT -->|"2. Auto Download Template -> Fill via excelize<br/>-> POST Upload Import Resmi (localhost:8154)"| WEB["Aplikasi Web e-Rapor SMK<br/>(Port 8154)"]
```

### Perbandingan 2 Teknik Eksekusi di Laptop Operator

| Aspek | Teknik A: **Hybrid (Read-Only DB `58154` + Auto-Import Web `8154`)** ⭐ *Rekomendasi* | Teknik B: **Direct Read/Write PostgreSQL (`58154`)** |
| :--- | :--- | :--- |
| **Cara Kerja** | Agent membaca daftar mapel/NISN secara *read-only* dari `58154`, lalu otomatis login ke web e-Rapor (`localhost:8154`), unduh template Excel bertoken, isi otomatis pakai `excelize`, dan upload balik lewat endpoint import resmi Laravel `8154`. | Agent menulis `INSERT/UPSERT` nilai & deskripsi langsung ke tabel internal PostgreSQL `58154`. |
| **Beban Guru** | **Input 1x saja di `nibasuperapps`!** Guru tidak perlu buka e-Rapor atau urus file Excel. | **Input 1x saja di `nibasuperapps`!** |
| **Beban Operator** | Jalankan `.exe` $\rightarrow$ klik **"Sinkron Semua Kelas/Mapel"** $\rightarrow$ cek & kirim Dapodik di `8154`. | Jalankan `.exe` $\rightarrow$ klik **"Sinkron DB"** $\rightarrow$ cek & kirim Dapodik di `8154`. |
| **Keamanan Data e-Rapor** | **Sangat Aman.** Melewati validasi resmi controller e-Rapor `8154` (token, pembulatan, relasi internal, & status terjamin valid). | **Berisiko Sedang-Tinggi.** Jika ada trigger/kolom Laravel yang terlewat atau skema berubah antar-patch, data e-Rapor bisa korup. |
| **Ketahanan Patch e-Rapor** | Tahan terhadap perubahan struktur internal tabel karena bertumpu pada format import resmi. | Rentan pecah jika patch e-Rapor (misal v7 $\rightarrow$ v8) mengubah nama tabel/kolom nilai. |
| **Safeguard Wajib** | Simpan log sukses/gagal per mapel, lalu baca balik hasil final dari DB `58154` (read-only) untuk sync status ke `nibasuperapps`. | Wajib **auto `pg_dump` backup** sebelum transaksi tulis + cek *schema fingerprint* versi e-Rapor sebelum eksekusi. |

**Kesimpulan Teknis:** Pola **"Guru input sekali di `nibasuperapps`, Operator klik sinkron di laptop lokal"** sangat **bisa dan realistis** diwujudkan di Go. Teknik terbaiknya adalah **Operator Sync Agent (`.exe` Go)** dengan **Teknik A (Hybrid: `58154` Read-Only + `8154` Auto-Import)**—guru tetap bebas dari kerja dua kali, operator tidak perlu upload Excel satu per satu, dan database e-Rapor SMK terlindungi oleh validasi resmi aplikasinya sendiri.
