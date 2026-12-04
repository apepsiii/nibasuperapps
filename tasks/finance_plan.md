# Implementation Plan: Modul Keuangan & Tagihan SPP (Real-World School Flow)

## Overview
Meningkatkan modul Keuangan & SPP (`siakad_phase5.go` + `views/admin/finance.html` + `views/student/app.html`) agar sesuai dengan operasional nyata Bendahara/TU SMK: mendukung tagihan rutin bulanan & tagihan event yang bisa dicicil (pembayaran parsial), tarif per tingkat/jurusan, keringanan/beasiswa per siswa, nomor referensi tagihan (`invoice_no`), pembayaran keranjang multi-tagihan dalam 1 kwitansi, cetak **Kwitansi A4 dibagi 2 (setengah A4)**, **Void/Pembatalan transaksi**, **Kartu Kontrol SPP 12 bulan**, **Export & Import/Rekap Excel (`excelize/v2`)**, serta **notifikasi WhatsApp**. Belum menggunakan payment gateway eksternal.

## Architecture & Schema Changes
1. **Perluasan Tabel Keuangan (`internal/repository/db.go` — SQLite & MySQL):**
   - `fee_types`: tambah `billing_cycle` (`monthly`|`semester`|`annual`|`event`), `allow_partial` (`0`|`1`), `min_installment` (`REAL/DOUBLE`).
   - `fee_tariffs`: `id`, `fee_type_id`, `academic_year`, `grade_level` (`X`|`XI`|`XII`|`ALL`), `major_id` (opsional), `amount` — agar nominal tagihan bisa berbeda di setiap tahun ajaran & tingkat/jurusan tanpa mengubah tarif tahun lalu.
   - `student_fee_discounts`: `id`, `student_id`, `fee_type_id`, `academic_year`, `discount_type` (`percent`|`fixed`), `discount_value`, `reason`, `is_active`.
   - `student_invoices`: tambah `invoice_no` (nomor referensi tagihan unik, mis. `TAG-202612-0001`), `academic_year` (mengikat ke tahun ajaran saat tagihan dibuat), `class_id` (snapshot kelas siswa saat tagihan dibuat), `gross_amount`, `discount_amount`, `discount_reason` (di mana `amount` = `net_amount = gross - discount`). Unique key per `(student_id, fee_type_id, academic_year, period)` sehingga riwayat tagihan kelas/tahun sebelumnya tetap utuh saat siswa naik kelas.
   - `payment_transactions`: `id`, `receipt_no` (unik), `student_id`, `total_amount`, `method` (`cash`|`transfer`|`qris`), `note`, `recorded_by`, `paid_at`, `voided_at`, `void_reason`, `voided_by`.
   - `fee_payments`: tambah `transaction_id`, `installment_no` (cicilan ke-1, ke-2, dst.), `is_voided` (`0`|`1`).

## Vertical Task Breakdown

### Task F1: Skema Baru, Nomor Referensi Tagihan & Keringanan/Beasiswa
- Update DDL `fee_types`, `student_invoices`, `fee_payments` + tabel baru `student_fee_discounts` dan `payment_transactions` (SQLite & MySQL + `ALTER TABLE` untuk DB eksisting).
- Generate `invoice_no` unik otomatis saat generate tagihan massal, sekaligus menerapkan `student_fee_discounts` (`gross_amount - discount_amount = amount`).
- **Verifikasi:** `go test ./tests/...` & `go build -o nul .`.

### Task F2: Pembayaran Parsial, Keranjang Multi-Tagihan & Void Transaksi
- Endpoint `POST /admin/finance/checkout` untuk membayar 1 atau banyak tagihan sekaligus (termasuk nominal parsial pada tagihan `allow_partial = 1`, validasi `min_installment`), menghasilkan 1 `payment_transactions` (`receipt_no`) + beberapa baris `fee_payments` dengan `installment_no`.
- Endpoint `POST /admin/finance/transactions/:id/void` untuk membatalkan transaksi secara aman (audit trail) dan mengembalikan `paid_amount` + `status` tagihan.
- **Verifikasi:** Unit test parsial, multi-tagihan, dan void transaksi.

### Task F3: Cetak Kwitansi A4 Dibagi 2 & Kirim Bukti WA
- Template cetak `views/print/receipt.html` menggunakan layout **A4 dibagi 2 (setengah halaman A4, ~148mm)** siap *Save as PDF* / print langsung, menampilkan kop sekolah, `receipt_no`, nomor referensi tagihan (`invoice_no`), keterangan Cicilan ke-X / Lunas, dan TTD Bendahara.
- Tombol otomatis/manual kirim bukti pembayaran ke `parent_phone` via `service.NewWhatsAppService`.

### Task F4: Kartu Kontrol SPP 12 Bulan + Export/Import Pencatatan Excel
- Endpoint `GET /admin/finance/spp-card` (matriks Juli–Juni per kelas) + UI di `views/admin/finance.html`.
- Endpoint `GET /admin/finance/export-excel` (rekap kas & tunggakan) dan `POST /admin/finance/import-excel` (pencatatan pembayaran massal dari Excel berdasarkan **nomor referensi tagihan** `invoice_no` atau NIS + Periode).
- Update `views/student/app.html` agar siswa bisa melihat rincian cicilan event & nomor referensi tagihan.
