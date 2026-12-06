# SMK NIBA Super Apps — Perombakan Arsitektur v2 (360° School MIS)

**Target Terkunci:** Sekolah / SMK Swasta Nasional & Islam Terpadu (*Single School*)  
**Engine Database Terkunci:** Dual-Engine **SQLite** (WAL + FK ON) & **MySQL 8+** (`InnoDB`, `utf8mb4`)  
**Standar Nasional Terintegrasi:** **Buku Induk Siswa Dapodik** + **Feeder Standar e-Rapor SMK Kurikulum Merdeka** (`8154` / `58154`)  
**Tolok Ukur Utama:** iSAMS School MIS + Keunggulan Lokal SMK & Islam Terpadu

Folder ini menyimpan dokumen riset, konstitusi agen & aturan rekayasa, papan Kanban progres kerja, catatan rilis, spesifikasi skema database bebas *anti-pattern*, desain keamanan UU PDP, dan rencana implementasi bertahap **NIBA Super Apps v2**.

## Tata Kelola & Tracking Proyek (Wajib Dibaca Agen)
- [AGENTS.md](./AGENTS.md) — **Konstitusi AI Agent & Standar Engineering v2** (prinsip Clean/DRY/Safety, aturan wajib breakdown rencana sebelum coding, aturan DB anti-pattern, Git branching, Conventional Commits, & SemVer 2.0.0).
- [KANBAN.md](./KANBAN.md) — **Papan Progres Kanban** (`Backlog` $\rightarrow$ `Ready` $\rightarrow$ `In Progress` $\rightarrow$ `QA` $\rightarrow$ `Done`) lengkap dengan daftar kartu `V2-001` s.d. `V2-030`.
- [CHANGELOG.md](./CHANGELOG.md) — **Catatan Rilis (Keep a Changelog)** untuk memisahkan rilis `Minor` (`v2.2.0`+) dan `Major` (`v3.0.0`).

## Daftar Dokumen Arsitektur & Riset
1. [ISAMS_AUDIT_MAPPING.md](./ISAMS_AUDIT_MAPPING.md) — Pemetaan menyeluruh 7 pilar utama iSAMS vs kondisi kode `nibasuperapps` saat ini, daftar *gap*, serta 9 keunggulan unik (*nilai plus*) `nibasuperapps`.
2. [V2_STRATEGY_AND_ROADMAP.md](./V2_STRATEGY_AND_ROADMAP.md) — Sintesis Strategi 4 Pilar, keputusan lingkup terkunci (*Single School SMK Islam Terpadu*), dan peta jalan pengembangan 3 fase.
3. [CROSS_MODULE_DATA_FLOW.md](./CROSS_MODULE_DATA_FLOW.md) — Simulasi alur data lintas modul 360° (PPDB $\rightarrow$ Fee Billing $\rightarrow$ Buku Induk & Profil 360°, Cover Manager, Unexplained Absence/BK, dan e-Rapor SMK).
4. [RBAC_AND_PRIVACY_DESIGN.md](./RBAC_AND_PRIVACY_DESIGN.md) — Arsitektur keamanan 4 lapis (Granular RBAC, Sensitivity Tiers Wellbeing/BK, Server-Side Projection di Student Profile 360°, Enkripsi & `unified_audit_logs`).
5. [CENTRAL_BI_ANALYTICS.md](./CENTRAL_BI_ANALYTICS.md) — Riset iSAMS Central & desain arsitektur **NIBA Central** (Executive BI, Early Warning Radar, & AI Q&A Reporting patuh RBAC).
6. [DB_ANTI_PATTERN_AUDIT.md](./DB_ANTI_PATTERN_AUDIT.md) — Audit SQL *anti-pattern* nyata pada kode v1 (`REAL` untuk uang, query `DATE()`/`strftime()` non-SARGable, N+1, kurangnya FK) & standar query v2 Dual-Engine.
7. [DB_SCHEMA_V2.md](./DB_SCHEMA_V2.md) — Blueprint Skema Database v2 lengkap (konsolidasi v1, 6 tabel Buku Induk Dapodik, standar e-Rapor SMK, 7 domain DDL SQLite/MySQL, & rencana migrasi aman).
8. [ERAPOR_SMK_SYNC_DESIGN.md](./ERAPOR_SMK_SYNC_DESIGN.md) — Standarisasi penilaian Kurikulum Merdeka e-Rapor SMK (TP, Formatif/Sumatif, Deskripsi Capaian, P5, PKL) & arsitektur **Local Operator Sync Agent** (Port `8154` & `58154`).
9. [V2_IMPLEMENTATION_PLAN.md](./V2_IMPLEMENTATION_PLAN.md) — Rencana implementasi & refactoring kode Go v2 per tahap (`schema_migrations`, paket modular `internal/modules/`, `cmd/erapor-agent`, & checklist verifikasi).
