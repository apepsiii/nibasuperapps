package utils

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const maxPhotoSize = 5 * 1024 * 1024 // 5 MB

var allowedImageExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".webp": true,
}

var allowedImageMIME = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
}

func ValidatePhotoFile(src io.Reader, filename string, size int64) (io.Reader, error) {
	if size > maxPhotoSize {
		return nil, errors.New("ukuran foto maksimal 5 MB")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	if !allowedImageExts[ext] {
		return nil, errors.New("format foto tidak didukung, gunakan JPG, PNG, atau WEBP")
	}
	buf := make([]byte, 512)
	n, err := src.Read(buf)
	if err != nil && err != io.EOF {
		return nil, errors.New("gagal membaca file")
	}
	mime := http.DetectContentType(buf[:n])
	if !allowedImageMIME[mime] {
		return nil, errors.New("file bukan gambar yang valid")
	}
	return io.MultiReader(bytes.NewReader(buf[:n]), src), nil
}

func SaveUploadedFile(file io.Reader, dstPath string) error {
	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".upload_*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, file); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	success = true
	return nil
}

func ExtractBase64Data(dataStr string) string {
	prefixes := []string{
		"data:image/jpeg;base64,",
		"data:image/png;base64,",
		"data:image/jpg;base64,",
	}

	for _, prefix := range prefixes {
		if strings.HasPrefix(dataStr, prefix) {
			return strings.TrimPrefix(dataStr, prefix)
		}
	}
	return dataStr
}

func SaveBase64Image(base64Data, dstPath string) error {
	dataStr := ExtractBase64Data(base64Data)

	decoded, err := base64.StdEncoding.DecodeString(dataStr)
	if err != nil {
		return err
	}

	return SaveUploadedFile(bytes.NewReader(decoded), dstPath)
}

var allowedDocumentMIME = map[string]map[string]string{
	".pdf":  {"application/pdf": "application/pdf"},
	".jpg":  {"image/jpeg": "image/jpeg"},
	".jpeg": {"image/jpeg": "image/jpeg"},
	".png":  {"image/png": "image/png"},
	".webp": {"image/webp": "image/webp"},
	".doc":  {"application/octet-stream": "application/msword", "application/x-ole-storage": "application/msword"},
	".docx": {"application/zip": "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/octet-stream": "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
}

// ValidateDocumentFile validates extension, size, and sniffed MIME bytes for
// document uploads (HR, Pastoral, etc.), returning a replayable reader and a
// server-derived Content-Type instead of trusting client headers (FS-10).
func ValidateDocumentFile(src io.Reader, filename string, fileSize, maxSize int64) (io.Reader, string, error) {
	if maxSize > 0 && fileSize > maxSize {
		return nil, "", errors.New("ukuran file melebihi batas maksimal")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	allowed, ok := allowedDocumentMIME[ext]
	if !ok {
		return nil, "", errors.New("format file harus PDF, JPG, PNG, WEBP, atau DOC/DOCX")
	}

	buf := make([]byte, 512)
	n, err := src.Read(buf)
	if err != nil && err != io.EOF {
		return nil, "", errors.New("gagal membaca isi file")
	}
	sniffed := http.DetectContentType(buf[:n])
	// Strip parameters such as "; charset=utf-8"
	if idx := strings.Index(sniffed, ";"); idx != -1 {
		sniffed = strings.TrimSpace(sniffed[:idx])
	}
	if sniffed == "text/html" || sniffed == "image/svg+xml" {
		return nil, "", errors.New("tipe konten file tidak diizinkan")
	}
	canonicalCT, ok := allowed[sniffed]
	if !ok {
		return nil, "", errors.New("isi file tidak sesuai dengan ekstensi yang diunggah")
	}
	return io.MultiReader(bytes.NewReader(buf[:n]), src), canonicalCT, nil
}

func GetPhotoExtension(filename string) string {
	ext := filepath.Ext(filename)
	if ext == "" {
		ext = ".jpg"
	}
	return ext
}

// BuildPhotoFilename builds a photo filename from a student NIS. The NIS is
// sanitized to a conservative token so a hostile value (for example one
// containing "../" injected through CSV import) cannot escape the photo
// directory via path traversal.
func BuildPhotoFilename(nis string, ext string) string {
	if ext == "" {
		ext = ".jpg"
	}
	safeNIS := sanitizeFileToken(nis)
	if safeNIS == "" {
		safeNIS = "siswa"
	}
	return safeNIS + "_" + time.Now().Format("20060102150405") + ext
}

// SafeUploadFilename builds a collision-resistant, traversal-safe filename
// from a prefix, a user-derived identifier (such as NIS), and an extension.
func SafeUploadFilename(prefix, identifier, ext string) string {
	safePrefix := sanitizeFileToken(prefix)
	if safePrefix == "" {
		safePrefix = "file"
	}
	safeID := sanitizeFileToken(identifier)
	if safeID == "" {
		safeID = "item"
	}
	safeExt := strings.ToLower(strings.TrimSpace(ext))
	if safeExt == "" || !strings.HasPrefix(safeExt, ".") || strings.ContainsAny(safeExt, "/\\") {
		safeExt = ".jpg"
	}
	return safePrefix + "_" + safeID + "_" + strconv.FormatInt(time.Now().UnixNano(), 10) + safeExt
}

// unsafeTokenChars matches everything that is not safe inside a filename.
var unsafeTokenChars = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// sanitizeFileToken strips path separators, traversal sequences and any other
// unsafe characters, returning a bounded token.
func sanitizeFileToken(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\\", "/")
	value = filepath.Base(value)
	if value == "." || value == ".." {
		return ""
	}
	value = unsafeTokenChars.ReplaceAllString(value, "")
	if len(value) > 40 {
		value = value[:40]
	}
	return value
}
