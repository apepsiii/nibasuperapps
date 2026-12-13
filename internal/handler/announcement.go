package handler

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
)

const maxTTSDownloadSize = 10 * 1024 * 1024 // 10 MB

// downloadTTSAudio fetches an MP3 from Google Translate TTS and saves it atomically.
func downloadTTSAudio(text, lang, folder, fileName string) (string, error) {
	if err := os.MkdirAll(folder, 0755); err != nil {
		return "", err
	}
	f := filepath.Join(folder, fileName+".mp3")

	q := url.QueryEscape(text)
	dlURL := fmt.Sprintf("https://translate.google.com/translate_tts?ie=UTF-8&total=1&idx=0&textlen=%d&client=tw-ob&q=%s&tl=%s", len([]rune(text)), q, lang)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(dlURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("TTS download failed: HTTP %d", resp.StatusCode)
	}

	tmp, err := os.CreateTemp(folder, ".tts_*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()

	n, err := io.Copy(tmp, io.LimitReader(resp.Body, maxTTSDownloadSize+1))
	if err != nil {
		tmp.Close()
		return "", err
	}
	if n > maxTTSDownloadSize {
		tmp.Close()
		return "", fmt.Errorf("TTS response exceeds limit (%d bytes)", maxTTSDownloadSize)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, f); err != nil {
		return "", err
	}
	success = true
	return f, nil
}

type Announcement struct {
	ID          int          `json:"id"`
	Title       string       `json:"title"`
	Message     string       `json:"message"`
	AudioFile   string       `json:"audio_file"`
	ScheduledAt sql.NullTime `json:"scheduled_at"`
	PlayedAt    sql.NullTime `json:"played_at"`
	Status      string       `json:"status"`
	CreatedAt   time.Time    `json:"created_at"`
}

func GetAnnouncements(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rows, err := db.Query("SELECT id, title, message, audio_file, scheduled_at, played_at, status, created_at FROM announcements ORDER BY created_at DESC")
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Terjadi kesalahan server"})
		}
		defer rows.Close()

		var announcements []Announcement
		for rows.Next() {
			var ann Announcement
			err := rows.Scan(&ann.ID, &ann.Title, &ann.Message, &ann.AudioFile, &ann.ScheduledAt, &ann.PlayedAt, &ann.Status, &ann.CreatedAt)
			if err != nil {
				continue
			}
			announcements = append(announcements, ann)
		}

		return c.JSON(http.StatusOK, announcements)
	}
}

func CreateAnnouncement(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		title := c.FormValue("title")
		message := c.FormValue("message")
		scheduledAtStr := c.FormValue("scheduled_at")

		if title == "" || message == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Title and message are required"})
		}

		// Unique, collision-resistant filename decoupled from message text (FS-08).
		sum := sha256.Sum256([]byte(message))
		baseFileName := fmt.Sprintf("announcement_%d_%s", time.Now().UnixNano(), hex.EncodeToString(sum[:4]))
		audioDir := config.GetAudioPath()

		speechFile, err := downloadTTSAudio(message, "id", audioDir, baseFileName)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Failed to create audio file: " + err.Error()})
		}
		fileName := baseFileName + ".mp3"

		var scheduledAt sql.NullTime
		if scheduledAtStr != "" {
			loc, err := time.LoadLocation("Asia/Jakarta")
			if err != nil {
				loc = time.Local
			}
			t, err := time.ParseInLocation("2006-01-02T15:04", scheduledAtStr, loc)
			if err == nil {
				scheduledAt = sql.NullTime{Time: t, Valid: true}
			}
		}

		status := "played"
		if scheduledAt.Valid {
			status = "pending"
		}

		res, err := db.Exec("INSERT INTO announcements (title, message, audio_file, scheduled_at, status) VALUES (?, ?, ?, ?, ?)",
			title, message, fileName, scheduledAt, status)
		if err != nil {
			// Best-effort cleanup so failed DB insert does not leave an orphan MP3.
			_ = os.Remove(speechFile)
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Database error: " + err.Error()})
		}

		id, _ := res.LastInsertId()
		if status == "played" {
			_, _ = db.Exec("UPDATE announcements SET played_at = CURRENT_TIMESTAMP WHERE id = ?", id)
		}

		return c.JSON(http.StatusCreated, map[string]string{"message": "Announcement created successfully"})
	}
}

func DeleteAnnouncement(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id := c.Param("id")
		if id == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID is required"})
		}

		var audioFile string
		err := db.QueryRow("SELECT audio_file FROM announcements WHERE id = ?", id).Scan(&audioFile)
		if err != nil && err != sql.ErrNoRows {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Failed to find announcement: " + err.Error()})
		}

		_, err = db.Exec("DELETE FROM announcements WHERE id = ?", id)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Failed to delete announcement: " + err.Error()})
		}

		// Only delete audio file when no other announcement still references it.
		if audioFile != "" {
			cleanName := filepath.Base(strings.ReplaceAll(audioFile, "\\", "/"))
			var refCount int
			if qerr := db.QueryRow("SELECT COUNT(*) FROM announcements WHERE audio_file = ?", audioFile).Scan(&refCount); qerr == nil && refCount == 0 {
				_ = os.Remove(filepath.Join(config.GetAudioPath(), cleanName))
			}
		}

		return c.JSON(http.StatusOK, map[string]string{"message": "Announcement deleted successfully"})
	}
}

func PlayAnnouncement(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id := c.Param("id")
		if id == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID is required"})
		}

		_, err := db.Exec("UPDATE announcements SET status = 'played', played_at = CURRENT_TIMESTAMP WHERE id = ?", id)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Failed to play announcement: " + err.Error()})
		}

		return c.JSON(http.StatusOK, map[string]string{"message": "Announcement marked as played"})
	}
}
