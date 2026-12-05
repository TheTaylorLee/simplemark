package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

//go:embed static/default-icon.svg
var defaultWidgetIcon []byte

const (
	widgetIconTreeURL    = "https://api.github.com/repos/TheTaylorLee/selfhost-icons/git/trees/main?recursive=1"
	widgetIconRawBaseURL = "https://raw.githubusercontent.com/TheTaylorLee/selfhost-icons/main/"
	maxWidgetIconTree    = 16 << 20
	maxWidgetIconSVG     = 512 << 10
)

type widgetIconTree struct {
	Truncated bool `json:"truncated"`
	Tree      []struct {
		Path string `json:"path"`
	} `json:"tree"`
}

type widgetIconAsset struct {
	WidgetType string
	Style      string
	SourcePath string
}

var widgetIconAliases = map[string][]string{
	"apcups":                 {"apc"},
	"argocd":                 {"argo-cd"},
	"changedetectionio":      {"changedetection"},
	"channelsdvrserver":      {"channels-dvr"},
	"cloudflared":            {"cloudflare-zero-trust", "cloudflare"},
	"coin-market-cap":        {"coinmarketcap"},
	"filebrowser":            {"file-browser"},
	"fritzbox":               {"fritz"},
	"paperlessngx":           {"paperless-ngx"},
	"plex-tautulli":          {"plex"},
	"proxmoxbackupserver":    {"proxmox-backup-server"},
	"rutorrent":              {"utorrent"},
	"swagdashboard":          {"arr-dashboard"},
	"syncthing-relay-server": {"syncthing"},
	"tandoor":                {"tandoor-recipes"},
	"trilium":                {"trilium-notes"},
	"truenas":                {"truenas-scale", "truenas-core"},
	"unifi-controller":       {"ubiquiti-unifi"},
	"whatsupdocker":          {"whats-up-docker"},
}

func syncWidgetIcons(ctx context.Context, cacheDir string) error {
	transport := &http.Transport{MaxIdleConns: 16, MaxIdleConnsPerHost: 12, IdleConnTimeout: 30 * time.Second}
	client := &http.Client{Transport: transport, Timeout: 15 * time.Second}
	return syncWidgetIconsFrom(ctx, cacheDir, widgetIconTreeURL, widgetIconRawBaseURL, client, widgetIconDefinitions())
}

func widgetIconDefinitions() []WidgetDefinition {
	definitions := make([]WidgetDefinition, 0, len(widgetTypeNames))
	for _, entry := range widgetTypeNames {
		if definition, exists := widgetDefinitionByType[entry.Type]; exists {
			definitions = append(definitions, definition)
		}
	}
	return definitions
}

func syncWidgetIconsFrom(ctx context.Context, cacheDir, treeURL, rawBaseURL string, client *http.Client, definitions []WidgetDefinition) error {
	if client == nil {
		return errors.New("widget icon HTTP client is required")
	}
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return fmt.Errorf("create widget icon cache: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, treeURL, nil)
	if err != nil {
		return fmt.Errorf("create widget icon index request: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "simplemark")
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("fetch widget icon index: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch widget icon index: HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetIconTree+1))
	if err != nil {
		return fmt.Errorf("read widget icon index: %w", err)
	}
	if len(body) > maxWidgetIconTree {
		return errors.New("widget icon index exceeds the size limit")
	}
	var tree widgetIconTree
	if err := json.Unmarshal(body, &tree); err != nil {
		return fmt.Errorf("parse widget icon index: %w", err)
	}
	if tree.Truncated {
		return errors.New("widget icon index is truncated")
	}

	files := make(map[string]bool, len(tree.Tree))
	for _, entry := range tree.Tree {
		if !strings.HasPrefix(entry.Path, "svg/") || strings.Count(entry.Path, "/") != 1 || !strings.HasSuffix(entry.Path, ".svg") {
			continue
		}
		files[entry.Path] = true
	}
	var assets []widgetIconAsset
	seenCachePaths := make(map[string]bool)
	for _, definition := range definitions {
		slug := resolveWidgetIconSlug(definition, files)
		if slug == "" {
			continue
		}
		for _, style := range []string{"colored", "light", "dark"} {
			sourcePath := widgetIconSourcePath(slug, style)
			if !files[sourcePath] {
				continue
			}
			cachePath, err := widgetIconCachePath(cacheDir, definition.Type, style)
			if err != nil {
				return err
			}
			if seenCachePaths[cachePath] {
				continue
			}
			seenCachePaths[cachePath] = true
			info, err := os.Stat(cachePath)
			if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
				continue
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("inspect cached widget icon %s: %w", definition.Type, err)
			}
			assets = append(assets, widgetIconAsset{
				WidgetType: definition.Type,
				Style:      style,
				SourcePath: sourcePath,
			})
		}
	}
	if len(assets) == 0 {
		return nil
	}

	const workerCount = 8
	jobs := make(chan widgetIconAsset)
	errs := make(chan error, len(assets))
	var workers sync.WaitGroup
	for range min(workerCount, len(assets)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for asset := range jobs {
				if err := downloadWidgetIcon(ctx, cacheDir, rawBaseURL, client, asset); err != nil {
					errs <- fmt.Errorf("cache %s icon (%s): %w", asset.WidgetType, asset.Style, err)
				}
			}
		}()
	}
	for _, asset := range assets {
		jobs <- asset
	}
	close(jobs)
	workers.Wait()
	close(errs)
	var failures []error
	for err := range errs {
		failures = append(failures, err)
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	return nil
}

func resolveWidgetIconSlug(definition WidgetDefinition, files map[string]bool) string {
	candidates := []string{widgetIconSlug(definition.Name), widgetIconSlug(definition.Type)}
	candidates = append(candidates, widgetIconAliases[definition.Type]...)
	seen := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		candidate = widgetIconSlug(candidate)
		if candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		for _, style := range []string{"colored", "light", "dark"} {
			if files[widgetIconSourcePath(candidate, style)] {
				return candidate
			}
		}
	}
	return ""
}

func widgetIconSlug(value string) string {
	value = strings.ToLower(strings.ReplaceAll(value, "&", " and "))
	var slug strings.Builder
	lastHyphen := false
	for _, character := range value {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			slug.WriteRune(character)
			lastHyphen = false
			continue
		}
		if slug.Len() > 0 && !lastHyphen {
			slug.WriteByte('-')
			lastHyphen = true
		}
	}
	return strings.Trim(slug.String(), "-")
}

func widgetIconSourcePath(slug, style string) string {
	suffix := map[string]string{"colored": "", "light": "-light", "dark": "-dark"}[style]
	return "svg/" + slug + suffix + ".svg"
}

func widgetIconCachePath(cacheDir, widgetType, style string) (string, error) {
	if !validWidgetIconType(widgetType) {
		return "", errors.New("invalid widget type for icon cache")
	}
	suffix, exists := map[string]string{"colored": "", "light": "-light", "dark": "-dark"}[style]
	if !exists {
		return "", errors.New("invalid widget icon style")
	}
	return filepath.Join(cacheDir, widgetType+suffix+".svg"), nil
}

func validWidgetIconType(widgetType string) bool {
	if widgetType == "" {
		return false
	}
	for _, character := range widgetType {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '-' {
			return false
		}
	}
	return true
}

func downloadWidgetIcon(ctx context.Context, cacheDir, rawBaseURL string, client *http.Client, asset widgetIconAsset) error {
	cachePath, err := widgetIconCachePath(cacheDir, asset.WidgetType, asset.Style)
	if err != nil {
		return err
	}
	rawURL, err := url.JoinPath(rawBaseURL, asset.SourcePath)
	if err != nil {
		return fmt.Errorf("build remote icon URL: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf("create remote icon request: %w", err)
	}
	request.Header.Set("User-Agent", "simplemark")
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("download remote icon: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download remote icon: HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetIconSVG+1))
	if err != nil {
		return fmt.Errorf("read remote icon: %w", err)
	}
	if len(body) == 0 || len(body) > maxWidgetIconSVG || !bytes.Contains(bytes.ToLower(body), []byte("<svg")) {
		return errors.New("remote icon is empty, oversized, or not SVG")
	}
	temporary, err := os.CreateTemp(cacheDir, ".widget-icon-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary icon file: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := temporary.Write(body); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write temporary icon file: %w", err)
	}
	if err := temporary.Chmod(0644); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("set icon file permissions: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close temporary icon file: %w", err)
	}
	if err := os.Rename(temporaryPath, cachePath); err != nil {
		return fmt.Errorf("save cached widget icon: %w", err)
	}
	return nil
}

func readCachedWidgetIcon(widgetType, style string) ([]byte, bool, error) {
	if style != "colored" && style != "light" && style != "dark" {
		style = "colored"
	}
	candidates := []string{style, "colored", "light", "dark"}
	seen := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		path, err := widgetIconCachePath(widgetIconDir, widgetType, candidate)
		if err != nil {
			return nil, false, err
		}
		icon, err := os.ReadFile(path)
		if err == nil {
			return icon, false, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, false, err
		}
	}
	return defaultWidgetIcon, true, nil
}
