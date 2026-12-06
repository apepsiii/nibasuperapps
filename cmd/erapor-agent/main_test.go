package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunSync_OfflineExcelAndWebAck(t *testing.T) {
	ackCalled := false
	webUploaded := false

	nibaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "secret-agent-token", r.Header.Get("X-Agent-Token"))
		switch r.URL.Path {
		case "/api/erapor-agent/bundle":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "success",
				"data": map[string]any{
					"academic_year": map[string]any{"id": 1, "name": "2026/2027", "semester": 1},
					"assignments": []map[string]any{
						{
							"assignment_id": 12,
							"class_name":    "XI TKJ 1",
							"subject_code":  "TKJ-01",
							"subject_name":  "Administrasi Server",
							"erapor_token":  "TOK-9988",
							"grades": []map[string]any{
								{
									"student_id":               101,
									"nis":                      "2026101",
									"nisn":                     "0099887766",
									"student_name":             "Budi Santoso",
									"final_score":              89.5,
									"highest_achievement_desc": "Menunjukkan penguasaan baik dalam konfigurasi DNS.",
									"lowest_achievement_desc":  "Perlu penguatan pada firewall.",
								},
							},
						},
					},
				},
			})
		case "/api/erapor-agent/ack":
			ackCalled = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"success"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer nibaSrv.Close()

	eraporWeb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nilai-akhir/import" && r.Method == http.MethodPost {
			webUploaded = true
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer eraporWeb.Close()

	outDir := t.TempDir()
	cnt, err := RunSync(AgentConfig{
		ServerURL:    nibaSrv.URL,
		AgentToken:   "secret-agent-token",
		EraporWebURL: eraporWeb.URL,
		OutputDir:    outDir,
		SkipPG:       true,
	})
	require.NoError(t, err)
	assert.Equal(t, 1, cnt)
	assert.True(t, webUploaded)
	assert.True(t, ackCalled)

	_, statErr := os.Stat(filepath.Join(outDir, "sync_12_XI_TKJ_1.xlsx"))
	assert.NoError(t, statErr)
}
