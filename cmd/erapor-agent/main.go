package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// AgentConfig configures the local operator e-Rapor sync agent (Hybrid Teknik A: PG 58154 + Web 8154).
type AgentConfig struct {
	ServerURL      string
	AgentToken     string
	EraporPGAddr   string
	EraporPGUser   string
	EraporPGPass   string
	EraporPGDB     string
	EraporWebURL   string
	OutputDir      string
	SkipPG         bool
	SkipWebUpload  bool
	HTTPClient     *http.Client
}

type apiBundleEnvelope struct {
	Data agentBundle `json:"data"`
}

type agentBundle struct {
	AcademicYear struct {
		ID       int    `json:"id"`
		Name     string `json:"name"`
		Semester int    `json:"semester"`
	} `json:"academic_year"`
	Assignments []struct {
		AssignmentID int    `json:"assignment_id"`
		ClassName    string `json:"class_name"`
		SubjectCode  string `json:"subject_code"`
		SubjectName  string `json:"subject_name"`
		EraporToken  string `json:"erapor_token"`
		Grades       []struct {
			StudentID              int     `json:"student_id"`
			NIS                    string  `json:"nis"`
			NISN                   string  `json:"nisn"`
			StudentName            string  `json:"student_name"`
			FinalScore             float64 `json:"final_score"`
			HighestAchievementDesc string  `json:"highest_achievement_desc"`
			LowestAchievementDesc  string  `json:"lowest_achievement_desc"`
		} `json:"grades"`
	} `json:"assignments"`
}

// RunSync executes one hybrid synchronization cycle:
// 1. Pull bundle from NIBA Super Apps (/api/erapor-agent/bundle)
// 2. Optionally match NISN/UUID against Read-Only PostgreSQL e-Rapor (port 58154)
// 3. Build Excel import files per assignment with excelize/v2
// 4. Optionally upload generated Excel to e-Rapor Web (port 8154)
// 5. POST acknowledgment to NIBA Super Apps (/api/erapor-agent/ack)
func RunSync(cfg AgentConfig) (int, error) {
	if strings.TrimSpace(cfg.ServerURL) == "" || strings.TrimSpace(cfg.AgentToken) == "" {
		return 0, errors.New("server-url dan token agent wajib diisi")
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(cfg.ServerURL, "/")+"/api/erapor-agent/bundle", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Agent-Token", cfg.AgentToken)
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("gagal mengambil bundle NIBA: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return 0, fmt.Errorf("server NIBA menolak (%d): %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}

	var env apiBundleEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return 0, fmt.Errorf("gagal decode bundle NIBA: %w", err)
	}

	var pgRefs map[string]EraporRefStudent
	if !cfg.SkipPG && strings.TrimSpace(cfg.EraporPGAddr) != "" {
		pg := &PGClient{
			Addr:     cfg.EraporPGAddr,
			User:     cfg.EraporPGUser,
			Password: cfg.EraporPGPass,
			Database: cfg.EraporPGDB,
		}
		pgRefs, err = pg.FetchStudentsByNISN()
		if err != nil {
			return 0, fmt.Errorf("cek PG read-only e-Rapor gagal: %w", err)
		}
	}

	if cfg.OutputDir == "" {
		cfg.OutputDir = "."
	}
	if err := os.MkdirAll(cfg.OutputDir, 0o755); err != nil {
		return 0, err
	}

	syncedIDs := make([]int, 0, len(env.Data.Assignments))
	unmatched := 0
	for _, a := range env.Data.Assignments {
		f := excelize.NewFile()
		sheet := "Nilai eRapor SMK"
		f.SetSheetName("Sheet1", sheet)
		headers := []string{"No", "NISN", "NIS", "Nama Siswa", "UUID eRapor", "Nilai Akhir", "Capaian Tertinggi", "Capaian Terendah", "Token"}
		for idx, h := range headers {
			col, _ := excelize.ColumnNumberToName(idx + 1)
			_ = f.SetCellValue(sheet, col+"1", h)
		}

		for i, g := range a.Grades {
			r := i + 2
			uuid := ""
			if pgRefs != nil {
				if ref, ok := pgRefs[strings.TrimSpace(g.NISN)]; ok {
					uuid = ref.PesertaDidikID
				} else {
					unmatched++
				}
			}
			_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", r), i+1)
			_ = f.SetCellValue(sheet, fmt.Sprintf("B%d", r), g.NISN)
			_ = f.SetCellValue(sheet, fmt.Sprintf("C%d", r), g.NIS)
			_ = f.SetCellValue(sheet, fmt.Sprintf("D%d", r), g.StudentName)
			_ = f.SetCellValue(sheet, fmt.Sprintf("E%d", r), uuid)
			_ = f.SetCellValue(sheet, fmt.Sprintf("F%d", r), g.FinalScore)
			_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", r), g.HighestAchievementDesc)
			_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", r), g.LowestAchievementDesc)
			_ = f.SetCellValue(sheet, fmt.Sprintf("I%d", r), a.EraporToken)
		}

		var buf bytes.Buffer
		if err := f.Write(&buf); err != nil {
			_ = f.Close()
			return 0, err
		}
		_ = f.Close()

		filename := fmt.Sprintf("sync_%d_%s.xlsx", a.AssignmentID, sanitizeFilename(a.ClassName))
		outPath := filepath.Join(cfg.OutputDir, filename)
		if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
			return 0, err
		}

		if !cfg.SkipWebUpload && strings.TrimSpace(cfg.EraporWebURL) != "" {
			if err := uploadToEraporWeb(client, cfg.EraporWebURL, filename, buf.Bytes()); err != nil {
				_ = postAgentAck(client, cfg.ServerURL, cfg.AgentToken, []int{a.AssignmentID}, "failed", err.Error())
				return len(syncedIDs), err
			}
		}
		syncedIDs = append(syncedIDs, a.AssignmentID)
	}

	status := "success"
	notes := fmt.Sprintf("Agent sync selesai (%d penugasan, unmatched NISN=%d)", len(syncedIDs), unmatched)
	if unmatched > 0 && len(syncedIDs) > 0 {
		status = "partial"
	}
	if err := postAgentAck(client, cfg.ServerURL, cfg.AgentToken, syncedIDs, status, notes); err != nil {
		return len(syncedIDs), err
	}
	return len(syncedIDs), nil
}

func uploadToEraporWeb(client *http.Client, webBaseURL, filename string, payload []byte) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return err
	}
	if _, err := part.Write(payload); err != nil {
		return err
	}
	_ = mw.Close()

	target := strings.TrimRight(webBaseURL, "/") + "/nilai-akhir/import"
	req, err := http.NewRequest(http.MethodPost, target, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("gagal upload ke web e-Rapor %s: %w", target, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("web e-Rapor HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func postAgentAck(client *http.Client, serverURL, token string, assignmentIDs []int, status, notes string) error {
	payload, _ := json.Marshal(map[string]any{
		"assignment_ids": assignmentIDs,
		"status":         status,
		"notes":          notes,
		"method":         "local_agent_hybrid",
	})
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(serverURL, "/")+"/api/erapor-agent/ack", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Agent-Token", token)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("gagal kirim ACK ke NIBA (HTTP %d)", resp.StatusCode)
	}
	return nil
}

func sanitizeFilename(s string) string {
	s = strings.TrimSpace(s)
	replacer := strings.NewReplacer(" ", "_", "/", "-", "\\", "-", ":", "-")
	if out := replacer.Replace(s); out != "" {
		return out
	}
	return "kelas"
}

func main() {
	cfg := AgentConfig{}
	flag.StringVar(&cfg.ServerURL, "server-url", "http://localhost:8080", "Base URL NIBA Super Apps")
	flag.StringVar(&cfg.AgentToken, "token", "", "Agent API token (erapor_agent_token / device_token)")
	flag.StringVar(&cfg.EraporPGAddr, "erapor-pg", "127.0.0.1:58154", "Host:port PostgreSQL Read-Only e-Rapor SMK")
	flag.StringVar(&cfg.EraporPGUser, "erapor-pg-user", "postgres", "User PostgreSQL e-Rapor SMK")
	flag.StringVar(&cfg.EraporPGPass, "erapor-pg-pass", "", "Password PostgreSQL e-Rapor SMK")
	flag.StringVar(&cfg.EraporPGDB, "erapor-pg-db", "db_erapor_smk", "Nama database e-Rapor SMK")
	flag.StringVar(&cfg.EraporWebURL, "erapor-web", "http://127.0.0.1:8154", "Base URL Web e-Rapor SMK")
	flag.StringVar(&cfg.OutputDir, "out-dir", "./erapor_exports", "Direktori output file Excel")
	flag.BoolVar(&cfg.SkipPG, "skip-pg", false, "Lewati pencocokan PostgreSQL port 58154")
	flag.BoolVar(&cfg.SkipWebUpload, "skip-web", false, "Hanya hasilkan Excel tanpa auto-upload ke port 8154")
	flag.Parse()

	count, err := RunSync(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[erapor-agent] error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("[erapor-agent] sinkronisasi selesai: %d penugasan diproses.\n", count)
}
