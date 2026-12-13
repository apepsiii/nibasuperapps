# Audit Manajemen Filesystem (`nibasuperapps` v3)

Dokumen ini mencatat hasil audit pengelolaan filesystem pada basis kode `nibasuperapps`: upload media, penyajian file statis, penamaan & sanitasi path, backup/restore, penanganan error I/O, serta higiene artefak runtime di root repo.

- **Tanggal audit:** 2026-12-13
- **Branch:** `dev`
- **Cakupan:** seluruh operasi `os.*`, `filepath.*`, `FormFile`, `excelize.OpenReader`, `csv.NewReader`, `e.Static`, dan handler backup/restore di `internal/`, `pkg/`, `cmd/`, serta skrip deploy.
- **Metodologi:** pembacaan kode statis + penelusuran seluruh pemanggilan filesystem + probe runtime kecil untuk memverifikasi precedence mount static Echo. Test suite penuh belum dijalankan pada audit ini.

---

## 1. Ringkasan Eksekutif

Manajemen filesystem aplikasi ini **fungsional untuk happy path**, tetapi belum aman untuk data sensitif dan belum tahan terhadap kegagalan operasional. Tiga akar masalah utamanya:

1. **Semua file upload berada di dalam web root** (`public/uploads`, `public/assets/photos`, `public/assets/audio`) sehingga dapat diakses publik tanpa autentikasi.
2. **Backup/restore tidak simetris dan berbahaya**: backup hanya mencakup foto + audio, sedangkan restore mengganti database SQLite saat koneksi masih terbuka dan tanpa membersihkan `-wal`/`-shm`.
3. **Tidak ada satu lapisan storage yang konsisten**: tiga root path berbeda, sanitasi nama file tidak seragam, dan tidak ada garbage collection untuk file yatim.

### Rekap temuan

| Severity | Jumlah | ID |
| :--- | ---: | :--- |
| **Critical** | 4 | FS-01, FS-02, FS-03, FS-04 |
| **High** | 4 | FS-05, FS-06, FS-07, FS-08 |
| **Medium** | 7 | FS-09 … FS-15 |
| **Low** | 4 | FS-16 … FS-19 |

---

## 2. Peta Arsitektur Filesystem Saat Ini

```
cwd
├── database.db (+ -wal, -shm)          ← SQLite WAL, dipakai langsung dari sql.DB
├── config.yaml                         ← path media dikonfigurasi di sini
├── logs/
│   └── app.log                         ← append-only, tanpa rotasi
└── public/
    ├── assets/                         ← e.Static("/assets", "public/assets")
    │   ├── banners/                    ← aset statis repo
    │   ├── photos/                     ← config.paths.photo (dibuat lazy)
    │   ├── audio/                      ← config.paths.audio/upload (dibuat lazy)
    │   └── signage/                    ← config.paths.signage (tidak dipakai konsisten)
    └── uploads/                        ← e.Static("/assets/uploads", "public/uploads")
        └── lms/                        ← StorageService fallback lokal (hardcoded)
```

**Tiga sumber path yang tidak saling terhubung:**

| Sumber | Lokasi kode | Root path |
| :--- | :--- | :--- |
| Konfigurasi | `internal/config/config.go:145-157, 220-235` | `public/assets/{photo,audio,signage}` |
| `StorageService` | `internal/service/storage.go:122-124, 153` | `./public/uploads/lms` (hardcoded) |
| Announcement TTS | `internal/handler/announcement.go:122, 177` | `public/assets/audio` (hardcoded) |

**Verifikasi mount static:** probe Echo dengan dua mount (`/assets` lalu `/assets/uploads`) menunjukkan `/assets/uploads/lms/y.txt` tetap terlayani dari `public/uploads`. Jadi bukan bug fungsional, tetapi namespace URL-nya tumpang tindih dan urutan registrasi menjadi *fragile*.

---

## 3. Temuan Detail

### FS-01 — Critical — Restore database tidak aman dan berpotensi merusak data

**Lokasi:** `internal/handler/backup.go:226-244` (swap & rollback), `:246-283` (ekstraksi), `:183-207` (validasi zip)

**Bukti:**

```go
backupPath := dbPath + ".bak"
if _, err := os.Stat(dbPath); err == nil {
    os.Remove(backupPath)
    os.Rename(dbPath, backupPath)   // error tidak dicek
}
rollback := func() {
    if _, err := os.Stat(backupPath); err == nil {
        os.Remove(dbPath)           // bisa menghapus DB aktif
        os.Rename(backupPath, dbPath)
    }
}
```

**Dampak:**

- Database direstore **saat `sql.DB` masih terbuka**. Di Linux, aplikasi tetap menulis ke inode lama hingga restart; di Windows, rename/truncate gagal karena file terkunci.
- `database.db-wal` dan `database.db-shm` lama **tidak dihapus**. Saat restart, SQLite dapat melakukan recovery WAL lama ke database hasil restore → korupsi.
- Semua error `os.Rename` diabaikan; jalur rollback bisa menghapus `database.db` aktif ketika rename awal sebenarnya gagal.
- Tidak ada validasi isi: file `database.db` arbitrer langsung menimpa DB live. `sql.Open` bersifat lazy dan `RunMigrations` error-nya diabaikan, sehingga aplikasi bisa di-brick.
- Rollback hanya mengembalikan DB, bukan media yang sudah terlanjur ditimpa → restore parsial.

**Rekomendasi (urutan wajib):**

1. Tolak restore jika ada request aktif; masuk *maintenance mode*.
2. Tutup `sql.DB` (`db.Close()`), atau lakukan restore via proses terpisah + restart service.
3. `PRAGMA wal_checkpoint(TRUNCATE)` lalu hapus `database.db-wal` dan `database.db-shm` sebelum swap.
4. Validasi kandidat DB di path sementara: buka read-only, jalankan `PRAGMA integrity_check`, cek tabel wajib (`students`, `attendance_logs`, `schema_migrations`).
5. Swap dengan `os.Rename` + cek error; rollback yang memulihkan DB **dan** media.
6. Backup media yang akan ditimpa sebelum ekstraksi.

---

### FS-02 — Critical — Dokumen PII tersaji publik tanpa autentikasi

**Lokasi:** `internal/router/router.go:216` — `e.Static("/assets/uploads", "public/uploads")`

**Isi `public/uploads`:**

| Subdirektori | Sumber | Sensitivitas |
| :--- | :--- | :--- |
| `lms/ppdb/...` | `internal/modules/admissions/service.go:530-560` | KTP/KK/rapor calon siswa |
| `lms/hr/...` | `internal/modules/hr/handler.go:155-180` | Dokumen kepegawaian |
| `lms/disciplinary/...` | `internal/modules/pastoral/handler_affairs.go:260-290` | Bukti pelanggaran siswa |
| `lms/leaves/...` | `internal/handler/leave_request.go:150-190` | Surat sakit/izin siswa |
| `lms/materials/...`, `lms/submissions/...` | `internal/handler/lms_materials_assignments.go` | Tugas & materi |

**Dampak:** URL memang memuat timestamp (sulit ditebak), tetapi siapa pun yang memperoleh URL — dari log proxy, riwayat browser, pesan WhatsApp, atau referer — dapat mengunduh PII tanpa login. Tidak ada `Content-Disposition`, `Cache-Control`, atau masa berlaku.

**Rekomendasi:**

- Pindahkan upload ke luar web root (mis. `var/uploads`) atau gunakan R2 bucket **privat**.
- Sajikan lewat handler ber-auth (`/api/files/:id`) dengan pemeriksaan kepemilikan/RBAC + `Content-Disposition: attachment` + `Cache-Control: private, no-store`.
- Jangan pernah mengembalikan URL storage langsung ke klien untuk data sensitif.

---

### FS-03 — Critical — Backup dan restore tidak mencakup seluruh data filesystem

**Lokasi:** `internal/handler/backup.go:57-64` (backup), `:186-196` (restore)

**Bukti:** hanya dua direktori yang dibackup/direstore:

```go
{config.GetPhotoPath(), "uploads/photos"},
{config.GetAudioPath(), "uploads/audio"},
```

**Dampak:**

- `public/uploads` (LMS, PPDB, HR, izin, disciplinary) **tidak dibackup** dan **tidak direstore**.
- `public/assets/signage` tidak dibackup meskipun ada di konfigurasi.
- `filepath.Walk` error diabaikan (`backup.go:70-78`), sehingga backup bisa tidak lengkap tanpa peringatan.
- Zip ditulis langsung ke response setelah status 200 (`backup.go:44-52`); kegagalan di tengah jalan menghasilkan arsip terpotong yang tetap terlihat sukses oleh klien.
- Restore menimpa media tanpa backup media lama; kegagalan di tengah proses tidak dapat di-rollback penuh.

**Rekomendasi:**

- Sertakan seluruh root media (uploads, photos, audio, signage) dalam backup.
- Tulis arsip ke file sementara dulu, verifikasi selesai, baru stream ke response.
- Propagasikan error `Walk`/`addFileToZip`.
- Tambahkan `manifest.json` (versi skema, daftar file, SHA-256 tiap file).
- Uji restore end-to-end di CI dengan data contoh.

---

### FS-04 — Critical — Path traversal pada nama file bukti klaim poin

**Lokasi:** `internal/handler/student_portal.go:976-1001`

**Bukti:**

```go
var nis string
db.QueryRow("SELECT nis FROM students WHERE id = ?", studentID).Scan(&nis)
ext := utils.GetPhotoExtension(file.Filename)
filename := fmt.Sprintf("claim_%s_%d%s", nis, time.Now().UnixNano(), ext)
dstPath := filepath.Join(config.GetPhotoPath(), filename)
```

`nis` **tidak disanitasi**, sementara upload foto siswa memakai `utils.BuildPhotoFilename` yang sudah disanitasi. NIS dapat diisi bebas lewat form admin, CSV import, atau JSON import; nilai seperti `../../x` akan membuat `filepath.Join` menulis di luar direktori foto.

**Dampak:** penulisan file `.jpg`/`.png`/`.webp` ke lokasi arbitrer relatif terhadap cwd (mis. menimpa file di `public/` atau `logs/`). Membutuhkan NIS yang teracuni, tetapi NIS adalah input yang tidak divalidasi di banyak jalur.

**Rekomendasi:**

- Gunakan satu helper wajib, mis. `utils.SafeUploadFilename(prefix, nis, ext)`, untuk semua nama file turunan data pengguna.
- Terapkan juga pada jalur `evidence_base64` (baris ~998).
- Tambahkan test regresi dengan NIS `../../evil`.

---

### FS-05 — High — Import CSV/Excel tanpa batas ukuran dan rentan zip bomb

**Lokasi:**

| Handler | Baris | Masalah |
| :--- | :--- | :--- |
| `internal/handler/import.go` | `:29`, `:114` | `csv.ReadAll` tanpa batas |
| `internal/handler/import.go` | `:150-170` | `make([]byte, file.Size)` + `src.Read` parsial |
| `internal/handler/asset_excel.go` | `:510` | `excelize.OpenReader` tanpa batas |
| `internal/handler/siakad_finance_pro.go` | `:1507` | idem |
| `internal/handler/point_rules_management.go` | `:465`, `:613` | `csv.ReadAll` tanpa batas |
| `internal/modules/academic/erapor_excel.go` | `:100` | `excelize.OpenReader` tanpa batas |

**Dampak:** file besar atau XLSX berisi zip bomb dapat menghabiskan memori/disk proses. `ImportStudentsJSON` juga hanya membaca sebagian file (`src.Read` sekali) sehingga data bisa terpotong tanpa error.

**Rekomendasi:**

- Tambahkan `http.MaxBytesReader` global di middleware (mis. 64 MB untuk non-upload) dan limit khusus per endpoint import (10–20 MB).
- Bungkus `FormFile` dengan `io.LimitReader`.
- Batasi jumlah baris CSV (`csv.Reader` + counter) dan gunakan `io.ReadAll(io.LimitReader(...))`.
- Untuk XLSX, cek header zip dan batas `UncompressedSize64` sebelum parsing.

---

### FS-06 — High — `StorageService` tidak thread-safe dan inkonsisten antar operasi

**Lokasi:** `internal/service/storage.go:28-32, 100-102, 144-155`

**Bukti:** `UploadFile` memanggil `s.loadConfig()` setiap request; `loadConfig` menulis banyak field struct tanpa sinkronisasi. `DeleteFile` **tidak** memanggil `loadConfig`, sehingga memakai snapshot lama.

**Dampak:**

- Data race saat dua upload berjalan bersamaan.
- S3 client dibuat ulang setiap upload (overhead + koneksi baru).
- Jika kredensial R2 diubah via UI, upload memakai config baru tetapi delete memakai config lama → file tidak terhapus atau menunjuk bucket salah.

**Rekomendasi:**

- Jadikan `StorageService` singleton dengan `sync.RWMutex` (atau `atomic.Pointer[config]`).
- `DeleteFile` harus memakai snapshot config yang sama dengan `UploadFile`.
- Buat client S3 sekali per perubahan config, bukan per request.
- Kembalikan error yang bermakna dan jangan menelan error delete di handler.

---

### FS-07 — High — File yatim menumpuk; tidak ada kuota atau pembersihan

**Lokasi:**

- Foto lama tidak dihapus saat update: `internal/handler/student.go:126-160`.
- `DeleteStudent` tidak menghapus foto/facial evidence: `internal/handler/student.go` (fungsi `DeleteStudent`).
- Resubmit tugas menimpa `file_key` tanpa menghapus file lama: `internal/handler/lms_materials_assignments.go:790-820`.
- Cascade delete meeting/assignment tidak menghapus file `lms_materials`/`lms_submissions`.
- Upload sukses tetapi insert DB gagal meninggalkan file (mis. `lms_materials_assignments.go:55-110`).

**Dampak:** disk terus tumbuh; siswa dapat mengunggah ulang 50 MB berkali-kali tanpa batas. Tidak ada mekanisme untuk menghitung atau membersihkan orphan.

**Rekomendasi:**

- Hapus file lama secara transaksional best-effort saat record diganti/dihapus.
- Tambahkan sweeper berkala: bandingkan daftar file di storage dengan `file_key`/`photo` di DB, hapus yang tidak direferensikan setelah masa tenggang.
- Terapkan kuota per siswa (mis. total 200 MB) dan rate limit upload.

---

### FS-08 — High — Announcement TTS: path hardcoded dan nama file rawan tabrakan

**Lokasi:** `internal/handler/announcement.go:22-61, 102-134, 168-185`

**Bukti:** nama file diturunkan dari isi pesan:

```go
baseFileName := strings.ReplaceAll(strings.TrimSpace(strings.ToLower(safeMessage)), " ", "_")
...
speechFile, err := downloadTTSAudio(message, "id", "public/assets/audio", baseFileName)
```

**Dampak:**

- Dua pengumuman dengan teks sama berbagi satu MP3; menghapus salah satu menghapus file milik yang lain (`os.Remove` di baris 178).
- Path mengabaikan `config.GetAudioPath()`; deployment dengan path kustom akan menulis ke lokasi yang salah.
- Tidak ada batas ukuran unduhan TTS.

**Rekomendasi:**

- Gunakan `config.GetAudioPath()`.
- Nama file: `announcement_<id/timestamp>_<hash>.mp3` agar unik; jangan turunkan dari teks.
- Hapus file hanya jika tidak direferensikan record lain.
- Batasi ukuran respons TTS (`io.LimitReader`) dan validasi status konten.

---

### FS-09 — Medium — Tiga root path media tidak konsisten

**Lokasi:** `internal/config/config.go:145-157, 220-235`; `internal/service/storage.go:122-124`; `internal/handler/announcement.go:122, 177`

**Dampak:** dokumentasi, backup, static URL, dan perilaku upload tidak sinkron. `public/assets/photos`, `audio`, dan `signage` bahkan belum ada di repo; dibuat lazy. `setup.sh` membuat set direktori berbeda dari `build.sh` (tidak membuat `signage`/`uploads`).

**Rekomendasi:** satu konfigurasi `storage.root` + subpath tetap; startup wajib membuat semua direktori dengan permission eksplisit; URL publik dihitung dari satu fungsi.

---

### FS-10 — Medium — Content-Type dari client dipercaya pada upload HR & Pastoral

**Lokasi:** `internal/modules/hr/handler.go:155-180`; `internal/modules/pastoral/handler_affairs.go:260-290`

**Bukti:** `fh.Header.Get("Content-Type")` diteruskan langsung ke `StorageService.UploadFile`, tanpa sniffing. Ekstensi divalidasi, tetapi isi tidak.

**Dampak:** pada mode R2, file HTML yang dinamai `.pdf` dapat tersimpan dengan `Content-Type: text/html` dan disajikan di domain publik R2 (stored XSS pada origin storage). Pada mode lokal, MIME diabaikan sehingga risiko lebih rendah.

**Rekomendasi:** sniff 512 byte pertama seperti pola LMS/PPDB, petakan ekstensi → MIME server-side, dan tolak `text/html`/`image/svg+xml`.

---

### FS-11 — Medium — Penulisan file tidak atomik dan ada TOCTOU

**Lokasi:** `pkg/utils/file.go:51-65`; `internal/service/storage.go:126-140`; `internal/handler/audio.go:68-80`

**Dampak:**

- `os.Create` langsung ke path final; kegagalan `io.Copy` meninggalkan file parsial.
- Cek `Stat` lalu `Create` pada audio memiliki jendela race; dua upload dengan nama sama dapat saling menimpa.
- Tidak ada `fsync` sebelum respons sukses.

**Rekomendasi:** tulis ke `*.tmp` di direktori tujuan, `Sync`, lalu `Rename`; gunakan suffix acak (UUID) bukan hanya timestamp; bersihkan temp saat gagal.

---

### FS-12 — Medium — `DeleteFile` tanpa guard

**Lokasi:** `internal/service/storage.go:144-155`

**Dampak:**

- `fileKey == ""` akan memanggil `os.Remove("public/uploads/lms")`; jika direktori kosong, direktori ikut terhapus.
- `fileKey` dipercaya mentah dari DB; jika DB dapat dimanipulasi, key `../../...` dapat menghapus file di luar root.

**Rekomendasi:** tolak key kosong, validasi dengan `filepath.IsLocal`/`filepath.Rel`, dan pastikan path hasil join tetap di dalam root.

---

### FS-13 — Medium — Paket distribusi memuat `config.yaml` berisi secret

**Lokasi:** `build.sh` (blok `[3/6] Menyalin aset dan konfigurasi`)

**Dampak:** `config.yaml` lokal memuat `admin_password` plaintext dan `weather.openweather_api_key`; file ini disalin ke `dist/` lalu dikemas menjadi zip distribusi. Siapa pun yang memegang zip deployment mendapatkan kredensial tersebut.

**Rekomendasi:** jangan salin `config.yaml`; hanya `config.example.yaml`. Untuk deployment, gunakan environment variable/secret manager dan rotasi kredensial yang pernah ikut terpaket.

---

### FS-14 — Medium — Log tanpa rotasi

**Lokasi:** `internal/config/logging.go:18-38`

**Dampak:** `logs/app.log` dibuka `O_APPEND` dan tidak pernah dirotasi; pada server yang berjalan lama, disk dapat penuh dan menghentikan penulisan (serta berpotensi memengaruhi upload karena disk penuh).

**Rekomendasi:** gunakan rotasi ukuran (mis. `lumberjack`) atau rotasi eksternal (logrotate), plus health check disk.

---

### FS-15 — Medium — Artefak runtime bercampur dengan source di root

**Lokasi:** root repo

| Artefak | Ukuran | Status git |
| :--- | ---: | :--- |
| `dist/` | ±107 MB | ignored |
| `bell-apps` (binary) | ±40 MB | ignored |
| `database.db` + `-wal` + `-shm` | ±3,6 MB | ignored |
| `database-bac.db` | ±389 KB | ignored |
| `.kilo/`, `.idea/`, `context/`, `scratch/`, `test_data/` | — | ignored/context |

**Dampak:** tree git bersih, tetapi disk lokal cepat penuh; `database-bac.db` berpotensi memuat PII dan tidak punya masa retensi. Tidak ada dokumentasi mana artefak yang aman dihapus.

**Rekomendasi:** pisahkan direktori runtime (mis. `var/` atau `%LOCALAPPDATA%`), dokumentasikan pembersihan, dan jangan menyimpan salinan DB berisi PII tanpa enkripsi/retensi.

---

### FS-16 — Low — `GetConfigPath()` tidak konsisten dengan loader

**Lokasi:** `internal/config/config.go:369-371` vs `:80, 118`

`configPath = "config.yaml"` relatif terhadap cwd, sedangkan `GetConfigPath()` mengembalikan path di direktori executable. Jika dipakai, dua sumber kebenaran config dapat berbeda.

**Rekomendasi:** satu fungsi resolusi path dengan urutan eksplisit (env → flag → cwd → exe dir) dan gunakan di semua tempat.

---

### FS-17 — Low — Namespace static tumpang tindih

**Lokasi:** `internal/router/router.go:215-216`

`/assets` dan `/assets/uploads` terdaftar berurutan dan saat ini bekerja (mount terdalam menang), tetapi bergantung pada perilaku router. Menambah mount lain di masa depan dapat mengubah hasil.

**Rekomendasi:** gunakan prefix terpisah (mis. `/media/*` untuk upload) dan dokumentasikan.

---

### FS-18 — Low — Pengecekan zip-slip terlalu lebar

**Lokasi:** `internal/handler/backup.go:202-207`

`strings.HasPrefix(relToTarget, "..")` menolak nama file sah seperti `..foo.txt` di dalam direktori tujuan.

**Rekomendasi:** gunakan `relToTarget == ".." || strings.HasPrefix(relToTarget, ".."+string(filepath.Separator))`.

---

### FS-19 — Low — Folder media tidak dibuat saat startup

**Lokasi:** `main.go:2334-2367` (startup), `internal/config/config.go`

Folder `public/assets/photos`, `audio`, `signage`, dan `public/uploads` tidak dijamin ada saat aplikasi mulai; pembuatan bergantung pada `MkdirAll` di jalur upload. Jika `MkdirAll` gagal (permission), error sering diabaikan (mis. `internal/handler/audio.go:68`).

**Rekomendasi:** buat dan validasi seluruh direktori pada startup; gagal cepat dengan pesan yang jelas jika permission tidak memadai.

---

## 4. Matriks Endpoint Upload & Validasi

| Endpoint | Tujuan | Batas ukuran | Validasi isi | Sanitasi nama | Catatan |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `POST /admin/audio/upload` | Audio bel | 20 MB | sniff `audio/*` | `filepath.Base` | TOCTOU nama |
| `POST /admin/announcement/add` | TTS MP3 | — | — | turunan teks | path hardcoded, rawan tabrakan |
| `POST /admin/student/add`, `/student/update/:id` | Foto siswa | 5 MB (multipart) | ext + MIME | `BuildPhotoFilename` | base64 tanpa batas |
| `POST /api/student/photo` | Foto siswa | 5 MB (multipart) | ext + MIME | `BuildPhotoFilename` | base64 tanpa batas |
| `POST /api/student/claims` | Bukti klaim | — | ext + MIME (multipart saja) | **NIS mentah** | FS-04 |
| `POST /api/student/leave-requests` | Surat izin | 5 MB | ext + MIME | `sanitizeFilenameSegment` | key unik |
| `POST /api/guru/materials` | Materi LMS | 50 MB | ext + MIME | `sanitizeFilenameSegment` | file lama tidak dihapus saat diganti |
| `POST /api/student/assignments/submit` | Tugas | 50 MB | ext + MIME | `sanitizeFilenameSegment` | resubmit meninggalkan orphan |
| `POST /admin/ppdb/applicants/:id/documents` | Dokumen PPDB | 5 MB | ext + MIME | `sanitizeFileSegment` | publik via `/assets/uploads` |
| `POST /api/ppdb/documents` | Dokumen PPDB | 5 MB | ext + MIME | `sanitizeFileSegment` | publik via `/assets/uploads` |
| `POST /admin/hr/staff/:id/documents/upload` | Dokumen HR | 10 MB | **ext saja** | key timestamp | client Content-Type |
| `POST /admin/pastoral/disciplinary/upload` | Bukti sanksi | 10 MB | **ext saja** | key timestamp | client Content-Type |
| `POST /admin/asset/import-excel` | Import aset | — | format XLSX | — | tanpa batas |
| `POST /admin/finance/import-excel` | Import pembayaran | — | format XLSX | — | tanpa batas |
| `POST /admin/student/import`, `/import-json` | Import siswa | — | CSV/JSON | — | tanpa batas, `Read` parsial |
| `POST /api/guru/erapor/import/:assignment_id` | Leger e-Rapor | — | format XLSX | — | tanpa batas |

---

## 5. Hal yang Sudah Baik

- Sanitasi nama file konsisten di LMS (`internal/handler/lms_upload.go:74-101`), PPDB (`internal/modules/admissions/service.go:538-545`), dan lampiran izin.
- Validasi ukuran + ekstensi + sniffing MIME pada foto, audio, LMS, PPDB, dan lampiran izin.
- Zip-slip restore sudah dicek dengan `filepath.Rel` dan menghasilkan 400 (ada test `tests/p0_security_fixes_test.go`).
- Proteksi zip bomb restore: batas 500 MB per file dan 2 GB total.
- Temp file restore unik (`os.CreateTemp`) sehingga dua restore paralel tidak saling menimpa.
- Permission log sudah benar: direktori `0750`, file `0640`.
- `.gitignore` sudah mengecualikan uploads, database, config, log, dan data biometrik.

---

## 6. Rencana Remediasi Bertahap

### Tindak lanjut hasil audit ulang

- [x] **FS-01/FS-03** — Backup SQLite menggunakan snapshot dari koneksi aktif. Restore memvalidasi ZIP, integritas SQLite, dan checksum SHA-256 bila manifest tersedia. Endpoint mengembalikan HTTP 202 setelah menyimpan arsip tervalidasi. Pemulihan berjalan pada startup berikutnya, sebelum pool database dan scheduler dimulai. Backup lama tanpa manifest tetap dapat dipulihkan.
- [x] **FS-02** — Download lewat aplikasi memeriksa kepemilikan surat izin dan tugas, kelas untuk materi yang dipublikasikan, serta izin panel untuk dokumen sensitif. URL baru memakai endpoint aplikasi untuk storage lokal maupun R2. Saat startup, URL lama yang cocok dengan endpoint bucket atau domain R2 terkonfigurasi diperbarui ke endpoint aplikasi.
- [x] **FS-05** — Batas request berlaku sebelum parsing CSRF. Restore dibatasi hingga 501 MiB per request dan 500 MiB per ZIP. CSV impor dibatasi hingga 15 MiB dan 50.000 baris. XLSX aset, keuangan, dan e-Rapor dibatasi hingga 15 MiB terkompresi serta 128 MiB setelah ekstraksi.
- [x] **FS-07** — Foto lama dilepas setelah update berhasil. Unggahan LMS dibersihkan bila penyimpanan record gagal, dan resubmit membuang objek lama setelah transaksi berhasil.
- [x] **FS-08/FS-09/FS-16/FS-19** — URL foto, bel, dan pengumuman mengikuti direktori penyimpanan terkonfigurasi. Direktori bel yang berbeda ikut dibackup dan dibuat saat startup. Pembaca dan penulis konfigurasi menggunakan jalur resolusi yang sama.
- [x] **FS-14** — Rotasi log mempertahankan jalur penulisan atau membuka ulang log aktif saat operasi rotasi gagal.
- [ ] **FS-07/FS-15** — Sweeper terjadwal, kuota upload, dan pemindahan artefak runtime lama masih terbuka. Perubahan prefix di FS-17 tetap opsional.

#### Operasional restore dan penyimpanan

1. Unduh backup dari halaman **Pengaturan → Backup & Restore**, lalu simpan salinan arsip di luar direktori aplikasi. Untuk restore, unggah arsip pada halaman yang sama. Setelah muncul status **Pemulihan Dijadwalkan**, restart layanan dalam waktu pemeliharaan. Untuk SQLite, pastikan semua instance yang memakai file database tersebut berhenti sebelum satu instance menerapkan arsip.
2. Arsip yang dijadwalkan berada di sebelah database dengan suffix '.restore-pending.zip'. Apabila startup melaporkan kegagalan, periksa log sebelum mencoba lagi. Simpan arsip pending dan direktori '.niba-restore-*' yang tersisa jika rollback juga gagal. Jika proses terhenti paksa dan meninggalkan direktori '.restore-pending.zip.lock', periksa keadaan file database serta media sebelum melepas lock. Untuk membatalkan penjadwalan, pindahkan arsip pending ke lokasi aman saat layanan berhenti.
3. ZIP mencakup snapshot database dan media lokal. Gunakan backup R2 terpisah dengan periode retensi yang selaras dengan ZIP. Bucket dokumen harus privat. Nonaktifkan akses publik bawaan dan domain publik yang melayani berkas sensitif. Jika URL lama memakai domain lain, cocokkan referensinya dengan bucket yang benar sebelum memigrasi tautan.
4. Simpan database aktif, WAL, dan SHM sebagai satu kesatuan. Himpun arsip lama dan database salinan di luar root repo dengan akses terbatas. Hapus paket build di 'dist/' hanya setelah memastikan salinan deployment yang dibutuhkan tersedia. Log aktif memakai rotasi 10 MiB dengan maksimal lima cadangan.

### P0 — Wajib sebelum produksi

- [x] FS-01: rombak alur restore (lock anti-paralel, tutup DB, checkpoint + hapus `-wal`/`-shm`, validasi `integrity_check` & tabel wajib di file temp, cek semua error, rollback DB + media).
- [x] FS-02: ganti `e.Static("/assets/uploads", ...)` dengan handler ber-auth `ServeProtectedUpload` (`Cache-Control: private, no-store`, `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`; admin-only untuk `hr`/`ppdb`/`disciplinary`). *(Opsional tahap lanjut: pindahkan fisik ke luar web root `var/uploads`.)*
- [x] FS-03: backup/restore mencakup seluruh media (`photos`, `audio`, `signage`, `public/uploads`); tulis arsip ke temp; propagasikan error; tambahkan `manifest.json` dengan SHA-256.
- [x] FS-04: sanitasi NIS/nama file pada bukti klaim (`utils.SafeUploadFilename`); test regresi path traversal.

### P1 — Sprint berikutnya

- [x] FS-05: `BodyLimitWithConfig` global (64 MB, skip restore) + limit 15 MB & batas baris CSV (50.000) di `import.go` + fix partial `src.Read` pada JSON import. *(Catatan: XLSX zip-bomb pre-check pada `excelize` dapat ditambahkan di tahap lanjutan.)*
- [x] FS-06: `StorageService` thread-safe (`sync.RWMutex`), client S3 di-cache per fingerprint config, `DeleteFile` memakai snapshot config yang sama.
- [x] FS-07: hapus foto siswa lama saat update/delete di `student.go` & cleanup MP3 jika insert announcement gagal. *(Catatan: sweeper orphan periodik, resubmit LMS, dan kuota per siswa dapat ditambahkan di tahap lanjutan.)*
- [x] FS-08: nama file announcement unik berbasis `UnixNano` + hash SHA-256; gunakan `config.GetAudioPath()`; limit download TTS 10 MB; tulis atomik; hapus file hanya jika tidak direferensikan record lain.
- [x] FS-09: pembuatan & validasi seluruh direktori media (`photos`, `audio`, `signage`, `public/uploads/lms`) saat startup di `main.go` (termasuk FS-19).
- [x] FS-13: hentikan penyalinan `config.yaml` ke paket distribusi di `build.sh`. *(Ingat: rotasi kredensial yang pernah ikut terpaket di zip distribusi lama.)*

### P2 — Hardening & operasional

- [x] FS-10: sniff MIME 512 byte & tolak `text/html`/`image/svg+xml` di HR/Pastoral melalui `utils.ValidateDocumentFile`.
- [x] FS-11: tulis atomik (`CreateTemp` → `Sync` → `Rename`) di `pkg/utils/file.go` (`SaveUploadedFile`, `SaveBase64Image`), `internal/service/storage.go`, dan `internal/handler/audio.go` (suffix `UnixNano` hilangkan TOCTOU).
- [x] FS-12: guard `DeleteFile` (tolak key kosong & path traversal via `resolveLocalStoragePath`).
- [x] FS-14: rotasi log ukuran di `internal/config/logging.go` (`rotatingLogWriter`: 10 MB × 5 backup).
- [ ] FS-15: pisahkan artefak runtime (`dist/`, `bell-apps`, `database-bac.db`); dokumentasikan retensi.
- [x] FS-16: selaraskan `GetConfigPath()` dengan urutan `CONFIG_PATH` → `configPath` → exe dir.
- [ ] FS-17: ubah prefix static upload ke `/media/*` (opsional, karena `/assets/uploads/*` kini sudah ditangani route handler ber-auth).
- [x] FS-18: perketat cek zip-slip di `internal/handler/backup.go` agar nama sah seperti `..foo.txt` tidak tertolak.
- [x] FS-19: buat & validasi seluruh direktori media saat startup di `main.go`.

---

## 7. Usulan Target Desain (v3)

```
var/                                   ← di luar web root
├── db/
│   └── database.db
├── uploads/
│   ├── lms/
│   ├── ppdb/
│   ├── hr/
│   ├── pastoral/
│   └── leaves/
├── media/
│   ├── photos/
│   ├── audio/
│   └── signage/
└── logs/
```

- Satu `StorageService` dengan antarmuka `Put/Get/Delete/Stat` dan implementasi `local`/`r2`.
- Semua key divalidasi (`filepath.IsLocal`) dan disimpan di DB; URL publik tidak pernah menyimpan path fisik.
- File sensitif disajikan lewat `GET /api/files/:id` dengan RBAC + `Content-Disposition`.
- Backup = snapshot DB (setelah checkpoint) + seluruh `var/uploads` + `var/media` + manifest SHA-256.
- Restore dijalankan oleh proses maintenance, bukan dari dalam request handler yang sedang memegang koneksi DB.

---

## 8. Lampiran — Perintah Verifikasi Cepat

```bash
# Cek file upload yang dapat diakses publik (ganti base URL)
curl -I http://localhost:8080/assets/uploads/lms/ppdb/<id>/<file>

# Cek WAL/SHM sebelum & sesudah restore
ls -la database.db*

# Cek integritas SQLite
sqlite3 database.db "PRAGMA integrity_check;"

# Cari operasi filesystem yang belum memakai helper tersanitasi
rg -n "os\.(Create|OpenFile|Remove|Rename)|filepath\.Join" internal pkg
```

> Catatan: `rg`/`grep` pada lingkungan audit ini tidak berfungsi; pencarian dilakukan via PowerShell `Select-String`. Perintah di atas berlaku di lingkungan pengembang normal.
