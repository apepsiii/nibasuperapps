# Simulasi Alur Data Lintas Modul 360° (`nibasuperapps` v2)

Dokumen ini memodelkan **bagaimana data bergerak otomatis antar-modul** dalam arsitektur School MIS 360° (mengikuti pola **Single Centralized Database** ala iSAMS), sekaligus membandingkannya dengan kondisi `nibasuperapps` saat ini agar jelas *titik sambung* (*integration hooks*) mana yang perlu dibangun pada perombakan v2.

---

## Ringkasan 4 Skenario Alur Data Utama

1. **Alur A (Student Lifecycle):** PPDB (*Admissions*) $\rightarrow$ Tagihan Uang Pangkal/SPP (*Fee Billing*) $\rightarrow$ Kelas & LMS (*Academic*) $\rightarrow$ Profil Siswa 360° & Portal Orang Tua.
2. **Alur B (Operational Continuity):** Izin/Cuti Guru (*HR*) $\rightarrow$ Guru Pengganti (*Cover Manager*) $\rightarrow$ Jadwal (*Timetable*) $\rightarrow$ Jurnal KBM & Absensi Kelas (*Teacher Portal*).
3. **Alur C (Pastoral & Early Warning):** Presensi Gerbang + Jam ke-1 (*Registration*) $\rightarrow$ *Unexplained Absence* + Konseling BK (*Wellbeing*) + Poin (*Conduct*) $\rightarrow$ Portal Orang Tua & Rapor.
4. **Alur D (Academic & Financial Gatekeeping):** Tagihan (*Fee Billing*) + Tugas LMS (*Homework*) $\rightarrow$ Kartu Ujian (*Exams*) $\rightarrow$ Nilai & Rapor (*School Reporting*).

---

## Skenario A: PPDB (*Admissions*) $\rightarrow$ Tagihan (*Fee Billing*) $\rightarrow$ Profil Siswa 360°

### Kondisi Saat Ini di `nibasuperapps`
- Di `internal/handler/siakad_phase5.go`, fungsi `AdminConvertPPDBToStudent` baru menjalankan 3 langkah:
  1. `INSERT INTO students` (membuat data siswa aktif).
  2. `INSERT INTO student_enrollments` (menempatkan ke kelas & tahun ajaran aktif).
  3. `UPDATE ppdb_applicants SET converted_student_id = ?`.
- **Terputus di sini:** Tagihan uang pangkal/seragam/SPP awal (`student_invoices`) masih harus di-generate manual per kelas oleh bendahara melalui `AdminGenerateClassInvoices` (`internal/handler/siakad_finance_pro.go`), belum ada pendaftaran siswa ke *LMS/Ekskul/UKS*, dan belum ada notifikasi otomatis ke orang tua.

### Simulasi Alur Target v2 (End-to-End Otomatis)

```mermaid
flowchart LR
    P1["1. Admissions<br/>Enquiry & Daftar Online"] --> P2["2. Seleksi & Offer Letter<br/>Status: accepted"]
    P2 --> P3["3. Fee Billing Auto-Trigger<br/>Invoice Uang Pangkal / Daftar Ulang"]
    P3 --> P4["4. Pembayaran / Webhook<br/>Payment Gateway -> Jurnal Akuntansi"]
    P4 --> P5["5. Auto-Enroll & Onboarding<br/>students + enrollments + UKS + LMS"]
    P5 --> P6["6. Student Profile 360°<br/>& Aktivasi Portal Orang Tua"]
```

**Langkah demi Langkah Pergerakan Data:**
1. **Tahap *Enquiry & Application* (`ppdb_applicants`):**
   - Calon siswa/orang tua mengisi form online (`feeder_school_id` tertaut ke `feeder_schools`, pilihan jurusan `major_id`, informasi saudara kandung `has_sibling_student_id`, persetujuan UU PDP ke `data_privacy_consents`, serta data awal kesehatan/alergi).
2. **Tahap Diterima (*Offer Letter* & *Pre-Billing*):**
   - Admin mengubah status menjadi `accepted` (memicu generator surat diterima + pesan WhatsApp otomatis).
   - **Hook ke Keuangan (`Fee Billing`):** Sistem mengecek `fee_tariffs` untuk tahun ajaran baru & `major_id` pilihan, menghitung otomatis jika ada beasiswa prestasi PPDB atau *sibling discount* (`student_fee_discounts`), lalu menerbitkan **Invoice Daftar Ulang / Uang Pangkal** (`student_invoices` memakai kolom nominal `BIGINT` Rupiah yang masih tertaut via `ppdb_applicant_id`).
3. **Tahap Pelunasan Daftar Ulang (`Payment Gateway` & `Akuntansi`):**
   - Orang tua membayar via Virtual Account / QRIS (`payment_gateway_orders` + junction table `payment_gateway_order_items`).
   - *Webhook* pembayaran otomatis mencatat `payment_transactions` + `fee_payments`, mengubah status tagihan menjadi `paid`, dan menulis jurnal *double-entry* ke `finance_journal_entries` (Debit: Kas/Bank, Kredit: Pendapatan Diterima Dimuka / Uang Pangkal).
4. **Tahap Konversi Menjadi Siswa Aktif (*Atomic Transaction* `BEGIN ... COMMIT`):**
   - Begitu daftar ulang lunas (atau dikonversi manual oleh admin):
     - **Administration & Buku Induk Dapodik:** Membuat record di `students` + `guardians` & `student_guardians` (Ayah/Ibu/Wali) + `student_dapodik_profiles` + `student_registrations` + `student_welfare_programs` (KIP/PIP/PKH) + menerbitkan NIS & kode QR kartu pelajar.
     - **Academic:** Membuat `student_enrollments` ke kelas X yang dipilih $\rightarrow$ otomatis mewarisi daftar `teacher_assignments` & `class_timetables` kelas tersebut sehingga siswa langsung muncul di **LMS**, **Gradebook**, dan **Absensi Kelas** guru pengampu.
     - **Finance:** Memindahkan invoice daftar ulang ke `student_id` resmi dan men-generate tagihan SPP bulanan + membuka rekening tabungan siswa (`student_savings_accounts`) jika diaktifkan.
     - **Pastoral (UKS & Registers):** Menyalin catatan alergi/kesehatan dari formulir PPDB ke `student_medical_profiles` dan menandai kohort khusus (misal `KIP/Beasiswa`) di `custom_registers` (`custom_register_members`).
5. **Hasil di `Student Profile 360°` & `Parent Portal`:**
   - Saat Wali Kelas, Guru BK, Bendahara, atau Kepala Sekolah membuka **Profil Siswa 360°**, seluruh tab (Biodata & Buku Induk Dapodik, Akademik/LMS, Presensi, Poin, Keuangan, Medis UKS, Tahfidz, dan *7-Day Feed*) langsung terisi dari satu `student_id` yang sama—dengan filter privasi RBAC (*Server-Side Projection*).
   - Orang tua otomatis menerima pesan WhatsApp berisi akses *Magic Link* ke **Parent Portal** yang sudah menampilkan jadwal anak, status SPP, dan profil kelas.

---

## Skenario B: Guru Izin (*HR*) $\rightarrow$ Guru Pengganti (*Cover Manager*) $\rightarrow$ KBM

### Kondisi Saat Ini
- Izin staf/guru hanya dicatat di `attendance_logs` (`user_type = 'Staff'`) melalui `ManualStaffAttendance`. Tidak ada hubungan ke `class_timetables` hari itu, sehingga saat guru berhalangan, jadwal kelas & jurnal KBM (`teacher_journals`) kosong tanpa penugasan pengganti terstruktur.

### Simulasi Alur Target v2
```mermaid
flowchart LR
    H1["1. HR Manager<br/>Guru Ajukan Cuti / Sakit"] --> H2["2. Timetable Lookup<br/>Cari Slot Mengajar Hari Ini"]
    H2 --> H3["3. Cover Manager<br/>Filter Guru Kosong & Serumpun"]
    H3 --> H4["4. Notifikasi & Assignment<br/>WA/Notif ke Guru Pengganti"]
    H4 --> H5["5. Teacher Portal<br/>Akses Sementara Absen & Jurnal KBM"]
```

1. Guru mengajukan izin/sakit dari **Portal Guru** (`staff_leave_requests`) atau dicatat TU di **HR Manager**.
2. **Cover Manager** otomatis membaca `class_timetables` milik guru tersebut pada tanggal izin (termasuk cek `week_cycle` teori/praktik & `room_id`).
3. Sistem memfilter daftar guru aktif yang **tidak memiliki jadwal mengajar** pada slot waktu yang sama (`class_timetables` kosong) dan memprioritaskan guru satu rumpun mapel (`subject_departments`).
4. Admin/Wakasek Kurikulum klik *Assign Cover* (`teacher_cover_assignments`) $\rightarrow$ guru pengganti mendapat notifikasi Portal & WhatsApp, sekaligus memperoleh **hak akses sementara** di Portal Guru untuk mengisi `lms_attendances` dan `teacher_journals` (ditandai sebagai *Guru Pengganti/Inval*), sedangkan **HR Manager** merekap jam pengganti tersebut untuk laporan beban kerja/insentif.

---

## Skenario C: Presensi Gerbang & Kelas $\rightarrow$ *Wellbeing* (BK) $\rightarrow$ Rapor & Orang Tua

### Simulasi Alur Target v2
```mermaid
flowchart LR
    R1["1. Gate & Class Attendance<br/>Tidak Tap Gerbang + Alpa Jam ke-1"] --> R2["2. Unexplained Absence<br/>Flag Merah Harian"]
    R2 --> R3["3. WA Gateway & Parent Portal<br/>Konfirmasi Otomatis ke Ortu"]
    R2 --> R4["4. Pastoral / Wellbeing & Conduct<br/>Poin / Tiket Konseling BK"]
    R4 --> R5["5. School Reporting<br/>Rekap S/I/A & Catatan Wali Kelas"]
```

1. Pukul 07:45 WIB, sistem membandingkan siswa aktif yang **belum tap gerbang** (`attendance_logs`), **belum mengajukan izin** (`student_leave_requests`), dan **ditandai Alpa (`A`) oleh guru jam ke-1** (`lms_attendances`).
2. Siswa masuk ke daftar **Unexplained Absence** di dasbor Piket/Wali Kelas/BK.
3. Jika hingga jam 08:30 tidak ada konfirmasi izin:
   - **Komunikasi:** WA Gateway mengirim pesan konfirmasi kehadiran ke `parent_phone`.
   - **Conduct:** Jika terlambat melewati ambang batas, otomatis (atau via konfirmasi piket) mencatat `student_violation_points`.
   - **Wellbeing (BK):** Jika siswa Alpa berturut-turut (misal 3 hari), sistem otomatis membuka tiket perhatian di modul **BK/Wellbeing** dengan status *confidential* untuk *home visit* / panggilan orang tua.
4. Di akhir semester, rekap `Sakit / Izin / Alpa` langsung ditarik ke `report_cards` tanpa input ulang oleh Wali Kelas.

---

## Skenario D: Keuangan + LMS $\rightarrow$ Kartu Ujian $\rightarrow$ Rapor Standar e-Rapor SMK

> **Catatan:** Fondasi gatekeeper ujian dan rapor dasar **sudah berjalan** di `nibasuperapps` (`internal/handler/siakad_phase6.go`, `siakad_phase2.go`, `siakad_phase3.go`). Di v2, alur penilaian diselaraskan dengan standar **e-Rapor SMK** (`ERAPOR_SMK_SYNC_DESIGN.md`) sehingga guru cukup input 1x.

1. **Gatekeeper Ujian (`EvaluateExamEligibility`):**
   - Saat periode ujian (`exam_periods`) dibuka, sistem mengecek 2 sumber data secara *real-time*:
     - **Keuangan:** Total tunggakan di `student_invoices` ($\le$ `max_unpaid_amount`).
     - **Akademik/LMS:** Persentase ketuntasan tugas di `lms_submissions` ($\ge$ `min_task_completion_pct`).
   - Jika ada dispensasi (`exam_card_overrides`), pengecualian dicatat lengkap dengan alasan dan masa berlaku, lalu **Kartu Ujian QR** (`exam_cards`) terbit di Portal Siswa/Orang Tua.
2. **Penilaian Berbasis TP & Auto-Deskripsi (`e-Rapor SMK Feeder`):**
   - Nilai tugas/kuis di `lms_gradebook.go` dan asesmen praktik ditarik ke `assessment_plans` & `student_tp_scores` (mengacu ke Tujuan Pembelajaran `learning_objectives`).
   - Sistem menghitung `subject_grades` berdasarkan bobot `grading_schemes` sekaligus menyusun otomatis `highest_achievement_desc` dan `lowest_achievement_desc` ($\le$ 300 karakter) + P5 (`p5_student_sub_element_scores`) & PKL.
3. **Sinkronisasi Dua Arah ke e-Rapor SMK Resmi (`Port 8154 & 58154`):**
   - Operator menjalankan **NIBA e-Rapor Sync Agent** di laptop lokal Dapodik: membaca mapping NISN/mapel secara *read-only* dari PostgreSQL `58154`, lalu otomatis mengunduh template Excel bertoken dari web e-Rapor `8154`, mengisinya dengan nilai & deskripsi dari `nibasuperapps`, dan mengunggah balik ke e-Rapor `8154` (`erapor_sync_logs`).
   - Nilai final yang telah dicetak dari e-Rapor SMK ditarik kembali ke `subject_grades` (`erapor_sync_status = 'synced'`) dan diterbitkan via `report_cards` ke **Portal Siswa/Orang Tua** serta **Buku Induk Digital**.
