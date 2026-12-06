package main

import (
	"archive/zip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dgraph-io/badger/v4"
	"golang.org/x/crypto/bcrypt"
)

const (
	backupVersion      = 2
	maxBackupBytes     = 512 << 20
	maxBackupFiles     = 20000
	maxBackupDBBytes   = 64 << 20
	backupDatabaseFile = "database.json"
	backupAssetPrefix  = "data/"
	restoreStagePrefix = ".simplemark-restore-"
	restoreMarker      = "restore-in-progress"
)

var backupMu sync.RWMutex

type backupEntry struct {
	Key   []byte `json:"key"`
	Value []byte `json:"value"`
}

type backupDatabase struct {
	Version int           `json:"version"`
	Entries []backupEntry `json:"entries"`
}

func backupAuthKey(key []byte) bool {
	return strings.HasPrefix(string(key), settingKeyPrefix+"auth_")
}

func checkInterruptedRestore(directory string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), restoreStagePrefix) {
			continue
		}
		marker := filepath.Join(directory, entry.Name(), restoreMarker)
		if _, err := os.Lstat(marker); err == nil {
			return fmt.Errorf("interrupted restore requires manual recovery; original files may be in %s", filepath.Join(directory, entry.Name(), "old"))
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func backupMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/backup" {
			backupMu.Lock()
			defer backupMu.Unlock()
		} else {
			backupMu.RLock()
			defer backupMu.RUnlock()
		}
		next.ServeHTTP(w, r)
	})
}

func backupHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := checkInterruptedRestore(dataDir); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	switch r.Method {
	case http.MethodGet:
		file, err := os.CreateTemp("", "simplemark-export-*.zip")
		if err != nil {
			http.Error(w, "Could not prepare backup: "+err.Error(), http.StatusInternalServerError)
			return
		}
		defer func() {
			file.Close()
			if err := os.Remove(file.Name()); err != nil {
				log.Printf("remove temporary backup: %v", err)
			}
		}()
		if err := writeBackup(file); err != nil {
			http.Error(w, "Could not create backup: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			http.Error(w, "Could not read backup: "+err.Error(), http.StatusInternalServerError)
			return
		}
		info, err := file.Stat()
		if err != nil || info.Size() > maxBackupBytes {
			http.Error(w, "Backup exceeds the size limit or could not be read", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="simplemark-backup.zip"`)
		http.ServeContent(w, r, "simplemark-backup.zip", time.Time{}, file)
	case http.MethodPost:
		if !sameOriginRequest(r) {
			http.Error(w, "Cross-origin request rejected", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBackupBytes+(1<<20))
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, "Could not read backup upload: "+err.Error(), http.StatusBadRequest)
			return
		}
		defer r.MultipartForm.RemoveAll()
		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "No backup file provided", http.StatusBadRequest)
			return
		}
		defer file.Close()
		temporary, err := os.CreateTemp("", "simplemark-upload-*.zip")
		if err != nil {
			http.Error(w, "Could not prepare backup upload: "+err.Error(), http.StatusInternalServerError)
			return
		}
		defer func() {
			temporary.Close()
			if err := os.Remove(temporary.Name()); err != nil {
				log.Printf("remove temporary upload: %v", err)
			}
		}()
		size, err := io.Copy(temporary, io.LimitReader(file, maxBackupBytes+1))
		if err != nil || size > maxBackupBytes {
			http.Error(w, "Backup upload is unreadable or exceeds the size limit", http.StatusBadRequest)
			return
		}
		reader, err := zip.NewReader(temporary, size)
		if err == nil {
			err = restoreBackup(reader)
		}
		if err != nil {
			log.Printf("backup restore failed: %v", err)
			http.Error(w, "Could not restore backup: "+err.Error(), http.StatusBadRequest)
			return
		}
		jsonOut(w, http.StatusOK, map[string]string{"status": "restored"})
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func writeBackup(output io.Writer) error {
	if err := validateBackupAuthentication(appStore.Snapshot().Settings); err != nil {
		return fmt.Errorf("authentication must be unlocked and migrated before export: %w", err)
	}
	database := backupDatabase{Version: backupVersion, Entries: []backupEntry{}}
	var estimatedSize int64
	appStore.mu.RLock()
	err := appStore.db.View(func(txn *badger.Txn) error {
		it := txn.NewIterator(badger.DefaultIteratorOptions)
		defer it.Close()
		for it.Rewind(); it.Valid(); it.Next() {
			key := it.Item().KeyCopy(nil)
			value, err := it.Item().ValueCopy(nil)
			if err != nil {
				return err
			}
			estimatedSize += int64(len(key)+len(value))*4/3 + 64
			if estimatedSize > maxBackupDBBytes {
				return errors.New("database exceeds backup size limit")
			}
			database.Entries = append(database.Entries, backupEntry{Key: key, Value: value})
		}
		return nil
	})
	appStore.mu.RUnlock()
	if err != nil {
		return err
	}
	appStore.mu.RLock()
	txn := appStore.db.NewTransaction(true)
	err = applyBackupEntries(txn, database)
	txn.Discard()
	appStore.mu.RUnlock()
	if err != nil {
		return fmt.Errorf("database cannot be restored in one transaction: %w", err)
	}
	raw, err := json.Marshal(database)
	if err != nil {
		return err
	}
	if len(raw) > maxBackupDBBytes {
		return errors.New("database exceeds backup size limit")
	}
	archive := zip.NewWriter(output)
	writer, err := archive.Create(backupDatabaseFile)
	if err != nil {
		return err
	}
	if _, err := writer.Write(raw); err != nil {
		return err
	}
	total, count := int64(len(raw)), 1
	err = filepath.WalkDir(dataDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(dataDir, path)
		if err != nil || relative == "." {
			return err
		}
		if relative == "badger" {
			return filepath.SkipDir
		}
		if strings.HasPrefix(strings.Split(relative, string(filepath.Separator))[0], restoreStagePrefix) {
			return fmt.Errorf("reserved restore staging path in data: %s", relative)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported data file: %s", relative)
		}
		count++
		total += info.Size()
		if count > maxBackupFiles || total > maxBackupBytes {
			return errors.New("data exceeds backup size or file count limit")
		}
		name := backupAssetPrefix + filepath.ToSlash(relative)
		if info.IsDir() {
			_, err = archive.Create(name + "/")
			return err
		}
		writer, err := archive.Create(name)
		if err != nil {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		written, copyErr := io.Copy(writer, io.LimitReader(file, info.Size()+1))
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if written != info.Size() {
			return fmt.Errorf("data file changed during backup: %s", relative)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return archive.Close()
}

func restoreBackup(archive *zip.Reader) error {
	if len(archive.File) > maxBackupFiles {
		return errors.New("too many backup files")
	}
	stage, err := os.MkdirTemp(dataDir, restoreStagePrefix+"*")
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			if err := os.RemoveAll(stage); err != nil {
				log.Printf("remove temporary restore files: %v", err)
			}
		}
	}()
	if err := os.WriteFile(filepath.Join(stage, restoreMarker), nil, 0600); err != nil {
		return err
	}
	assets := filepath.Join(stage, "new")
	old := filepath.Join(stage, "old")
	if err := os.Mkdir(assets, 0700); err != nil {
		return err
	}
	if err := os.Mkdir(old, 0700); err != nil {
		return err
	}
	seen := map[string]bool{}
	var database backupDatabase
	var total uint64
	foundDatabase := false
	for _, file := range archive.File {
		name := strings.TrimSuffix(file.Name, "/")
		if name == "" || strings.Contains(name, "\\") || !filepath.IsLocal(name) || filepath.ToSlash(filepath.Clean(name)) != name || seen[name] {
			return fmt.Errorf("invalid or duplicate backup path: %q", file.Name)
		}
		seen[name] = true
		if file.Mode()&os.ModeSymlink != 0 || (!file.FileInfo().IsDir() && !file.Mode().IsRegular()) {
			return fmt.Errorf("unsupported backup entry: %q", file.Name)
		}
		if file.UncompressedSize64 > maxBackupBytes || total > maxBackupBytes-file.UncompressedSize64 {
			return errors.New("backup exceeds uncompressed size limit")
		}
		total += file.UncompressedSize64
		if name == backupDatabaseFile {
			if file.FileInfo().IsDir() || file.UncompressedSize64 > maxBackupDBBytes {
				return errors.New("invalid backup database")
			}
			input, err := file.Open()
			if err != nil {
				return err
			}
			raw, readErr := io.ReadAll(io.LimitReader(input, maxBackupDBBytes+1))
			closeErr := input.Close()
			if readErr != nil {
				return readErr
			}
			if closeErr != nil {
				return closeErr
			}
			if len(raw) > maxBackupDBBytes {
				return errors.New("backup database exceeds size limit")
			}
			if err := json.Unmarshal(raw, &database); err != nil {
				return fmt.Errorf("invalid backup database: %w", err)
			}
			foundDatabase = true
			continue
		}
		if !strings.HasPrefix(name, backupAssetPrefix) {
			return fmt.Errorf("unknown backup entry: %q", file.Name)
		}
		relative := strings.TrimPrefix(name, backupAssetPrefix)
		if relative == "badger" || strings.HasPrefix(relative, "badger/") {
			return errors.New("backup contains a raw database directory")
		}
		if strings.HasPrefix(strings.Split(relative, "/")[0], restoreStagePrefix) {
			return errors.New("backup contains a reserved restore staging path")
		}
		target := filepath.Join(assets, filepath.FromSlash(relative))
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		input, err := file.Open()
		if err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			input.Close()
			return err
		}
		written, copyErr := io.Copy(output, io.LimitReader(input, int64(file.UncompressedSize64)+1))
		inputErr, outputErr := input.Close(), output.Close()
		if copyErr != nil {
			return copyErr
		}
		if inputErr != nil {
			return inputErr
		}
		if outputErr != nil {
			return outputErr
		}
		if written != int64(file.UncompressedSize64) {
			return errors.New("backup entry size mismatch")
		}
	}
	if !foundDatabase || (database.Version != 1 && database.Version != backupVersion) || database.Entries == nil {
		return errors.New("missing or unsupported backup database version")
	}
	if err := prepareBackupDatabase(&database); err != nil {
		return err
	}
	for _, name := range []string{"favicons", "backgrounds", "icons", "search-icons", "widget-icons"} {
		if err := os.MkdirAll(filepath.Join(assets, name), 0755); err != nil {
			return err
		}
	}
	if _, err := os.Lstat(filepath.Join(assets, filepath.Base(stage))); err == nil {
		return errors.New("backup conflicts with restore staging directory")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	err, rollbackFailed := restoreBackupData(database, assets, old, filepath.Base(stage))
	if rollbackFailed {
		cleanup = false
		return fmt.Errorf("%w; original files retained at %s", err, old)
	}
	if err == nil && database.Version == backupVersion {
		appStore.setEncryptionKey(nil)
		authSessions.clear()
	}
	return err
}

func restoreBackupData(database backupDatabase, assets, old, stageName string) (error, bool) {
	appStore.mu.Lock()
	defer appStore.mu.Unlock()
	txn := appStore.db.NewTransaction(true)
	defer txn.Discard()
	if err := applyBackupEntries(txn, database); err != nil {
		return err, false
	}
	loaded, err := readStoreState(txn)
	if err != nil {
		return fmt.Errorf("backup database is unreadable: %w", err), false
	}
	if err := validateNodeRecords(txn, loaded); err != nil {
		return fmt.Errorf("backup bookmark tree is invalid: %w", err), false
	}
	normalized := cloneState(loaded)
	setDefaults(&normalized)
	if err := validateEncryptedWidgetFields(normalized.Settings[widgetSettingsKey]); err != nil {
		return fmt.Errorf("backup widget settings are unreadable: %w", err), false
	}
	if _, err := parseSearchSites(normalized.Settings["search_sites"]); err != nil {
		return fmt.Errorf("backup search settings are unreadable: %w", err), false
	}
	if err := persistStateTxn(txn, &loaded, &normalized); err != nil {
		return err, false
	}
	existing, err := os.ReadDir(dataDir)
	if err != nil {
		return err, false
	}
	incoming, err := os.ReadDir(assets)
	if err != nil {
		return err, false
	}
	var movedOld, movedNew []string
	rollback := func(cause error) (error, bool) {
		var failures []string
		for i := len(movedNew) - 1; i >= 0; i-- {
			name := movedNew[i]
			if err := os.Rename(filepath.Join(dataDir, name), filepath.Join(assets, name)); err != nil {
				failures = append(failures, err.Error())
			}
		}
		for i := len(movedOld) - 1; i >= 0; i-- {
			name := movedOld[i]
			if err := os.Rename(filepath.Join(old, name), filepath.Join(dataDir, name)); err != nil {
				failures = append(failures, err.Error())
			}
		}
		if len(failures) > 0 {
			return fmt.Errorf("%w; rollback failed: %s", cause, strings.Join(failures, "; ")), true
		}
		return cause, false
	}
	for _, entry := range existing {
		if entry.Name() == "badger" || entry.Name() == stageName {
			continue
		}
		if err := os.Rename(filepath.Join(dataDir, entry.Name()), filepath.Join(old, entry.Name())); err != nil {
			return rollback(err)
		}
		movedOld = append(movedOld, entry.Name())
	}
	for _, entry := range incoming {
		if err := os.Rename(filepath.Join(assets, entry.Name()), filepath.Join(dataDir, entry.Name())); err != nil {
			return rollback(err)
		}
		movedNew = append(movedNew, entry.Name())
	}
	if err := txn.Commit(); err != nil {
		return rollback(err)
	}
	appStore.state = normalized
	return nil, false
}

func applyBackupEntries(txn *badger.Txn, database backupDatabase) error {
	seen := map[string]bool{}
	for _, entry := range database.Entries {
		key := string(entry.Key)
		if len(entry.Key) == 0 || seen[key] || (database.Version == 1 && backupAuthKey(entry.Key)) {
			return errors.New("invalid, duplicate, or authentication database key")
		}
		seen[key] = true
	}
	iterator := txn.NewIterator(badger.DefaultIteratorOptions)
	for iterator.Rewind(); iterator.Valid(); iterator.Next() {
		key := iterator.Item().KeyCopy(nil)
		if !(database.Version == 1 && backupAuthKey(key)) && !seen[string(key)] {
			if err := txn.Delete(key); err != nil {
				iterator.Close()
				return err
			}
		}
	}
	iterator.Close()
	for _, entry := range database.Entries {
		if err := txn.Set(entry.Key, entry.Value); err != nil {
			return err
		}
	}
	return nil
}

func validateBackupAuthentication(settings Settings) error {
	if settings["auth_enabled"] != "true" || settings["auth_crypto_version"] != "1" || settings["auth_rotation"] != "" {
		return errors.New("invalid or incomplete authentication metadata")
	}
	salt, err := base64.RawStdEncoding.DecodeString(settings["auth_crypto_salt"])
	if err != nil || len(salt) != 16 || !validEncryptedValue(settings["auth_username"]) {
		return errors.New("invalid authentication encryption metadata")
	}
	hash := settings["auth_password_hash"]
	if _, err := bcrypt.Cost([]byte(strings.TrimPrefix(hash, authenticationPasswordHashPrefix))); err != nil {
		return errors.New("invalid authentication password hash")
	}
	return validateEncryptedWidgetFields(settings[widgetSettingsKey])
}

func validEncryptedValue(value string) bool {
	if !strings.HasPrefix(value, widgetEncryptionPrefix) {
		return false
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(value, widgetEncryptionPrefix))
	return err == nil && len(raw) >= 12+16
}

func validateEncryptedWidgetFields(raw string) error {
	if raw == "" {
		return nil
	}
	var widgets []WidgetConfig
	if err := json.Unmarshal([]byte(raw), &widgets); err != nil {
		return err
	}
	for _, widget := range widgets {
		if widget.Href != "" && !validEncryptedValue(widget.Href) {
			return errors.New("widget URL is not encrypted")
		}
		for name, value := range widget.Options {
			if value != "" && (widgetFieldProtected(widget.Type, name) || strings.HasPrefix(value, widgetEncryptionPrefix)) && !validEncryptedValue(value) {
				return fmt.Errorf("widget option %q is not encrypted", name)
			}
		}
	}
	return nil
}

func prepareBackupDatabase(database *backupDatabase) error {
	settings := make(Settings)
	seen := make(map[string]bool)
	for i := range database.Entries {
		entry := &database.Entries[i]
		key := string(entry.Key)
		if key == "" || seen[key] || (database.Version == 1 && backupAuthKey(entry.Key)) {
			return errors.New("invalid or duplicate backup key")
		}
		seen[key] = true
		if strings.HasPrefix(key, settingKeyPrefix) {
			name := strings.TrimPrefix(key, settingKeyPrefix)
			if database.Version == 1 && name == widgetSettingsKey {
				key := appStore.encryptionKey()
				if len(key) == 0 {
					return errors.New("sign in before restoring a legacy backup")
				}
				encrypted, err := encodeWidgetFields(string(entry.Value), key, true)
				if err != nil {
					return fmt.Errorf("encrypt legacy widget settings: %w", err)
				}
				entry.Value = []byte(encrypted)
			}
			settings[name] = string(entry.Value)
		}
	}
	if database.Version == backupVersion {
		return validateBackupAuthentication(settings)
	}
	return nil
}
