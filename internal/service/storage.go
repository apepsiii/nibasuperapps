package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

type storageSnapshot struct {
	accountID       string
	accessKeyID     string
	secretAccessKey string
	bucketName      string
	publicURL       string
	s3Client        *s3.Client
}

func (snap storageSnapshot) isR2Configured() bool {
	return snap.accountID != "" && snap.accessKeyID != "" && snap.secretAccessKey != "" && snap.bucketName != ""
}

func (snap storageSnapshot) fingerprint() string {
	return snap.accountID + "\x00" + snap.accessKeyID + "\x00" + snap.secretAccessKey + "\x00" + snap.bucketName + "\x00" + snap.publicURL
}

type StorageService struct {
	db              *sql.DB
	mu              sync.RWMutex
	accountID       string
	accessKeyID     string
	secretAccessKey string
	bucketName      string
	publicURL       string
	s3Client        *s3.Client
	lastFingerprint string
}

// NewStorageService initializes the storage service, pulling configuration from env or attendance_settings.
func NewStorageService(db *sql.DB) *StorageService {
	s := &StorageService{db: db}
	s.refreshSnapshot()
	return s
}

func (s *StorageService) readSetting(key string) string {
	if s.db == nil {
		return ""
	}
	var val string
	_ = s.db.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key = ?", key).Scan(&val)
	if val == "" {
		_ = s.db.QueryRow("SELECT setting_value FROM school_settings WHERE setting_key = ?", key).Scan(&val)
	}
	return val
}

func (s *StorageService) refreshSnapshot() storageSnapshot {
	accountID := os.Getenv("R2_ACCOUNT_ID")
	accessKeyID := os.Getenv("R2_ACCESS_KEY_ID")
	secretAccessKey := os.Getenv("R2_SECRET_ACCESS_KEY")
	bucketName := os.Getenv("R2_BUCKET_NAME")
	publicURL := strings.TrimSuffix(os.Getenv("R2_PUBLIC_URL"), "/")

	if accountID == "" {
		accountID = s.readSetting("r2_account_id")
	}
	if accessKeyID == "" {
		accessKeyID = s.readSetting("r2_access_key_id")
	}
	if secretAccessKey == "" {
		secretAccessKey = s.readSetting("r2_secret_access_key")
	}
	if bucketName == "" {
		bucketName = s.readSetting("r2_bucket_name")
	}
	if publicURL == "" {
		publicURL = strings.TrimSuffix(s.readSetting("r2_public_url"), "/")
	}

	next := storageSnapshot{
		accountID:       accountID,
		accessKeyID:     accessKeyID,
		secretAccessKey: secretAccessKey,
		bucketName:      bucketName,
		publicURL:       publicURL,
	}
	fp := next.fingerprint()

	s.mu.RLock()
	if fp == s.lastFingerprint {
		next.s3Client = s.s3Client
		s.mu.RUnlock()
		return next
	}
	s.mu.RUnlock()

	var client *s3.Client
	if next.isR2Configured() {
		endpoint := fmt.Sprintf("https://%s.r2.cloudflarestorage.com", next.accountID)
		cfg := aws.Config{
			Region: "auto",
			Credentials: credentials.NewStaticCredentialsProvider(
				next.accessKeyID,
				next.secretAccessKey,
				"",
			),
		}
		client = s3.NewFromConfig(cfg, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(endpoint)
		})
	}
	next.s3Client = client

	s.mu.Lock()
	s.accountID = next.accountID
	s.accessKeyID = next.accessKeyID
	s.secretAccessKey = next.secretAccessKey
	s.bucketName = next.bucketName
	s.publicURL = next.publicURL
	s.s3Client = next.s3Client
	s.lastFingerprint = fp
	s.mu.Unlock()

	return next
}

// IsR2Configured checks whether R2 credentials are validly supplied.
func (s *StorageService) IsR2Configured() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.accountID != "" && s.accessKeyID != "" && s.secretAccessKey != "" && s.bucketName != ""
}

func resolveLocalStoragePath(fileKey string) (string, error) {
	key := strings.TrimSpace(strings.ReplaceAll(fileKey, "\\", "/"))
	if !validStorageKey(key) {
		return "", errors.New("fileKey kosong atau tidak valid")
	}
	localBasePath, err := filepath.Abs(filepath.Join(".", "public", "uploads", "lms"))
	if err != nil {
		return "", fmt.Errorf("gagal menentukan direktori storage: %w", err)
	}
	destPath := filepath.Clean(filepath.Join(localBasePath, filepath.FromSlash(key)))
	rel, err := filepath.Rel(localBasePath, destPath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", errors.New("fileKey tidak valid: terdeteksi path traversal")
	}
	return destPath, nil
}

func validStorageKey(key string) bool {
	return key != "." && fs.ValidPath(key) && !strings.ContainsAny(key, "\\:\x00") && filepath.IsLocal(filepath.FromSlash(key))
}

func storageURL(key string) string {
	return (&url.URL{Path: "/assets/uploads/lms/" + key}).EscapedPath()
}

// UploadFile uploads file to Cloudflare R2 if configured, or saves atomically to local disk.
func (s *StorageService) UploadFile(ctx context.Context, fileKey string, reader io.Reader, contentType string) (string, error) {
	cleanKey := strings.TrimSpace(strings.ReplaceAll(fileKey, "\\", "/"))
	if !validStorageKey(cleanKey) {
		return "", errors.New("fileKey tidak valid")
	}
	snap := s.refreshSnapshot()

	if snap.s3Client != nil && snap.isR2Configured() {
		_, err := snap.s3Client.PutObject(ctx, &s3.PutObjectInput{
			Bucket:      aws.String(snap.bucketName),
			Key:         aws.String(cleanKey),
			Body:        reader,
			ContentType: aws.String(contentType),
		})
		if err != nil {
			return "", fmt.Errorf("gagal upload ke Cloudflare R2: %w", err)
		}

		return storageURL(cleanKey), nil
	}

	destPath, err := resolveLocalStoragePath(cleanKey)
	if err != nil {
		return "", err
	}

	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("gagal membuat direktori lokal: %w", err)
	}

	// Write atomically via temp file + sync + rename (FS-11).
	tmpFile, err := os.CreateTemp(dir, ".upload_*.tmp")
	if err != nil {
		return "", fmt.Errorf("gagal membuat berkas sementara: %w", err)
	}
	tmpPath := tmpFile.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmpFile, reader); err != nil {
		tmpFile.Close()
		return "", fmt.Errorf("gagal menulis data berkas lokal: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		tmpFile.Close()
		return "", fmt.Errorf("gagal menyinkronkan berkas lokal: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return "", fmt.Errorf("gagal menutup berkas sementara: %w", err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return "", fmt.Errorf("gagal memindahkan berkas ke tujuan: %w", err)
	}
	success = true

	return storageURL(cleanKey), nil
}

// OpenRemoteFile is called after authorization by the application's download handler.
func (s *StorageService) OpenRemoteFile(ctx context.Context, key string, headOnly bool) (io.ReadCloser, int64, error) {
	if !validStorageKey(key) {
		return nil, -1, fs.ErrNotExist
	}
	snap := s.refreshSnapshot()
	if snap.s3Client == nil {
		return nil, -1, fs.ErrNotExist
	}
	if headOnly {
		result, err := snap.s3Client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(snap.bucketName), Key: aws.String(key)})
		if err != nil {
			return nil, -1, remoteReadError(err)
		}
		return nil, aws.ToInt64(result.ContentLength), nil
	}
	result, err := snap.s3Client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(snap.bucketName), Key: aws.String(key)})
	if err != nil {
		return nil, -1, remoteReadError(err)
	}
	size := int64(-1)
	if result.ContentLength != nil {
		size = *result.ContentLength
	}
	return result.Body, size, nil
}

func remoteReadError(err error) error {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) && (apiErr.ErrorCode() == "NoSuchKey" || apiErr.ErrorCode() == "NotFound") {
		return fs.ErrNotExist
	}
	return err
}

// DeleteFile deletes a file from Cloudflare R2 or local disk using the same config snapshot.
func (s *StorageService) DeleteFile(ctx context.Context, fileKey string) error {
	cleanKey := strings.TrimSpace(strings.ReplaceAll(fileKey, "\\", "/"))
	if !validStorageKey(cleanKey) {
		return errors.New("fileKey tidak boleh dihapus")
	}

	root, err := os.OpenRoot(filepath.Join("public", "uploads", "lms"))
	if err == nil {
		defer root.Close()
		info, statErr := root.Lstat(filepath.FromSlash(cleanKey))
		if statErr == nil {
			if !info.Mode().IsRegular() {
				return errors.New("storage key bukan file biasa")
			}
			err := root.Remove(filepath.FromSlash(cleanKey))
			if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return statErr
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	snap := s.refreshSnapshot()
	if snap.s3Client != nil && snap.isR2Configured() {
		_, err := snap.s3Client.DeleteObject(ctx, &s3.DeleteObjectInput{
			Bucket: aws.String(snap.bucketName),
			Key:    aws.String(cleanKey),
		})
		return err
	}

	return nil
}
