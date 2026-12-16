package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/dgraph-io/badger/v4"
	nethtml "golang.org/x/net/html"
	"golang.org/x/net/publicsuffix"
)

const nodeKeyPrefix = "node:"
const settingKeyPrefix = "setting:"
const nextIDKey = "meta:next-id"
const defaultSearchSites = `[{"url":"https://chatgpt.com/?q=%s&hints=reason,search","enabled":true,"default":false},{"url":"https://claude.ai/new?q=%s","enabled":true,"default":false},{"url":"https://www.google.com/search?q=%s","enabled":true,"default":true}]`
const legacyChatGPTSearchURL = "https://chat.openai.com/?q=%s&hints=reason,search"
const maxDBEntryKeyBytes = 1024
const maxDBEntryValueBytes = 1 << 20
const maxDBPageSize = 100

type Node struct {
	ID        int64  `json:"id"`
	ParentID  *int64 `json:"parentId"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	URL       string `json:"url,omitempty"`
	Icon      string `json:"icon,omitempty"`
	Favicon   string `json:"favicon,omitempty"`
	SortOrder int    `json:"sortOrder"`
}

type Settings map[string]string

type SearchSite struct {
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
	Default bool   `json:"default"`
}

type AppState struct {
	Nodes    map[int64]Node `json:"nodes"`
	Settings Settings       `json:"settings"`
	NextID   int64          `json:"nextId"`
}

type Store struct {
	db        *badger.DB
	mu        sync.RWMutex
	state     AppState
	keyMu     sync.RWMutex
	widgetKey []byte
}

var appStore *Store
var dataDir, faviconDir, backgroundDir, iconDir, searchIconDir, widgetIconDir string
var searchIconMu sync.Mutex

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func defaultState() AppState {
	return AppState{
		Nodes:  make(map[int64]Node),
		NextID: 1,
		Settings: Settings{
			"background": "", "background_mode": "color", "background_color": "#111827",
			"background_opacity": "100", "wallpaper_brightness": "100", "glass_enabled": "true", "glass_blur": "16",
			"glass_color": "#1f2937", "glass_opacity": "55", "bookmark_text_color": "#ffffff",
			"folder_text_color": "#ffffff", "default_icon": "", "web_icon": "",
			"bookmark_spacing": "normal", "bookmark_panel_height": "100", "bookmark_position": "top",
			"search_sites": defaultSearchSites,
			"widget_pages": "0", "widget_icon_style": "colored", "widget_font_size": "15",
			"widget_refresh_interval": "10",
			"toggle_bookmark_folders": "false",
			"auth_enabled":            "false", "auth_username": "", "auth_password_hash": "",
		},
	}
}

func cloneState(state AppState) AppState {
	clone := AppState{
		Nodes:    make(map[int64]Node, len(state.Nodes)),
		Settings: make(Settings, len(state.Settings)),
		NextID:   state.NextID,
	}
	for id, node := range state.Nodes {
		if node.ParentID != nil {
			parentID := *node.ParentID
			node.ParentID = &parentID
		}
		clone.Nodes[id] = node
	}
	for key, value := range state.Settings {
		clone.Settings[key] = value
	}
	return clone
}

func (store *Store) Update(change func(*AppState) error) error {
	store.mu.Lock()
	defer store.mu.Unlock()

	next := cloneState(store.state)
	if err := change(&next); err != nil {
		return err
	}
	if err := persistState(store.db, &store.state, &next); err != nil {
		return err
	}
	store.state = next
	return nil
}

func (store *Store) Snapshot() AppState {
	store.mu.RLock()
	defer store.mu.RUnlock()
	return cloneState(store.state)
}

func (store *Store) Node(id int64) (Node, bool) {
	store.mu.RLock()
	defer store.mu.RUnlock()
	node, ok := store.state.Nodes[id]
	return node, ok
}

func openStore(path string) (*Store, error) {
	// Compact pending updates on clean shutdown so the next startup can
	// reclaim obsolete values even on low-write installations.
	options := badger.DefaultOptions(filepath.Join(path, "badger")).
		WithValueLogFileSize(64 << 20).
		WithCompactL0OnClose(true).
		WithLogger(nil)
	db, err := badger.Open(options)
	if err != nil {
		return nil, err
	}
	var loaded AppState
	err = db.View(func(txn *badger.Txn) error {
		var readErr error
		loaded, readErr = readStoreState(txn)
		return readErr
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	store := &Store{db: db}
	store.state = cloneState(loaded)
	setDefaults(&store.state)
	if err := persistState(db, &loaded, &store.state); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func readStoreState(txn *badger.Txn) (AppState, error) {
	loaded := defaultState()
	iterator := txn.NewIterator(badger.DefaultIteratorOptions)
	defer iterator.Close()
	for iterator.Seek([]byte(nodeKeyPrefix)); iterator.ValidForPrefix([]byte(nodeKeyPrefix)); iterator.Next() {
		var node Node
		if err := iterator.Item().Value(func(value []byte) error {
			return json.Unmarshal(value, &node)
		}); err != nil {
			return AppState{}, err
		}
		loaded.Nodes[node.ID] = node
	}
	for iterator.Seek([]byte(settingKeyPrefix)); iterator.ValidForPrefix([]byte(settingKeyPrefix)); iterator.Next() {
		key := strings.TrimPrefix(string(iterator.Item().Key()), settingKeyPrefix)
		if err := iterator.Item().Value(func(value []byte) error {
			loaded.Settings[key] = string(value)
			return nil
		}); err != nil {
			return AppState{}, err
		}
	}
	if item, err := txn.Get([]byte(nextIDKey)); err == nil {
		if err := item.Value(func(value []byte) error {
			nextID, err := strconv.ParseInt(string(value), 10, 64)
			if err == nil {
				loaded.NextID = nextID
			}
			return err
		}); err != nil {
			return AppState{}, err
		}
	} else if !errors.Is(err, badger.ErrKeyNotFound) {
		return AppState{}, err
	}
	return loaded, nil
}

func validateNodeRecords(txn *badger.Txn, state AppState) error {
	if state.NextID < 1 || state.NextID == math.MaxInt64 {
		return errors.New("invalid next bookmark ID")
	}
	iterator := txn.NewIterator(badger.DefaultIteratorOptions)
	defer iterator.Close()
	for iterator.Seek([]byte(nodeKeyPrefix)); iterator.ValidForPrefix([]byte(nodeKeyPrefix)); iterator.Next() {
		key := string(iterator.Item().Key())
		var node Node
		if err := iterator.Item().Value(func(value []byte) error {
			return json.Unmarshal(value, &node)
		}); err != nil {
			return fmt.Errorf("invalid node %q: %w", key, err)
		}
		if node.ID <= 0 || node.ID == math.MaxInt64 || key != nodeKey(node.ID) {
			return fmt.Errorf("node key %q does not match a valid node ID", key)
		}
		if node.Kind != "folder" && node.Kind != "bookmark" {
			return fmt.Errorf("node %d has an invalid kind", node.ID)
		}
	}
	done := make(map[int64]bool, len(state.Nodes))
	for id := range state.Nodes {
		path := make(map[int64]bool)
		for current := id; !done[current]; {
			if path[current] {
				return fmt.Errorf("bookmark tree contains a cycle at node %d", current)
			}
			path[current] = true
			node := state.Nodes[current]
			if node.ParentID == nil {
				break
			}
			parent, exists := state.Nodes[*node.ParentID]
			if !exists || parent.Kind != "folder" {
				return fmt.Errorf("node %d has a missing or non-folder parent", current)
			}
			current = *node.ParentID
		}
		for visited := range path {
			done[visited] = true
		}
	}
	return nil
}

func persistState(db *badger.DB, previous, next *AppState) error {
	return db.Update(func(txn *badger.Txn) error {
		return persistStateTxn(txn, previous, next)
	})
}

func persistStateTxn(txn *badger.Txn, previous, next *AppState) error {
	for id := range previous.Nodes {
		if _, exists := next.Nodes[id]; !exists {
			if err := txn.Delete([]byte(nodeKey(id))); err != nil {
				return err
			}
		}
	}
	for id, node := range next.Nodes {
		old, exists := previous.Nodes[id]
		if exists && equalNode(old, node) {
			continue
		}
		serialized, err := json.Marshal(node)
		if err != nil {
			return err
		}
		if err := txn.Set([]byte(nodeKey(id)), serialized); err != nil {
			return err
		}
	}
	for key := range previous.Settings {
		if _, exists := next.Settings[key]; !exists {
			if err := txn.Delete([]byte(settingKeyPrefix + key)); err != nil {
				return err
			}
		}
	}
	for key, value := range next.Settings {
		if previous.Settings[key] != value {
			if err := txn.Set([]byte(settingKeyPrefix+key), []byte(value)); err != nil {
				return err
			}
		}
	}
	if previous.NextID != next.NextID {
		return txn.Set([]byte(nextIDKey), []byte(strconv.FormatInt(next.NextID, 10)))
	}
	return nil
}

func nodeKey(id int64) string {
	return nodeKeyPrefix + strconv.FormatInt(id, 10)
}

func equalNode(a, b Node) bool {
	return a.ID == b.ID && sameParent(a.ParentID, b.ParentID) && a.Kind == b.Kind &&
		a.Name == b.Name && a.URL == b.URL && a.Icon == b.Icon &&
		a.Favicon == b.Favicon && a.SortOrder == b.SortOrder
}

func setDefaults(state *AppState) {
	defaults := defaultState()
	if state.NextID < 1 {
		state.NextID = 1
	}
	for key, value := range defaults.Settings {
		if _, exists := state.Settings[key]; !exists {
			state.Settings[key] = value
		}
	}
	if sites, err := parseSearchSites(state.Settings["search_sites"]); err == nil {
		for index := range sites {
			if sites[index].URL == legacyChatGPTSearchURL {
				sites[index].URL = "https://chatgpt.com/?q=%s&hints=reason,search"
			}
		}
		if serialized, err := json.Marshal(sites); err == nil {
			state.Settings["search_sites"] = string(serialized)
		}
	}
	for id, node := range state.Nodes {
		if node.ID == 0 {
			node.ID = id
			state.Nodes[id] = node
		}
		if id >= state.NextID {
			state.NextID = id + 1
		}
	}
}

func main() {
	if err := runServer(); err != nil {
		log.Fatal(err)
	}
}

func runServer() error {
	dataDir = env("DATA_DIR", "/data")
	faviconDir = filepath.Join(dataDir, "favicons")
	backgroundDir = filepath.Join(dataDir, "backgrounds")
	iconDir = filepath.Join(dataDir, "icons")
	searchIconDir = filepath.Join(dataDir, "search-icons")
	widgetIconDir = filepath.Join(dataDir, "widget-icons")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return err
	}
	if err := checkInterruptedRestore(dataDir); err != nil {
		return err
	}
	for _, directory := range []string{faviconDir, backgroundDir, iconDir, searchIconDir, widgetIconDir} {
		if err := os.MkdirAll(directory, 0755); err != nil {
			return err
		}
	}
	var err error
	appStore, err = openStore(dataDir)
	if err != nil {
		return err
	}
	defer appStore.db.Close()
	registerAuthResetSignal()
	go func() {
		backupMu.RLock()
		defer backupMu.RUnlock()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if err := syncWidgetIcons(ctx, widgetIconDir); err != nil {
			log.Printf("widget icon cache sync failed: %v", err)
		}
	}()

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir("/app")))
	mux.HandleFunc("/login", loginHandler)
	mux.HandleFunc("/setup", setupHandler)
	mux.HandleFunc("/logout", logoutHandler)
	mux.HandleFunc("/{$}", applicationPage("index.html"))
	mux.HandleFunc("/db", applicationPage("db.html"))
	mux.HandleFunc("/api/db/entries", dbEntriesHandler)
	mux.HandleFunc("/api/db/entry", dbEntryHandler)
	mux.HandleFunc("/api/nodes", nodesHandler)
	mux.HandleFunc("/api/nodes/reorder", reorderHandler)
	mux.HandleFunc("/api/nodes/", nodeHandler)
	mux.HandleFunc("/api/settings", settingsHandler)
	mux.HandleFunc("/api/docker/", dockerHandler)
	mux.HandleFunc("/api/widgets/catalog", widgetCatalogHandler)
	mux.HandleFunc("/api/widgets", widgetConfigsHandler)
	mux.HandleFunc("/api/widgets/", widgetHandler)
	mux.HandleFunc("/api/search-site-icon", searchSiteIconHandler)
	mux.HandleFunc("/api/backgrounds", backgroundListHandler)
	mux.HandleFunc("/api/backgrounds/", backgroundHandler)
	mux.HandleFunc("/api/icons", iconUploadHandler)
	mux.HandleFunc("/api/icons/folder", folderIconUploadHandler)
	mux.HandleFunc("/api/import", importHandler)
	mux.HandleFunc("/api/import/replace", importHandler)
	mux.HandleFunc("/api/export", exportHandler)
	mux.HandleFunc("/api/backup", backupHandler)
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("/app/static"))))
	mux.Handle("/backgrounds/", imageFileHandler("/backgrounds/", backgroundDir))
	mux.Handle("/favicons/", imageFileHandler("/favicons/", faviconDir))
	mux.Handle("/icons/", imageFileHandler("/icons/", iconDir))

	go func() {
		backupMu.RLock()
		defer backupMu.RUnlock()
		refreshMissingFavicons()
	}()
	port := env("PORT", "8090")
	log.Printf("Simplemark listening on http://0.0.0.0:%s", port)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	server := &http.Server{Addr: "0.0.0.0:" + port, Handler: withDockerTerminal(backupMiddleware(authenticationMiddleware(mux)))}
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.ListenAndServe() }()
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		maintainDatabase(ctx, ticker.C, appStore.db.RunValueLogGC)
	}()
	defer func() { stop(); <-done }()
	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func applicationPage(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		data := struct{ AssetVersion int64 }{authSessions.assetVersion(r)}
		if err := pageTemplates.ExecuteTemplate(w, name, data); err != nil {
			log.Printf("render %s: %v", name, err)
		}
	}
}

func jsonOut(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func imageResponseHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

type imageResponseWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (w *imageResponseWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	mediaType, _, _ := mime.ParseMediaType(w.Header().Get("Content-Type"))
	if !strings.HasPrefix(mediaType, "image/") && (mediaType != "" || status != http.StatusNotModified) {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *imageResponseWriter) Write(body []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func imageFileHandler(prefix, directory string) http.Handler {
	files := http.StripPrefix(prefix, http.FileServer(http.Dir(directory)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		imageResponseHeaders(w)
		files.ServeHTTP(&imageResponseWriter{ResponseWriter: w}, r)
	})
}

func serveImageFile(w http.ResponseWriter, r *http.Request, filename string) {
	imageResponseHeaders(w)
	http.ServeFile(&imageResponseWriter{ResponseWriter: w}, r, filename)
}

type dbEntry struct {
	Key         string `json:"key"`
	ValueBase64 string `json:"valueBase64"`
}

func dbEntriesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	prefix := r.URL.Query().Get("prefix")
	cursor := r.URL.Query().Get("cursor")
	if !utf8.ValidString(prefix) || !utf8.ValidString(cursor) || (cursor != "" && !strings.HasPrefix(cursor, prefix)) {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid database key prefix or cursor"})
		return
	}
	limit := 50
	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > maxDBPageSize {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Page size must be between 1 and 100"})
			return
		}
		limit = parsed
	}

	usage := databaseUsage(appStore.db.Opts().Dir)
	appStore.mu.RLock()
	defer appStore.mu.RUnlock()
	entries := make([]dbEntry, 0, limit)
	nextCursor := ""
	hasMore := false
	err := appStore.db.View(func(txn *badger.Txn) error {
		iterator := txn.NewIterator(badger.DefaultIteratorOptions)
		defer iterator.Close()
		start := []byte(prefix)
		if cursor != "" {
			start = []byte(cursor)
		}
		iterator.Seek(start)
		if cursor != "" && iterator.Valid() && string(iterator.Item().Key()) == cursor {
			iterator.Next()
		}
		for iterator.ValidForPrefix([]byte(prefix)) {
			item := iterator.Item()
			key := item.KeyCopy(nil)
			if !utf8.Valid(key) {
				return errors.New("database contains a key that is not valid UTF-8")
			}
			value, err := item.ValueCopy(nil)
			if err != nil {
				return err
			}
			if len(entries) == limit {
				hasMore = true
				break
			}
			entries = append(entries, dbEntry{Key: string(key), ValueBase64: base64.StdEncoding.EncodeToString(value)})
			nextCursor = string(key)
			iterator.Next()
		}
		return nil
	})
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	jsonOut(w, http.StatusOK, map[string]any{
		"diskUsage": usage, "entries": entries, "nextCursor": nextCursor, "hasMore": hasMore,
	})
}

var (
	errDBEntryNotFound = errors.New("database entry not found")
	errDBEntryExists   = errors.New("database entry already exists")
	errDBEntryInvalid  = errors.New("invalid database entry")
)

func validDBEntryKey(key string) bool {
	return key != "" && len(key) <= maxDBEntryKeyBytes && utf8.ValidString(key)
}

func writeDBEntry(store *Store, originalKey, key string, value []byte) error {
	if !validDBEntryKey(key) || (originalKey != "" && !validDBEntryKey(originalKey)) {
		return fmt.Errorf("%w: keys must be valid UTF-8 and between 1 and 1024 bytes", errDBEntryInvalid)
	}
	if protectedDBKey(key) || protectedDBKey(originalKey) {
		return fmt.Errorf("%w: authentication and widget records cannot be edited directly", errDBEntryInvalid)
	}
	store.mu.Lock()
	defer store.mu.Unlock()

	txn := store.db.NewTransaction(true)
	defer txn.Discard()
	if originalKey == "" {
		if _, err := txn.Get([]byte(key)); err == nil {
			return errDBEntryExists
		} else if !errors.Is(err, badger.ErrKeyNotFound) {
			return err
		}
	} else {
		if _, err := txn.Get([]byte(originalKey)); errors.Is(err, badger.ErrKeyNotFound) {
			return errDBEntryNotFound
		} else if err != nil {
			return err
		}
		if originalKey != key {
			if _, err := txn.Get([]byte(key)); err == nil {
				return errDBEntryExists
			} else if !errors.Is(err, badger.ErrKeyNotFound) {
				return err
			}
			if err := txn.Delete([]byte(originalKey)); err != nil {
				return err
			}
		}
	}
	if err := txn.Set([]byte(key), value); err != nil {
		return err
	}
	loaded, err := readStoreState(txn)
	if err != nil {
		return fmt.Errorf("%w: edit would make application data unreadable: %v", errDBEntryInvalid, err)
	}
	if err := validateNodeRecords(txn, loaded); err != nil {
		return fmt.Errorf("%w: %v", errDBEntryInvalid, err)
	}
	normalized := cloneState(loaded)
	setDefaults(&normalized)
	if err := persistStateTxn(txn, &loaded, &normalized); err != nil {
		return err
	}
	if err := txn.Commit(); err != nil {
		return err
	}
	store.state = normalized
	return nil
}

func deleteDBEntry(store *Store, key string) error {
	if !validDBEntryKey(key) {
		return fmt.Errorf("%w: keys must be valid UTF-8 and between 1 and 1024 bytes", errDBEntryInvalid)
	}
	if protectedDBKey(key) {
		return fmt.Errorf("%w: authentication and widget records cannot be deleted directly", errDBEntryInvalid)
	}
	store.mu.Lock()
	defer store.mu.Unlock()

	txn := store.db.NewTransaction(true)
	defer txn.Discard()
	if _, err := txn.Get([]byte(key)); errors.Is(err, badger.ErrKeyNotFound) {
		return errDBEntryNotFound
	} else if err != nil {
		return err
	}
	if err := txn.Delete([]byte(key)); err != nil {
		return err
	}
	loaded, err := readStoreState(txn)
	if err != nil {
		return fmt.Errorf("%w: edit would make application data unreadable: %v", errDBEntryInvalid, err)
	}
	if err := validateNodeRecords(txn, loaded); err != nil {
		return fmt.Errorf("%w: %v", errDBEntryInvalid, err)
	}
	normalized := cloneState(loaded)
	setDefaults(&normalized)
	if err := persistStateTxn(txn, &loaded, &normalized); err != nil {
		return err
	}
	if err := txn.Commit(); err != nil {
		return err
	}
	store.state = normalized
	return nil
}

func protectedDBKey(key string) bool {
	return strings.HasPrefix(key, settingKeyPrefix+"auth_") || key == settingKeyPrefix+widgetSettingsKey
}

func dbEntryErrorStatus(err error) int {
	switch {
	case errors.Is(err, errDBEntryNotFound):
		return http.StatusNotFound
	case errors.Is(err, errDBEntryExists):
		return http.StatusConflict
	case errors.Is(err, errDBEntryInvalid):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func dbEntryHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodDelete {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2*maxDBEntryValueBytes)
	if r.Method == http.MethodPut {
		var input struct {
			OriginalKey string `json:"originalKey"`
			Key         string `json:"key"`
			ValueBase64 string `json:"valueBase64"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		value, err := base64.StdEncoding.DecodeString(input.ValueBase64)
		if err != nil || len(value) > maxDBEntryValueBytes {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Value must be valid base64 of at most 1 MiB"})
			return
		}
		if err := writeDBEntry(appStore, input.OriginalKey, input.Key, value); err != nil {
			jsonOut(w, dbEntryErrorStatus(err), map[string]string{"error": err.Error()})
			return
		}
		jsonOut(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	var input struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	if err := deleteDBEntry(appStore, input.Key); err != nil {
		jsonOut(w, dbEntryErrorStatus(err), map[string]string{"error": err.Error()})
		return
	}
	jsonOut(w, http.StatusOK, map[string]bool{"ok": true})
}

func normalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	return raw
}

func validBookmarkURL(raw string) bool {
	parsed, err := url.ParseRequestURI(raw)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func sortedNodes(state AppState) []Node {
	nodes := make([]Node, 0, len(state.Nodes))
	for _, node := range state.Nodes {
		nodes = append(nodes, node)
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].ParentID == nil && nodes[j].ParentID != nil {
			return true
		}
		if nodes[i].ParentID != nil && nodes[j].ParentID == nil {
			return false
		}
		if nodes[i].ParentID != nil && *nodes[i].ParentID != *nodes[j].ParentID {
			return *nodes[i].ParentID < *nodes[j].ParentID
		}
		if nodes[i].SortOrder != nodes[j].SortOrder {
			return nodes[i].SortOrder < nodes[j].SortOrder
		}
		return nodes[i].ID < nodes[j].ID
	})
	return nodes
}

func nextSortOrder(state *AppState, parentID *int64) int {
	order := 0
	for _, node := range state.Nodes {
		if sameParent(node.ParentID, parentID) && node.SortOrder >= order {
			order = node.SortOrder + 1
		}
	}
	return order
}

func sameParent(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func validateParent(state *AppState, parentID *int64) error {
	if parentID == nil {
		return nil
	}
	parent, exists := state.Nodes[*parentID]
	if !exists || parent.Kind != "folder" {
		return errors.New("parent must be an existing folder")
	}
	return nil
}

func nodesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		jsonOut(w, http.StatusOK, sortedNodes(appStore.Snapshot()))
		return
	}
	if r.Method == http.MethodDelete {
		var removed []Node
		err := appStore.Update(func(state *AppState) error {
			removed = make([]Node, 0, len(state.Nodes))
			for _, node := range state.Nodes {
				removed = append(removed, node)
			}
			state.Nodes = make(map[int64]Node)
			return nil
		})
		if err != nil {
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		removeFavicons(removed)
		jsonOut(w, http.StatusOK, map[string]int{"count": len(removed)})
		return
	}
	if r.Method != http.MethodPost {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var input Node
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Favicon = ""
	if input.Name == "" || (input.Kind != "bookmark" && input.Kind != "folder") {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Name and valid kind are required"})
		return
	}
	if input.Kind == "bookmark" {
		input.URL = normalizeURL(input.URL)
		if !validBookmarkURL(input.URL) {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "A valid http or https URL is required"})
			return
		}
		input.Icon = ""
	} else {
		input.URL = ""
	}

	var created Node
	err := appStore.Update(func(state *AppState) error {
		if err := validateParent(state, input.ParentID); err != nil {
			return err
		}
		created = input
		created.ID = state.NextID
		created.SortOrder = nextSortOrder(state, input.ParentID)
		state.NextID++
		state.Nodes[created.ID] = created
		return nil
	})
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if created.Kind == "bookmark" {
		if err := refreshFavicon(created.ID, created.URL); err != nil {
			log.Printf("favicon refresh failed for bookmark %d: %v", created.ID, err)
		}
		created, _ = appStore.Node(created.ID)
	}
	jsonOut(w, http.StatusCreated, created)
}

func isDescendant(state AppState, nodeID, ancestorID int64) bool {
	current := nodeID
	seen := map[int64]bool{}
	for {
		if current == ancestorID {
			return true
		}
		if seen[current] {
			return false
		}
		seen[current] = true
		node, exists := state.Nodes[current]
		if !exists || node.ParentID == nil {
			return false
		}
		current = *node.ParentID
	}
}

func collectSubtree(state *AppState, id int64, removed *[]Node) error {
	children := make(map[int64][]int64)
	for childID, node := range state.Nodes {
		if node.ParentID != nil {
			children[*node.ParentID] = append(children[*node.ParentID], childID)
		}
	}
	seen := map[int64]bool{}
	pending := []int64{id}
	var ids []int64
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[current] {
			return fmt.Errorf("bookmark tree contains a cycle at node %d", current)
		}
		seen[current] = true
		ids = append(ids, current)
		pending = append(pending, children[current]...)
	}
	for _, current := range ids {
		if node, exists := state.Nodes[current]; exists {
			*removed = append(*removed, node)
			delete(state.Nodes, current)
		}
	}
	return nil
}

func removeFavicons(nodes []Node) {
	for _, node := range nodes {
		if filename := storedFilePath(node.Favicon); filename != "" {
			removeFaviconFile(filename)
		}
	}
}

func removeFaviconFile(filename string) {
	if err := os.Remove(filename); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("remove favicon %q: %v", filename, err)
	}
}

func storedFilePath(relative string) string {
	relative = strings.TrimPrefix(relative, "/")
	if !strings.HasPrefix(relative, "favicons/") {
		return ""
	}
	clean := filepath.FromSlash(strings.TrimPrefix(relative, "favicons/"))
	if !filepath.IsLocal(clean) || filepath.Clean(clean) != clean {
		return ""
	}
	filename := filepath.Join(faviconDir, clean)
	if !safeFaviconPath(filename) {
		return ""
	}
	return filename
}

func safeFaviconPath(filename string) bool {
	relative, err := filepath.Rel(faviconDir, filename)
	if err != nil || !filepath.IsLocal(relative) || relative == "." {
		return false
	}
	current := faviconDir
	parts := append([]string{""}, strings.Split(relative, string(filepath.Separator))...)
	for index, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 ||
			(index < len(parts)-1 && !info.IsDir()) ||
			(index == len(parts)-1 && !info.Mode().IsRegular()) {
			return false
		}
	}
	return true
}

func nodeHandler(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/nodes/")
	parts := strings.Split(path, "/")
	if len(parts) == 2 && parts[1] == "favicon" {
		id, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid node id"})
			return
		}
		node, exists := appStore.Node(id)
		if !exists || node.Kind != "bookmark" {
			jsonOut(w, http.StatusNotFound, map[string]string{"error": "Bookmark not found"})
			return
		}
		if r.Method != http.MethodPost {
			jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		if err := refreshFavicon(id, node.URL); err != nil {
			jsonOut(w, http.StatusOK, map[string]any{"favicon": faviconFor(id), "found": false})
			return
		}
		jsonOut(w, http.StatusOK, map[string]any{"favicon": faviconFor(id), "found": true})
		return
	}
	if len(parts) != 1 {
		http.NotFound(w, r)
		return
	}
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid node id"})
		return
	}
	current, exists := appStore.Node(id)
	if !exists {
		jsonOut(w, http.StatusNotFound, map[string]string{"error": "Not found"})
		return
	}
	switch r.Method {
	case http.MethodDelete:
		var removed []Node
		err := appStore.Update(func(state *AppState) error {
			if _, exists := state.Nodes[id]; !exists {
				return errors.New("not found")
			}
			return collectSubtree(state, id, &removed)
		})
		if err != nil {
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		removeFavicons(removed)
		jsonOut(w, http.StatusOK, map[string]bool{"ok": true})
	case http.MethodPut:
		var raw map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
			return
		}
		var input Node
		bytes, _ := json.Marshal(raw)
		if err := json.Unmarshal(bytes, &input); err != nil {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid node"})
			return
		}
		if _, provided := raw["parentId"]; !provided {
			input.ParentID = current.ParentID
		}
		if _, provided := raw["name"]; !provided || strings.TrimSpace(input.Name) == "" {
			input.Name = current.Name
		}
		if input.Kind == "" {
			input.Kind = current.Kind
		}
		if input.Kind != "bookmark" && input.Kind != "folder" {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid kind"})
			return
		}
		if input.Kind == "bookmark" {
			if _, provided := raw["url"]; !provided {
				input.URL = current.URL
			}
			input.URL = normalizeURL(input.URL)
			if !validBookmarkURL(input.URL) {
				jsonOut(w, http.StatusBadRequest, map[string]string{"error": "A valid http or https URL is required"})
				return
			}
			input.Icon = ""
		} else {
			input.URL = ""
			if _, provided := raw["icon"]; !provided {
				input.Icon = current.Icon
			}
		}
		var removed []Node
		var updated Node
		err := appStore.Update(func(state *AppState) error {
			if err := validateParent(state, input.ParentID); err != nil {
				return err
			}
			if input.ParentID != nil && (*input.ParentID == id || isDescendant(*state, *input.ParentID, id)) {
				return errors.New("a folder cannot be moved inside itself")
			}
			if current.Kind == "folder" && input.Kind == "bookmark" {
				for childID, child := range state.Nodes {
					if child.ParentID != nil && *child.ParentID == id {
						if err := collectSubtree(state, childID, &removed); err != nil {
							return err
						}
					}
				}
			}
			updated = Node{
				ID: id, ParentID: input.ParentID, Kind: input.Kind, Name: input.Name,
				URL: input.URL, Icon: input.Icon, Favicon: current.Favicon,
				SortOrder: current.SortOrder,
			}
			if updated.URL != current.URL || updated.Name != current.Name || !sameParent(updated.ParentID, current.ParentID) {
				updated.Favicon = ""
				removed = append(removed, current)
			}
			state.Nodes[id] = updated
			return nil
		})
		if err != nil {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		removeFavicons(removed)
		if err := reconcileFavicons(); err != nil {
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if updated.Kind == "bookmark" && (updated.URL != current.URL || updated.Favicon == "") {
			if err := refreshFavicon(id, updated.URL); err != nil {
				log.Printf("favicon refresh failed for bookmark %d: %v", id, err)
			}
		}
		updated, _ = appStore.Node(id)
		jsonOut(w, http.StatusOK, updated)
	default:
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func slug(value string) string {
	re := regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
	value = strings.Trim(re.ReplaceAllString(strings.ToLower(strings.TrimSpace(value)), "-"), "-")
	if value == "" {
		return "untitled"
	}
	return value
}

func faviconPath(state AppState, node Node, extension string) (string, error) {
	ancestors := []string{}
	seen := map[int64]bool{node.ID: true}
	for parent := node.ParentID; parent != nil; {
		if seen[*parent] {
			return "", fmt.Errorf("bookmark tree contains a cycle at node %d", *parent)
		}
		seen[*parent] = true
		parentNode, exists := state.Nodes[*parent]
		if !exists {
			break
		}
		ancestors = append([]string{slug(parentNode.Name)}, ancestors...)
		parent = parentNode.ParentID
	}
	if extension == "" {
		extension = ".ico"
	}
	if !strings.HasPrefix(extension, ".") {
		extension = "." + extension
	}
	parts := append([]string{faviconDir}, ancestors...)
	parts = append(parts, fmt.Sprintf("%s-%d%s", slug(node.Name), node.ID, extension))
	return filepath.Join(parts...), nil
}

func faviconFor(id int64) string {
	node, exists := appStore.Node(id)
	if !exists {
		return ""
	}
	return node.Favicon
}

func faviconExtension(contentType, rawURL string) string {
	mediaType, _, _ := mime.ParseMediaType(contentType)
	if !strings.HasPrefix(mediaType, "image/") {
		mediaType = mime.TypeByExtension(filepath.Ext(rawURL))
	}
	if extensions, err := mime.ExtensionsByType(mediaType); err == nil {
		for _, extension := range extensions {
			switch extension {
			case ".ico", ".png", ".gif", ".jpg", ".jpeg", ".svg", ".webp":
				return extension
			}
		}
	}
	parsed, _ := url.Parse(rawURL)
	switch strings.ToLower(filepath.Ext(parsed.Path)) {
	case ".ico", ".png", ".gif", ".jpg", ".jpeg", ".svg", ".webp":
		return strings.ToLower(filepath.Ext(parsed.Path))
	default:
		return ".ico"
	}
}

func faviconCandidates(documentURL string, body []byte) []string {
	pageURL, err := url.Parse(documentURL)
	if err != nil {
		return nil
	}
	baseURL := pageURL
	document, err := nethtml.Parse(strings.NewReader(string(body)))
	if err == nil {
		var icons []string
		var baseHref string
		var walk func(*nethtml.Node)
		walk = func(node *nethtml.Node) {
			if node.Type == nethtml.ElementNode {
				switch strings.ToLower(node.Data) {
				case "base":
					if baseHref == "" {
						baseHref = attribute(node, "href")
					}
				case "link":
					if strings.Contains(strings.ToLower(attribute(node, "rel")), "icon") {
						if target, parseErr := url.Parse(attribute(node, "href")); parseErr == nil {
							icons = append(icons, target.String())
						}
					}
				}
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
		walk(document)
		if target, parseErr := url.Parse(baseHref); baseHref != "" && parseErr == nil {
			baseURL = pageURL.ResolveReference(target)
		}
		candidates := make([]string, 0, len(icons)+4)
		seen := make(map[string]bool)
		appendCandidate := func(raw string, reference *url.URL) {
			target, parseErr := url.Parse(raw)
			if parseErr != nil {
				return
			}
			target = reference.ResolveReference(target)
			if (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" || seen[target.String()] {
				return
			}
			seen[target.String()] = true
			candidates = append(candidates, target.String())
		}
		for _, icon := range icons {
			appendCandidate(icon, baseURL)
		}
		for _, path := range []string{"/favicon.ico", "/favicon.png", "/favicon.svg", "/apple-touch-icon.png"} {
			appendCandidate(path, pageURL)
		}
		return candidates
	}

	candidates := make([]string, 0, 4)
	for _, path := range []string{"/favicon.ico", "/favicon.png", "/favicon.svg", "/apple-touch-icon.png"} {
		candidates = append(candidates, pageURL.ResolveReference(&url.URL{Path: path}).String())
	}
	return candidates
}

func faviconMediaType(contentType string, body []byte) string {
	mediaType, _, _ := mime.ParseMediaType(contentType)
	if strings.HasPrefix(mediaType, "image/") {
		return mediaType
	}
	detectedType, _, _ := mime.ParseMediaType(http.DetectContentType(body))
	if strings.HasPrefix(detectedType, "image/") {
		return detectedType
	}
	if mediaType != "text/html" && len(body) >= 4 &&
		body[0] == 0x00 && body[1] == 0x00 && body[2] == 0x01 && body[3] == 0x00 {
		return "image/x-icon"
	}
	if mediaType != "text/html" && strings.Contains(strings.ToLower(string(body)), "<svg") {
		return "image/svg+xml"
	}
	return mediaType
}

func faviconImage(contentType string, body []byte) bool {
	return strings.HasPrefix(faviconMediaType(contentType, body), "image/")
}

func faviconRequest(ctx context.Context, client *http.Client, target, referer, accept string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Simplemark/1.0; +https://github.com/thetaylorlee/simplemark)")
	request.Header.Set("Accept", accept)
	request.Header.Set("Accept-Language", "en-US,en;q=0.9")
	if referer != "" {
		request.Header.Set("Referer", referer)
	}
	return client.Do(request)
}

func fetchFavicon(rawURL string) ([]byte, string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, "", errors.New("favicon URL must use http or https")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 8 * time.Second}
	candidates := faviconCandidates(rawURL, nil)
	if response, requestErr := faviconRequest(ctx, client, rawURL, "", "text/html,application/xhtml+xml"); requestErr == nil {
		if response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices {
			body, readErr := io.ReadAll(io.LimitReader(response.Body, 512*1024))
			documentURL := rawURL
			if response.Request != nil && response.Request.URL != nil {
				documentURL = response.Request.URL.String()
			}
			if readErr == nil {
				candidates = faviconCandidates(documentURL, body)
			}
		}
		response.Body.Close()
	}
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			break
		}
		response, requestErr := faviconRequest(ctx, client, candidate, rawURL, "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8")
		if requestErr != nil {
			continue
		}
		contentType := response.Header.Get("Content-Type")
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 512*1024))
		response.Body.Close()
		if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices ||
			readErr != nil || len(body) == 0 || !faviconImage(contentType, body) {
			continue
		}
		return body, faviconExtension(faviconMediaType(contentType, body), candidate), nil
	}
	return nil, "", errors.New("no favicon found")
}

func refreshFavicon(id int64, rawURL string) error {
	body, extension, err := fetchFavicon(rawURL)
	if err != nil {
		return err
	}
	var oldPath string
	err = appStore.Update(func(state *AppState) error {
		node, exists := state.Nodes[id]
		if !exists || node.Kind != "bookmark" || node.URL != rawURL {
			return errors.New("bookmark changed while refreshing its favicon")
		}
		oldPath = storedFilePath(node.Favicon)
		destination, err := faviconPath(*state, node, extension)
		if err != nil {
			return err
		}
		if !safeFaviconPath(destination) {
			return errors.New("unsafe favicon destination")
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
			return err
		}
		if !safeFaviconPath(destination) {
			return errors.New("unsafe favicon destination")
		}
		if err := os.WriteFile(destination, body, 0644); err != nil {
			return err
		}
		relative, err := filepath.Rel(dataDir, destination)
		if err != nil {
			return err
		}
		node.Favicon = "/" + filepath.ToSlash(relative)
		state.Nodes[id] = node
		return nil
	})
	if err != nil {
		return err
	}
	current, _ := appStore.Node(id)
	newPath := storedFilePath(current.Favicon)
	if oldPath != "" && oldPath != newPath {
		removeFaviconFile(oldPath)
	}
	return nil
}

func refreshMissingFavicons() {
	const workers = 4
	nodes := appStore.Snapshot().Nodes
	jobs := make(chan Node)
	var wait sync.WaitGroup
	for range workers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for node := range jobs {
				if err := refreshFavicon(node.ID, node.URL); err != nil {
					log.Printf("favicon refresh failed for bookmark %d: %v", node.ID, err)
				}
			}
		}()
	}
	for _, node := range nodes {
		if node.Kind == "bookmark" && node.Favicon == "" {
			jobs <- node
		}
	}
	close(jobs)
	wait.Wait()
}

func reconcileFavicons() error {
	state := appStore.Snapshot()
	type move struct {
		id   int64
		from string
		to   string
		uri  string
	}
	moves := []move{}
	for id, node := range state.Nodes {
		if node.Kind != "bookmark" || node.Favicon == "" {
			continue
		}
		oldPath := storedFilePath(node.Favicon)
		extension := filepath.Ext(oldPath)
		destination, err := faviconPath(state, node, extension)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(dataDir, destination)
		if err != nil {
			return err
		}
		newURI := "/" + filepath.ToSlash(relative)
		if node.Favicon != newURI {
			moves = append(moves, move{id: id, from: oldPath, to: destination, uri: newURI})
		}
	}
	for index := range moves {
		item := &moves[index]
		if item.from == "" {
			item.uri = ""
			continue
		}
		if _, err := os.Stat(item.from); errors.Is(err, os.ErrNotExist) {
			item.uri = ""
			continue
		} else if err != nil {
			return err
		}
		if !safeFaviconPath(item.to) {
			return errors.New("unsafe favicon destination")
		}
		if err := os.MkdirAll(filepath.Dir(item.to), 0755); err != nil {
			return err
		}
		if !safeFaviconPath(item.to) {
			return errors.New("unsafe favicon destination")
		}
		if err := os.Rename(item.from, item.to); err != nil {
			return err
		}
	}
	return appStore.Update(func(state *AppState) error {
		for _, item := range moves {
			node, exists := state.Nodes[item.id]
			if exists {
				node.Favicon = item.uri
				state.Nodes[item.id] = node
			}
		}
		return nil
	})
}

func reorderHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var input struct {
		ParentID *int64  `json:"parentId"`
		IDs      []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	err := appStore.Update(func(state *AppState) error {
		if err := validateParent(state, input.ParentID); err != nil {
			return err
		}
		seen := map[int64]bool{}
		for index, id := range input.IDs {
			node, exists := state.Nodes[id]
			if !exists || seen[id] {
				return errors.New("invalid or duplicate node id")
			}
			if input.ParentID != nil && (*input.ParentID == id || isDescendant(*state, *input.ParentID, id)) {
				return errors.New("a folder cannot be moved inside itself")
			}
			seen[id] = true
			node.ParentID = input.ParentID
			node.SortOrder = index
			state.Nodes[id] = node
		}
		return nil
	})
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := reconcileFavicons(); err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	jsonOut(w, http.StatusOK, map[string]bool{"ok": true})
}

func appearanceTheme(settings Settings) string {
	switch settings["appearance_theme"] {
	case "neumorphism":
		return "material"
	case "glass", "material", "minimal", "none":
		return settings["appearance_theme"]
	}
	if settings["glass_enabled"] == "true" {
		return "glass"
	}
	return "none"
}

func settingsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		settings, err := publicSettings(appStore.Snapshot().Settings)
		if err != nil {
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Authentication settings are locked"})
			return
		}
		jsonOut(w, http.StatusOK, settings)
		return
	}
	if r.Method != http.MethodPut {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var input Settings
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON"})
		return
	}
	authInput := make(Settings)
	for _, key := range []string{"auth_enabled", "auth_username", "auth_password", "auth_current_password"} {
		if value, exists := input[key]; exists {
			authInput[key] = value
			delete(input, key)
		}
	}
	if brightness, exists := input["wallpaper_brightness"]; exists {
		value, err := strconv.Atoi(brightness)
		if err != nil || value < 0 || value > 200 {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Wallpaper brightness must be between 0 and 200"})
			return
		}
		input["wallpaper_brightness"] = strconv.Itoa(value)
	}
	if rawSites, exists := input["search_sites"]; exists {
		sites, err := parseSearchSites(rawSites)
		if err != nil {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		normalized, err := json.Marshal(sites)
		if err != nil {
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		input["search_sites"] = string(normalized)
	}
	if pages, exists := input["widget_pages"]; exists {
		count, err := strconv.Atoi(pages)
		if err != nil || count < 0 || count > maxWidgetPage {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Additional widget pages must be between 0 and 4"})
			return
		}
		input["widget_pages"] = strconv.Itoa(count)
	}
	if toggle, exists := input["toggle_bookmark_folders"]; exists && toggle != "true" && toggle != "false" {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Bookmark folder toggle must be true or false"})
		return
	}
	if spacing, exists := input["bookmark_spacing"]; exists && spacing != "normal" && spacing != "compact" {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Bookmark spacing must be normal or compact"})
		return
	}
	if position, exists := input["bookmark_position"]; exists && position != "top" && position != "bottom" {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Bookmark position must be top or bottom"})
		return
	}
	if height, exists := input["bookmark_panel_height"]; exists {
		value, err := strconv.Atoi(height)
		if err != nil || value < 30 || value > 100 {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Bookmarks area height must be between 30 and 100"})
			return
		}
		input["bookmark_panel_height"] = strconv.Itoa(value)
	}
	if style, exists := input["widget_icon_style"]; exists && style != "colored" && style != "light" && style != "dark" {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Widget icon style must be colored, light, or dark"})
		return
	}
	if fontSize, exists := input["widget_font_size"]; exists {
		size, err := strconv.Atoi(fontSize)
		if err != nil || size < 13 || size > 18 {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Widget font size must be between 13 and 18"})
			return
		}
		input["widget_font_size"] = strconv.Itoa(size)
	}
	if interval, exists := input["widget_refresh_interval"]; exists {
		seconds, err := strconv.Atoi(interval)
		if err != nil || seconds < 1 || seconds > 3600 {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Widget refresh interval must be between 1 and 3600 seconds"})
			return
		}
		input["widget_refresh_interval"] = strconv.Itoa(seconds)
	}
	if err := validateDockerSettings(input); err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if theme, exists := input["appearance_theme"]; exists {
		if theme == "neumorphism" {
			theme = "material"
			input["appearance_theme"] = theme
		}
		switch theme {
		case "glass", "material", "minimal", "none":
			input["glass_enabled"] = strconv.FormatBool(theme == "glass")
		default:
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid appearance theme"})
			return
		}
	}
	for _, key := range []string{"appearance_accent", "folder_monochrome_color"} {
		if color, exists := input[key]; exists && safeLoginColor(color, "") == "" {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid appearance color"})
			return
		}
	}
	for key, max := range map[string]int{"appearance_radius": 28, "appearance_depth": 100} {
		if value, exists := input[key]; exists {
			number, err := strconv.Atoi(value)
			if err != nil || number < 0 || number > max {
				jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid appearance control value"})
				return
			}
			input[key] = strconv.Itoa(number)
		}
	}
	allowed := map[string]bool{
		"appearance_theme": true, "appearance_accent": true, "appearance_radius": true, "appearance_depth": true, "folder_monochrome_color": true,
		"docker_log_keywords": true,
		"docker_enabled":      true, "docker_log_lines": true,
		"background": true, "background_mode": true, "background_color": true,
		"background_opacity": true, "wallpaper_brightness": true, "glass_enabled": true, "glass_blur": true,
		"glass_color": true, "glass_opacity": true, "bookmark_text_color": true,
		"folder_text_color": true, "bookmark_spacing": true, "bookmark_panel_height": true, "bookmark_position": true, "default_icon": true, "web_icon": true,
		"search_sites": true, "widget_pages": true, "toggle_bookmark_folders": true,
		"widget_icon_style": true, "widget_font_size": true, "widget_refresh_interval": true,
	}
	for _, key := range monitoringFlags {
		allowed[key] = true
	}
	if enabled, exists := authInput["auth_enabled"]; exists && enabled != "true" {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Authentication cannot be disabled"})
		return
	}
	current, err := publicSettings(appStore.Snapshot().Settings)
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Authentication settings are locked"})
		return
	}
	username, hasUsername := authInput["auth_username"]
	if !hasUsername {
		username = current["auth_username"]
	}
	authChanged := authInput["auth_password"] != "" || (hasUsername && strings.TrimSpace(username) != current["auth_username"])
	if authChanged {
		if err := rotateAuthentication(strings.TrimSpace(username), authInput["auth_current_password"], authInput["auth_password"]); err != nil {
			var authErr *authenticationSettingsError
			if errors.As(err, &authErr) {
				jsonOut(w, http.StatusBadRequest, map[string]string{"error": authErr.Error()})
			} else {
				log.Printf("change authentication: %v", err)
				jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not change authentication"})
			}
			return
		}
	}
	err = appStore.Update(func(state *AppState) error {
		for key, value := range input {
			if allowed[key] {
				state.Settings[key] = value
			}
		}
		return nil
	})
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if authChanged {
		jsonOut(w, http.StatusOK, map[string]string{"status": "authentication updated"})
		return
	}
	settings, err := publicSettings(appStore.Snapshot().Settings)
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Authentication settings are locked"})
		return
	}
	jsonOut(w, http.StatusOK, settings)
}

func parseSearchSites(raw string) ([]SearchSite, error) {
	var sites []SearchSite
	if err := json.Unmarshal([]byte(raw), &sites); err != nil || sites == nil {
		return nil, errors.New("Search sites must be a JSON array")
	}
	defaultIndex := -1
	for index := range sites {
		template := strings.TrimSpace(sites[index].URL)
		if !strings.Contains(template, "%s") {
			return nil, errors.New("Each search URL must include the %s query placeholder")
		}
		parsed, err := url.ParseRequestURI(strings.ReplaceAll(template, "%s", "simplemark-query"))
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, errors.New("Each search URL must be an absolute HTTP or HTTPS URL")
		}
		sites[index].URL = template
		if sites[index].Default {
			if !sites[index].Enabled || defaultIndex >= 0 {
				return nil, errors.New("Choose one enabled search site as the default")
			}
			defaultIndex = index
		}
	}
	if defaultIndex < 0 {
		for index, site := range sites {
			if !site.Enabled {
				continue
			}
			parsed, _ := url.Parse(strings.ReplaceAll(site.URL, "%s", "simplemark-query"))
			if strings.EqualFold(parsed.Hostname(), "www.google.com") || strings.EqualFold(parsed.Hostname(), "google.com") {
				defaultIndex = index
				break
			}
			if defaultIndex < 0 {
				defaultIndex = index
			}
		}
		if defaultIndex >= 0 {
			sites[defaultIndex].Default = true
		}
	}
	return sites, nil
}

func searchSiteIconHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	target, err := url.Parse(strings.TrimSpace(r.URL.Query().Get("origin")))
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" ||
		target.User != nil || (target.Path != "" && target.Path != "/") || target.RawQuery != "" || target.Fragment != "" {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid search site origin"})
		return
	}
	origin := strings.ToLower(target.Scheme + "://" + target.Host)
	sites, err := parseSearchSites(appStore.Snapshot().Settings["search_sites"])
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	allowed := false
	for _, site := range sites {
		if !site.Enabled {
			continue
		}
		siteURL, _ := url.Parse(strings.ReplaceAll(site.URL, "%s", "simplemark-query"))
		if strings.EqualFold(siteURL.Scheme+"://"+siteURL.Host, origin) {
			allowed = true
			break
		}
	}
	if !allowed {
		jsonOut(w, http.StatusNotFound, map[string]string{"error": "Search site is not enabled"})
		return
	}

	hash := sha256.Sum256([]byte(origin))
	cachePrefix := filepath.Join(searchIconDir, hex.EncodeToString(hash[:]))
	searchIconMu.Lock()
	defer searchIconMu.Unlock()
	if matches, err := filepath.Glob(cachePrefix + ".*"); err == nil && len(matches) > 0 {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		serveImageFile(w, r, matches[0])
		return
	}
	body, extension, err := fetchFavicon(origin + "/")
	if err != nil {
		jsonOut(w, http.StatusNotFound, map[string]string{"error": "Could not retrieve search site icon"})
		return
	}
	if err := os.MkdirAll(searchIconDir, 0755); err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	filename := cachePrefix + extension
	if err := os.WriteFile(filename, body, 0644); err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	serveImageFile(w, r, filename)
}

func backgroundListHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		entries, err := os.ReadDir(backgroundDir)
		if err != nil {
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		names := []string{}
		for _, entry := range entries {
			if !entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
		jsonOut(w, http.StatusOK, names)
		return
	}
	if r.Method != http.MethodPost {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "No file"})
		return
	}
	defer file.Close()
	name := filepath.Base(header.Filename)
	if name == "." || name == "" {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid filename"})
		return
	}
	destination, err := os.Create(filepath.Join(backgroundDir, name))
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer destination.Close()
	if _, err := io.Copy(destination, io.LimitReader(file, 25*1024*1024)); err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	jsonOut(w, http.StatusOK, map[string]string{"name": name})
}

func backgroundHandler(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(strings.TrimPrefix(r.URL.Path, "/api/backgrounds/"))
	if r.Method != http.MethodDelete {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	if err := os.Remove(filepath.Join(backgroundDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	err := appStore.Update(func(state *AppState) error {
		if state.Settings["background"] == name {
			state.Settings["background"] = ""
		}
		return nil
	})
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	jsonOut(w, http.StatusOK, map[string]bool{"ok": true})
}

func folderIconUploadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxWidgetCustomIconBytes+64*1024)
	file, _, err := r.FormFile("file")
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Select an image no larger than 5 MB"})
		return
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maxWidgetCustomIconBytes+1))
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Could not read icon"})
		return
	}
	ext, _, err := validateWidgetCustomIcon(body)
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	iconURL, err := storeFolderIcon(body, ext)
	if err != nil {
		log.Printf("store folder icon: %v", err)
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not store folder icon"})
		return
	}
	jsonOut(w, http.StatusOK, map[string]string{"url": iconURL})
}

func storeFolderIcon(body []byte, ext string) (string, error) {
	file, err := os.CreateTemp(iconDir, "folder-*"+ext)
	if err != nil {
		return "", err
	}
	_, writeErr := file.Write(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return "/icons/" + filepath.Base(file.Name()), nil
}

func iconUploadHandler(w http.ResponseWriter, r *http.Request) {
	file, header, err := r.FormFile("file")
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "No file"})
		return
	}
	defer file.Close()
	name := filepath.Base(header.Filename)
	if name == "." || name == "" {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid filename"})
		return
	}
	destination, err := os.Create(filepath.Join(iconDir, name))
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer destination.Close()
	if _, err := io.Copy(destination, io.LimitReader(file, 5*1024*1024)); err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	jsonOut(w, http.StatusOK, map[string]string{"name": name, "url": "/icons/" + url.PathEscape(name)})
}

func textContent(node *nethtml.Node) string {
	var builder strings.Builder
	var visit func(*nethtml.Node)
	visit = func(current *nethtml.Node) {
		if current.Type == nethtml.TextNode {
			builder.WriteString(current.Data)
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(node)
	return strings.TrimSpace(builder.String())
}

func attribute(node *nethtml.Node, name string) string {
	for _, attr := range node.Attr {
		if strings.EqualFold(attr.Key, name) {
			return attr.Val
		}
	}
	return ""
}

func findTag(node *nethtml.Node, tag string) *nethtml.Node {
	if node.Type == nethtml.ElementNode && strings.EqualFold(node.Data, tag) {
		return node
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if found := findTag(child, tag); found != nil {
			return found
		}
	}
	return nil
}

func directChild(node *nethtml.Node, tag string) *nethtml.Node {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == nethtml.ElementNode && strings.EqualFold(child.Data, tag) {
			return child
		}
	}
	return nil
}

func importHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	replace := r.URL.Path == "/api/import/replace"
	file, _, err := r.FormFile("file")
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "No file"})
		return
	}
	defer file.Close()
	const maxImportBytes = 25 * 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(file, maxImportBytes+1))
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Could not read bookmark file"})
		return
	}
	if len(data) > maxImportBytes {
		jsonOut(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Bookmark file exceeds 25 MiB"})
		return
	}
	document, err := nethtml.Parse(strings.NewReader(string(data)))
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid HTML"})
		return
	}
	rootDL := findTag(document, "dl")
	if rootDL == nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "No bookmark list found in HTML"})
		return
	}

	count, skipped := 0, 0
	var importedIDs []int64
	var removed []Node
	var importErr error
	err = appStore.Update(func(state *AppState) error {
		var oldState AppState
		if replace {
			oldState = *state
			state.Nodes = make(map[int64]Node)
		}
		count, skipped, importedIDs, removed, importErr = importBookmarkTreeMode(state, rootDL, replace)
		if replace && importErr == nil {
			preserveReplacementFolderIcons(oldState, state)
			removed = append(removed, sortedNodes(oldState)...)
		}
		return importErr
	})
	if err != nil {
		status := http.StatusInternalServerError
		if importErr != nil {
			status = http.StatusBadRequest
		}
		jsonOut(w, status, map[string]string{"error": err.Error()})
		return
	}
	if replace {
		folderIcons := make(map[string]bool)
		for _, node := range appStore.Snapshot().Nodes {
			if node.Kind == "folder" {
				if path := storedFilePath(node.Icon); path != "" {
					folderIcons[path] = true
				}
			}
		}
		for i := range removed {
			if folderIcons[storedFilePath(removed[i].Favicon)] {
				removed[i].Favicon = ""
			}
		}
	}
	removeFavicons(removed)
	_ = reconcileFavicons()
	for _, id := range importedIDs {
		node, exists := appStore.Node(id)
		if exists {
			go func(id int64, rawURL string) {
				backupMu.RLock()
				defer backupMu.RUnlock()
				if err := refreshFavicon(id, rawURL); err != nil {
					log.Printf("favicon refresh failed for bookmark %d: %v", id, err)
				}
			}(id, node.URL)
		}
	}
	jsonOut(w, http.StatusOK, map[string]int{"count": count, "skipped": skipped})
}

func preserveReplacementFolderIcons(oldState AppState, state *AppState) {
	type folderKey struct {
		parent int64
		name   string
	}
	oldFolders := make(map[folderKey][]Node)
	for _, node := range sortedNodes(oldState) {
		if node.Kind != "folder" {
			continue
		}
		var parent int64
		if node.ParentID != nil {
			parent = *node.ParentID
		}
		key := folderKey{parent: parent, name: node.Name}
		oldFolders[key] = append(oldFolders[key], node)
	}

	newChildren := make(map[int64][]Node)
	for _, node := range sortedNodes(*state) {
		if node.Kind != "folder" {
			continue
		}
		var parent int64
		if node.ParentID != nil {
			parent = *node.ParentID
		}
		newChildren[parent] = append(newChildren[parent], node)
	}
	type parentPair struct{ old, new int64 }
	pending := []parentPair{{}}
	for len(pending) > 0 {
		pair := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, node := range newChildren[pair.new] {
			key := folderKey{parent: pair.old, name: node.Name}
			matches := oldFolders[key]
			if len(matches) == 0 {
				continue
			}
			oldFolders[key] = matches[1:]
			node.Icon = matches[0].Icon
			state.Nodes[node.ID] = node
			pending = append(pending, parentPair{old: matches[0].ID, new: node.ID})
		}
	}
}

func importBookmarkTree(state *AppState, rootDL *nethtml.Node) (int, []int64, []Node, error) {
	count, _, importedIDs, removed, err := importBookmarkTreeMode(state, rootDL, false)
	return count, importedIDs, removed, err
}

func importBookmarkTreeMode(state *AppState, rootDL *nethtml.Node, replace bool) (int, int, []int64, []Node, error) {
	count, skipped := 0, 0
	var importedIDs []int64
	var removed []Node
	var processDL func(*nethtml.Node, *int64, bool, *[]int64) error
	processDL = func(dl *nethtml.Node, parent *int64, topLevel bool, orderedIDs *[]int64) error {
		var pendingFolder *int64
		for element := dl.FirstChild; element != nil; element = element.NextSibling {
			if element.Type != nethtml.ElementNode {
				continue
			}
			if strings.EqualFold(element.Data, "dt") {
				if heading := directChild(element, "h3"); heading != nil {
					name := strings.TrimSpace(textContent(heading))
					pendingFolder = parent
					if !topLevel || !strings.EqualFold(name, "Favorites Bar") {
						folder, err := upsertImportedNode(state, parent, "folder", name, "", &removed, replace)
						if err != nil {
							return err
						}
						pendingFolder = &folder.ID
						*orderedIDs = append(*orderedIDs, folder.ID)
						count++
					}
					if nested := directChild(element, "dl"); nested != nil {
						if topLevel && strings.EqualFold(name, "Favorites Bar") {
							if err := processDL(nested, pendingFolder, false, orderedIDs); err != nil {
								return err
							}
						} else {
							nestedOrder := []int64{}
							if err := processDL(nested, pendingFolder, false, &nestedOrder); err != nil {
								return err
							}
						}
						pendingFolder = nil
					}
					continue
				}
				if anchor := directChild(element, "a"); anchor != nil {
					name := textContent(anchor)
					rawURL := attribute(anchor, "href")
					if !replace && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "javascript:") {
						rawURL = normalizeURL(rawURL)
					}
					if !validBookmarkURL(rawURL) {
						skipped++
						continue
					}
					bookmark, err := upsertImportedNode(state, parent, "bookmark", name, rawURL, &removed, replace)
					if err != nil {
						return err
					}
					*orderedIDs = append(*orderedIDs, bookmark.ID)
					importedIDs = append(importedIDs, bookmark.ID)
					count++
				}
				continue
			}
			if strings.EqualFold(element.Data, "dl") {
				nestedOrder := []int64{}
				if err := processDL(element, pendingFolder, false, &nestedOrder); err != nil {
					return err
				}
				pendingFolder = nil
			}
		}
		reorderImportedNodes(state, parent, *orderedIDs)
		return nil
	}
	rootOrder := []int64{}
	err := processDL(rootDL, nil, true, &rootOrder)
	return count, skipped, importedIDs, removed, err
}

func reorderImportedNodes(state *AppState, parentID *int64, importedIDs []int64) {
	if len(importedIDs) == 0 {
		return
	}
	orderedIDs := make([]int64, 0, len(state.Nodes))
	included := make(map[int64]bool, len(state.Nodes))
	for _, id := range importedIDs {
		node, exists := state.Nodes[id]
		if exists && sameParent(node.ParentID, parentID) && !included[id] {
			orderedIDs = append(orderedIDs, id)
			included[id] = true
		}
	}
	for _, node := range sortedNodes(*state) {
		if sameParent(node.ParentID, parentID) && !included[node.ID] {
			orderedIDs = append(orderedIDs, node.ID)
			included[node.ID] = true
		}
	}
	for order, id := range orderedIDs {
		node := state.Nodes[id]
		node.SortOrder = order
		state.Nodes[id] = node
	}
}

func importedBookmarkName(rawURL string) string {
	parsed, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if net.ParseIP(host) != nil {
		return host
	}
	domain, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return host
	}
	return domain
}

func upsertImportedNode(state *AppState, parentID *int64, kind, name, rawURL string, removed *[]Node, createOnly bool) (Node, error) {
	name = strings.TrimSpace(name)
	generated := kind == "bookmark" && name == ""
	if generated {
		name = importedBookmarkName(rawURL)
	}
	if name == "" {
		return Node{}, errors.New("bookmark item has an empty name")
	}
	if !createOnly {
		for id, existing := range state.Nodes {
			if existing.Name != name || !sameParent(existing.ParentID, parentID) {
				continue
			}
			// A generated domain can be shared by unrelated links and folders.
			if generated && (existing.Kind != kind || existing.URL != rawURL) {
				continue
			}
			if existing.Kind != kind {
				if existing.Kind == "folder" {
					if err := collectSubtree(state, id, removed); err != nil {
						return Node{}, err
					}
				} else if existing.Favicon != "" {
					*removed = append(*removed, existing)
				}
				existing.Kind = kind
				existing.URL = ""
				existing.Icon = ""
				existing.Favicon = ""
				if kind == "folder" {
					existing.Icon = "/static/icons/folder.svg"
				}
				if kind == "bookmark" {
					existing.URL = rawURL
				}
				state.Nodes[id] = existing
			} else if kind == "bookmark" && existing.URL != rawURL {
				if existing.Favicon != "" {
					*removed = append(*removed, existing)
				}
				existing.URL = rawURL
				existing.Favicon = ""
				state.Nodes[id] = existing
			}
			return state.Nodes[id], nil
		}
	}
	node := Node{
		ID: state.NextID, ParentID: parentID, Kind: kind, Name: name,
		URL: rawURL, SortOrder: nextSortOrder(state, parentID),
	}
	if kind == "folder" {
		node.Icon = "/static/icons/folder.svg"
	}
	state.NextID++
	state.Nodes[node.ID] = node
	return node, nil
}

func exportNodes(state AppState, parent *int64, depth int) []string {
	lines := []string{}
	for _, node := range sortedNodes(state) {
		if !sameParent(node.ParentID, parent) {
			continue
		}
		lines = append(lines, exportNode(state, node, depth)...)
	}
	return lines
}

func exportNode(state AppState, node Node, depth int) []string {
	indent := strings.Repeat("    ", depth)
	if node.Kind == "folder" {
		lines := []string{fmt.Sprintf("%s<DT><H3>%s</H3>", indent, html.EscapeString(node.Name)), indent + "<DL><p>"}
		lines = append(lines, exportNodes(state, &node.ID, depth+1)...)
		return append(lines, indent+"</DL><p>")
	}
	return []string{fmt.Sprintf("%s<DT><A HREF=\"%s\">%s</A>", indent, html.EscapeString(node.URL), html.EscapeString(node.Name))}
}

func exportBookmarkHTML(state AppState) string {
	lines := []string{
		"<!DOCTYPE NETSCAPE-Bookmark-file-1>",
		`<META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=UTF-8">`,
		"<TITLE>Bookmarks</TITLE>",
		"<H1>Bookmarks</H1>",
		"<DL><p>",
		"    <DT><H3>Favorites Bar</H3>",
		"    <DL><p>",
	}
	var otherFavorites []Node
	for _, node := range sortedNodes(state) {
		if node.ParentID != nil {
			continue
		}
		if node.Kind == "folder" && strings.EqualFold(node.Name, "Other Favorites") {
			otherFavorites = append(otherFavorites, node)
		} else if node.Kind == "folder" && strings.EqualFold(node.Name, "Favorites Bar") {
			lines = append(lines, exportNodes(state, &node.ID, 2)...)
		} else {
			lines = append(lines, exportNode(state, node, 2)...)
		}
	}
	lines = append(lines, "    </DL><p>")
	for _, node := range otherFavorites {
		lines = append(lines, exportNode(state, node, 1)...)
	}
	lines = append(lines, "</DL><p>")
	return strings.Join(lines, "\n")
}

func exportHandler(w http.ResponseWriter, r *http.Request) {
	output := exportBookmarkHTML(appStore.Snapshot())
	w.Header().Set("Content-Type", "text/html; charset=UTF-8")
	w.Header().Set("Content-Disposition", `attachment; filename="simplemark-bookmarks.html"`)
	_, _ = io.WriteString(w, output)
}
