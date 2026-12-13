package handler

import (
	"archive/zip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
)

const (
	maxBackupSize       = 500 * 1024 * 1024
	maxUnzippedSize     = 2 * 1024 * 1024 * 1024
	maxUnzippedFileSize = 500 * 1024 * 1024
	maxManifestSize     = 8 * 1024 * 1024
	maxBackupEntries    = 50000
)

const RestoreBodyLimit = "501M"

var restoreMu sync.Mutex

type backupManifest struct {
	Version   string            `json:"version"`
	CreatedAt string            `json:"created_at"`
	Files     map[string]string `json:"files"`
}

type backupDir struct {
	root   string
	prefix string
}

func mediaBackupDirs() []backupDir {
	return []backupDir{
		{config.GetPhotoPath(), "uploads/photos"},
		{config.GetAudioPath(), "uploads/audio"},
		{config.GetSignagePath(), "uploads/signage"},
		{filepath.Join("public", "uploads"), "uploads/files"},
		{config.GetUploadPath(), "uploads/bells"},
	}
}

func BackupDatabase(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		if config.IsMySQL() {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Backup otomatis hanya tersedia untuk SQLite. Untuk MySQL, gunakan mysqldump."})
		}

		work, err := os.MkdirTemp("", "niba-backup-*")
		if err != nil {
			return backupFailure(c, err)
		}
		defer os.RemoveAll(work)
		snapshot := filepath.Join(work, "database.db")
		if _, err := db.ExecContext(c.Request().Context(), "VACUUM INTO ?", snapshot); err != nil {
			return backupFailure(c, err)
		}

		archivePath := filepath.Join(work, "backup.zip")
		if err := writeBackup(archivePath, snapshot); err != nil {
			return backupFailure(c, err)
		}
		c.Response().Header().Set("Cache-Control", "no-store")
		c.Response().Header().Set(echo.HeaderContentType, "application/zip")
		return c.Attachment(archivePath, "backup_smkniba_"+time.Now().Format("2006-01-02_15-04-05")+".zip")
	}
}

func backupFailure(c echo.Context, err error) error {
	c.Logger().Errorf("SQLite backup: %v", err)
	return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membuat backup SQLite dan media lokal."})
}

func writeBackup(archivePath, snapshot string) (retErr error) {
	out, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, out.Close()) }()
	archive := zip.NewWriter(out)
	manifest := backupManifest{"3.1", time.Now().UTC().Format(time.RFC3339), make(map[string]string)}
	var total int64
	addFile := func(source, name string) error {
		f, err := os.Open(source)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > maxUnzippedFileSize || total+info.Size() > maxUnzippedSize || len(manifest.Files)+1 >= maxBackupEntries {
			return fmt.Errorf("file di luar batas backup: %s", name)
		}
		entry, err := archive.Create(name)
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(entry, h), io.LimitReader(f, maxUnzippedFileSize+1))
		if err != nil {
			return err
		}
		if n != info.Size() {
			return fmt.Errorf("ukuran file berubah selama backup: %s", name)
		}
		total += n
		manifest.Files[name] = hex.EncodeToString(h.Sum(nil))
		return nil
	}
	if err := addFile(snapshot, "database.db"); err != nil {
		return err
	}
	seenRoots := make(map[string]bool)
	for _, dir := range mediaBackupDirs() {
		if dir.root == "" {
			continue
		}
		if _, err := os.Stat(dir.root); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		root, err := filepath.Abs(dir.root)
		if err != nil {
			return err
		}
		if seenRoots[root] {
			continue
		}
		seenRoots[root] = true
		err = filepath.WalkDir(dir.root, func(file string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if file != dir.root && isMediaTemporary(entry.Name()) {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(dir.root, file)
			if err != nil {
				return err
			}
			return addFile(file, dir.prefix+"/"+filepath.ToSlash(rel))
		})
		if err != nil {
			return err
		}
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	if len(data) > maxManifestSize || total+int64(len(data)) > maxUnzippedSize {
		return errors.New("manifest melampaui batas ukuran backup")
	}
	entry, err := archive.Create("manifest.json")
	if err != nil {
		return err
	}
	if _, err := entry.Write(data); err != nil {
		return err
	}
	if err := archive.Close(); err != nil {
		return err
	}
	info, err := out.Stat()
	if err != nil {
		return err
	}
	if info.Size() > maxBackupSize {
		return errors.New("arsip melebihi batas restore 500 MB")
	}
	return out.Sync()
}

func isMediaTemporary(name string) bool {
	return strings.HasPrefix(name, ".niba-restore-") ||
		(strings.HasSuffix(name, ".tmp") && (strings.HasPrefix(name, ".upload_") || strings.HasPrefix(name, ".tts_")))
}

func pendingRestorePath() string {
	return config.GetDBConfig().Path + ".restore-pending.zip"
}

// RestoreDatabase validates the upload and queues it for the next startup.
// The running server and its database pool continue to serve requests.
func RestoreDatabase(_ *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		if config.IsMySQL() {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Restore otomatis hanya tersedia untuk SQLite."})
		}
		if !restoreMu.TryLock() {
			return c.JSON(http.StatusConflict, map[string]string{"message": "Proses persiapan restore sedang berlangsung."})
		}
		defer restoreMu.Unlock()

		pending := pendingRestorePath()
		if _, err := os.Lstat(pending); !errors.Is(err, fs.ErrNotExist) {
			if err != nil {
				return err
			}
			return c.JSON(http.StatusConflict, map[string]string{"message": "Restore sudah dijadwalkan. Restart server untuk menerapkannya."})
		}
		file, err := c.FormFile("backup_file")
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "Ukuran request restore melebihi batas")
			}
			var echoErr *echo.HTTPError
			if errors.As(err, &echoErr) && echoErr.Code == http.StatusRequestEntityTooLarge {
				return err
			}
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "File backup tidak ditemukan atau tidak valid."})
		}
		if file.Size > maxBackupSize {
			return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "Ukuran file backup maksimal 500 MB")
		}
		upload, err := saveRestoreUpload(file, filepath.Dir(pending))
		if err != nil {
			return err
		}
		defer os.Remove(upload)

		if err := readBackup(upload, false); err != nil {
			c.Logger().Warnf("SQLite backup rejected: %v", err)
			return c.JSON(http.StatusBadRequest, map[string]string{"status": "error", "message": "Backup tidak valid: " + err.Error()})
		}
		if err := os.Rename(upload, pending); err != nil {
			return err
		}
		return c.JSON(http.StatusAccepted, map[string]string{
			"status": "pending", "message": "Backup tervalidasi. Restart server untuk menerapkan pemulihan.",
		})
	}
}

func saveRestoreUpload(file *multipart.FileHeader, dir string) (string, error) {
	in, err := file.Open()
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.CreateTemp(dir, ".niba-restore-upload-*")
	if err != nil {
		return "", err
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, maxBackupSize+1))
	err = errors.Join(copyErr, out.Sync(), out.Close())
	if err != nil || n > maxBackupSize {
		_ = os.Remove(out.Name())
		if err != nil {
			return "", err
		}
		return "", echo.NewHTTPError(http.StatusRequestEntityTooLarge, "Ukuran file backup maksimal 500 MB")
	}
	return out.Name(), nil
}

// ApplyPendingRestore must run before opening the database or starting workers.
func ApplyPendingRestore() (retErr error) {
	if config.IsMySQL() {
		return nil
	}
	pending := pendingRestorePath()
	if _, err := os.Stat(pending); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	lock := pending + ".lock"
	if err := os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("gagal mengunci restore %q: %w", lock, err)
	}
	defer func() { retErr = errors.Join(retErr, os.Remove(lock)) }()
	return readBackup(pending, true)
}

type restoreEntry struct {
	file   *zip.File
	target backupDir
	name   string
}

func readBackup(archivePath string, apply bool) error {
	info, err := os.Stat(archivePath)
	if err != nil {
		return err
	}
	if info.Size() > maxBackupSize {
		return errors.New("ukuran arsip melebihi 500 MB")
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return errors.New("format ZIP tidak valid")
	}
	defer archive.Close()
	if len(archive.File) > maxBackupEntries {
		return errors.New("jumlah file dalam arsip melampaui batas")
	}
	var manifest backupManifest
	var manifestPresent bool
	var total uint64
	var entries []restoreEntry
	var database *zip.File
	seen := make(map[string]bool)
	targets := mediaBackupDirs()
	dbPath := config.GetDBConfig().Path
	dbTarget := backupDir{root: filepath.Dir(dbPath)}
	for _, f := range archive.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if f.FileInfo().IsDir() {
			continue
		}
		if !fs.ValidPath(name) || name == "." || strings.Contains(name, ":") {
			return fmt.Errorf("path traversal ilegal atau nama arsip tidak valid: %q", name)
		}
		if !f.Mode().IsRegular() {
			return fmt.Errorf("tipe file arsip tidak valid: %q", name)
		}
		if seen[name] {
			return fmt.Errorf("file ganda di dalam arsip: %q", name)
		}
		seen[name] = true
		if f.UncompressedSize64 > maxUnzippedFileSize || total+f.UncompressedSize64 > maxUnzippedSize {
			return errors.New("ukuran isi arsip melampaui batas")
		}
		total += f.UncompressedSize64
		switch name {
		case "database.db":
			database = f
		case "manifest.json":
			if f.UncompressedSize64 > maxManifestSize {
				return errors.New("manifest melebihi batas ukuran")
			}
			if err := readManifest(f, &manifest); err != nil {
				return err
			}
			manifestPresent = true
		default:
			for _, target := range targets {
				if rel, ok := strings.CutPrefix(name, target.prefix+"/"); ok && target.root != "" && !isMediaTemporary(path.Base(rel)) {
					if !filepath.IsLocal(filepath.FromSlash(rel)) {
						return fmt.Errorf("path media tidak valid: %q", name)
					}
					entries = append(entries, restoreEntry{f, target, filepath.FromSlash(rel)})
					break
				}
			}
		}
	}
	if database == nil {
		return errors.New("database.db tidak ditemukan")
	}
	if manifestPresent && (len(manifest.Files) != len(entries)+1 || len(seen)-1 != len(entries)+1) {
		return errors.New("daftar file tidak cocok dengan manifest")
	}

	stage, err := os.MkdirTemp("", "niba-restore-check-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	candidate := filepath.Join(stage, "candidate.db")
	out, err := os.Create(candidate)
	if err != nil {
		return err
	}
	err = errors.Join(checkBackupEntry(database, out, manifest.Files, manifestPresent), out.Close())
	if err != nil {
		return err
	}
	if err := validateCandidateSQLite(candidate); err != nil {
		return err
	}
	if !apply {
		for _, entry := range entries {
			if err := checkBackupEntry(entry.file, io.Discard, manifest.Files, manifestPresent); err != nil {
				return err
			}
		}
		return nil
	}
	// Read and verify every entry before replacing any active file.
	plan := append(entries, restoreEntry{database, dbTarget, filepath.Base(dbPath)})
	if err := applyRestorePlan(plan, dbPath, manifest, manifestPresent); err != nil {
		return err
	}
	// Close the archive before removing it on Windows.
	if err := archive.Close(); err != nil {
		return err
	}
	return os.Remove(archivePath)
}

func readManifest(file *zip.File, manifest *backupManifest) error {
	src, err := file.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	data, err := io.ReadAll(io.LimitReader(src, maxManifestSize+1))
	if err != nil {
		return err
	}
	if len(data) > maxManifestSize || json.Unmarshal(data, manifest) != nil || manifest.Files == nil {
		return errors.New("manifest backup tidak valid")
	}
	return nil
}

func checkBackupEntry(file *zip.File, dst io.Writer, hashes map[string]string, verify bool) error {
	src, err := file.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(src, maxUnzippedFileSize+1))
	if err != nil {
		return err
	}
	if n > maxUnzippedFileSize || uint64(n) != file.UncompressedSize64 {
		return fmt.Errorf("ukuran file arsip tidak cocok: %s", file.Name)
	}
	if verify && !strings.EqualFold(hashes[file.Name], hex.EncodeToString(hash.Sum(nil))) {
		return fmt.Errorf("checksum file tidak cocok: %s", file.Name)
	}
	return nil
}

type restoreRoot struct {
	root *os.Root
	temp string
}

type restoreChange struct {
	target   *restoreRoot
	name     string
	staged   string
	previous string
	moved    bool
	applied  bool
}

func applyRestorePlan(entries []restoreEntry, dbPath string, manifest backupManifest, verify bool) (retErr error) {
	roots := make(map[string]*restoreRoot)
	keepRollback := false
	defer func() {
		for _, target := range roots {
			if !keepRollback {
				_ = target.root.RemoveAll(target.temp)
			}
			_ = target.root.Close()
		}
	}()

	getRoot := func(dir string) (*restoreRoot, error) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, err
		}
		if roots[abs] != nil {
			return roots[abs], nil
		}
		root, err := os.OpenRoot(abs)
		if err != nil {
			return nil, err
		}
		temp, err := os.MkdirTemp(abs, ".niba-restore-*")
		if err != nil {
			root.Close()
			return nil, err
		}
		target := &restoreRoot{root, filepath.Base(temp)}
		roots[abs] = target
		return target, nil
	}

	var changes []restoreChange
	seen := make(map[string]bool)
	dbRoot, err := getRoot(filepath.Dir(dbPath))
	if err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		name := filepath.Base(dbPath) + suffix
		changes = append(changes, restoreChange{target: dbRoot, name: name, previous: filepath.Join(dbRoot.temp, name)})
		seen[filepath.Join(dbRoot.root.Name(), name)] = true
	}
	for i, entry := range entries {
		target, err := getRoot(entry.target.root)
		if err != nil {
			return err
		}
		destination := filepath.Join(target.root.Name(), entry.name)
		if seen[destination] {
			return fmt.Errorf("tujuan restore ganda: %s", destination)
		}
		seen[destination] = true
		staged := filepath.Join(target.temp, fmt.Sprintf("new-%d", i))
		out, err := target.root.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		err = errors.Join(checkBackupEntry(entry.file, out, manifest.Files, verify), out.Sync(), out.Close())
		if err != nil {
			return err
		}
		changes = append(changes, restoreChange{
			target: target, name: entry.name, staged: staged,
			previous: filepath.Join(target.temp, fmt.Sprintf("old-%d", i)),
		})
	}
	defer func() {
		if retErr == nil {
			return
		}
		for i := len(changes) - 1; i >= 0; i-- {
			change := changes[i]
			if change.applied {
				if err := change.target.root.Remove(change.name); err != nil {
					keepRollback = true
					retErr = errors.Join(retErr, err)
				}
			}
			if change.moved {
				if err := change.target.root.Rename(change.previous, change.name); err != nil {
					keepRollback = true
					retErr = errors.Join(retErr, err)
				}
			}
		}
	}()
	for i := range changes {
		change := &changes[i]
		root := change.target.root
		if err := root.MkdirAll(filepath.Dir(change.name), 0755); err != nil {
			return err
		}
		info, err := root.Lstat(change.name)
		if err == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("tujuan restore bukan file biasa: %s", change.name)
			}
			if err := root.Rename(change.name, change.previous); err != nil {
				return err
			}
			change.moved = true
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if change.staged != "" {
			if err := root.Rename(change.staged, change.name); err != nil {
				return err
			}
			change.applied = true
		}
	}
	return nil
}

func validateCandidateSQLite(file string) error {
	dsn := "file:" + (&url.URL{Path: filepath.ToSlash(file)}).EscapedPath() + "?mode=ro&immutable=1"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	var integrity string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil {
		return err
	}
	if integrity != "ok" {
		return errors.New("integrity_check SQLite gagal")
	}
	for _, table := range []string{"students", "attendance_logs", "schema_migrations"} {
		var exists int
		if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&exists); err != nil {
			return err
		}
		if exists != 1 {
			return fmt.Errorf("tabel wajib %s tidak ditemukan", table)
		}
	}
	return nil
}
