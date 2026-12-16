package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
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
	widgetIconTreeURL            = "https://api.github.com/repos/TheTaylorLee/selfhost-icons/git/trees/main?recursive=1"
	widgetIconRawBaseURL         = "https://raw.githubusercontent.com/TheTaylorLee/selfhost-icons/main/"
	widgetFallbackIconTreeURL    = "https://api.github.com/repos/TheTaylorLee/dashboard-icons/git/trees/main?recursive=1"
	widgetFallbackIconRawBaseURL = "https://raw.githubusercontent.com/TheTaylorLee/dashboard-icons/main/"
	maxWidgetIconTree            = 16 << 20
	maxWidgetIconSVG             = 512 << 10
	maxWidgetCustomIconBytes     = 5 << 20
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
	"dockhand":               {"dockhand-svg"},
}

func syncWidgetIcons(ctx context.Context, cacheDir string) error {
	transport := &http.Transport{MaxIdleConns: 16, MaxIdleConnsPerHost: 12, IdleConnTimeout: 30 * time.Second}
	client := &http.Client{Transport: transport, Timeout: 15 * time.Second}
	return syncWidgetIconsWithFallbackFrom(ctx, cacheDir, widgetIconTreeURL, widgetIconRawBaseURL, widgetFallbackIconTreeURL, widgetFallbackIconRawBaseURL, client, widgetIconDefinitions())
}

func syncWidgetIconsWithFallbackFrom(ctx context.Context, cacheDir, primaryTreeURL, primaryRawBaseURL, fallbackTreeURL, fallbackRawBaseURL string, client *http.Client, definitions []WidgetDefinition) error {
	primaryErr := syncWidgetIconsFrom(ctx, cacheDir, primaryTreeURL, primaryRawBaseURL, client, definitions)
	fallbackErr := syncWidgetIconsFrom(ctx, cacheDir, fallbackTreeURL, fallbackRawBaseURL, client, definitions)
	if primaryErr != nil && fallbackErr != nil {
		return errors.Join(primaryErr, fallbackErr)
	}
	if primaryErr == nil {
		return fallbackErr
	}
	return nil
}

func widgetIconDefinitions() []WidgetDefinition {
	definitions := make([]WidgetDefinition, 0, len(widgetTypeNames))
	for _, entry := range widgetTypeNames {
		if entry.Type == "disk-space" || entry.Type == "stocks" || entry.Type == "cpu" || entry.Type == "memory" {
			continue
		}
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
	if widgetType == "cpu" || widgetType == "memory" {
		return usageWidgetIcon(widgetType, style), false, nil
	}
	if widgetType == "stocks" {
		return stocksWidgetIcon(style), false, nil
	}
	if widgetType == "disk-space" {
		return diskSpaceWidgetIcon(style), false, nil
	}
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

func diskSpaceWidgetIcon(style string) []byte {
	outline, light := "#7dd3fc", "#86efac"
	switch style {
	case "light":
		outline, light = "#fff", "#fff"
	case "dark":
		outline, light = "#111827", "#111827"
	}
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">
		<g fill="none" stroke="%s" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">
			<path d="m3 13 3.4-7.1A2 2 0 0 1 8.2 4.8h7.6a2 2 0 0 1 1.8 1.1L21 13"/>
			<rect x="3" y="12" width="18" height="7.2" rx="2"/>
			<path d="M8 15.6h3"/>
		</g>
		<circle cx="17" cy="15.6" r="1.2" fill="%s"/>
	</svg>`, outline, light))
}

func validWidgetCustomIconName(filename string) bool {
	extension := filepath.Ext(filename)
	id := strings.TrimSuffix(filename, extension)
	if len(id) != 24 {
		return false
	}
	for _, character := range id {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return extension == ".svg" || extension == ".png" || extension == ".jpg" || extension == ".gif"
}

func widgetCustomIconPath(filename string) (string, error) {
	if !validWidgetCustomIconName(filename) {
		return "", errors.New("invalid custom widget icon filename")
	}
	if widgetIconDir == "" {
		return "", errors.New("widget icon directory is not configured")
	}
	return filepath.Join(widgetIconDir, "custom", filename), nil
}

func removeWidgetCustomIcon(filename string) error {
	if filename == "" {
		return nil
	}
	path, err := widgetCustomIconPath(filename)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func validateWidgetCustomIcon(body []byte) (string, string, error) {
	if len(body) == 0 || len(body) > maxWidgetCustomIconBytes {
		return "", "", errors.New("Icon must be a non-empty image no larger than 5 MB")
	}
	if bytes.Contains(bytes.ToLower(body), []byte("<svg")) {
		if err := validateWidgetCustomSVG(body); err != nil {
			return "", "", err
		}
		return ".svg", "image/svg+xml", nil
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		return "", "", errors.New("Icon must be a valid SVG, PNG, JPEG, or GIF image")
	}
	if config.Width < 1 || config.Height < 1 || config.Width > 8192 || config.Height > 8192 || int64(config.Width)*int64(config.Height) > 32*1024*1024 {
		return "", "", errors.New("Icon image dimensions are too large")
	}
	switch format {
	case "png":
		return ".png", "image/png", nil
	case "jpeg":
		return ".jpg", "image/jpeg", nil
	case "gif":
		return ".gif", "image/gif", nil
	default:
		return "", "", errors.New("Icon must be a valid SVG, PNG, JPEG, or GIF image")
	}
}

func validateWidgetCustomSVG(body []byte) error {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	rootFound := false
	inStyle := false
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return errors.New("Icon SVG is not valid XML")
		}
		switch value := token.(type) {
		case xml.StartElement:
			name := strings.ToLower(value.Name.Local)
			if !rootFound {
				if name != "svg" {
					return errors.New("Icon SVG must have an SVG root element")
				}
				rootFound = true
			}
			if name == "script" || name == "foreignobject" {
				return errors.New("Icon SVG contains unsupported active content")
			}
			if name == "style" {
				inStyle = true
			}
			for _, attribute := range value.Attr {
				key := strings.ToLower(attribute.Name.Local)
				content := strings.ToLower(strings.TrimSpace(attribute.Value))
				if strings.HasPrefix(key, "on") || key == "base" ||
					(strings.Contains(content, "url(") && !svgURLsAreFragmentOnly(content)) {
					return errors.New("Icon SVG contains unsupported active content")
				}
				if key == "href" && content != "" && !strings.HasPrefix(content, "#") {
					return errors.New("Icon SVG cannot reference external resources")
				}
			}
		case xml.EndElement:
			if strings.EqualFold(value.Name.Local, "style") {
				inStyle = false
			}
		case xml.CharData:
			if inStyle {
				content := strings.ToLower(string(value))
				if !svgURLsAreFragmentOnly(content) || strings.Contains(content, "@import") ||
					strings.Contains(content, "expression(") || strings.Contains(content, "javascript:") {
					return errors.New("Icon SVG contains unsupported active content")
				}
			}
		case xml.Directive:
			return errors.New("Icon SVG cannot contain document directives")
		case xml.ProcInst:
			if !strings.EqualFold(value.Target, "xml") {
				return errors.New("Icon SVG cannot contain processing instructions")
			}
		}
	}
	if !rootFound {
		return errors.New("Icon SVG is empty")
	}
	return nil
}

func svgURLsAreFragmentOnly(content string) bool {
	for {
		start := strings.Index(content, "url(")
		if start < 0 {
			return true
		}
		referenceStart := start + len("url(")
		end := strings.IndexByte(content[referenceStart:], ')')
		if end < 0 {
			return false
		}
		end += referenceStart
		reference := strings.Trim(strings.TrimSpace(content[referenceStart:end]), `"'`)
		if len(reference) < 2 || reference[0] != '#' {
			return false
		}
		for _, character := range reference[1:] {
			if !unicode.IsLetter(character) && !unicode.IsDigit(character) &&
				!strings.ContainsRune("_:.-", character) {
				return false
			}
		}
		content = content[end+1:]
	}
}

// sanitizeWidgetCustomSVG removes active content (scripts, event handlers,
// external references, unsafe styles) from an SVG so it can still be used.
func sanitizeWidgetCustomSVG(body []byte) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	var out bytes.Buffer
	rootFound := false
	skipDepth := 0
	inStyle := false
	qualified := func(name xml.Name) string {
		if name.Space != "" {
			return name.Space + ":" + name.Local
		}
		return name.Local
	}
	for {
		token, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("Icon SVG is not valid XML")
		}
		switch value := token.(type) {
		case xml.StartElement:
			name := strings.ToLower(value.Name.Local)
			if !rootFound {
				if name != "svg" {
					return nil, errors.New("Icon SVG must have an SVG root element")
				}
				rootFound = true
			}
			drop := skipDepth > 0 || name == "script" || name == "foreignobject"
			if !drop && (name == "set" || name == "animate") {
				for _, attribute := range value.Attr {
					if strings.Contains(strings.ToLower(attribute.Name.Local+attribute.Value), "href") {
						drop = true
					}
				}
			}
			if drop {
				skipDepth++
				continue
			}
			if name == "style" {
				inStyle = true
			}
			out.WriteString("<" + qualified(value.Name))
			for _, attribute := range value.Attr {
				key := strings.ToLower(attribute.Name.Local)
				content := strings.ToLower(strings.TrimSpace(attribute.Value))
				isNamespace := attribute.Name.Space == "xmlns" || (attribute.Name.Space == "" && key == "xmlns")
				if !isNamespace && (strings.HasPrefix(key, "on") || key == "base" ||
					strings.Contains(content, "javascript:") ||
					(strings.Contains(content, "url(") && !svgURLsAreFragmentOnly(content)) ||
					(key == "href" && content != "" && !strings.HasPrefix(content, "#"))) {
					continue
				}
				out.WriteString(" " + qualified(attribute.Name) + `="`)
				xml.EscapeText(&out, []byte(attribute.Value))
				out.WriteString(`"`)
			}
			out.WriteString(">")
		case xml.EndElement:
			if skipDepth > 0 {
				skipDepth--
				continue
			}
			if strings.EqualFold(value.Name.Local, "style") {
				inStyle = false
			}
			out.WriteString("</" + qualified(value.Name) + ">")
		case xml.CharData:
			if skipDepth > 0 {
				continue
			}
			if inStyle {
				content := strings.ToLower(string(value))
				if !svgURLsAreFragmentOnly(content) || strings.Contains(content, "@import") ||
					strings.Contains(content, "expression(") || strings.Contains(content, "javascript:") {
					continue
				}
			}
			xml.EscapeText(&out, value)
		}
	}
	if !rootFound {
		return nil, errors.New("Icon SVG is empty")
	}
	return out.Bytes(), nil
}

func stocksWidgetIcon(style string) []byte {
	bars, trend := "#60a5fa", "#4ade80"
	switch style {
	case "light":
		bars, trend = "#fff", "#fff"
	case "dark":
		bars, trend = "#111827", "#111827"
	}
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">
        <path fill="%s" d="M2 17h3v5H2zm5-4h3v9H7zm5 2h3v7h-3zm5-5h3v12h-3z"/>
        <path fill="none" stroke="%s" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" d="M2.5 12.5 8.5 7l5 3L21 2.5M15 2.5h6v6"/>
    </svg>`, bars, trend))
}

func cloneWidgetIcon(filename string) (string, error) {
	path, err := widgetCustomIconPath(filename)
	if err != nil {
		return "", err
	}
	src, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	id, err := newWidgetID()
	if err != nil {
		return "", err
	}
	name := id + filepath.Ext(filename)
	dest, err := widgetCustomIconPath(name)
	if err != nil {
		return "", err
	}
	file, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return "", err
	}
	n, copyErr := io.Copy(file, io.LimitReader(src, maxWidgetCustomIconBytes+1))
	if closeErr := file.Close(); copyErr != nil || closeErr != nil || n > maxWidgetCustomIconBytes {
		_ = os.Remove(dest)
		return "", errors.New("could not copy custom icon")
	}
	return name, nil
}

func usageWidgetIcon(kind, style string) []byte {
	color := "#38bdf8"
	shape := `<rect x="5" y="5" width="14" height="14" rx="2"/><rect x="9" y="9" width="6" height="6" rx="1"/><path d="M8 2v3m4-3v3m4-3v3M8 19v3m4-3v3m4-3v3M2 8h3m-3 4h3m-3 4h3M19 8h3m-3 4h3m-3 4h3"/>`
	if kind == "memory" {
		color = "#34d399"
		shape = `<rect x="1.5" y="6" width="21" height="11" rx="2"/><path d="M5 10v3m3.5-3v3m3.5-3v3m3.5-3v3m3.5-3v3M5 17v2m3-2v2m3-2v2m5-2v2m3-2v2"/>`
	}
	switch style {
	case "light":
		color = "#fff"
	case "dark":
		color = "#111827"
	}
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="%s" stroke-width="1.7" stroke-linecap="round">%s</svg>`, color, shape))
}
