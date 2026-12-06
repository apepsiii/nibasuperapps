package central

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

func allowPrivateAIURL() bool {
	return strings.EqualFold(os.Getenv("ALLOW_PRIVATE_AI_URLS"), "true") ||
		strings.EqualFold(os.Getenv("NIBA_ALLOW_PRIVATE_AI"), "true")
}

func validateAIURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return errors.New("URL AI tidak valid")
	}
	if allowPrivateAIURL() {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return errors.New("URL host internal tidak diizinkan")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return errors.New("alamat IP privat/loopback tidak diizinkan")
		}
	}
	return nil
}

func resolveChatCompletionsURL(base string) string {
	clean := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(clean, "/chat/completions") {
		return clean
	}
	return clean + "/chat/completions"
}

// AskAnalyst answers executive questions strictly using allowlisted, RBAC-projected analytics views (zero arbitrary SQL).
func (s *Service) AskAnalyst(ctx context.Context, actor iam.ActorContext, perms []string, question string) (AIAskResponse, error) {
	q := strings.TrimSpace(question)
	if q == "" {
		return AIAskResponse{}, errors.New("pertanyaan wajib diisi")
	}

	scope := BuildScopeFromPermissions(perms)
	lower := strings.ToLower(q)

	// Intent detection over strictly curated views (zero arbitrary SQL execution)
	wantFinance := strings.Contains(lower, "spp") || strings.Contains(lower, "tunggak") || strings.Contains(lower, "keuang") || strings.Contains(lower, "tagih") || strings.Contains(lower, "rab") || strings.Contains(lower, "kas")
	wantAttendance := strings.Contains(lower, "absen") || strings.Contains(lower, "presen") || strings.Contains(lower, "alpa") || strings.Contains(lower, "hadir")
	wantAcademic := strings.Contains(lower, "nilai") || strings.Contains(lower, "rapor") || strings.Contains(lower, "pkl") || strings.Contains(lower, "siswa")
	wantRisk := strings.Contains(lower, "risiko") || strings.Contains(lower, "risk") || strings.Contains(lower, "peringatan") || strings.Contains(lower, "warning")
	wantPPDB := strings.Contains(lower, "ppdb") || strings.Contains(lower, "daftar") || strings.Contains(lower, "calon")
	wantSarpras := strings.Contains(lower, "aset") || strings.Contains(lower, "sarpras") || strings.Contains(lower, "inventaris")
	wantAlumni := strings.Contains(lower, "alumni") || strings.Contains(lower, "tracer") || strings.Contains(lower, "lulus")
	wantWellbeing := strings.Contains(lower, "bk") || strings.Contains(lower, "konsel") || strings.Contains(lower, "wellbeing") || strings.Contains(lower, "safeguard")
	wantMedical := strings.Contains(lower, "uks") || strings.Contains(lower, "medis") || strings.Contains(lower, "sakit") || strings.Contains(lower, "alergi")

	// Default broad executive summary if question is general
	if !wantFinance && !wantAttendance && !wantAcademic && !wantRisk && !wantPPDB && !wantSarpras && !wantAlumni && !wantWellbeing && !wantMedical {
		wantAcademic = true
		wantAttendance = true
		wantFinance = true
		wantRisk = true
	}

	// Enforce RBAC privacy wall: record blocked domains & strip unauthorized views BEFORE querying DB
	blocked := make([]string, 0)
	queryScope := PermScope{}
	if wantAcademic {
		if scope.Academic {
			queryScope.Academic = true
		} else {
			blocked = append(blocked, "academic")
		}
	}
	if wantAttendance {
		if scope.Attendance {
			queryScope.Attendance = true
		} else {
			blocked = append(blocked, "attendance")
		}
	}
	if wantFinance {
		if scope.Finance {
			queryScope.Finance = true
		} else {
			blocked = append(blocked, "finance")
		}
	}
	if wantSarpras {
		if scope.Sarpras {
			queryScope.Sarpras = true
		} else {
			blocked = append(blocked, "sarpras")
		}
	}
	if wantPPDB {
		if scope.PPDB {
			queryScope.PPDB = true
		} else {
			blocked = append(blocked, "ppdb")
		}
	}
	if wantAlumni {
		if scope.Alumni {
			queryScope.Alumni = true
		} else {
			blocked = append(blocked, "alumni")
		}
	}
	if wantWellbeing {
		if scope.Wellbeing {
			queryScope.Wellbeing = true
		} else {
			blocked = append(blocked, "wellbeing")
		}
	}
	if wantMedical {
		if scope.Medical {
			queryScope.Medical = true
		} else {
			blocked = append(blocked, "medical")
		}
	}

	report, err := s.repo.GetProjectedKPIs(ctx, queryScope)
	if err != nil {
		return AIAskResponse{}, err
	}

	summaryData := make(map[string]any)
	matchedViews := make([]string, 0)
	var bullets []string

	if wantRisk {
		matchedViews = append(matchedViews, "analytics_student_risk_snapshots_summary")
		summaryData["risk_summary"] = report.RiskSummary
		bullets = append(bullets, fmt.Sprintf("Radar Risiko (%s): Critical=%d, High=%d, Medium=%d, Low=%d",
			report.RiskSummary.LatestSnapshotDate, report.RiskSummary.CriticalCount, report.RiskSummary.HighCount, report.RiskSummary.MediumCount, report.RiskSummary.LowCount))
	}
	if report.Academic != nil {
		matchedViews = append(matchedViews, "v_academic_summary")
		summaryData["academic"] = report.Academic
		bullets = append(bullets, fmt.Sprintf("Akademik: %d siswa aktif, rata-rata nilai %.2f (%d entri), PKL=%d",
			report.Academic.ActiveStudents, report.Academic.AverageSubjectScore, report.Academic.GradedEntries, report.Academic.ActivePKLStudents))
	}
	if report.Attendance != nil {
		matchedViews = append(matchedViews, "v_attendance_30d")
		summaryData["attendance"] = report.Attendance
		bullets = append(bullets, fmt.Sprintf("Presensi 30h: tingkat kehadiran %.2f%% (%d hadir/telat, %d alpa)",
			report.Attendance.AttendanceRate30d, report.Attendance.PresentOrLate30d, report.Attendance.UnexplainedAbsent30d))
	}
	if report.Finance != nil {
		matchedViews = append(matchedViews, "v_finance_summary")
		summaryData["finance"] = report.Finance
		bullets = append(bullets, fmt.Sprintf("Keuangan: tunggakan Rp %d (%d tagihan), pemasukan 30h Rp %d, tabungan Rp %d",
			report.Finance.UnpaidInvoicesAmount, report.Finance.UnpaidInvoiceCount, report.Finance.CollectedAmount30d, report.Finance.TotalStudentSavings))
	}
	if report.Sarpras != nil {
		matchedViews = append(matchedViews, "v_sarpras_summary")
		summaryData["sarpras"] = report.Sarpras
		bullets = append(bullets, fmt.Sprintf("Sarpras: %d aset (total perolehan Rp %d), tiket perawatan terbuka=%d",
			report.Sarpras.TotalAssets, report.Sarpras.TotalAssetValue, report.Sarpras.OpenMaintenanceCount))
	}
	if report.PPDB != nil {
		matchedViews = append(matchedViews, "v_ppdb_funnel")
		summaryData["ppdb"] = report.PPDB
		bullets = append(bullets, fmt.Sprintf("PPDB: pendaftar=%d, diterima=%d, lunas daftar ulang=%d, masuk Dapodik=%d",
			report.PPDB.TotalApplicants, report.PPDB.AcceptedCount, report.PPDB.PaidReregCount, report.PPDB.EnrolledCount))
	}
	if report.Alumni != nil {
		matchedViews = append(matchedViews, "v_alumni_bmw")
		summaryData["alumni"] = report.Alumni
		bullets = append(bullets, fmt.Sprintf("Alumni: total=%d (Bekerja=%d, Kuliah=%d, Wirausaha=%d, kesesuaian jurusan=%.2f%%)",
			report.Alumni.TotalAlumni, report.Alumni.WorkingCount, report.Alumni.StudyingCount, report.Alumni.EntrepreneurCnt, report.Alumni.RelevancePercent))
	}
	if report.Wellbeing != nil {
		matchedViews = append(matchedViews, "v_wellbeing_summary")
		summaryData["wellbeing"] = report.Wellbeing
		bullets = append(bullets, fmt.Sprintf("Wellbeing BK: kasus open=%d, monitoring=%d",
			report.Wellbeing.OpenCasesCount, report.Wellbeing.MonitoringCasesCount))
	}
	if report.Medical != nil {
		matchedViews = append(matchedViews, "v_medical_summary")
		summaryData["medical"] = report.Medical
		bullets = append(bullets, fmt.Sprintf("UKS/Medis: kunjungan 30 hari=%d", report.Medical.UKSVisits30d))
	}

	if len(blocked) > 0 {
		bullets = append(bullets, fmt.Sprintf("Catatan Akses RBAC: domain [%s] tidak ditampilkan karena di luar kewenangan akun Anda.", strings.Join(blocked, ", ")))
	}

	answer := strings.Join(bullets, "\n- ")
	if answer != "" {
		answer = "- " + answer
	} else {
		answer = "Tidak ada domain data yang dapat diakses untuk pertanyaan ini berdasarkan hak akses RBAC Anda."
	}

	usedExternalAI := false
	modelUsed := ""

	// Optional external LLM summarization using ai_settings (strictly on RBAC-projected summaryData)
	var baseURL, apiKey, model string
	_ = s.repo.db.QueryRowContext(ctx, `SELECT setting_value FROM ai_settings WHERE setting_key = 'ai_base_url'`).Scan(&baseURL)
	_ = s.repo.db.QueryRowContext(ctx, `SELECT setting_value FROM ai_settings WHERE setting_key = 'ai_api_key'`).Scan(&apiKey)
	_ = s.repo.db.QueryRowContext(ctx, `SELECT setting_value FROM ai_settings WHERE setting_key = 'ai_model'`).Scan(&model)
	if strings.TrimSpace(model) == "" {
		model = "gpt-4o-mini"
	}

	if strings.TrimSpace(baseURL) != "" && strings.TrimSpace(apiKey) != "" && validateAIURL(baseURL) == nil {
		ctxBytes, _ := json.Marshal(summaryData)
		reqPayload, _ := json.Marshal(map[string]any{
			"model": model,
			"messages": []map[string]string{
				{
					"role":    "system",
					"content": "Anda adalah NIBA Central BI Analyst. Jawab pertanyaan pimpinan secara ringkas dan faktual dalam Bahasa Indonesia HANYA berdasarkan JSON metrik terproyeksi berikut. Jika blocked_domains tidak kosong, jelaskan batasan RBAC dengan sopan.",
				},
				{
					"role":    "user",
					"content": fmt.Sprintf("Pertanyaan: %s\nBlockedDomains: %v\nData Terotorisasi: %s", q, blocked, string(ctxBytes)),
				},
			},
		})
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, resolveChatCompletionsURL(baseURL), bytes.NewReader(reqPayload))
		if err == nil {
			httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
			httpReq.Header.Set("Content-Type", "application/json")
			client := &http.Client{Timeout: 12 * time.Second}
			if resp, err := client.Do(httpReq); err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
					var chatResp struct {
						Choices []struct {
							Message struct {
								Content string `json:"content"`
							} `json:"message"`
						} `json:"choices"`
					}
					if json.Unmarshal(rawBody, &chatResp) == nil && len(chatResp.Choices) > 0 && strings.TrimSpace(chatResp.Choices[0].Message.Content) != "" {
						answer = strings.TrimSpace(chatResp.Choices[0].Message.Content)
						usedExternalAI = true
						modelUsed = model
					}
				}
			}
		}
	}

	// Record AI query in unified_audit_logs
	if actor.UserID > 0 {
		_ = s.repo.iamRepo.RecordAuditLog(ctx, nil, iam.AuditLogInput{
			ActorType:  "user",
			ActorID:    actor.UserID,
			ActorName:  actor.DisplayName(),
			Action:     "AI_QUERY",
			Module:     "central",
			EntityType: "analytics_views",
			NewValues: map[string]any{
				"question":        q,
				"matched_views":   matchedViews,
				"blocked_domains": blocked,
				"external_ai":     usedExternalAI,
			},
			IPAddress: actor.IPAddress,
			UserAgent: actor.UserAgent,
		})
	}

	// Reference shared package constants cleanly (lint satisfaction)
	_ = shared.DialectSQLite

	return AIAskResponse{
		Question:       q,
		MatchedViews:   matchedViews,
		BlockedDomains: blocked,
		UsedExternalAI: usedExternalAI,
		Model:          modelUsed,
		Answer:         answer,
		SummaryData:    summaryData,
	}, nil
}
