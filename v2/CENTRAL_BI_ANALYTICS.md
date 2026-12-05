# Riset iSAMS Central & Desain Arsitektur "NIBA Central" (BI & Early Warning)

**Tolok Ukur:** [iSAMS Central (Power BI Reporting & Analytics)](https://www.isams.com/central-reporting-analytics-for-schools/)  
**Lingkup Terkunci v2:** **Single School** (SMK Swasta Nasional & Islam Terpadu) di atas **Dual-Engine SQLite + MySQL 8+** *(kolom multi-cabang/yayasan `school_unit_id` tidak dipakai pada v2 agar tetap ramping).*  
**Status `nibasuperapps` Saat Ini:** Analitik masih terpisah-pisah (*siloed*) per modul (`report.go`, `AdminLMSAnalytics`, `AdminGetFinanceDashboard`, `composite_score.go`). Belum ada konsolidasi lintas departemen, pelacakan tren multi-periode, *Early Warning* lintas modul, maupun AI Q&A Reporting.

---

## 1. Pemetaan 4 Tahap iSAMS Central vs Kondisi `nibasuperapps`

| Tahap di iSAMS Central | Fitur Utama iSAMS | Kondisi `nibasuperapps` Saat Ini | Rancangan Solusi untuk `nibasuperapps` v2 ("NIBA Central") |
| :--- | :--- | :--- | :--- |
| **1. Data Ingestion & Standardisasi** | - Penarikan data via REST API<br>- **Central Manage** (seragamkan master antar cabang yayasan)<br>- **Central Connect** (Snowflake Data Warehouse) | - Dual-engine SQLite / MySQL (`internal/repository/db.go`).<br>- Belum ada endpoint ekspor data analitik terstruktur maupun snapshot tren historis. | - Tambahkan **Read-Only BI Views & Snapshot Tables** (`analytics_student_risk_snapshots` di `DB_SCHEMA_V2.md`) dengan query SARGable.<br>- Sediakan **BI Export API** (REST/JSON/CSV terproteksi API Key) untuk integrasi ke Power BI / Metabase / Looker Studio bila diperlukan. *(Central Manage multi-cabang dilewati karena fokus Single School).* |
| **2. Konsolidasi & Pemodelan Lintas Departemen** | - Menghapus *data silos* (misal absensi guru HR vs nilai siswa)<br>- Impor asesmen eksternal (ANBK, UTBK, sertifikasi) | - Laporan absensi (`report.go`), nilai (`siakad_phase2.go`), keuangan (`siakad_finance_pro.go`), dan poin (`point_v2.go`) berada di query terpisah tanpa korelasi silang. | - Bangun **Cross-Module Fact Views** yang menyambungkan: `Kehadiran Guru (staff_id) + Jurnal KBM + Kehadiran Siswa + Nilai TP/e-Rapor + Poin + Tunggakan SPP + UKS/BK + Tahfidz + PKL`.<br>- Tambah tabel `external_assessments` (ANBK, UKK, TOEIC, LSP/BNSP) & pantau kelengkapan **Buku Induk Dapodik** serta status sinkron **e-Rapor SMK**. |
| **3. Visualisasi Dasbor & AI Reporting** | - *In-Built Dashboards* per domain<br>- **AI Q&A Visualisation** (tanya pakai bahasa natural $\rightarrow$ jadi grafik)<br>- Pelacakan tren historis antar semester/tahun | - `ai_settings.go` **sudah memiliki** infrastruktur koneksi LLM (OpenAI-compatible, masking API Key, SSRF protection) yang saat ini baru dipakai untuk `GenerateAIQuest`. | - **In-Built Executive Dashboards:** Kehadiran, PPDB Conversion Funnel, Akademik & KKM, Disiplin & Wellbeing, Keuangan & Arus Kas.<br>- **AI Reporting Assistant (Text-to-Chart/SQL Terbatas):** Manfaatkan `ai_settings.go` + schema metadata read-only (hanya diizinkan query ke *Analytics Views* non-sensitif dan mematuhi RBAC user!) untuk menjawab pertanyaan pimpinan menjadi tabel/grafik langsung. |
| **4. Drill-Down & Early Warning** | - Makro (yayasan/sekolah) $\rightarrow$ Mikro (kelas/mapel/siswa individu)<br>- **Early Warning** lintas indikator<br>- Distribusi aman sesuai RBAC | - Sudah ada `composite_score.go` (menghitung skor komposit poin & absensi) dan `EvaluateExamEligibility` (gatekeeper ujian). | - **Early Warning Engine (Skor Risiko Siswa):** Aturan otomatis mendeteksi siswa berisiko (misal: *kehadiran turun >15% + ≥2 mapel di bawah KKTP + tunggakan ≥2 bulan + tiket BK*).<br>- **Drill-Down Interaktif:** Klik dari grafik jurusan/kelas langsung menuju daftar siswa dan ke **Student Profile 360°** (dengan filter privasi RBAC dari `RBAC_AND_PRIVACY_DESIGN.md`). |

---

## 2. Arsitektur "NIBA Central" yang Realistis untuk Stack `nibasuperapps`

Berbeda dengan iSAMS yang mengandalkan lisensi enterprise **Microsoft Power BI Embedded** dan **Snowflake**, `nibasuperapps` (Go + SQLite/MySQL + Tailwind) dapat mencapai **90% kapabilitas iSAMS Central** tanpa biaya lisensi cloud mahal melalui 3 lapisan berikut:

```mermaid
flowchart TB
    subgraph Operational["Modul Operasional (OLTP)"]
        A1["Akademik & LMS"]
        A2["Presensi & HR"]
        A3["Pastoral, BK & UKS"]
        A4["Keuangan & PPDB"]
    end

    subgraph AnalyticsLayer["Lapisan Analitik NIBA Central (SQL Views + Snapshots di SQLite/MySQL)"]
        S1["analytics_student_risk_snapshots"]
        S2["view_class_erapor_readiness"]
        S3["view_finance_cashflow_monthly"]
        S4["view_ppdb_dapodik_audit"]
    end

    subgraph Presentation["Komando Pimpinan & AI"]
        D1["Executive Dashboard<br/>(Chart / Drill-Down)"]
        D2["Early Warning Radar<br/>(Intervensi Wali Kelas & BK)"]
        D3["AI Q&A Analyst<br/>(Memanfaatkan ai_settings.go)"]
        D4["Central Connect API<br/>(Metabase / Power BI / Excel)"]
    end

    Operational --> AnalyticsLayer
    AnalyticsLayer --> Presentation
```

### Tiga Prinsip Desain Penting
1. **Keamanan & Privasi di AI Reporting (Wajib Patuh RBAC):**
   - AI Q&A tidak boleh mengakses database mentah secara bebas (*arbitrary SQL*).
   - Gunakan pola **Allowed Analytics Views + Intent/SQL Validator (hanya `SELECT` pada view terkurasi)** serta filter `role` pemanggil: misalnya Staf Keuangan yang bertanya ke AI tidak akan pernah mendapat akses ke view `wellbeing` atau `medical`.
2. **Skor Risiko Dini (*Early Warning Index*) Lintas Modul:**
   Setiap akhir pekan (atau *on-demand*), sistem menghitung profil risiko per siswa dari 4 sinyal:
   - **Akademik:** Jumlah mapel di bawah KKTP atau tugas LMS menunggak.
   - **Kehadiran:** Persentase hadir turun atau ada *Unexplained Absence* beruntun.
   - **Pastoral/Wellbeing:** Lonjakan poin pelanggaran atau status kasus BK aktif.
   - **Keuangan:** Tunggakan SPP menumpuk (indikator potensi kesulitan ekonomi keluarga untuk intervensi beasiswa/keringanan).
3. **Kesiapan Skala Masa Depan (Opsional):**
   Walaupun v2 dikunci untuk **Single School** agar skema dan performa tetap optimal, seluruh modul dipisahkan bersih per domain di `internal/modules/` sehingga apabila di masa depan berkembang menjadi yayasan multi-unit, ekspansi dapat dilakukan bertahap tanpa menulis ulang logika bisnis inti.
