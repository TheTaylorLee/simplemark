package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

const widgetSettingsKey = "widget_configs"
const maxWidgetPage = 4
const dockerWidgetPage = maxWidgetPage + 1
const maxWidgetConfigBytes = 1 << 20
const maxWidgetResponseBytes = 2 << 20
const maxArrLibraryResponseBytes = 32 << 20
const maxBazarrWantedResponseBytes = 32 << 20

var feedImagePattern = regexp.MustCompile(`(?i)<img[^>]+src=["']([^"']+)["']`)
var shortcutIconLocks [32]sync.Mutex

type WidgetField struct {
	Label   string         `json:"label"`
	Path    string         `json:"path"`
	Format  string         `json:"format,omitempty"`
	Options map[string]any `json:"options,omitempty"`
}

type WidgetOption struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Secret   bool     `json:"secret,omitempty"`
	Default  string   `json:"default,omitempty"`
	Tooltip  string   `json:"tooltip,omitempty"`
	Choices  []string `json:"choices,omitempty"`
	Min      float64  `json:"min,omitempty"`
	Max      float64  `json:"max,omitempty"`
	Step     float64  `json:"step,omitempty"`
}

type WidgetDefinition struct {
	Type           string         `json:"type"`
	Name           string         `json:"name"`
	Category       string         `json:"category"`
	Options        []WidgetOption `json:"options"`
	DefaultFields  []WidgetField  `json:"defaultFields,omitempty"`
	OptionalFields []WidgetField  `json:"optionalFields,omitempty"`
	FieldHelp      string         `json:"fieldHelp,omitempty"`
}

type WidgetConfig struct {
	HealthServiceOnly bool              `json:"healthServiceOnly,omitempty"`
	HealthContainer   string            `json:"healthContainer,omitempty"`
	ID                string            `json:"id"`
	Type              string            `json:"type"`
	Name              string            `json:"name"`
	Href              string            `json:"href,omitempty"`
	Page              int               `json:"page"`
	Side              string            `json:"side,omitempty"`
	SectionID         string            `json:"sectionId,omitempty"`
	Collapsed         bool              `json:"collapsed,omitempty"`
	Icon              string            `json:"icon,omitempty"`
	Width             int               `json:"width"`
	Height            int               `json:"height"`
	Fields            []WidgetField     `json:"fields"`
	Options           map[string]string `json:"options"`
	CustomIcon        string            `json:"customIcon,omitempty"`
	HasSecret         bool              `json:"hasSecret,omitempty"`
	SortOrder         int               `json:"sortOrder"`
}

type WidgetData struct {
	Health          string           `json:"health,omitempty"`
	Stocks          *stockTable      `json:"stocks,omitempty"`
	UsagePercent    *float64         `json:"usagePercent,omitempty"`
	DiskUsedPercent *float64         `json:"diskUsedPercent,omitempty"`
	Weather         *weatherForecast `json:"weather,omitempty"`
	Fields          []WidgetValue    `json:"fields"`
	Items           []WidgetValue    `json:"items,omitempty"`
	EmbedURL        string           `json:"embedUrl,omitempty"`
	Message         string           `json:"message,omitempty"`
	Error           string           `json:"error,omitempty"`
	Layout          string           `json:"layout,omitempty"`
	CalendarView    string           `json:"calendarView,omitempty"`
	FirstDayInWeek  string           `json:"firstDayInWeek,omitempty"`
	MaxEvents       int              `json:"maxEvents,omitempty"`
	ShowTime        bool             `json:"showTime,omitempty"`
	Timezone        string           `json:"timezone,omitempty"`
	MediaControl    bool             `json:"mediaControl,omitempty"`
}

type WidgetValue struct {
	Label           string  `json:"label"`
	Value           string  `json:"value"`
	ImageURL        string  `json:"imageUrl,omitempty"`
	Time            string  `json:"time,omitempty"`
	Href            string  `json:"href,omitempty"`
	Source          string  `json:"source,omitempty"`
	ReleaseType     string  `json:"releaseType,omitempty"`
	Tooltip         string  `json:"tooltip,omitempty"`
	Downloaded      bool    `json:"downloaded,omitempty"`
	Additional      string  `json:"additional,omitempty"`
	SessionID       string  `json:"sessionId,omitempty"`
	Paused          bool    `json:"paused,omitempty"`
	Progress        float64 `json:"progress,omitempty"`
	Position        string  `json:"position,omitempty"`
	Duration        string  `json:"duration,omitempty"`
	AdditionalColor string  `json:"additionalColor,omitempty"`
}

type widgetMediaControlRequest struct {
	SessionID string `json:"sessionId"`
	Command   string `json:"command"`
}

type widgetTypeName struct {
	Type     string
	Name     string
	Category string
}

var widgetTypeNames = []widgetTypeName{
	{"adguard", "AdGuard Home", "DNS & Network"}, {"apcups", "APC UPS", "System"}, {"arcane", "Arcane", "Containers"},
	{"argocd", "ArgoCD", "Development"}, {"atsumeru", "Atsumeru", "Media"}, {"audiobookshelf", "Audiobookshelf", "Media"},
	{"authentik", "Authentik", "Security"}, {"autobrr", "Autobrr", "Media"}, {"azuredevops", "Azure DevOps", "Development"},
	{"backrest", "Backrest", "System"}, {"bazarr", "Bazarr", "Media"}, {"booklore", "Booklore", "Media"},
	{"bookorbit", "BookOrbit", "Media"}, {"caddy", "Caddy", "Network"},
	{"cpu", "Host CPU", "System"}, {"memory", "Host Memory", "System"},
	{"disk-space", "Disk Space", "System"}, {"calendar", "Calendar", "General"}, {"weather", "Weather", "General"}, {"calibre-web", "Calibre-Web", "Media"}, {"changedetectionio", "ChangeDetection.io", "System"},
	{"channelsdvrserver", "Channels DVR Server", "Media"}, {"cloudflared", "Cloudflared", "Network"},
	{"coin-market-cap", "Coin Market Cap", "Finance"}, {"crowdsec", "CrowdSec", "Security"}, {"customapi", "Custom API", "General"},
	{"deluge", "Deluge", "Downloads"}, {"develancacheui", "DeveLanCacheUI", "Network"}, {"diskstation", "DiskStation", "Storage"},
	{"dispatcharr", "Dispatcharr", "Media"}, {"dockhand", "Dockhand", "Containers"}, {"downloadstation", "DownloadStation", "Downloads"},
	{"emby", "Emby", "Media"}, {"esphome", "ESPHome", "Home"}, {"evcc", "EVCC", "Home"},
	{"feed", "Feed", "General"}, {"filebrowser", "Filebrowser", "Storage"}, {"fileflows", "Fileflows", "Media"},
	{"firefly", "Firefly III", "Finance"}, {"flood", "Flood", "Downloads"}, {"freshrss", "FreshRSS", "General"},
	{"frigate", "Frigate", "Home"}, {"fritzbox", "Fritz!Box", "Network"}, {"gamedig", "GameDig", "Gaming"},
	{"ghostfolio", "Ghostfolio", "Finance"}, {"gitea", "Gitea", "Development"},
	{"gitlab", "GitLab", "Development"}, {"gluetun", "Gluetun", "Network"},
	{"gotify", "Gotify", "Notifications"}, {"hdhomerun", "HDHomeRun", "Media"},
	{"headscale", "Headscale", "Network"}, {"homeassistant", "Home Assistant", "Home"},
	{"homebox", "HomeBox", "Home"}, {"homebridge", "Homebridge", "Home"}, {"iframe", "iFrame", "General"},
	{"immich", "Immich", "Media"}, {"jackett", "Jackett", "Media"}, {"jdownloader", "JDownloader", "Downloads"},
	{"jellyfin", "Jellyfin", "Media"}, {"seerr", "Seerr", "Media"}, {"jellystat", "Jellystat", "Media"},
	{"karakeep", "Karakeep", "General"}, {"kavita", "Kavita", "Media"}, {"komga", "Komga", "Media"},
	{"komodo", "Komodo", "Containers"},
	{"kopia", "Kopia", "Storage"}, {"lidarr", "Lidarr", "Media"}, {"linkwarden", "Linkwarden", "General"},
	{"lubelogger", "Lubelogger", "Home"}, {"mastodon", "Mastodon", "Social"}, {"mailcow", "Mailcow", "Email"},
	{"mealie", "Mealie", "Home"}, {"medusa", "Medusa", "Media"}, {"mikrotik", "Mikrotik", "Network"},
	{"minecraft", "Minecraft", "Gaming"}, {"miniflux", "Miniflux", "General"}, {"mjpeg", "MJpeg", "Home"},
	{"moonraker", "Moonraker", "Home"}, {"mylar", "Mylar", "Media"},
	{"navidrome", "Navidrome", "Media"}, {"netalertx", "NetAlertX", "Network"},
	{"nextcloud", "Nextcloud", "Storage"}, {"nextdns", "NextDNS", "Network"}, {"nginx-proxy-manager", "NGINX Proxy Manager", "Network"},
	{"nzbget", "NZBGet", "Downloads"}, {"octoprint", "OctoPrint", "Home"}, {"omada", "Omada", "Network"},
	{"ombi", "Ombi", "Media"}, {"opendtu", "OpenDTU", "Home"}, {"openmediavault", "OpenMediaVault", "Storage"},
	{"openwrt", "OpenWRT", "Network"}, {"opnsense", "OPNsense", "Network"}, {"paperlessngx", "PaperlessNGX", "General"},
	{"peanut", "Peanut", "System"}, {"pfsense", "pfSense", "Network"}, {"photoprism", "PhotoPrism", "Media"},
	{"pihole", "Pi-hole", "Network"}, {"plantit", "PlantIt", "Home"}, {"plex-tautulli", "Plex & Tautulli", "Media"},
	{"plex", "Plex", "Media"}, {"portainer", "Portainer", "Containers"}, {"prowlarr", "Prowlarr", "Media"}, {"proxmox", "Proxmox", "System"},
	{"proxmoxbackupserver", "Proxmox Backup Server", "Storage"}, {"pterodactyl", "Pterodactyl", "Gaming"}, {"pyload", "PyLoad", "Downloads"},
	{"qbittorrent", "qBittorrent", "Downloads"}, {"qnap", "QNAP", "Storage"}, {"qui", "qui", "Downloads"},
	{"radarr", "Radarr", "Media"}, {"readarr", "Readarr", "Media"}, {"romm", "ROMM", "Gaming"},
	{"rutorrent", "ruTorrent", "Downloads"}, {"sabnzbd", "SABnzbd", "Downloads"}, {"scrutiny", "Scrutiny", "Storage"},
	{"slskd", "Slskd", "Downloads"}, {"sonarr", "Sonarr", "Media"},
	{"stash", "Stash", "Media"}, {"stocks", "Stocks", "Finance"}, {"swagdashboard", "SwagDashboard", "Network"},
	{"syncthing", "Syncthing", "Storage"}, {"syncthing-relay-server", "Syncthing Relay Server", "Storage"}, {"tailscale", "Tailscale", "Network"}, {"tandoor", "Tandoor", "Home"},
	{"technitium", "Technitium DNS", "Network"}, {"tdarr", "TDarr", "Media"}, {"traefik", "Traefik", "Network"},
	{"transmission", "Transmission", "Downloads"}, {"tracearr", "Tracearr", "Media"},
	{"trilium", "Trilium", "General"}, {"truenas", "TrueNAS", "Storage"},
	{"tubearchivist", "TubeArchivist", "Media"}, {"unifi-controller", "UniFi Controller", "Network"}, {"unmanic", "Unmanic", "Media"},
	{"unraid", "Unraid", "Storage"}, {"urbackup", "UrBackup", "Storage"}, {"vikunja", "Vikunja", "General"}, {"wallos", "Wallos", "Finance"},
	{"watchtower", "Watchtower", "Containers"}, {"wgeasy", "WGEasy", "Network"}, {"whatsupdocker", "WhatsUpDocker", "Containers"},
	{"xteve", "xTeVe", "Media"},
}

var widgetDefinitionByType = func() map[string]WidgetDefinition {
	definitions := make(map[string]WidgetDefinition, len(widgetTypeNames))
	for _, entry := range widgetTypeNames {
		options := []WidgetOption{{Name: "endpoint", Label: widgetEndpointLabel(entry.Type), Type: "url", Required: true}}
		if widgetUsesBasicAuth(entry.Type) {
			options = append(options,
				WidgetOption{Name: "username", Label: "Username", Type: "text"},
				WidgetOption{Name: "password", Label: "Password", Type: "password", Secret: true},
			)
		} else if widgetUsesAPIKey(entry.Type) {
			options = append(options, WidgetOption{Name: "api_key", Label: widgetAPIKeyLabel(entry.Type), Type: "password", Secret: true})
		}
		definitions[entry.Type] = WidgetDefinition{
			Type: entry.Type, Name: entry.Name, Category: entry.Category,
			Options: options,
		}
	}
	definitions["seerr"] = WidgetDefinition{
		Type: "seerr", Name: "Seerr", Category: "Media",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Seerr URL", Type: "url", Required: true},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Pending", Path: "pending"},
			{Label: "Approved", Path: "approved"},
			{Label: "Available", Path: "available"},
		},
		FieldHelp: "Available fields: pending, approved, available.",
	}
	definitions["iframe"] = WidgetDefinition{
		Type: "iframe", Name: "iFrame", Category: "General",
		Options: []WidgetOption{
			{Name: "src", Label: "iFrame source URL", Type: "url", Required: true},
		},
	}
	definitions["mjpeg"] = WidgetDefinition{
		Type: "mjpeg", Name: "MJpeg", Category: "Home",
		Options: []WidgetOption{
			{Name: "stream", Label: "MJPEG stream URL", Type: "url", Required: true},
		},
	}
	definitions["customapi"] = WidgetDefinition{
		Type: "customapi", Name: "Custom API", Category: "General",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "API URL", Type: "url", Required: true},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			{Name: "method", Label: "HTTP method", Type: "select", Default: "GET", Choices: []string{"GET", "POST", "PUT", "PATCH", "DELETE"}},
			{Name: "headers", Label: "Request headers (JSON object)", Type: "textarea", Default: "{}"},
			{Name: "request_body", Label: "Request body", Type: "textarea"},
			{Name: "display", Label: "Display style", Type: "select", Default: "block", Choices: []string{"block", "list", "dynamic-list"}},
			{Name: "items_path", Label: "Dynamic list items path", Type: "text"},
			{Name: "name_path", Label: "Dynamic list name path", Type: "text"},
			{Name: "label_path", Label: "Dynamic list value path", Type: "text"},
			{Name: "target", Label: "Dynamic list link template (optional)", Type: "text"},
			{Name: "list_limit", Label: "Dynamic list item limit (0 = no limit)", Type: "number", Default: "0", Min: 0, Max: 100, Step: 1},
		},
		FieldHelp: "Add up to four label, JSON path, and format mappings below.",
	}
	definitions["feed"] = WidgetDefinition{
		Type: "feed", Name: "Feed", Category: "General",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "RSS or Atom feed URL", Type: "url", Required: true},
			{Name: "max_items", Label: "Maximum items", Type: "number", Default: "5", Min: 1, Max: 50, Step: 1},
			{Name: "layout", Label: "Layout", Type: "select", Default: "list", Choices: []string{"list", "grid"}},
			{Name: "images", Label: "Show feed images", Type: "checkbox", Default: "true"},
		},
	}
	nextcloud := definitions["nextcloud"]
	nextcloud.DefaultFields = []WidgetField{
		{Label: "Free space", Path: "freespace"},
		{Label: "Active users", Path: "activeUsers"},
		{Label: "Files", Path: "files"},
		{Label: "Shares", Path: "shares"},
	}
	nextcloud.FieldHelp = "Available fields: freespace, activeUsers, files, and shares."
	definitions["nextcloud"] = nextcloud
	qbittorrent := definitions["qbittorrent"]
	qbittorrent.DefaultFields = []WidgetField{
		{Label: "Leeching", Path: "leech"},
		{Label: "Download rate", Path: "download"},
		{Label: "Seeding", Path: "seed"},
		{Label: "Upload rate", Path: "upload"},
	}
	qbittorrent.FieldHelp = "Available fields: leech, download, seed, upload, and complete."
	qbittorrent.Options = append(qbittorrent.Options,
		WidgetOption{Name: "key", Label: "API key (optional)", Type: "password", Secret: true},
		WidgetOption{Name: "enable_leech_progress", Label: "Show leech progress", Type: "checkbox", Default: "false"},
		WidgetOption{Name: "enable_leech_size", Label: "Show leech size", Type: "checkbox", Default: "false"})
	for index := range qbittorrent.Options {
		switch qbittorrent.Options[index].Name {
		case "username":
			qbittorrent.Options[index].Label = "Username (optional)"
		case "password":
			qbittorrent.Options[index].Label = "Password (optional)"
		}
	}
	definitions["qbittorrent"] = qbittorrent
	for _, entry := range []struct {
		widgetType string
		fields     []WidgetField
	}{
		{widgetType: "adguard", fields: []WidgetField{
			{Label: "Queries", Path: "queries"},
			{Label: "Blocked", Path: "blocked"},
			{Label: "Filtered", Path: "filtered"},
		}},
		{widgetType: "sonarr", fields: []WidgetField{
			{Label: "Series", Path: "library.total"},
			{Label: "Monitored", Path: "library.monitored"},
			{Label: "Wanted", Path: "library.wanted"},
			{Label: "Queue", Path: "queue.total"},
		}},
		{widgetType: "radarr", fields: []WidgetField{
			{Label: "Movies", Path: "library.total"},
			{Label: "Have", Path: "library.have"},
			{Label: "Wanted", Path: "library.wanted"},
			{Label: "Queue", Path: "queue.total"},
		}},
		{widgetType: "lidarr", fields: []WidgetField{
			{Label: "Artists", Path: "library.total"},
			{Label: "Monitored", Path: "library.monitored"},
			{Label: "Queue", Path: "queue.total"},
		}},
		{widgetType: "readarr", fields: []WidgetField{
			{Label: "Books", Path: "library.total"},
			{Label: "Have", Path: "library.have"},
			{Label: "Queue", Path: "queue.total"},
		}},
		{widgetType: "prowlarr", fields: []WidgetField{
			{Label: "Indexers", Path: "indexer.total"},
			{Label: "Enabled", Path: "indexer.enabled"},
		}},
		{widgetType: "bazarr", fields: []WidgetField{
			{Label: "Movie subtitles wanted", Path: "movies.wanted"},
			{Label: "Episode subtitles wanted", Path: "episodes.wanted"},
		}},
		{widgetType: "jellyfin", fields: []WidgetField{
			{Label: "Movies", Path: "library.movies"},
			{Label: "Series", Path: "library.series"},
			{Label: "Episodes", Path: "library.episodes"},
			{Label: "Songs", Path: "library.songs"},
			{Label: "Albums", Path: "library.albums"},
		}},
		{widgetType: "emby", fields: []WidgetField{
			{Label: "Movies", Path: "library.movies"},
			{Label: "Series", Path: "library.series"},
			{Label: "Episodes", Path: "library.episodes"},
			{Label: "Songs", Path: "library.songs"},
		}},
		{widgetType: "immich", fields: []WidgetField{
			{Label: "Users", Path: "users"},
			{Label: "Photos", Path: "photos"},
			{Label: "Videos", Path: "videos"},
			{Label: "Storage", Path: "usage"},
		}},
		{widgetType: "plex", fields: []WidgetField{
			{Label: "Streams", Path: "streams"},
			{Label: "Albums", Path: "albums"},
			{Label: "Movies", Path: "movies"},
			{Label: "TV shows", Path: "tv"},
		}},
		{widgetType: "homeassistant", fields: []WidgetField{
			{Label: "Entities", Path: "entities.total"},
			{Label: "Lights on", Path: "lights.on"},
			{Label: "Switches on", Path: "switches.on"},
		}},
		{widgetType: "mealie", fields: []WidgetField{
			{Label: "Recipes", Path: "totalRecipes"},
			{Label: "Users", Path: "totalUsers"},
			{Label: "Categories", Path: "totalCategories"},
			{Label: "Tags", Path: "totalTags"},
		}},
		{widgetType: "paperlessngx", fields: []WidgetField{
			{Label: "Inbox", Path: "documents_inbox"},
			{Label: "Documents", Path: "documents_total"},
		}},
		{widgetType: "miniflux", fields: []WidgetField{
			{Label: "Unread", Path: "unread"},
			{Label: "Read", Path: "read"},
		}},
		{widgetType: "gitea", fields: []WidgetField{
			{Label: "Notifications", Path: "notifications.count"},
			{Label: "Issues", Path: "issues.count"},
			{Label: "Pull requests", Path: "pulls.count"},
			{Label: "Repositories", Path: "repositories.count"},
		}},
		{widgetType: "gitlab", fields: []WidgetField{
			{Label: "Groups", Path: "groups_count"},
			{Label: "Issues", Path: "issues_count"},
			{Label: "Merge requests", Path: "merge_requests_count"},
			{Label: "Projects", Path: "projects_count"},
		}},
		{widgetType: "nextcloud", fields: []WidgetField{
			{Label: "Free space", Path: "freespace"},
			{Label: "Active users", Path: "activeUsers"},
			{Label: "Files", Path: "files"},
			{Label: "Shares", Path: "shares"},
		}},
		{widgetType: "vikunja", fields: []WidgetField{
			{Label: "Projects", Path: "projects.total"},
			{Label: "Tasks due in 7 days", Path: "tasks.due7d"},
			{Label: "Overdue tasks", Path: "tasks.overdue"},
			{Label: "Tasks in progress", Path: "tasks.inProgress"},
		}},
		{widgetType: "karakeep", fields: []WidgetField{
			{Label: "Bookmarks", Path: "numBookmarks"},
			{Label: "Favorites", Path: "numFavorites"},
			{Label: "Archived", Path: "numArchived"},
			{Label: "Highlights", Path: "numHighlights"},
		}},
		{widgetType: "audiobookshelf", fields: []WidgetField{
			{Label: "Books", Path: "books.total"},
			{Label: "Book duration", Path: "books.duration"},
			{Label: "Podcasts", Path: "podcasts.total"},
			{Label: "Podcast duration", Path: "podcasts.duration"},
		}},
		{widgetType: "portainer", fields: []WidgetField{
			{Label: "Running", Path: "running"},
			{Label: "Stopped", Path: "stopped"},
			{Label: "Total", Path: "total"},
		}},
		{widgetType: "sabnzbd", fields: []WidgetField{
			{Label: "Download rate", Path: "queue.speed"},
			{Label: "Queued jobs", Path: "queue.noofslots"},
			{Label: "Time left", Path: "queue.timeleft"},
		}},
	} {
		definition := definitions[entry.widgetType]
		name := definition.Name
		if entry.widgetType == "nextcloud" {
			definition.Options = []WidgetOption{
				{Name: "endpoint", Label: name + " URL", Type: "url", Required: true},
				{Name: "username", Label: "Username", Type: "text", Required: true},
				{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
			}
		} else {
			definition.Options = []WidgetOption{
				{Name: "endpoint", Label: name + " URL", Type: "url", Required: true},
				{Name: "api_key", Label: widgetAPIKeyLabel(entry.widgetType), Type: "password", Secret: true},
			}
		}
		definition.DefaultFields = entry.fields
		definition.FieldHelp = "Use the prefilled service metric paths or choose other paths shown in this widget's API data."
		if entry.widgetType == "gitlab" {
			definition.Options = append(definition.Options,
				WidgetOption{Name: "user_id", Label: "GitLab user ID", Type: "text", Required: true})
		}
		if entry.widgetType == "portainer" {
			definition.Options = append(definition.Options,
				WidgetOption{Name: "environment_id", Label: "Environment ID", Type: "text", Required: true},
				WidgetOption{Name: "kubernetes", Label: "Kubernetes environment", Type: "checkbox", Default: "false"})
			definition.DefaultFields = append(definition.DefaultFields,
				WidgetField{Label: "Applications", Path: "applications"},
				WidgetField{Label: "Services", Path: "services"},
				WidgetField{Label: "Namespaces", Path: "namespaces"})
		}
		if entry.widgetType == "immich" {
			definition.Options = append(definition.Options,
				WidgetOption{Name: "api_version", Label: "Immich API version", Type: "select", Default: "1", Choices: []string{"1", "2"}})
		}
		if entry.widgetType == "mealie" {
			definition.Options = append(definition.Options,
				WidgetOption{Name: "api_version", Label: "Mealie API version", Type: "select", Default: "1", Choices: []string{"1", "2"}})
		}
		if entry.widgetType == "vikunja" {
			definition.Options = append(definition.Options,
				WidgetOption{Name: "api_version", Label: "Vikunja API version", Type: "select", Default: "1", Choices: []string{"1", "2"}},
				WidgetOption{Name: "enable_task_list", Label: "Show task list", Type: "checkbox", Default: "false"})
		}
		if entry.widgetType == "sonarr" || entry.widgetType == "radarr" {
			definition.Options = append(definition.Options,
				WidgetOption{Name: "enable_queue", Label: "Show detailed queue", Type: "checkbox", Default: "false"})
		}
		if entry.widgetType == "jellyfin" || entry.widgetType == "emby" {
			definition.Options = append(definition.Options,
				WidgetOption{Name: "enable_blocks", Label: "Show library blocks", Type: "checkbox", Default: "false"},
				WidgetOption{Name: "enable_now_playing", Label: "Show now playing", Type: "checkbox", Default: "true"},
				WidgetOption{Name: "enable_user", Label: "Show user names", Type: "checkbox", Default: "false"},
				WidgetOption{Name: "enable_media_control", Label: "Enable media controls", Type: "checkbox", Default: "true"},
				WidgetOption{Name: "show_episode_number", Label: "Show episode numbers", Type: "checkbox", Default: "false"},
				WidgetOption{Name: "expand_one_stream_to_two_rows", Label: "Expand a single stream to two rows", Type: "checkbox", Default: "true"})
			if entry.widgetType == "jellyfin" {
				definition.Options = append(definition.Options,
					WidgetOption{Name: "version", Label: "Jellyfin API version", Type: "select", Default: "1", Choices: []string{"1", "2"}})
			}
		}
		definitions[entry.widgetType] = definition
	}
	adguard := definitions["adguard"]
	adguard.Options = []WidgetOption{
		{Name: "endpoint", Label: "AdGuard Home URL", Type: "url", Required: true},
		{Name: "username", Label: "Username", Type: "text", Required: true},
		{Name: "password", Label: "Password", Type: "password", Required: true, Secret: true},
	}
	adguard.DefaultFields = append(adguard.DefaultFields,
		WidgetField{Label: "Latency", Path: "latency"})
	adguard.FieldHelp = "Available fields: queries, blocked, filtered, and average DNS query latency."
	definitions["adguard"] = adguard
	calendar := definitions["calendar"]
	calendar.Options = []WidgetOption{
		{Name: "endpoint", Label: "Optional iCalendar feed URL", Type: "url"},
		{Name: "sonarr_url", Label: "Sonarr API URL", Type: "url"},
		{Name: "sonarr_api_key", Label: "Sonarr API key", Type: "password", Secret: true},
		{Name: "sonarr_href", Label: "Sonarr href base URL", Type: "url"},
		{Name: "radarr_url", Label: "Radarr API URL", Type: "url"},
		{Name: "radarr_api_key", Label: "Radarr API key", Type: "password", Secret: true},
		{Name: "radarr_href", Label: "Radarr href base URL", Type: "url"},
		{Name: "view", Label: "Calendar view", Type: "select", Default: "monthly", Choices: []string{"monthly", "agenda"}},
		{Name: "first_day_in_week", Label: "First day of week", Type: "select", Default: "monday", Choices: []string{"monday", "sunday"}},
		{Name: "max_events", Label: "Maximum events", Type: "number", Default: "10", Min: 1, Max: 100, Step: 1},
		{Name: "show_time", Label: "Show event time", Type: "checkbox", Default: "false"},
		{Name: "timezone", Label: "Timezone (optional)", Type: "text"},
		{Name: "previous_days", Label: "Previous days in agenda", Type: "number", Default: "0", Min: 0, Max: 365, Step: 1},
		{Name: "unmonitored", Label: "Include unmonitored releases", Type: "checkbox", Default: "false"},
		{Name: "ical_name", Label: "iCalendar event name (optional)", Type: "text"},
		{Name: "ical_show_name", Label: "Show iCalendar name with events", Type: "checkbox", Default: "false"},
	}
	calendar.FieldHelp = "Enter Sonarr and/or Radarr API URLs and API keys here, or add the corresponding service widgets. Use the instance root URL, not /api/v3/calendar; the calendar constructs that endpoint automatically. Optional href base URLs should be reachable in your browser and are used for release links. An iCalendar feed is optional."
	definitions["calendar"] = calendar
	homeAssistant := definitions["homeassistant"]
	homeAssistant.Options = append(homeAssistant.Options,
		WidgetOption{Name: "custom", Label: "Custom entities or templates (JSON, up to 4)", Type: "textarea", Default: "[]"})
	homeAssistant.DefaultFields = append(homeAssistant.DefaultFields,
		WidgetField{Label: "Custom 1", Path: "custom[0]"},
		WidgetField{Label: "Custom 2", Path: "custom[1]"},
		WidgetField{Label: "Custom 3", Path: "custom[2]"},
		WidgetField{Label: "Custom 4", Path: "custom[3]"})
	definitions["homeassistant"] = homeAssistant
	definitions["shortcut"] = WidgetDefinition{
		Type: "shortcut", Name: "Shortcut", Category: "General",
		Options: []WidgetOption{
			{Name: "show_text", Label: "Show text next to icon", Type: "checkbox"},
			{Name: "alignment", Label: "Alignment", Type: "select", Default: "auto", Choices: []string{"auto", "left", "center", "right"}},
		},
	}
	return definitions
}()

var basicAuthWidgetTypes = map[string]bool{
	"adguard": true, "apcups": true, "calibre-web": true, "diskstation": true,
	"downloadstation": true, "fritzbox": true, "mikrotik": true, "nginx-proxy-manager": true,
	"nextcloud": true, "openmediavault": true, "openwrt": true, "pfsense": true, "qbittorrent": true, "qnap": true,
	"truenas": true, "unraid": true,
}

var unauthenticatedWidgetTypes = map[string]bool{
	"calendar": true, "feed": true, "gamedig": true, "iframe": true,
	"cpu": true, "memory": true, "disk-space": true, "mjpeg": true, "stocks": true, "weather": true,
}

func widgetUsesBasicAuth(widgetType string) bool {
	return basicAuthWidgetTypes[widgetType]
}

func widgetUsesAPIKey(widgetType string) bool {
	return !widgetUsesBasicAuth(widgetType) && !unauthenticatedWidgetTypes[widgetType]
}

func widgetEndpointLabel(widgetType string) string {
	switch widgetType {
	case "sonarr":
		return "Sonarr URL"
	case "radarr":
		return "Radarr URL"
	case "lidarr":
		return "Lidarr URL"
	case "readarr":
		return "Readarr URL"
	case "prowlarr":
		return "Prowlarr URL"
	case "bazarr":
		return "Bazarr URL"
	case "jellyfin":
		return "Jellyfin URL"
	case "emby":
		return "Emby URL"
	case "immich":
		return "Immich URL"
	case "plex":
		return "Plex URL"
	case "homeassistant":
		return "Home Assistant URL"
	case "mealie":
		return "Mealie URL"
	case "paperlessngx":
		return "Paperless-ngx URL"
	case "miniflux":
		return "Miniflux URL"
	case "gitea":
		return "Gitea URL"
	case "gitlab":
		return "GitLab URL"
	case "nextcloud":
		return "Nextcloud URL"
	case "vikunja":
		return "Vikunja URL"
	case "karakeep":
		return "Karakeep URL"
	case "audiobookshelf":
		return "Audiobookshelf URL"
	case "portainer":
		return "Portainer URL"
	case "sabnzbd":
		return "SABnzbd URL"
	case "qbittorrent":
		return "qBittorrent URL"
	case "calendar":
		return "iCalendar feed URL"
	case "mjpeg":
		return "MJPEG stream URL"
	case "feed":
		return "RSS or Atom feed URL"
	case "iframe":
		return "Embedded page URL"
	default:
		return "Service API endpoint"
	}
}

func widgetAPIKeyLabel(widgetType string) string {
	switch widgetType {
	case "jellyfin", "emby", "immich":
		return "API key"
	case "plex":
		return "Plex token"
	case "homeassistant":
		return "Long-lived access token"
	case "mealie", "paperlessngx", "miniflux":
		return "API token"
	case "gitea":
		return "Personal access token"
	case "vikunja":
		return "API token"
	case "karakeep", "audiobookshelf":
		return "API token"
	case "portainer":
		return "API key"
	case "sabnzbd":
		return "API key"
	case "gitlab":
		return "Personal access token"
	case "tracearr":
		return "API key"
	case "radarr", "sonarr", "lidarr", "readarr", "prowlarr", "bazarr":
		return "API key"
	default:
		return "API key or bearer token"
	}
}

func widgetCatalogHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	catalog := make([]WidgetDefinition, 0, len(widgetTypeNames))
	for _, entry := range widgetTypeNames {
		catalog = append(catalog, widgetDefinitionByType[entry.Type])
	}
	catalog = append(catalog, widgetDefinitionByType["shortcut"])
	jsonOut(w, http.StatusOK, catalog)
}

func widgetConfigs(state AppState) ([]WidgetConfig, error) {
	raw := state.Settings[widgetSettingsKey]
	if raw == "" {
		return []WidgetConfig{}, nil
	}
	var widgets []WidgetConfig
	if err := json.Unmarshal([]byte(raw), &widgets); err != nil {
		return nil, fmt.Errorf("saved widget configuration is invalid: %w", err)
	}
	if state.Settings["auth_crypto_version"] == "1" {
		if appStore == nil {
			return nil, errors.New("widget encryption key is unavailable")
		}
		key := appStore.encryptionKey()
		if len(key) == 0 {
			return nil, errors.New("widget encryption key is locked; sign in again")
		}
		if err := transformWidgetFields(widgets, key, false); err != nil {
			return nil, err
		}
	}
	return widgets, nil
}

func normalizeStoredWidgetConfigs(state *AppState) error {
	delete(state.Settings, "widget_columns_collapsible")
	widgets, err := widgetConfigs(*state)
	if err != nil {
		return err
	}
	changed := false
	for index := range widgets {
		maxWidth, maxHeight := widgetSizeLimits(widgets[index].Type)
		if widgets[index].Width < 1 || widgets[index].Width > maxWidth {
			widgets[index].Width = 4
			if widgets[index].Type == "shortcut" {
				widgets[index].Width = 1
			}
			changed = true
		}
		if widgets[index].Height < 1 || widgets[index].Height > maxHeight {
			widgets[index].Height = 1
			if widgets[index].Type == "calendar" {
				widgets[index].Height = 3
			}
			changed = true
		}
		if widgets[index].Type != "stocks" && len(widgets[index].Fields) > 4 {
			widgets[index].Fields = widgets[index].Fields[:4]
			changed = true
		}
		if widgets[index].CustomIcon != "" && !validWidgetCustomIconName(widgets[index].CustomIcon) {
			widgets[index].CustomIcon = ""
			changed = true
		}
	}
	if changed {
		return saveWidgetConfigs(state, widgets)
	}
	return nil
}

func saveWidgetConfigs(state *AppState, widgets []WidgetConfig) error {
	if state.Settings["auth_crypto_version"] == "1" {
		if appStore == nil {
			return errors.New("widget encryption key is unavailable")
		}
		key := appStore.encryptionKey()
		if len(key) == 0 {
			return errors.New("widget encryption key is locked; sign in again")
		}
		// Copy before encryption so callers can safely continue using plaintext.
		raw, err := json.Marshal(widgets)
		if err != nil {
			return err
		}
		widgets = nil // Decode into fresh maps even when cloned children share their source options.
		if err := json.Unmarshal(raw, &widgets); err != nil {
			return err
		}
		if err := transformWidgetFields(widgets, key, true); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(widgets)
	if err != nil {
		return err
	}
	if len(raw) > maxWidgetConfigBytes {
		return errors.New("widget configuration is too large")
	}
	state.Settings[widgetSettingsKey] = string(raw)
	return nil
}

func sanitizedWidget(widget WidgetConfig) WidgetConfig {
	copy := widget
	if widget.Type == "disk-space" {
		copy.Fields = diskSpaceFields(widget)
	} else if widget.Type == "stocks" {
		copy.Fields = stockFields(widget.Fields)
	}
	copy.Options = make(map[string]string, len(widget.Options))
	for key, value := range widget.Options {
		if widgetOptionIsSecret(widget.Type, key) {
			copy.HasSecret = copy.HasSecret || value != ""
			copy.Options[key] = ""
			continue
		}
		copy.Options[key] = value
	}
	return copy
}

func widgetOptionIsSecret(widgetType, optionName string) bool {
	if optionName == "api_key" || optionName == "password" {
		return true
	}
	definition, exists := widgetDefinitionByType[widgetType]
	if !exists {
		return false
	}
	for _, option := range definition.Options {
		if option.Name == optionName {
			return option.Secret
		}
	}
	return false
}

func preserveWidgetSecrets(input *WidgetConfig, previous WidgetConfig) {
	if input.Options == nil {
		input.Options = make(map[string]string)
	}
	definition, exists := widgetDefinitionByType[input.Type]
	if !exists {
		return
	}
	for _, option := range definition.Options {
		if option.Secret && strings.TrimSpace(input.Options[option.Name]) == "" {
			input.Options[option.Name] = previous.Options[option.Name]
		}
	}
}

func cloneWidgetSection(widgets []WidgetConfig, sourceID string, section *WidgetConfig, clonedIcons *[]string) ([]WidgetConfig, error) {
	copies := []WidgetConfig{*section}
	for _, child := range widgets {
		if child.SectionID != sourceID || child.Type == "section" {
			continue
		}
		id, err := newWidgetID()
		if err != nil {
			return nil, errors.New("Could not create widget ID")
		}
		child.ID, child.SectionID = id, section.ID
		child.Page, child.Side = section.Page, section.Side
		copies = append(copies, child)
	}
	for i := range copies {
		if copies[i].CustomIcon == "" {
			continue
		}
		name, err := cloneWidgetIcon(copies[i].CustomIcon)
		if err != nil {
			return nil, errors.New("Could not copy a section or widget icon")
		}
		*clonedIcons = append(*clonedIcons, name)
		copies[i].CustomIcon = name
	}
	section.CustomIcon = copies[0].CustomIcon
	return append(widgets, copies...), nil
}

func widgetConfigsHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		widgets, err := widgetConfigs(appStore.Snapshot())
		if err != nil {
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		for i := range widgets {
			widgets[i] = sanitizedWidget(widgets[i])
		}
		jsonOut(w, http.StatusOK, widgets)
	case http.MethodPost:
		var input WidgetConfig
		if err := decodeWidgetInput(w, r, &input); err != nil {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		input.CustomIcon = ""
		cloneFrom := r.URL.Query().Get("cloneFrom")
		id, err := newWidgetID()
		if err != nil {
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not create widget ID"})
			return
		}
		input.ID = id
		var validationErr error
		var clonedIcons []string
		err = appStore.Update(func(state *AppState) error {
			widgets, err := widgetConfigs(*state)
			if err != nil {
				return err
			}
			if cloneFrom != "" {
				found := false
				for _, source := range widgets {
					if source.ID == cloneFrom && source.Type == input.Type {
						if input.Type == "section" {
							if r.URL.Query().Get("clearIcon") != "true" {
								input.CustomIcon = source.CustomIcon
							}
						} else {
							preserveWidgetSecrets(&input, source)
						}
						found = true
						break
					}
				}
				if !found {
					validationErr = errors.New("Matching source widget not found")
					return validationErr
				}
			}
			if err := validateWidgetConfig(input); err != nil {
				validationErr = err
				return err
			}
			if err := validateWidgetSection(input, widgets); err != nil {
				validationErr = err
				return err
			}
			input.SortOrder = len(widgets)
			if cloneFrom != "" && input.Type == "section" {
				widgets, err = cloneWidgetSection(widgets, cloneFrom, &input, &clonedIcons)
				if err != nil {
					return err
				}
			} else {
				widgets = append(widgets, input)
			}
			return saveWidgetConfigs(state, widgets)
		})
		if err != nil {
			for _, filename := range clonedIcons {
				if cleanupErr := removeWidgetCustomIcon(filename); cleanupErr != nil {
					log.Printf("remove cloned widget icon: %v", cleanupErr)
				}
			}
			if validationErr != nil {
				jsonOut(w, http.StatusBadRequest, map[string]string{"error": validationErr.Error()})
				return
			}
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		jsonOut(w, http.StatusCreated, sanitizedWidget(input))
	default:
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func widgetHandler(w http.ResponseWriter, r *http.Request) {
	route := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/widgets/"), "/")
	if route == "reorder" {
		widgetReorderHandler(w, r)
		return
	}
	if route == "move" {
		widgetMoveHandler(w, r)
		return
	}
	parts := strings.Split(route, "/")
	id := parts[0]
	if id == "" {
		jsonOut(w, http.StatusNotFound, map[string]string{"error": "Widget not found"})
		return
	}
	if len(parts) == 2 && parts[1] == "data" {
		widgetDataHandler(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "control" {
		widgetMediaControlHandler(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "icon" {
		widgetIconHandler(w, r, id)
		return
	}
	if len(parts) != 1 {
		jsonOut(w, http.StatusNotFound, map[string]string{"error": "Widget not found"})
		return
	}
	switch r.Method {
	case http.MethodPut:
		var input WidgetConfig
		if err := decodeWidgetInput(w, r, &input); err != nil {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		var output WidgetConfig
		var validationErr error
		err := appStore.Update(func(state *AppState) error {
			widgets, err := widgetConfigs(*state)
			if err != nil {
				return err
			}
			for index, previous := range widgets {
				if previous.ID != id {
					continue
				}
				input.ID = id
				input.CustomIcon = previous.CustomIcon
				preserveWidgetSecrets(&input, previous)
				if input.Type != previous.Type {
					validationErr = errors.New("Widget type cannot be changed")
					return validationErr
				}
				if input.Page != previous.Page || input.Side != previous.Side {
					input.SectionID = ""
				}
				if err := validateWidgetConfig(input); err != nil {
					validationErr = err
					return err
				}
				if err := validateWidgetSection(input, widgets); err != nil {
					validationErr = err
					return err
				}
				if input.Type == "section" {
					for child := range widgets {
						if widgets[child].SectionID == id {
							widgets[child].Page = input.Page
							widgets[child].Side = input.Side
						}
					}
				}
				input.SortOrder = previous.SortOrder
				if input.Page != previous.Page {
					input.SortOrder = 0
					for _, widget := range widgets {
						if widget.ID != id && widget.Page == input.Page && widget.SortOrder >= input.SortOrder {
							input.SortOrder = widget.SortOrder + 1
						}
					}
				}
				widgets[index] = input
				if input.Page != previous.Page {
					sortPageWidgets(widgets, previous.Page)
				}
				output = sanitizedWidget(input)
				return saveWidgetConfigs(state, widgets)
			}
			return errors.New("widget not found")
		})
		if err != nil {
			status := http.StatusInternalServerError
			if validationErr != nil {
				status = http.StatusBadRequest
				err = validationErr
			} else if err.Error() == "widget not found" {
				status = http.StatusNotFound
			}
			jsonOut(w, status, map[string]string{"error": err.Error()})
			return
		}
		jsonOut(w, http.StatusOK, output)
	case http.MethodDelete:
		var removedCustomIcons []string
		err := appStore.Update(func(state *AppState) error {
			widgets, err := widgetConfigs(*state)
			if err != nil {
				return err
			}
			index := -1
			for i := range widgets {
				if widgets[i].ID == id {
					index = i
					break
				}
			}
			if index < 0 {
				return errors.New("widget not found")
			}
			page := widgets[index].Page
			if page == 0 {
				// Preserve the displayed side of legacy widgets before their indexes change.
				for position, widgetIndex := range pageWidgetIndices(widgets, page) {
					if !isHomeWidgetSide(widgets[widgetIndex].Side) {
						widgets[widgetIndex].Side = "left"
						if position%2 != 0 {
							widgets[widgetIndex].Side = "right"
						}
					}
				}
			}
			removeChildren := r.URL.Query().Get("contents") == "delete"
			if widgets[index].Type == "section" && r.URL.Query().Get("contents") != "delete" && r.URL.Query().Get("contents") != "keep" {
				return errors.New("Choose whether to keep or delete section contents")
			}
			removedID := widgets[index].ID
			if widgets[index].Type == "section" && !removeChildren {
				order := pageWidgetIndices(widgets, page)
				reordered := make([]int, 0, len(order))
				for _, widgetIndex := range order {
					if widgets[widgetIndex].SectionID == removedID {
						continue
					}
					reordered = append(reordered, widgetIndex)
					if widgets[widgetIndex].ID == removedID {
						for _, childIndex := range order {
							if widgets[childIndex].SectionID == removedID {
								reordered = append(reordered, childIndex)
							}
						}
					}
				}
				for position, widgetIndex := range reordered {
					widgets[widgetIndex].SortOrder = position
				}
			}
			remaining := make([]WidgetConfig, 0, len(widgets))
			for _, widget := range widgets {
				if widget.ID == removedID || (widget.SectionID == removedID && removeChildren) {
					removedCustomIcons = append(removedCustomIcons, widget.CustomIcon)
					continue
				}
				if widget.SectionID == removedID {
					widget.SectionID = ""
				}
				remaining = append(remaining, widget)
			}
			widgets = remaining
			sortPageWidgets(widgets, page)
			return saveWidgetConfigs(state, widgets)
		})
		if err != nil {
			status := http.StatusInternalServerError
			if err.Error() == "widget not found" {
				status = http.StatusNotFound
			} else if err.Error() == "Choose whether to keep or delete section contents" {
				status = http.StatusBadRequest
			}
			jsonOut(w, status, map[string]string{"error": err.Error()})
			return
		}
		for _, icon := range removedCustomIcons {
			if err := removeWidgetCustomIcon(icon); err != nil {
				log.Printf("remove custom widget icon: %v", err)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func widgetIconHandler(w http.ResponseWriter, r *http.Request, id string) {
	widgets, err := widgetConfigs(appStore.Snapshot())
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	for _, widget := range widgets {
		if widget.ID != id {
			continue
		}
		switch r.Method {
		case http.MethodGet:
			if widget.CustomIcon != "" {
				path, err := widgetCustomIconPath(widget.CustomIcon)
				if err != nil {
					jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Custom widget icon reference is invalid"})
					return
				}
				icon, err := os.ReadFile(path)
				if err == nil {
					imageResponseHeaders(w)
					w.Header().Set("Content-Type", widgetCustomIconContentType(widget.CustomIcon))
					w.Header().Set("Cache-Control", "no-store")
					_, _ = w.Write(icon)
					return
				}
				if !errors.Is(err, os.ErrNotExist) {
					jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not read the custom widget icon"})
					return
				}
				log.Printf("custom widget icon missing for widget %s", widget.ID)
				jsonOut(w, http.StatusNotFound, map[string]string{"error": "Custom widget icon file not found"})
				return
			}
			if widget.Type == "shortcut" {
				serveShortcutIcon(w, r, widget)
				return
			}
			settings := appStore.Snapshot().Settings
			icon, fallback, err := readCachedWidgetIcon(widget.Type, settings["widget_icon_style"])
			if err != nil {
				jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not read the cached widget icon"})
				return
			}
			imageResponseHeaders(w)
			w.Header().Set("Content-Type", "image/svg+xml")
			if fallback {
				w.Header().Set("Cache-Control", "no-store")
			} else {
				w.Header().Set("Cache-Control", "public, max-age=3600")
			}
			_, _ = w.Write(icon)
		case http.MethodPost:
			uploadWidgetCustomIcon(w, r, widget)
		case http.MethodDelete:
			filename, err := setWidgetCustomIcon(widget.ID, "")
			if err != nil {
				status := http.StatusInternalServerError
				if err.Error() == "widget not found" {
					status = http.StatusNotFound
				}
				jsonOut(w, status, map[string]string{"error": err.Error()})
				return
			}
			if err := removeWidgetCustomIcon(filename); err != nil {
				log.Printf("remove custom widget icon: %v", err)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		}
		return
	}
	jsonOut(w, http.StatusNotFound, map[string]string{"error": "Widget not found"})
}

func serveShortcutIcon(w http.ResponseWriter, r *http.Request, widget WidgetConfig) {
	hash := sha256.Sum256([]byte(widget.Href))
	cacheDir := filepath.Join(widgetIconDir, "shortcuts")
	prefix := filepath.Join(cacheDir, hex.EncodeToString(hash[:]))
	mu := &shortcutIconLocks[int(hash[0])%len(shortcutIconLocks)]
	mu.Lock()
	defer mu.Unlock()
	matches, err := filepath.Glob(prefix + ".*")
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not read shortcut icon cache"})
		return
	}
	if len(matches) == 0 {
		body, extension, err := fetchFavicon(widget.Href)
		if err != nil {
			jsonOut(w, http.StatusNotFound, map[string]string{"error": "Could not retrieve shortcut favicon"})
			return
		}
		if err := os.MkdirAll(cacheDir, 0755); err != nil {
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not create shortcut icon cache"})
			return
		}
		filename := prefix + extension
		if err := os.WriteFile(filename, body, 0644); err != nil {
			jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not save shortcut favicon"})
			return
		}
		matches = []string{filename}
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	serveImageFile(w, r, matches[0])
}

func uploadWidgetCustomIcon(w http.ResponseWriter, r *http.Request, widget WidgetConfig) {
	r.Body = http.MaxBytesReader(w, r.Body, maxWidgetCustomIconBytes+(1<<20))
	file, _, err := r.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			jsonOut(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Icon upload exceeds the 5 MB limit"})
			return
		}
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "No icon file was provided"})
		return
	}
	defer file.Close()
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	body, err := io.ReadAll(io.LimitReader(file, maxWidgetCustomIconBytes+1))
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Could not read the icon file"})
		return
	}
	if len(body) > maxWidgetCustomIconBytes {
		jsonOut(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Icon upload exceeds the 5 MB limit"})
		return
	}
	if bytes.Contains(bytes.ToLower(body), []byte("<svg")) && validateWidgetCustomSVG(body) != nil {
		if body, err = sanitizeWidgetCustomSVG(body); err != nil {
			jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	extension, contentType, err := validateWidgetCustomIcon(body)
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	fileID, err := newWidgetID()
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not create a custom icon filename"})
		return
	}
	filename := fileID + extension
	path, err := widgetCustomIconPath(filename)
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not create a custom icon path"})
		return
	}
	customIconDir := filepath.Dir(path)
	if err := os.MkdirAll(customIconDir, 0755); err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not create the custom icon directory"})
		return
	}
	temporary, err := os.CreateTemp(customIconDir, ".custom-widget-icon-*.tmp")
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not save the icon file"})
		return
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := temporary.Write(body); err != nil {
		_ = temporary.Close()
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not save the icon file"})
		return
	}
	if err := temporary.Chmod(0644); err != nil {
		_ = temporary.Close()
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not set icon file permissions"})
		return
	}
	if err := temporary.Close(); err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not finish saving the icon file"})
		return
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not store the icon file"})
		return
	}
	oldFilename, err := setWidgetCustomIcon(widget.ID, filename)
	if err != nil {
		_ = os.Remove(path)
		status := http.StatusInternalServerError
		if err.Error() == "widget not found" {
			status = http.StatusNotFound
		}
		jsonOut(w, status, map[string]string{"error": err.Error()})
		return
	}
	if err := removeWidgetCustomIcon(oldFilename); err != nil {
		log.Printf("remove replaced custom widget icon: %v", err)
	}
	jsonOut(w, http.StatusOK, map[string]string{"customIcon": filename, "contentType": contentType})
}

func setWidgetCustomIcon(widgetID, filename string) (string, error) {
	if filename != "" && !validWidgetCustomIconName(filename) {
		return "", errors.New("invalid custom widget icon filename")
	}
	var previous string
	err := appStore.Update(func(state *AppState) error {
		widgets, err := widgetConfigs(*state)
		if err != nil {
			return err
		}
		for index := range widgets {
			if widgets[index].ID != widgetID {
				continue
			}
			previous = widgets[index].CustomIcon
			widgets[index].CustomIcon = filename
			return saveWidgetConfigs(state, widgets)
		}
		return errors.New("widget not found")
	})
	return previous, err
}

func widgetCustomIconContentType(filename string) string {
	switch filepath.Ext(filename) {
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	default:
		return "application/octet-stream"
	}
}

func widgetSourceOptionName(widgetType string) string {
	switch widgetType {
	case "iframe":
		return "src"
	case "mjpeg":
		return "stream"
	case "azuredevops", "cloudflared", "coin-market-cap", "disk-space", "cpu", "memory", "jdownloader", "nextdns", "shortcut", "stocks", "tailscale", "weather":
		return ""
	default:
		return "endpoint"
	}
}

func pageWidgetIndices(widgets []WidgetConfig, page int) []int {
	order := make([]int, 0)
	for index := range widgets {
		if widgets[index].Page == page {
			order = append(order, index)
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		return widgets[order[i]].SortOrder < widgets[order[j]].SortOrder
	})
	return order
}

func sortPageWidgets(widgets []WidgetConfig, page int) {
	for position, index := range pageWidgetIndices(widgets, page) {
		widgets[index].SortOrder = position
	}
}

func isHomeWidgetSide(side string) bool {
	return side == "left" || side == "right" || side == "bottom"
}

func validWidgetSide(page int, side string) bool {
	if page == 0 {
		return side == "" || isHomeWidgetSide(side)
	}
	return side == "" || side == "left" || side == "right"
}

func validateWidgetSection(widget WidgetConfig, widgets []WidgetConfig) error {
	if widget.SectionID == "" {
		return nil
	}
	if widget.Type == "section" {
		return errors.New("Sections cannot be nested")
	}
	for _, section := range widgets {
		if section.ID == widget.SectionID && section.Type == "section" && section.Page == widget.Page && section.Side == widget.Side {
			return nil
		}
	}
	return errors.New("Section must exist on the same page and side")
}

func widgetMoveHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var input struct {
		ID        string `json:"id"`
		Page      int    `json:"page"`
		Side      string `json:"side"`
		SectionID string `json:"sectionId"`
		Position  int    `json:"position"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Page < 0 || input.Page > dockerWidgetPage || input.Position < 0 ||
		(input.Page == 0 && !isHomeWidgetSide(input.Side)) ||
		(input.Page == dockerWidgetPage && !validWidgetSide(input.Page, input.Side)) ||
		(input.Page != 0 && input.Page != dockerWidgetPage && input.Side != "") {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid widget placement"})
		return
	}
	var validationErr error
	var notFound bool
	if input.Page == dockerWidgetPage && input.Side == "" {
		input.Side = "left"
	}
	err := appStore.Update(func(state *AppState) error {
		widgets, err := widgetConfigs(*state)
		if err != nil {
			return err
		}
		// Freeze legacy alternating sides before order changes.
		for position, index := range pageWidgetIndices(widgets, 0) {
			if !isHomeWidgetSide(widgets[index].Side) {
				widgets[index].Side = "left"
				if position%2 != 0 {
					widgets[index].Side = "right"
				}
			}
		}
		if input.Page == dockerWidgetPage {
			for index := range widgets {
				if widgets[index].Page == dockerWidgetPage && widgets[index].Side == "" {
					widgets[index].Side = "left"
				}
			}
		}
		moving := -1
		for i := range widgets {
			if widgets[i].ID == input.ID {
				moving = i
				break
			}
		}
		if moving < 0 {
			notFound = true
			return errors.New("Widget not found")
		}
		oldPage := widgets[moving].Page
		widgets[moving].Page = input.Page
		widgets[moving].Side = input.Side
		widgets[moving].SectionID = input.SectionID
		if err := validateWidgetSection(widgets[moving], widgets); err != nil {
			validationErr = err
			return err
		}
		if widgets[moving].Type == "section" {
			for i := range widgets {
				if widgets[i].SectionID == input.ID {
					widgets[i].Page = input.Page
					widgets[i].Side = input.Side
				}
			}
		}
		order := pageWidgetIndices(widgets, input.Page)
		withoutMoving := make([]int, 0, len(order))
		siblings := make([]int, 0)
		for _, index := range order {
			if index == moving {
				continue
			}
			withoutMoving = append(withoutMoving, index)
			if widgets[index].SectionID == input.SectionID && ((input.Page != 0 && input.Page != dockerWidgetPage) || widgets[index].Side == input.Side) {
				siblings = append(siblings, index)
			}
		}
		position := input.Position
		if position > len(siblings) {
			position = len(siblings)
		}
		insertAt := len(withoutMoving)
		if len(siblings) > 0 {
			anchor := siblings[len(siblings)-1]
			before := false
			if position < len(siblings) {
				anchor = siblings[position]
				before = true
			}
			for i, index := range withoutMoving {
				if index == anchor {
					insertAt = i
					if !before {
						insertAt++
					}
					break
				}
			}
		}
		withoutMoving = append(withoutMoving, 0)
		copy(withoutMoving[insertAt+1:], withoutMoving[insertAt:])
		withoutMoving[insertAt] = moving
		for position, index := range withoutMoving {
			widgets[index].SortOrder = position
		}
		if oldPage != input.Page {
			sortPageWidgets(widgets, oldPage)
		}
		return saveWidgetConfigs(state, widgets)
	})
	if err != nil {
		status := http.StatusInternalServerError
		if validationErr != nil {
			status = http.StatusBadRequest
		} else if notFound {
			status = http.StatusNotFound
		}
		jsonOut(w, status, map[string]string{"error": err.Error()})
		return
	}
	jsonOut(w, http.StatusOK, map[string]bool{"ok": true})
}

func decodeWidgetInput(w http.ResponseWriter, r *http.Request, input *WidgetConfig) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxWidgetConfigBytes)
	if err := json.NewDecoder(r.Body).Decode(input); err != nil {
		return errors.New("Invalid widget JSON")
	}
	// Record an explicit empty selection without changing the defaults for earlier widgets.
	if input.Type == "disk-space" && input.Fields != nil && len(input.Fields) == 0 {
		if input.Options == nil {
			input.Options = make(map[string]string)
		}
		_, hasUsed := input.Options["show_used"]
		_, hasFree := input.Options["show_free"]
		_, hasTotal := input.Options["show_total"]
		if !hasUsed && !hasFree && !hasTotal {
			input.Options["show_used"] = "false"
			input.Options["show_free"] = "false"
		}
	}
	return nil
}

func widgetSizeLimits(widgetType string) (int, int) {
	if widgetType == "shortcut" {
		return 8, 6
	}
	return 4, 3
}

var healthContainerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,254}$`)

func validateWidgetConfig(widget WidgetConfig) error {
	if widget.HealthContainer != "" && !healthContainerName.MatchString(widget.HealthContainer) {
		return errors.New("Invalid monitoring container name")
	}
	if widget.Type == "section" {
		if strings.TrimSpace(widget.Name) == "" || len(widget.Name) > 120 {
			return errors.New("Section name is required and must be 120 characters or fewer")
		}
		if widget.Page < 0 || widget.Page > dockerWidgetPage || !validWidgetSide(widget.Page, widget.Side) || widget.SectionID != "" {
			return errors.New("Invalid section placement")
		}
		if widget.Width < 1 || widget.Width > 4 {
			return errors.New("Section width must be between 1 and 4 columns")
		}
		if len(widget.Icon) > 128 {
			return errors.New("Section icon must be 128 bytes or fewer")
		}
		return nil
	}
	definition, exists := widgetDefinitionByType[widget.Type]
	if !exists {
		return errors.New("Unknown widget type")
	}
	if strings.TrimSpace(widget.Name) == "" || len(widget.Name) > 120 {
		return errors.New("Widget name is required and must be 120 characters or fewer")
	}
	if widget.Page < 0 || widget.Page > dockerWidgetPage {
		return errors.New("Invalid widget page")
	}
	if !validWidgetSide(widget.Page, widget.Side) {
		return errors.New("Widget side must be left or right, or bottom on Home")
	}
	maxWidth, maxHeight := widgetSizeLimits(widget.Type)
	if widget.Width < 1 || widget.Width > maxWidth || widget.Height < 1 || widget.Height > maxHeight {
		return fmt.Errorf("Width must be between 1 and %d columns and height between 1 and %d rows", maxWidth, maxHeight)
	}
	if widget.Type != "stocks" && len(widget.Fields) > 4 {
		return errors.New("A widget can display at most four fields")
	}
	if widget.CustomIcon != "" && !validWidgetCustomIconName(widget.CustomIcon) {
		return errors.New("Custom widget icon reference is invalid")
	}
	if widget.Type == "shortcut" && strings.TrimSpace(widget.Href) == "" {
		return errors.New("Shortcut href is required")
	}
	if href := strings.TrimSpace(widget.Href); href != "" {
		if widget.Type == "disk-space" {
			return errors.New("Disk Space widgets do not support links")
		}
		parsed, err := url.Parse(href)
		if err != nil || !validBookmarkURL(href) || parsed.User != nil {
			return errors.New("Widget href must be an absolute HTTP or HTTPS URL without credentials")
		}
	}
	if widget.Options == nil {
		widget.Options = map[string]string{}
	}
	sourceOption := widgetSourceOptionName(widget.Type)
	if sourceOption != "" {
		endpoint := strings.TrimSpace(widget.Options[sourceOption])
		if endpoint == "" && widget.Type == "calendar" {
			// Sonarr and Radarr integrations use the configured service widgets.
		} else if !validBookmarkURL(endpoint) {
			return errors.New("Widget source must be an absolute HTTP or HTTPS URL")
		} else {
			parsed, err := url.Parse(endpoint)
			if err != nil || parsed.User != nil {
				return errors.New("Widget source URL is invalid")
			}
		}
		if widget.Type == "calendar" {
			for _, service := range []struct{ widgetType, name string }{{"sonarr", "Sonarr"}, {"radarr", "Radarr"}} {
				endpoint := strings.TrimSpace(widget.Options[service.widgetType+"_url"])
				if endpoint != "" {
					parsed, err := url.Parse(endpoint)
					if !validBookmarkURL(endpoint) || err != nil || parsed.User != nil {
						return fmt.Errorf("%s URL must be an absolute HTTP or HTTPS URL without credentials", service.name)
					}
					if strings.TrimSpace(widget.Options[service.widgetType+"_api_key"]) == "" {
						return fmt.Errorf("%s API key is required when its URL is set", service.name)
					}
				}
				href := strings.TrimSpace(widget.Options[service.widgetType+"_href"])
				if href != "" {
					parsed, err := url.Parse(href)
					if !validBookmarkURL(href) || err != nil || parsed.User != nil {
						return fmt.Errorf("%s href base URL must be an absolute HTTP or HTTPS URL without credentials", service.name)
					}
				}
			}
		}
	}
	usageFieldPaths := make(map[string]bool)
	for _, field := range widget.Fields {
		if containsString([]string{"disk-space", "cpu", "memory"}, widget.Type) {
			if !containsString([]string{"used", "free", "total"}, field.Path) || usageFieldPaths[field.Path] {
				return errors.New("Usage fields must contain unique Used, Free, or Total entries")
			}
			usageFieldPaths[field.Path] = true
		}
		if strings.TrimSpace(field.Label) == "" || len(field.Label) > 60 || strings.TrimSpace(field.Path) == "" || len(field.Path) > 200 {
			return errors.New("Each widget field needs a label and a JSON path")
		}
		if widget.Type == "customapi" {
			if field.Format != "" && !containsString([]string{
				"text", "number", "float", "percent", "duration", "bytes", "bitrate", "size", "date", "relativeDate",
			}, field.Format) {
				return errors.New("Custom API field contains an unsupported format")
			}
			if err := validateCustomAPIFieldOptions(field.Options); err != nil {
				return err
			}
		}
	}
	for _, option := range definition.Options {
		if option.Required && strings.TrimSpace(widget.Options[option.Name]) == "" && option.Name != sourceOption {
			return fmt.Errorf("%s is required", option.Label)
		}
	}
	for key, value := range widget.Options {
		if len(key) > 60 || len(value) > 2048 {
			return errors.New("Widget option is too long")
		}
		known := false
		for _, option := range definition.Options {
			if option.Name == key {
				known = true
				if key == "authHeader" && value != "" && !validWidgetHTTPHeaderName(value) {
					return errors.New("Widget contains an invalid authentication header name")
				}
				if option.Type == "select" && value != "" {
					validChoice := false
					for _, choice := range option.Choices {
						if value == choice {
							validChoice = true
							break
						}
					}
					if !validChoice {
						return errors.New("Widget option contains an invalid selection")
					}
				}
				if option.Type == "checkbox" && value != "" && value != "true" && value != "false" {
					return errors.New("Widget option must be true or false")
				}
				if option.Type == "number" && value != "" {
					number, err := strconv.ParseFloat(value, 64)
					if err != nil || (option.Min != 0 && number < option.Min) ||
						(option.Max != 0 && number > option.Max) {
						return errors.New("Widget option contains an invalid number")
					}
				}
				if key == "headers" && value != "" {
					var headers map[string]string
					if err := json.Unmarshal([]byte(value), &headers); err != nil {
						return errors.New("Custom API headers must be a JSON object of string values")
					}
					for name, headerValue := range headers {
						if !validWidgetHTTPHeaderName(name) || strings.ContainsAny(headerValue, "\r\n") {
							return errors.New("Custom API contains an invalid request header")
						}
					}
				}
				if key == "custom" && value != "" {
					if err := validateHomeAssistantCustom(value); err != nil {
						return err
					}
				}
				break
			}
		}
		if !known && widget.Type == "disk-space" && legacyDiskSpaceVisibilityOption(key) {
			known = value == "" || value == "true" || value == "false"
		}
		if !known && widget.Type == "komodo" && key == "mode" {
			known = containsString([]string{"containers", "stacks", "summary"}, value)
		}
		if !known && widget.Type == "customapi" && key == "refresh_interval" {
			known = true
			if value != "" {
				number, err := strconv.ParseFloat(value, 64)
				if err != nil || number < 1000 || number > 3600000 {
					return errors.New("Widget option contains an invalid number")
				}
			}
		}
		if !known {
			return errors.New("Widget contains an unsupported option")
		}
	}
	if widget.Type == "customapi" && widget.Options["display"] == "dynamic-list" &&
		(strings.TrimSpace(widget.Options["name_path"]) == "" || strings.TrimSpace(widget.Options["label_path"]) == "") {
		return errors.New("Dynamic-list display requires name and value JSON paths")
	}
	if widget.Type == "stocks" {
		if raw := widget.Options["refresh_minutes"]; raw != "" {
			if _, err := strconv.Atoi(raw); err != nil {
				return errors.New("Stock refresh interval must be a whole number of minutes")
			}
		}
		_, err := stockSymbols(widget.Options["symbol"])
		return err
	}
	if widget.Type == "disk-space" {
		_, err := diskSpaceOptionsFromWidget(widget)
		return err
	}
	if widget.Type == "weather" {
		_, err := weatherOptionsFromWidget(widget)
		return err
	}
	return nil
}

func validateCustomAPIFieldOptions(options map[string]any) error {
	if len(options) == 0 {
		return nil
	}
	allowed := map[string]bool{
		"prefix": true, "suffix": true, "scale": true, "remap": true, "locale": true,
		"dateStyle": true, "timeStyle": true, "style": true, "numeric": true,
		"additionalField": true,
	}
	for key, value := range options {
		if !allowed[key] {
			return errors.New("Custom API field contains an unsupported formatting option")
		}
		switch key {
		case "prefix", "suffix", "locale", "dateStyle", "timeStyle", "style", "numeric":
			if _, ok := value.(string); !ok {
				return errors.New("Custom API formatting options must use the correct value types")
			}
		case "scale":
			if _, err := customAPIScale(value); err != nil {
				return errors.New("Custom API scale must be a number or a simple fraction")
			}
		case "remap":
			entries, ok := value.([]any)
			if !ok || len(entries) > 30 {
				return errors.New("Custom API remap must be a list of at most 30 mappings")
			}
		case "additionalField":
			entry, ok := value.(map[string]any)
			if !ok || strings.TrimSpace(fmt.Sprint(entry["field"])) == "" {
				return errors.New("Custom API additionalField needs a JSON path")
			}
			if color, ok := entry["color"].(string); ok &&
				!containsString([]string{"theme", "adaptive", "black", "white"}, color) {
				return errors.New("Custom API additionalField has an unsupported color")
			}
		}
	}
	return nil
}

func newWidgetID() (string, error) {
	var value [12]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func widgetReorderHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var input struct {
		Page int      `json:"page"`
		IDs  []string `json:"ids"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Page < 0 || input.Page > dockerWidgetPage {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid widget order"})
		return
	}
	err := appStore.Update(func(state *AppState) error {
		widgets, err := widgetConfigs(*state)
		if err != nil {
			return err
		}
		byID := make(map[string]WidgetConfig, len(widgets))
		for _, widget := range widgets {
			byID[widget.ID] = widget
		}
		seen := make(map[string]bool, len(input.IDs))
		for index, id := range input.IDs {
			widget, exists := byID[id]
			if !exists || widget.Page != input.Page || seen[id] {
				return errors.New("Widget order contains an invalid ID")
			}
			seen[id] = true
			widget.SortOrder = index
			byID[id] = widget
		}
		for id, widget := range byID {
			if widget.Page == input.Page && !seen[id] {
				return errors.New("Widget order must include every widget on the page")
			}
		}
		for i := range widgets {
			widgets[i] = byID[widgets[i].ID]
		}
		return saveWidgetConfigs(state, widgets)
	})
	if err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	jsonOut(w, http.StatusOK, map[string]bool{"ok": true})
}

func widgetDataHandler(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	widgets, err := widgetConfigs(appStore.Snapshot())
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	for _, widget := range widgets {
		if widget.ID != id {
			continue
		}
		var data WidgetData
		if widget.Type == "calendar" {
			data, err = fetchCalendarWidgetData(r, widget, widgets)
		} else {
			data, err = fetchWidgetData(r, widget)
		}
		if err != nil {
			log.Printf("widget data unavailable for %s (%s): %v", widget.Name, widget.ID, err)
			jsonOut(w, http.StatusOK, unavailableWidgetData(widget, err))
			return
		}
		jsonOut(w, http.StatusOK, data)
		return
	}
	jsonOut(w, http.StatusNotFound, map[string]string{"error": "Widget not found"})
}

func widgetMediaControlHandler(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		jsonOut(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	var input widgetMediaControlRequest
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid media control request"})
		return
	}
	if input.SessionID == "" || len(input.SessionID) > 128 ||
		strings.ContainsAny(input.SessionID, "/?#") ||
		(input.Command != "Pause" && input.Command != "Unpause") {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Invalid media control action"})
		return
	}
	widgets, err := widgetConfigs(appStore.Snapshot())
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var widget *WidgetConfig
	for index := range widgets {
		if widgets[index].ID == id {
			widget = &widgets[index]
			break
		}
	}
	if widget == nil {
		jsonOut(w, http.StatusNotFound, map[string]string{"error": "Widget not found"})
		return
	}
	if widget.Type != "jellyfin" && widget.Type != "emby" {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Media controls are only supported for Jellyfin and Emby"})
		return
	}
	if !optionBool(*widget, "enable_media_control", true) {
		jsonOut(w, http.StatusForbidden, map[string]string{"error": "Media controls are disabled for this widget"})
		return
	}
	sessionEndpoint := "emby/Sessions"
	command := input.Command
	if widget.Type == "jellyfin" && optionString(*widget, "version", "1") == "2" {
		sessionEndpoint = "emby/SessionsV2"
		command += "V2"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	root, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || root.Host == "" {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "Widget API endpoint is invalid"})
		return
	}
	sessionsURL := *root
	sessionsURL.Path = strings.TrimRight(sessionsURL.Path, "/") + "/" + sessionEndpoint
	body, err := fetchWidgetResponse(ctx, *widget, sessionsURL.String())
	if err != nil {
		jsonOut(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	var sessions []struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(body, &sessions); err != nil {
		jsonOut(w, http.StatusBadGateway, map[string]string{"error": "Media session response must be a JSON array"})
		return
	}
	activeSession := false
	for _, session := range sessions {
		if session.ID == input.SessionID {
			activeSession = true
			break
		}
	}
	if !activeSession {
		jsonOut(w, http.StatusNotFound, map[string]string{"error": "Media session is no longer active"})
		return
	}
	controlURL := *root
	controlURL.Path = strings.TrimRight(controlURL.Path, "/") + "/emby/Sessions/" +
		url.PathEscape(input.SessionID) + "/Playing/" + command
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, controlURL.String(), nil)
	if err != nil {
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "Could not create media control request"})
		return
	}
	request.Header.Set("Accept", "application/json")
	if token := widget.Options["api_key"]; token != "" {
		request.Header.Set(widgetAPIKeyHeader(widget.Type), token)
	}
	if username := widget.Options["username"]; username != "" {
		request.SetBasicAuth(username, widget.Options["password"])
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(request)
	if err != nil {
		jsonOut(w, http.StatusBadGateway, map[string]string{"error": "Could not connect to media server"})
		return
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		jsonOut(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("Media server returned HTTP %d", response.StatusCode)})
		return
	}
	jsonOut(w, http.StatusOK, map[string]bool{"ok": true})
}

func fetchCalendarWidgetData(r *http.Request, calendarWidget WidgetConfig, widgets []WidgetConfig) (WidgetData, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	query := r.URL.Query()
	now, err := time.Parse(time.RFC3339, query.Get("now"))
	if err != nil {
		now = time.Now()
	}
	location := time.UTC
	for _, zone := range []string{strings.TrimSpace(calendarWidget.Options["timezone"]), query.Get("timezone")} {
		if zone != "" {
			if loc, err := time.LoadLocation(zone); err == nil {
				location = loc
				break
			}
		}
	}
	now = now.In(location)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	previousDays := optionInt(calendarWidget, "previous_days", 0)
	if previousDays > 0 {
		start = start.AddDate(0, 0, -previousDays)
	}
	end := start.AddDate(1, 0, 0)
	items := make([]WidgetValue, 0)
	configured := map[string]bool{"sonarr": false, "radarr": false}
	var messages []string
	for _, service := range []struct{ widgetType, name string }{{"sonarr", "Sonarr"}, {"radarr", "Radarr"}} {
		endpoint := strings.TrimSpace(calendarWidget.Options[service.widgetType+"_url"])
		if endpoint != "" {
			configured[service.widgetType] = true
			serviceWidget := WidgetConfig{
				ID: calendarWidget.ID, Type: service.widgetType, Name: service.name,
				Href: calendarWidget.Options[service.widgetType+"_href"],
				Options: map[string]string{
					"endpoint":    endpoint,
					"api_key":     calendarWidget.Options[service.widgetType+"_api_key"],
					"unmonitored": calendarWidget.Options["unmonitored"],
				},
			}
			events, err := fetchCalendarServiceEvents(ctx, serviceWidget, start, end)
			if err != nil {
				log.Printf("calendar integration unavailable for %s (%s): %v", serviceWidget.Name, serviceWidget.ID, err)
				messages = append(messages, serviceWidget.Name+" data unavailable")
				continue
			}
			items = append(items, events...)
			continue
		}
		for _, widget := range widgets {
			if widget.Type != service.widgetType {
				continue
			}
			configured[service.widgetType] = true
			events, err := fetchCalendarServiceEvents(ctx, widget, start, end)
			if err != nil {
				log.Printf("calendar integration unavailable for %s (%s): %v", widget.Name, widget.ID, err)
				messages = append(messages, widget.Name+" data unavailable")
				continue
			}
			items = append(items, events...)
		}
	}
	if endpoint := strings.TrimSpace(calendarWidget.Options["endpoint"]); endpoint != "" {
		body, _, err := fetchWidgetResponseWithHeaders(ctx, calendarWidget, endpoint, "text/calendar, text/plain;q=0.9")
		if err != nil {
			log.Printf("calendar iCalendar feed unavailable for %s (%s): %v", calendarWidget.Name, calendarWidget.ID, err)
			messages = append(messages, "iCalendar feed unavailable")
		} else if feed, parseErr := parseCalendarFeed(body, start); parseErr != nil {
			log.Printf("calendar iCalendar feed invalid for %s (%s): %v", calendarWidget.Name, calendarWidget.ID, parseErr)
			messages = append(messages, "iCalendar feed unavailable")
		} else {
			if optionBool(calendarWidget, "ical_show_name", false) {
				name := optionString(calendarWidget, "ical_name", "iCalendar")
				for index := range feed.Items {
					feed.Items[index].Value = name + ": " + feed.Items[index].Value
				}
			}
			items = append(items, feed.Items...)
		}
	}
	if !configured["sonarr"] && !configured["radarr"] {
		messages = append(messages, "Configure Sonarr or Radarr URL and API key, or add their service widgets, to show upcoming releases")
	} else {
		for _, service := range []string{"Sonarr", "Radarr"} {
			if !configured[strings.ToLower(service)] {
				messages = append(messages, service+" widget not configured")
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Label == items[j].Label {
			return items[i].Time < items[j].Time
		}
		return items[i].Label < items[j].Label
	})
	maxEvents := optionInt(calendarWidget, "max_events", 10)
	if len(items) > maxEvents {
		items = items[:maxEvents]
	}
	return WidgetData{
		Items: items, Message: strings.Join(messages, " | "),
		CalendarView:   optionString(calendarWidget, "view", "monthly"),
		FirstDayInWeek: optionString(calendarWidget, "first_day_in_week", "monday"),
		MaxEvents:      maxEvents, ShowTime: optionBool(calendarWidget, "show_time", false),
		Timezone: location.String(),
	}, nil
}

func fetchCalendarServiceEvents(ctx context.Context, widget WidgetConfig, start, end time.Time) ([]WidgetValue, error) {
	root, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || root.Host == "" {
		return nil, errors.New("service endpoint is invalid")
	}
	endpoint, err := url.Parse(widgetAdapterURL(root, "/api/v3/calendar"))
	if err != nil {
		return nil, errors.New("service calendar URL is invalid")
	}
	query := endpoint.Query()
	// Service queries use UTC dates. Include the full local day on either side.
	query.Set("start", start.UTC().Format("2006-01-02"))
	query.Set("end", end.AddDate(0, 0, 1).UTC().Format("2006-01-02"))
	switch widget.Type {
	case "sonarr":
		query.Set("includeSeries", "true")
	case "radarr":
		query.Set("includeMovie", "true")
	default:
		return nil, errors.New("calendar integration must be Sonarr or Radarr")
	}
	if optionBool(widget, "unmonitored", false) {
		query.Set("unmonitored", "true")
	}
	endpoint.RawQuery = query.Encode()
	body, err := fetchWidgetResponse(ctx, widget, endpoint.String())
	if err != nil {
		return nil, err
	}
	var events []map[string]any
	if err := decodeWidgetAdapterJSON(body, &events); err != nil {
		return nil, errors.New("service calendar response must be a JSON array")
	}
	items := make([]WidgetValue, 0, len(events))
	hrefBase := strings.TrimSpace(widget.Href)
	if hrefBase == "" {
		hrefBase = widget.Options["endpoint"]
	}
	for _, event := range events {
		date, releaseType, ok := calendarEventDateForService(event, widget.Type, start, end)
		if !ok {
			continue
		}
		title := calendarEventTitle(event, widget.Type)
		if title == "" {
			continue
		}
		items = append(items, WidgetValue{
			Label: date.Format("20060102"), Value: title,
			Time:   calendarEventTime(event, widget.Type, date),
			Href:   calendarServiceEventHref(event, widget.Type, hrefBase),
			Source: widget.Type, Tooltip: calendarEventTooltip(event, widget.Type),
			ReleaseType: releaseType, Downloaded: calendarEventDownloaded(event),
		})
	}
	return items, nil
}

func calendarServiceEventHref(event map[string]any, service, baseURL string) string {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || !validBookmarkURL(baseURL) || base.User != nil {
		return ""
	}
	segments := []string{}
	switch service {
	case "sonarr":
		series, _ := event["series"].(map[string]any)
		slug, _ := series["titleSlug"].(string)
		id := calendarEventNumber(series["id"])
		if id < 1 {
			id = calendarEventNumber(event["seriesId"])
		}
		if strings.TrimSpace(slug) == "" || id < 1 {
			return ""
		}
		segments = []string{"series", slug, strconv.Itoa(id)}
	case "radarr":
		slug, _ := event["titleSlug"].(string)
		movie, _ := event["movie"].(map[string]any)
		if strings.TrimSpace(slug) == "" {
			slug, _ = movie["titleSlug"].(string)
		}
		if strings.TrimSpace(slug) != "" {
			segments = []string{"movie", slug}
		} else {
			id := calendarEventNumber(event["movieId"])
			if id < 1 {
				id = calendarEventNumber(movie["id"])
			}
			if id < 1 {
				id = calendarEventNumber(event["id"])
			}
			if id < 1 {
				return ""
			}
			segments = []string{"movie", strconv.Itoa(id)}
		}
	default:
		return ""
	}
	escapedSegments := make([]string, len(segments))
	for index, segment := range segments {
		escapedSegments[index] = url.PathEscape(segment)
	}
	pathSuffix := "/" + strings.Join(segments, "/")
	escapedSuffix := "/" + strings.Join(escapedSegments, "/")
	basePath := strings.TrimRight(base.Path, "/")
	escapedBasePath := strings.TrimRight(base.EscapedPath(), "/")
	base.Path = basePath + pathSuffix
	base.RawPath = escapedBasePath + escapedSuffix
	base.Fragment = ""
	return base.String()
}

func calendarEventTime(event map[string]any, service string, date time.Time) string {
	var candidates []string
	switch service {
	case "sonarr":
		candidates = []string{"airDateUtc"}
	case "radarr":
		candidates = []string{"digitalRelease", "inCinemas", "physicalRelease"}
	}
	for _, key := range candidates {
		if value, ok := event[key].(string); ok {
			if service == "radarr" {
				candidate, valid := parseWidgetCalendarDate(value, date.Location())
				if !valid || !candidate.Equal(date) {
					continue
				}
			}
			if parsed, err := time.Parse(time.RFC3339, value); err == nil {
				return parsed.UTC().Format(time.RFC3339)
			}
		}
	}
	return ""
}

func calendarEventDateForService(event map[string]any, service string, start, end time.Time) (time.Time, string, bool) {
	var candidates []struct{ key, releaseType string }
	switch service {
	case "sonarr":
		if value, ok := event["airDateUtc"].(string); ok {
			if date, valid := parseWidgetCalendarDate(value, start.Location()); valid {
				return date, "", !date.Before(start) && !date.After(end)
			}
		}
		candidates = []struct{ key, releaseType string }{{"airDate", ""}}
	case "radarr":
		candidates = []struct{ key, releaseType string }{
			{"digitalRelease", "Digital"}, {"inCinemas", "Cinema"}, {"physicalRelease", "Physical"},
		}
	}
	var earliest time.Time
	var releaseTypes []string
	for _, candidate := range candidates {
		value, ok := event[candidate.key].(string)
		if !ok || value == "" {
			continue
		}
		date, ok := parseWidgetCalendarDate(value, start.Location())
		if !ok || date.Before(start) || date.After(end) {
			continue
		}
		if earliest.IsZero() || date.Before(earliest) {
			earliest = date
			releaseTypes = nil
		}
		if date.Equal(earliest) && candidate.releaseType != "" {
			releaseTypes = append(releaseTypes, candidate.releaseType)
		}
	}
	if earliest.IsZero() {
		return time.Time{}, "", false
	}
	return earliest, strings.Join(releaseTypes, " / "), true
}

func parseWidgetCalendarDate(value string, location *time.Location) (time.Time, bool) {
	if instant, err := time.Parse(time.RFC3339, value); err == nil {
		local := instant.In(location)
		return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location), true
	}
	date, err := time.ParseInLocation("2006-01-02", value, location)
	return date, err == nil
}

func calendarEventTitle(event map[string]any, service string) string {
	title, _ := event["title"].(string)
	if service != "sonarr" {
		return title
	}
	seriesTitle := ""
	if series, ok := event["series"].(map[string]any); ok {
		seriesTitle, _ = series["title"].(string)
	}
	parts := make([]string, 0, 2)
	if seriesTitle != "" {
		parts = append(parts, seriesTitle)
	}
	if title != "" {
		parts = append(parts, title)
	}
	return strings.Join(parts, " - ")
}

func calendarEventTooltip(event map[string]any, service string) string {
	if service != "sonarr" {
		return ""
	}
	season := calendarEventNumber(event["seasonNumber"])
	episode := calendarEventNumber(event["episodeNumber"])
	if season < 1 && episode < 1 {
		return ""
	}
	return fmt.Sprintf("S%02dE%02d", season, episode)
}

func calendarEventDownloaded(event map[string]any) bool {
	if hasFile, exists := event["hasFile"].(bool); exists {
		return hasFile
	}
	if calendarEventNumber(event["episodeFileId"]) > 0 {
		return true
	}
	for _, key := range []string{"episodeFile", "movieFile"} {
		if file, ok := event[key].(map[string]any); ok && len(file) > 0 {
			return true
		}
	}
	return false
}

func calendarEventNumber(value any) int {
	switch number := value.(type) {
	case json.Number:
		result, _ := number.Int64()
		return int(result)
	case float64:
		return int(number)
	case int:
		return number
	default:
		result, _ := strconv.Atoi(fmt.Sprint(value))
		return result
	}
}

func unavailableWidgetData(widget WidgetConfig, failure error) WidgetData {
	fields := make([]WidgetValue, 0, len(widget.Fields))
	for _, field := range widget.Fields {
		fields = append(fields, WidgetValue{Label: field.Label, Value: "NA"})
	}
	return WidgetData{Fields: fields, Error: failure.Error()}
}

func fetchWidgetData(r *http.Request, widget WidgetConfig) (WidgetData, error) {
	if widget.Type == "iframe" {
		return WidgetData{EmbedURL: widget.Options["src"]}, nil
	}
	if widget.Type == "mjpeg" {
		return WidgetData{EmbedURL: widget.Options["stream"]}, nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if isNativeServiceWidget(widget.Type) {
		return fetchNativeServiceWidgetData(ctx, widget)
	}
	endpoint, err := widgetRequestURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	if widget.Type == "customapi" {
		return fetchCustomAPIWidgetData(ctx, widget, endpoint)
	}
	body, err := fetchWidgetResponse(ctx, widget, endpoint)
	if err != nil {
		return WidgetData{}, err
	}
	if widget.Type == "feed" {
		data, err := parseWidgetFeed(body)
		if err != nil {
			return WidgetData{}, err
		}
		maxItems := optionInt(widget, "max_items", 5)
		if len(data.Items) > maxItems {
			data.Items = data.Items[:maxItems]
		}
		data.Layout = optionString(widget, "layout", "list")
		if !optionBool(widget, "images", true) {
			for index := range data.Items {
				data.Items[index].ImageURL = ""
			}
		}
		return data, nil
	}
	if widget.Type == "calendar" {
		return parseWidgetCalendar(body)
	}
	var root any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		return WidgetData{}, errors.New("Widget API must return JSON")
	}
	result := WidgetData{Fields: make([]WidgetValue, 0, len(widget.Fields))}
	for _, field := range widget.Fields {
		value, ok := jsonPathValue(root, field.Path)
		text := ""
		if ok {
			if value == nil {
				text = "—"
			} else {
				text = formatWidgetValue(value, field.Format, field.Options)
			}
		}
		result.Fields = append(result.Fields, WidgetValue{Label: field.Label, Value: text})
	}
	return result, nil
}

func fetchWidgetResponse(ctx context.Context, widget WidgetConfig, endpoint string) ([]byte, error) {
	return fetchWidgetResponseWithAccept(ctx, widget, endpoint, "application/json")
}

func fetchBazarrWantedCount(ctx context.Context, endpoint, name string) (int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, errors.New("Could not create Bazarr API request")
	}
	request.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(request)
	if err != nil {
		return 0, fmt.Errorf("Could not connect to %s", name)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return 0, fmt.Errorf("%s returned HTTP %d", name, response.StatusCode)
	}
	limitedBody := &io.LimitedReader{R: response.Body, N: maxBazarrWantedResponseBytes + 1}
	decoder := json.NewDecoder(limitedBody)
	decoder.UseNumber()
	var result struct {
		Total json.Number `json:"total"`
	}
	if err := decoder.Decode(&result); err != nil {
		if limitedBody.N == 0 {
			return 0, errors.New("Bazarr wanted list response is too large")
		}
		return 0, errors.New("Bazarr wanted list response must be JSON")
	}
	if limitedBody.N == 0 {
		return 0, errors.New("Bazarr wanted list response is too large")
	}
	total, err := result.Total.Int64()
	if err != nil || total < 0 {
		return 0, errors.New("Bazarr wanted list response has an invalid total")
	}
	return int(total), nil
}

func fetchWidgetResponseWithAccept(ctx context.Context, widget WidgetConfig, endpoint, accept string) ([]byte, error) {
	body, _, err := fetchWidgetResponseWithHeaders(ctx, widget, endpoint, accept)
	return body, err
}

func fetchWidgetResponseWithHeaders(ctx context.Context, widget WidgetConfig, endpoint, accept string) ([]byte, http.Header, error) {
	response, err := performWidgetAPIRequest(ctx, widget, endpoint, accept)
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetResponseBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("Could not read a response from %s", widget.Name)
	}
	if len(body) > maxWidgetResponseBytes {
		return nil, nil, errors.New("Widget API response is too large")
	}
	return body, response.Header.Clone(), nil
}

func performWidgetAPIRequest(ctx context.Context, widget WidgetConfig, endpoint, accept string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("Could not create widget API request")
	}
	request.Header.Set("Accept", accept)
	if token := widget.Options["api_key"]; token != "" {
		header := widgetAPIKeyHeader(widget.Type)
		if header == "Authorization" {
			prefix := widgetAPIKeyPrefix(widget.Type)
			request.Header.Set(header, prefix+token)
		} else {
			request.Header.Set(header, token)
		}
	}
	if username := widget.Options["username"]; username != "" {
		request.SetBasicAuth(username, widget.Options["password"])
	}
	if widget.Type == "nextcloud" {
		request.Header.Set("OCS-APIRequest", "true")
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("Could not connect to %s", widget.Name)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = response.Body.Close()
		if (response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden) && widget.Options["api_key"] != "" {
			return nil, fmt.Errorf("%s rejected the API key (HTTP %d)", widget.Name, response.StatusCode)
		}
		return nil, fmt.Errorf("%s returned HTTP %d", widget.Name, response.StatusCode)
	}
	return response, nil
}

func fetchArrLibraryItems(ctx context.Context, widget WidgetConfig, endpoint string) ([]any, error) {
	response, err := performWidgetAPIRequest(ctx, widget, endpoint, "application/json")
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	limitedBody := &io.LimitedReader{R: response.Body, N: maxArrLibraryResponseBytes + 1}
	decoder := json.NewDecoder(limitedBody)
	token, err := decoder.Token()
	if err != nil {
		if limitedBody.N == 0 {
			return nil, fmt.Errorf("%s library response is too large", widget.Name)
		}
		return nil, fmt.Errorf("%s library response must be a JSON array", widget.Name)
	}
	if delimiter, ok := token.(json.Delim); !ok || delimiter != '[' {
		return nil, fmt.Errorf("%s library response must be a JSON array", widget.Name)
	}
	items := make([]any, 0)
	for decoder.More() {
		var item struct {
			Monitored   bool `json:"monitored"`
			HasFile     bool `json:"hasFile"`
			IsAvailable bool `json:"isAvailable"`
			Statistics  struct {
				EpisodeCount     int `json:"episodeCount"`
				EpisodeFileCount int `json:"episodeFileCount"`
			} `json:"statistics"`
		}
		if err := decoder.Decode(&item); err != nil {
			if limitedBody.N == 0 {
				return nil, fmt.Errorf("%s library response is too large", widget.Name)
			}
			return nil, fmt.Errorf("%s library response must be a JSON array", widget.Name)
		}
		items = append(items, map[string]any{
			"monitored": item.Monitored, "hasFile": item.HasFile, "isAvailable": item.IsAvailable,
			"statistics": map[string]any{
				"episodeCount":     json.Number(strconv.Itoa(item.Statistics.EpisodeCount)),
				"episodeFileCount": json.Number(strconv.Itoa(item.Statistics.EpisodeFileCount)),
			},
		})
	}
	if _, err := decoder.Token(); err != nil {
		if limitedBody.N == 0 {
			return nil, fmt.Errorf("%s library response is too large", widget.Name)
		}
		return nil, fmt.Errorf("%s library response must be a JSON array", widget.Name)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s library response must be a JSON array", widget.Name)
	}
	if limitedBody.N == 0 {
		return nil, fmt.Errorf("%s library response is too large", widget.Name)
	}
	return items, nil
}

func optionString(widget WidgetConfig, name, fallback string) string {
	if value := strings.TrimSpace(widget.Options[name]); value != "" {
		return value
	}
	return fallback
}

func optionBool(widget WidgetConfig, name string, fallback bool) bool {
	value := strings.TrimSpace(widget.Options[name])
	if value == "" {
		return fallback
	}
	return value == "true"
}

func optionInt(widget WidgetConfig, name string, fallback int) int {
	value := strings.TrimSpace(widget.Options[name])
	if value == "" {
		return fallback
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return number
}

func fetchCustomAPIWidgetData(ctx context.Context, widget WidgetConfig, endpoint string) (WidgetData, error) {
	method := optionString(widget, "method", http.MethodGet)
	bodyText := widget.Options["request_body"]
	var requestBody io.Reader
	if bodyText != "" {
		requestBody = strings.NewReader(bodyText)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, requestBody)
	if err != nil {
		return WidgetData{}, errors.New("Could not create Custom API request")
	}
	request.Header.Set("Accept", "application/json")
	if bodyText != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if username := widget.Options["username"]; username != "" {
		request.SetBasicAuth(username, widget.Options["password"])
	}
	var headers map[string]string
	if rawHeaders := widget.Options["headers"]; rawHeaders != "" {
		if err := json.Unmarshal([]byte(rawHeaders), &headers); err != nil {
			return WidgetData{}, errors.New("Custom API headers must be a JSON object")
		}
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(request)
	if err != nil {
		return WidgetData{}, fmt.Errorf("Could not connect to %s", widget.Name)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return WidgetData{}, fmt.Errorf("%s returned HTTP %d", widget.Name, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetResponseBytes+1))
	if err != nil {
		return WidgetData{}, errors.New("Could not read a response from Custom API")
	}
	if len(body) > maxWidgetResponseBytes {
		return WidgetData{}, errors.New("Widget API response is too large")
	}
	var root any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		return WidgetData{}, errors.New("Custom API must return JSON")
	}
	switch widget.Options["display"] {
	case "list":
		fields := widgetDataFromRoot(root, widget.Fields, nil).Fields
		items := make([]WidgetValue, 0, len(fields))
		for _, field := range fields {
			items = append(items, WidgetValue{
				Label: field.Label, Value: field.Value,
				Additional: field.Additional, AdditionalColor: field.AdditionalColor,
			})
		}
		return WidgetData{Health: serviceHealth(root), Items: items, Layout: "list"}, nil
	case "dynamic-list":
		listValue := root
		if path := widget.Options["items_path"]; path != "" {
			var ok bool
			listValue, ok = jsonPathValue(root, path)
			if !ok {
				return WidgetData{}, errors.New("Custom API could not find the dynamic-list items path")
			}
		}
		values, ok := listValue.([]any)
		if !ok {
			return WidgetData{}, errors.New("Custom API dynamic-list items must be a JSON array")
		}
		limit := optionInt(widget, "list_limit", 0)
		if limit > 0 && len(values) > limit {
			values = values[:limit]
		}
		items := make([]WidgetValue, 0, len(values))
		for _, value := range values {
			name, nameOK := jsonPathValue(value, widget.Options["name_path"])
			label, labelOK := jsonPathValue(value, widget.Options["label_path"])
			if !nameOK || !labelOK {
				continue
			}
			item := WidgetValue{Label: fmt.Sprint(name), Value: fmt.Sprint(label)}
			if target := widget.Options["target"]; target != "" {
				item.Href = customAPITarget(target, value)
			}
			items = append(items, item)
		}
		return WidgetData{Health: serviceHealth(root), Items: items, Layout: "dynamic-list"}, nil
	default:
		return widgetDataFromRoot(root, widget.Fields, nil), nil
	}
}

func customAPITarget(template string, item any) string {
	result := template
	for {
		start := strings.IndexByte(result, '{')
		if start < 0 {
			break
		}
		end := strings.IndexByte(result[start:], '}')
		if end < 0 {
			return ""
		}
		end += start
		path := result[start+1 : end]
		value, ok := jsonPathValue(item, path)
		if !ok {
			return ""
		}
		result = result[:start] + url.QueryEscape(fmt.Sprint(value)) + result[end+1:]
	}
	if !validBookmarkURL(result) {
		return ""
	}
	parsed, err := url.Parse(result)
	if err != nil || parsed.User != nil {
		return ""
	}
	return result
}

func customAPIScale(value any) (float64, error) {
	switch typed := value.(type) {
	case json.Number:
		return typed.Float64()
	case float64:
		return typed, nil
	case int:
		return float64(typed), nil
	case string:
		if numerator, denominator, ok := strings.Cut(typed, "/"); ok {
			top, errTop := strconv.ParseFloat(strings.TrimSpace(numerator), 64)
			bottom, errBottom := strconv.ParseFloat(strings.TrimSpace(denominator), 64)
			if errTop != nil || errBottom != nil || bottom == 0 {
				return 0, errors.New("invalid scale fraction")
			}
			return top / bottom, nil
		}
		return strconv.ParseFloat(strings.TrimSpace(typed), 64)
	default:
		return 0, errors.New("scale is not numeric")
	}
}

func formatWidgetValue(value any, format string, options map[string]any) string {
	if value == nil {
		return "—"
	}
	if scaleValue, exists := options["scale"]; exists {
		scale, err := customAPIScale(scaleValue)
		number, numberErr := numericFloat(value)
		if err == nil && numberErr == nil {
			value = number * scale
		}
	}
	if remaps, ok := options["remap"].([]any); ok {
		for _, raw := range remaps {
			mapping, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if anyValue, _ := mapping["any"].(bool); anyValue ||
				fmt.Sprint(mapping["value"]) == fmt.Sprint(value) {
				value = mapping["to"]
				break
			}
		}
	}
	text := ""
	switch format {
	case "number":
		if number, err := numericFloat(value); err == nil {
			text = strconv.FormatFloat(number, 'f', -1, 64)
		}
	case "float":
		if number, err := numericFloat(value); err == nil {
			text = strconv.FormatFloat(number, 'f', 2, 64)
		}
	case "percent":
		if number, err := numericFloat(value); err == nil {
			if number <= 1 && number >= -1 {
				number *= 100
			}
			text = strconv.FormatFloat(number, 'f', 0, 64) + "%"
		}
	case "bytes":
		if number, err := numericFloat(value); err == nil {
			text = formatWidgetBytes(int64(number))
		}
	case "bitrate":
		if number, err := numericFloat(value); err == nil {
			text = formatWidgetBitrate(number)
		}
	case "duration":
		if number, err := numericFloat(value); err == nil {
			text = formatWidgetDuration(number)
		}
	case "size":
		switch typed := value.(type) {
		case []any:
			text = strconv.Itoa(len(typed))
		case map[string]any:
			text = strconv.Itoa(len(typed))
		case string:
			text = strconv.Itoa(len(typed))
		}
	case "date":
		if date, ok := value.(string); ok {
			if parsed, err := time.Parse(time.RFC3339, date); err == nil {
				layout := "Jan 2, 2006"
				if options["dateStyle"] == "short" {
					layout = "1/2/06"
				} else if options["dateStyle"] == "long" || options["dateStyle"] == "full" {
					layout = "January 2, 2006"
				}
				text = parsed.Local().Format(layout)
			} else {
				text = date
			}
		}
	case "relativeDate":
		if date, ok := value.(string); ok {
			if parsed, err := time.Parse(time.RFC3339, date); err == nil {
				days := int(time.Until(parsed).Hours() / 24)
				switch {
				case days == 0:
					text = "today"
				case days == 1:
					text = "in 1 day"
				case days == -1:
					text = "1 day ago"
				case days > 0:
					text = fmt.Sprintf("in %d days", days)
				default:
					text = fmt.Sprintf("%d days ago", -days)
				}
			} else {
				text = date
			}
		}
	}
	if text == "" {
		text = fmt.Sprint(value)
	}
	if prefix, ok := options["prefix"].(string); ok {
		text = prefix + text
	}
	if suffix, ok := options["suffix"].(string); ok {
		text += suffix
	}
	return text
}

func formatWidgetBitrate(bitsPerSecond float64) string {
	units := []string{"bit/s", "Kbit/s", "Mbit/s", "Gbit/s", "Tbit/s"}
	for _, unit := range units {
		if bitsPerSecond < 1000 || unit == units[len(units)-1] {
			return fmt.Sprintf("%.1f %s", bitsPerSecond, unit)
		}
		bitsPerSecond /= 1000
	}
	return fmt.Sprintf("%.1f bit/s", bitsPerSecond)
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func isNativeServiceWidget(widgetType string) bool {
	if _, exists := additionalWidgetAdapters[widgetType]; exists {
		return true
	}
	switch widgetType {
	case "adguard", "sonarr", "radarr", "lidarr", "readarr", "prowlarr", "bazarr", "jellyfin", "emby", "immich", "plex", "homeassistant",
		"mealie", "paperlessngx", "miniflux", "gitea", "gitlab", "nextcloud", "vikunja",
		"karakeep", "audiobookshelf", "portainer", "sabnzbd", "qbittorrent":
		return true
	default:
		return false
	}
}

func fetchNativeServiceWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	if _, exists := additionalWidgetAdapters[widget.Type]; exists {
		return loadAdditionalWidgetAdapter(ctx, widget)
	}
	if widget.Type == "adguard" {
		return fetchAdGuardHomeWidgetData(ctx, widget)
	}
	if widget.Type == "qbittorrent" {
		return fetchQBittorrentWidgetData(ctx, widget)
	}
	if widget.Type == "sabnzbd" {
		return fetchSabnzbdWidgetData(ctx, widget)
	}
	if widget.Type == "portainer" {
		return fetchPortainerWidgetData(ctx, widget)
	}
	if widget.Type == "karakeep" || widget.Type == "audiobookshelf" {
		return fetchNativeMediaCollectionWidgetData(ctx, widget)
	}
	if widget.Type == "vikunja" {
		return fetchVikunjaWidgetData(ctx, widget)
	}
	if widget.Type == "nextcloud" {
		return fetchNextcloudWidgetData(ctx, widget)
	}
	if widget.Type == "mealie" || widget.Type == "paperlessngx" || widget.Type == "miniflux" {
		return fetchNativeSummaryWidgetData(ctx, widget)
	}
	if widget.Type == "gitea" {
		return fetchGiteaWidgetData(ctx, widget)
	}
	if widget.Type == "gitlab" {
		return fetchGitLabWidgetData(ctx, widget)
	}
	if widget.Type == "homeassistant" {
		return fetchHomeAssistantWidgetData(ctx, widget)
	}
	if widget.Type == "immich" {
		return fetchImmichWidgetData(ctx, widget)
	}
	if widget.Type == "plex" {
		return fetchPlexWidgetData(ctx, widget)
	}
	version, primaryPath := "v3", ""
	secondaryPath := ""
	apiBase := "/api/"
	switch widget.Type {
	case "sonarr":
		primaryPath, secondaryPath = "series", "queue/status"
	case "radarr":
		primaryPath, secondaryPath = "movie", "queue/status"
	case "lidarr":
		version, primaryPath, secondaryPath = "v1", "artist", "queue/status"
	case "readarr":
		version, primaryPath, secondaryPath = "v1", "book", "queue/status"
	case "prowlarr":
		version, primaryPath = "v1", "indexer"
	case "bazarr":
		version, primaryPath, secondaryPath = "", "movies/wanted", "episodes/wanted"
	case "jellyfin", "emby":
		version, primaryPath, secondaryPath, apiBase = "", "emby/Sessions", "emby/Items/Counts", "/"
		if widget.Type == "jellyfin" && optionString(widget, "version", "1") == "2" {
			primaryPath, secondaryPath = "emby/SessionsV2", "emby/Items/CountsV2"
		}
		if !optionBool(widget, "enable_now_playing", true) {
			primaryPath = ""
		}
		if !optionBool(widget, "enable_blocks", false) {
			secondaryPath = ""
		}
	}
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	fetch := func(path string) (any, error) {
		requestURL := *apiRoot
		apiPrefix := apiBase
		if version != "" {
			apiPrefix += version + "/"
		}
		apiPath, err := url.Parse(apiPrefix + path)
		if err != nil {
			return nil, errors.New("Widget API endpoint is invalid")
		}
		requestURL.Path = strings.TrimRight(requestURL.Path, "/") + apiPath.Path
		requestURL.RawQuery = apiPath.RawQuery
		requestWidget := widget
		if widget.Type == "bazarr" && widget.Options["api_key"] != "" {
			query := requestURL.Query()
			query.Set("apikey", widget.Options["api_key"])
			requestURL.RawQuery = query.Encode()
			requestWidget.Options = make(map[string]string, len(widget.Options))
			for key, value := range widget.Options {
				if key != "api_key" {
					requestWidget.Options[key] = value
				}
			}
		}
		if widget.Type == "bazarr" {
			count, err := fetchBazarrWantedCount(ctx, requestURL.String(), widget.Name)
			if err != nil {
				return nil, err
			}
			return map[string]any{"total": json.Number(strconv.Itoa(count))}, nil
		}
		if (widget.Type == "sonarr" && path == "series") || (widget.Type == "radarr" && path == "movie") {
			return fetchArrLibraryItems(ctx, requestWidget, requestURL.String())
		}
		body, err := fetchWidgetResponse(ctx, requestWidget, requestURL.String())
		if err != nil {
			return nil, err
		}
		var value any
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			return nil, errors.New("Widget API must return JSON")
		}
		return value, nil
	}

	var primaryValue any = []any{}
	if primaryPath != "" {
		primaryValue, err = fetch(primaryPath)
		if err != nil {
			return WidgetData{}, err
		}
	}
	root := map[string]any{}
	items := make([]WidgetValue, 0)
	switch widget.Type {
	case "sonarr", "radarr", "lidarr", "readarr":
		library, ok := primaryValue.([]any)
		if !ok {
			return WidgetData{}, errors.New("Service library response must be a JSON array")
		}
		monitored, have, wanted := 0, 0, 0
		for _, item := range library {
			object, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if object["monitored"] == true {
				monitored++
			}
			switch widget.Type {
			case "sonarr":
				if object["monitored"] == true {
					statistics, _ := object["statistics"].(map[string]any)
					total, _ := statistics["episodeCount"].(json.Number)
					files, _ := statistics["episodeFileCount"].(json.Number)
					totalCount, _ := total.Int64()
					fileCount, _ := files.Int64()
					if totalCount > fileCount {
						wanted += int(totalCount - fileCount)
					}
				}
			case "radarr":
				if object["hasFile"] == true {
					have++
				}
				if object["monitored"] == true && object["hasFile"] != true && object["isAvailable"] == true {
					wanted++
				}
			case "readarr":
				statistics, _ := object["statistics"].(map[string]any)
				if count, ok := statistics["bookFileCount"].(json.Number); ok {
					if value, parseErr := count.Int64(); parseErr == nil && value > 0 {
						have++
					}
				}
			}
		}
		root["library"] = map[string]any{
			"total": len(library), "monitored": monitored, "have": have, "wanted": wanted,
		}
		queueValue, err := fetch(secondaryPath)
		if err != nil {
			return WidgetData{}, err
		}
		queue, ok := queueValue.(map[string]any)
		if !ok {
			return WidgetData{}, errors.New("Service queue status response must be a JSON object")
		}
		queueCount := 0
		if total, ok := queue["totalCount"].(json.Number); ok {
			if value, parseErr := total.Int64(); parseErr == nil && value > 0 {
				queueCount = int(value)
			}
		}
		root["queue"] = map[string]any{"total": queueCount}
		if optionBool(widget, "enable_queue", false) &&
			(widget.Type == "sonarr" || widget.Type == "radarr") {
			queueListValue, err := fetch("queue?page=1&pageSize=5")
			if err != nil {
				return WidgetData{}, err
			}
			queueList, ok := queueListValue.(map[string]any)
			if !ok {
				return WidgetData{}, errors.New("Service queue response must be a JSON object")
			}
			records, ok := queueList["records"].([]any)
			if !ok {
				return WidgetData{}, errors.New("Service queue response is missing records")
			}
			for _, record := range records {
				object, ok := record.(map[string]any)
				if !ok {
					continue
				}
				title, _ := object["title"].(string)
				if title == "" {
					if nested, ok := object["series"].(map[string]any); ok {
						title, _ = nested["title"].(string)
					}
				}
				if title == "" {
					if nested, ok := object["movie"].(map[string]any); ok {
						title, _ = nested["title"].(string)
					}
				}
				status, _ := object["status"].(string)
				if title != "" {
					items = append(items, WidgetValue{Label: status, Value: title})
				}
			}
		}
	case "prowlarr":
		indexers, ok := primaryValue.([]any)
		if !ok {
			return WidgetData{}, errors.New("Indexer response must be a JSON array")
		}
		enabled := 0
		for _, value := range indexers {
			object, ok := value.(map[string]any)
			if ok && object["enable"] == true {
				enabled++
			}
		}
		root["indexer"] = map[string]any{"total": len(indexers), "enabled": enabled}
	case "bazarr":
		movies, err := nativeWidgetCount(primaryValue)
		if err != nil {
			return WidgetData{}, err
		}
		episodesValue, err := fetch(secondaryPath)
		if err != nil {
			return WidgetData{}, err
		}
		episodes, err := nativeWidgetCount(episodesValue)
		if err != nil {
			return WidgetData{}, err
		}
		root["movies"] = map[string]any{"wanted": movies}
		root["episodes"] = map[string]any{"wanted": episodes}
	case "jellyfin", "emby":
		sessions, ok := primaryValue.([]any)
		if !ok {
			return WidgetData{}, errors.New("Media session response must be a JSON array")
		}
		counts := map[string]any{}
		if secondaryPath != "" {
			countsValue, err := fetch(secondaryPath)
			if err != nil {
				return WidgetData{}, err
			}
			var valid bool
			counts, valid = countsValue.(map[string]any)
			if !valid {
				return WidgetData{}, errors.New("Media library counts response must be a JSON object")
			}
		}
		root["library"] = map[string]any{
			"movies":   counts["MovieCount"],
			"series":   counts["SeriesCount"],
			"episodes": counts["EpisodeCount"],
			"songs":    counts["SongCount"],
			"albums":   counts["AlbumCount"],
		}
		nowPlayingItems := make([]WidgetValue, 0, len(sessions))
		for _, session := range sessions {
			object, ok := session.(map[string]any)
			if !ok {
				continue
			}
			nowPlaying, ok := object["NowPlayingItem"].(map[string]any)
			if !ok {
				continue
			}
			title, _ := nowPlaying["Name"].(string)
			if title == "" {
				continue
			}
			series, _ := nowPlaying["SeriesName"].(string)
			mediaType, _ := nowPlaying["Type"].(string)
			if mediaType == "Episode" && optionBool(widget, "show_episode_number", false) {
				season := calendarEventNumber(nowPlaying["ParentIndexNumber"])
				episode := calendarEventNumber(nowPlaying["IndexNumber"])
				title = fmt.Sprintf("%s: S%02d · E%02d - %s", series, season, episode, title)
			} else if mediaType == "Audio" {
				artist, _ := nowPlaying["AlbumArtist"].(string)
				album, _ := nowPlaying["Album"].(string)
				title = strings.Trim(strings.Join([]string{artist, album, title}, " - "), " -")
			} else if series != "" {
				title += " - " + series
			}
			user, _ := object["UserName"].(string)
			if optionBool(widget, "enable_user", false) && user != "" {
				title += " (" + user + ")"
			}
			sessionID, _ := object["Id"].(string)
			playState, _ := object["PlayState"].(map[string]any)
			paused, _ := playState["IsPaused"].(bool)
			position, _ := numericFloat(playState["PositionTicks"])
			duration, _ := numericFloat(nowPlaying["RunTimeTicks"])
			if duration == 0 {
				if currentProgram, ok := nowPlaying["CurrentProgram"].(map[string]any); ok {
					duration, _ = numericFloat(currentProgram["RunTimeTicks"])
				}
			}
			progress := float64(0)
			if duration > 0 {
				progress = position / duration * 100
			}
			nowPlayingItems = append(nowPlayingItems, WidgetValue{
				Value: title, SessionID: sessionID, Paused: paused, Progress: progress,
				Position: formatMediaTicks(position), Duration: formatMediaTicks(duration),
			})
		}
		if optionBool(widget, "enable_now_playing", true) {
			items = nowPlayingItems
		}
		fields := widget.Fields
		if !optionBool(widget, "enable_blocks", false) {
			fields = nil
		}
		data := widgetDataFromRoot(root, fields, items)
		if len(items) == 1 && optionBool(widget, "expand_one_stream_to_two_rows", true) {
			data.Layout = "expanded-stream"
		}
		data.MediaControl = optionBool(widget, "enable_media_control", true)
		return data, nil
	}
	return widgetDataFromRoot(root, widget.Fields, items), nil
}

// Only accept explicit service health, never arbitrary response text or request status.
func serviceHealth(root any) string {
	obj, _ := root.(map[string]any)
	for _, key := range []string{"health", "healthy", "status"} {
		switch value := obj[key].(type) {
		case bool:
			if key == "status" {
				continue
			}
			if value {
				return "Healthy"
			}
			return "Unhealthy"
		case string:
			switch strings.ToLower(value) {
			case "healthy":
				return "Healthy"
			case "unhealthy":
				return "Unhealthy"
			case "running":
				return "Running"
			case "stopped":
				return "Stopped"
			}
		}
	}
	return ""
}

func widgetDataFromRoot(root any, fields []WidgetField, items []WidgetValue) WidgetData {
	result := WidgetData{Health: serviceHealth(root), Fields: make([]WidgetValue, 0, len(fields)), Items: items}
	for _, field := range fields {
		value, exists := jsonPathValue(root, field.Path)
		text := ""
		if exists {
			text = formatWidgetValue(value, field.Format, field.Options)
		}
		fieldValue := WidgetValue{Label: field.Label, Value: text}
		if additional, ok := field.Options["additionalField"].(map[string]any); ok {
			path, _ := additional["field"].(string)
			if value, found := jsonPathValue(root, path); found {
				format, _ := additional["format"].(string)
				fieldValue.Additional = formatWidgetValue(value, format, nil)
				fieldValue.AdditionalColor, _ = additional["color"].(string)
			}
		}
		result.Fields = append(result.Fields, fieldValue)
	}
	return result
}

func fetchImmichWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiVersion := widget.Options["api_version"]
	if apiVersion != "1" && apiVersion != "2" {
		apiVersion = "1"
	}
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	base := "server/"
	if apiVersion == "1" {
		base = "server-info/"
	}
	versionURL := *apiRoot
	versionURL.Path = strings.TrimRight(versionURL.Path, "/") + "/api/" + base + "version"
	body, err := fetchWidgetResponse(ctx, widget, versionURL.String())
	if err != nil {
		return WidgetData{}, err
	}
	var version struct {
		Major int `json:"major"`
		Minor int `json:"minor"`
	}
	if err := json.Unmarshal(body, &version); err != nil {
		return WidgetData{}, errors.New("Immich version response must be JSON")
	}
	statsPath := "statistics"
	if apiVersion == "1" && (version.Major < 1 || (version.Major == 1 && version.Minor <= 84)) {
		statsPath = "stats"
	}
	statsURL := *apiRoot
	statsURL.Path = strings.TrimRight(statsURL.Path, "/") + "/api/" + base + statsPath
	body, err = fetchWidgetResponse(ctx, widget, statsURL.String())
	if err != nil {
		return WidgetData{}, err
	}
	var stats map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&stats); err != nil {
		return WidgetData{}, errors.New("Immich statistics response must be JSON")
	}
	usageByUser, ok := stats["usageByUser"].([]any)
	if !ok {
		return WidgetData{}, errors.New("Immich statistics response is missing usageByUser")
	}
	stats["users"] = len(usageByUser)
	return widgetDataFromRoot(stats, widget.Fields, nil), nil
}

func fetchHomeAssistantWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	statesURL := *apiRoot
	statesURL.Path = strings.TrimRight(statesURL.Path, "/") + "/api/states"
	body, err := fetchWidgetResponse(ctx, widget, statesURL.String())
	if err != nil {
		return WidgetData{}, err
	}
	var states []struct {
		EntityID   string         `json:"entity_id"`
		State      string         `json:"state"`
		Attributes map[string]any `json:"attributes"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&states); err != nil {
		return WidgetData{}, errors.New("Home Assistant states response must be a JSON array")
	}
	lightsOn, switchesOn := 0, 0
	stateByEntity := make(map[string]struct {
		state      string
		attributes map[string]any
	}, len(states))
	for _, state := range states {
		stateByEntity[state.EntityID] = struct {
			state      string
			attributes map[string]any
		}{state: state.State, attributes: state.Attributes}
		domain, _, ok := strings.Cut(state.EntityID, ".")
		if !ok {
			continue
		}
		if domain == "light" && state.State == "on" {
			lightsOn++
		}
		if domain == "switch" && state.State == "on" {
			switchesOn++
		}
	}
	root := map[string]any{
		"entities": map[string]any{"total": len(states)},
		"lights":   map[string]any{"on": lightsOn},
		"switches": map[string]any{"on": switchesOn},
	}
	custom, err := parseHomeAssistantCustom(widget.Options["custom"])
	if err != nil {
		return WidgetData{}, err
	}
	customValues := make([]any, 0, len(custom))
	customLabels := make([]string, 0, len(custom))
	for _, entry := range custom {
		value := "NA"
		label := entry.Label
		if entry.State != "" {
			if entity, exists := stateByEntity[entry.State]; exists {
				defaultLabel := entry.State
				if friendlyName, ok := entity.attributes["friendly_name"].(string); ok {
					defaultLabel = friendlyName
				}
				if entry.Value != "" {
					value = renderHomeAssistantValue(entry.Value, entity.state, entity.attributes)
				} else {
					value = renderHomeAssistantValue("{state} {attributes.unit_of_measurement}", entity.state, entity.attributes)
				}
				if label == "" {
					label = defaultLabel
				}
			}
		} else if entry.Template != "" {
			value, err = fetchHomeAssistantTemplate(ctx, widget, apiRoot, entry.Template)
			if err != nil {
				return WidgetData{}, err
			}
		}
		customValues = append(customValues, value)
		customLabels = append(customLabels, label)
	}
	root["custom"] = customValues
	data := widgetDataFromRoot(root, widget.Fields, nil)
	for index, field := range widget.Fields {
		if strings.HasPrefix(field.Path, "custom[") {
			positionEnd := strings.IndexByte(field.Path, ']')
			if positionEnd > len("custom[") {
				customIndex, parseErr := strconv.Atoi(field.Path[len("custom["):positionEnd])
				if parseErr == nil && customIndex < len(customLabels) && customLabels[customIndex] != "" {
					data.Fields[index].Label = customLabels[customIndex]
				}
			}
		}
	}
	return data, nil
}

func renderHomeAssistantValue(template, state string, attributes map[string]any) string {
	result := strings.ReplaceAll(template, "{state}", state)
	for name, value := range attributes {
		result = strings.ReplaceAll(result, "{attributes."+name+"}", fmt.Sprint(value))
	}
	var unresolved strings.Builder
	for index := 0; index < len(result); {
		open := strings.IndexByte(result[index:], '{')
		if open < 0 {
			unresolved.WriteString(result[index:])
			break
		}
		open += index
		unresolved.WriteString(result[index:open])
		close := strings.IndexByte(result[open:], '}')
		if close < 0 {
			unresolved.WriteString(result[open:])
			break
		}
		index = open + close + 1
	}
	return strings.Join(strings.Fields(unresolved.String()), " ")
}

type homeAssistantCustom struct {
	State    string `json:"state"`
	Template string `json:"template"`
	Label    string `json:"label"`
	Value    string `json:"value"`
}

func parseHomeAssistantCustom(raw string) ([]homeAssistantCustom, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var entries []homeAssistantCustom
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, errors.New("Home Assistant custom options must be a JSON array")
	}
	if len(entries) > 4 {
		return nil, errors.New("Home Assistant supports at most four custom entities or templates")
	}
	for _, entry := range entries {
		if (strings.TrimSpace(entry.State) == "") == (strings.TrimSpace(entry.Template) == "") {
			return nil, errors.New("Each Home Assistant custom item needs either a state or a template")
		}
		if len(entry.State) > 255 || len(entry.Template) > 2048 || len(entry.Label) > 60 || len(entry.Value) > 100 {
			return nil, errors.New("Home Assistant custom option is too long")
		}
	}
	return entries, nil
}

func validateHomeAssistantCustom(raw string) error {
	_, err := parseHomeAssistantCustom(raw)
	return err
}

func fetchHomeAssistantTemplate(ctx context.Context, widget WidgetConfig, apiRoot *url.URL, template string) (string, error) {
	requestURL := *apiRoot
	requestURL.Path = strings.TrimRight(requestURL.Path, "/") + "/api/template"
	body, err := json.Marshal(map[string]string{"template": template})
	if err != nil {
		return "", errors.New("Could not encode Home Assistant template")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL.String(), bytes.NewReader(body))
	if err != nil {
		return "", errors.New("Could not create Home Assistant template request")
	}
	request.Header.Set("Authorization", "Bearer "+widget.Options["api_key"])
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(request)
	if err != nil {
		return "", errors.New("Could not connect to Home Assistant template API")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("Home Assistant template API returned HTTP %d", response.StatusCode)
	}
	result, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetResponseBytes+1))
	if err != nil || len(result) > maxWidgetResponseBytes {
		return "", errors.New("Could not read Home Assistant template response")
	}
	return strings.TrimSpace(string(result)), nil
}

func fetchAdGuardHomeWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	apiRoot.Path = strings.TrimRight(apiRoot.Path, "/") + "/control/stats"
	body, err := fetchWidgetResponse(ctx, widget, apiRoot.String())
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&response); err != nil {
		return WidgetData{}, errors.New("AdGuard Home response must be JSON")
	}
	queries, err := numericFloat(response["num_dns_queries"])
	if err != nil || queries < 0 {
		return WidgetData{}, errors.New("AdGuard Home response is missing DNS query counters")
	}
	blocked, err := numericFloat(response["num_blocked_filtering"])
	if err != nil || blocked < 0 {
		return WidgetData{}, errors.New("AdGuard Home response is missing blocked query counters")
	}
	filtered := float64(0)
	for _, field := range []string{
		"num_replaced_safebrowsing",
		"num_replaced_safesearch",
		"num_replaced_parental",
	} {
		count, err := numericFloat(response[field])
		if err != nil || count < 0 {
			return WidgetData{}, errors.New("AdGuard Home response is missing filtered query counters")
		}
		filtered += count
	}
	latency := "NA"
	if average, err := numericFloat(response["avg_processing_time"]); err == nil && average >= 0 {
		latency = formatWidgetLatency(average * 1000)
	}
	root := map[string]any{
		"queries":  queries,
		"blocked":  blocked,
		"filtered": filtered,
		"latency":  latency,
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchNativeSummaryWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	path := ""
	switch widget.Type {
	case "mealie":
		if optionString(widget, "api_version", "1") == "1" {
			path = "/api/groups/statistics"
		} else {
			path = "/api/households/statistics"
		}
	case "paperlessngx":
		path = "/api/statistics/"
	case "miniflux":
		path = "/v1/feeds/counters"
	}
	apiRoot.Path = strings.TrimRight(apiRoot.Path, "/") + path
	body, err := fetchWidgetResponse(ctx, widget, apiRoot.String())
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&response); err != nil {
		return WidgetData{}, errors.New("Service summary response must be JSON")
	}
	if widget.Type == "miniflux" {
		read, err := sumJSONNumbers(response["reads"])
		if err != nil {
			return WidgetData{}, errors.New("Miniflux response is missing read counters")
		}
		unread, err := sumJSONNumbers(response["unreads"])
		if err != nil {
			return WidgetData{}, errors.New("Miniflux response is missing unread counters")
		}
		response = map[string]any{"read": read, "unread": unread}
	}
	return widgetDataFromRoot(response, widget.Fields, nil), nil
}

func sumJSONNumbers(value any) (int64, error) {
	values, ok := value.(map[string]any)
	if !ok {
		return 0, errors.New("Counter collection must be an object")
	}
	var sum int64
	for _, value := range values {
		count, ok := value.(json.Number)
		if !ok {
			return 0, errors.New("Counter values must be numeric")
		}
		number, err := count.Int64()
		if err != nil || number < 0 {
			return 0, errors.New("Counter values must be non-negative integers")
		}
		sum += number
	}
	return sum, nil
}

func fetchGiteaWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	endpoints := map[string]string{
		"notifications": "notifications?limit=1",
		"issues":        "repos/issues/search?type=issues&limit=1",
		"pulls":         "repos/issues/search?type=pulls&limit=1",
		"repositories":  "repos/search?limit=1",
	}
	root := make(map[string]any, len(endpoints))
	for name, path := range endpoints {
		requestURL := *apiRoot
		apiPath, err := url.Parse("/api/v1/" + path)
		if err != nil {
			return WidgetData{}, errors.New("Widget API endpoint is invalid")
		}
		requestURL.Path = strings.TrimRight(requestURL.Path, "/") + apiPath.Path
		requestURL.RawQuery = apiPath.RawQuery
		_, headers, err := fetchWidgetResponseWithHeaders(ctx, widget, requestURL.String(), "application/json")
		if err != nil {
			return WidgetData{}, err
		}
		count, err := strconv.Atoi(headers.Get("X-Total-Count"))
		if err != nil || count < 0 {
			return WidgetData{}, fmt.Errorf("Gitea %s response is missing a valid total count", name)
		}
		root[name] = map[string]any{"count": count}
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchGitLabWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	userID := strings.TrimSpace(widget.Options["user_id"])
	if userID == "" {
		return WidgetData{}, errors.New("GitLab user ID is required")
	}
	apiRoot.Path = strings.TrimRight(apiRoot.Path, "/") + "/api/v4/users/" +
		url.PathEscape(userID) + "/associations_count"
	body, err := fetchWidgetResponse(ctx, widget, apiRoot.String())
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&response); err != nil {
		return WidgetData{}, errors.New("GitLab associations response must be JSON")
	}
	return widgetDataFromRoot(response, widget.Fields, nil), nil
}

func fetchPortainerWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	environmentID := strings.TrimSpace(widget.Options["environment_id"])
	if environmentID == "" {
		return WidgetData{}, errors.New("Portainer environment ID is required")
	}
	if optionBool(widget, "kubernetes", false) {
		root := make(map[string]any, 3)
		for _, name := range []string{"applications", "services", "namespaces"} {
			requestURL := *apiRoot
			requestURL.Path = strings.TrimRight(requestURL.Path, "/") + "/api/endpoints/" +
				url.PathEscape(environmentID) + "/kubernetes/" + name
			body, err := fetchWidgetResponse(ctx, widget, requestURL.String())
			if err != nil {
				return WidgetData{}, err
			}
			var value any
			decoder := json.NewDecoder(bytes.NewReader(body))
			decoder.UseNumber()
			if err := decoder.Decode(&value); err != nil {
				return WidgetData{}, errors.New("Portainer Kubernetes response must be JSON")
			}
			switch typed := value.(type) {
			case []any:
				root[name] = len(typed)
			case json.Number:
				count, err := typed.Int64()
				if err != nil || count < 0 {
					return WidgetData{}, errors.New("Portainer Kubernetes count is invalid")
				}
				root[name] = count
			case map[string]any:
				if count, ok := typed["total"].(json.Number); ok {
					value, err := count.Int64()
					if err != nil || value < 0 {
						return WidgetData{}, errors.New("Portainer Kubernetes count is invalid")
					}
					root[name] = value
				} else if list, ok := typed["items"].([]any); ok {
					root[name] = len(list)
				} else {
					return WidgetData{}, errors.New("Portainer Kubernetes response does not contain a count")
				}
			default:
				return WidgetData{}, errors.New("Portainer Kubernetes response does not contain a count")
			}
		}
		return widgetDataFromRoot(root, widget.Fields, nil), nil
	}
	apiRoot.Path = strings.TrimRight(apiRoot.Path, "/") + "/api/endpoints/" +
		url.PathEscape(environmentID) + "/docker/containers/json"
	query := apiRoot.Query()
	query.Set("all", "1")
	apiRoot.RawQuery = query.Encode()
	body, err := fetchWidgetResponse(ctx, widget, apiRoot.String())
	if err != nil {
		return WidgetData{}, err
	}
	var containers []struct {
		State string `json:"State"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&containers); err != nil {
		return WidgetData{}, errors.New("Portainer containers response must be a JSON array")
	}
	running, stopped := 0, 0
	for _, container := range containers {
		switch container.State {
		case "running":
			running++
		case "exited":
			stopped++
		}
	}
	root := map[string]any{
		"running": running,
		"stopped": stopped,
		"total":   len(containers),
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchSabnzbdWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	apiRoot.Path = strings.TrimRight(apiRoot.Path, "/") + "/api/"
	query := apiRoot.Query()
	query.Set("apikey", widget.Options["api_key"])
	query.Set("output", "json")
	query.Set("mode", "queue")
	apiRoot.RawQuery = query.Encode()
	requestWidget := widget
	requestWidget.Options = make(map[string]string, len(widget.Options))
	for key, value := range widget.Options {
		if key != "api_key" {
			requestWidget.Options[key] = value
		}
	}
	body, err := fetchWidgetResponse(ctx, requestWidget, apiRoot.String())
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&response); err != nil {
		return WidgetData{}, errors.New("SABnzbd response must be JSON")
	}
	if _, ok := response["queue"].(map[string]any); !ok {
		return WidgetData{}, errors.New("SABnzbd response is missing queue data")
	}
	return widgetDataFromRoot(response, widget.Fields, nil), nil
}

func fetchQBittorrentWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	var sessionCookie *http.Cookie
	apiKey := strings.TrimSpace(widget.Options["key"])
	username, password := widget.Options["username"], widget.Options["password"]
	if apiKey == "" && (username != "" || password != "") {
		if username == "" || password == "" {
			return WidgetData{}, errors.New("Both qBittorrent username and password are required for login")
		}
		loginURL := *apiRoot
		loginURL.Path = strings.TrimRight(loginURL.Path, "/") + "/api/v2/auth/login"
		form := url.Values{
			"username": {username},
			"password": {password},
		}
		loginRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, loginURL.String(), strings.NewReader(form.Encode()))
		if err != nil {
			return WidgetData{}, errors.New("Could not create qBittorrent login request")
		}
		loginRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		loginResponse, err := client.Do(loginRequest)
		if err != nil {
			return WidgetData{}, fmt.Errorf("Could not connect to %s", widget.Name)
		}
		loginBody, readErr := io.ReadAll(io.LimitReader(loginResponse.Body, 4096))
		loginCookies := loginResponse.Cookies()
		loginStatus := loginResponse.StatusCode
		_ = loginResponse.Body.Close()
		if readErr != nil {
			return WidgetData{}, errors.New("Could not read qBittorrent login response")
		}
		if loginStatus < 200 || loginStatus >= 300 || strings.TrimSpace(string(loginBody)) != "Ok." {
			return WidgetData{}, errors.New("qBittorrent login failed")
		}
		for _, cookie := range loginCookies {
			if cookie.Name == "SID" {
				sessionCookie = cookie
				break
			}
		}
		if sessionCookie == nil {
			return WidgetData{}, errors.New("qBittorrent login did not return a session cookie")
		}
	}
	torrentsURL := *apiRoot
	torrentsURL.Path = strings.TrimRight(torrentsURL.Path, "/") + "/api/v2/torrents/info"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, torrentsURL.String(), nil)
	if err != nil {
		return WidgetData{}, errors.New("Could not create qBittorrent API request")
	}
	request.Header.Set("Accept", "application/json")
	if sessionCookie != nil {
		request.AddCookie(sessionCookie)
	}
	if apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+apiKey)
	}
	response, err := client.Do(request)
	if err != nil {
		return WidgetData{}, fmt.Errorf("Could not connect to %s", widget.Name)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return WidgetData{}, fmt.Errorf("%s returned HTTP %d", widget.Name, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxWidgetResponseBytes+1))
	if err != nil {
		return WidgetData{}, fmt.Errorf("Could not read a response from %s", widget.Name)
	}
	if len(body) > maxWidgetResponseBytes {
		return WidgetData{}, errors.New("Widget API response is too large")
	}
	var torrents []struct {
		Name     string      `json:"name"`
		State    string      `json:"state"`
		Progress json.Number `json:"progress"`
		Download json.Number `json:"dlspeed"`
		Upload   json.Number `json:"upspeed"`
		Size     json.Number `json:"size"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&torrents); err != nil {
		return WidgetData{}, errors.New("qBittorrent torrents response must be a JSON array")
	}
	seeding, complete := 0, 0
	var downloadRate, uploadRate float64
	progressItems := make([]WidgetValue, 0)
	for _, torrent := range torrents {
		progress, _ := torrent.Progress.Float64()
		if progress == 1 {
			complete++
		}
		switch torrent.State {
		case "uploading", "stalledUP", "forcedUP":
			seeding++
		}
		download, _ := torrent.Download.Float64()
		upload, _ := torrent.Upload.Float64()
		downloadRate += download
		uploadRate += upload
		if optionBool(widget, "enable_leech_progress", false) &&
			(strings.Contains(torrent.State, "DL") || torrent.State == "downloading") {
			item := WidgetValue{
				Label: torrent.Name, Value: fmt.Sprintf("%.1f%%", progress*100), Progress: progress * 100,
			}
			if optionBool(widget, "enable_leech_size", false) {
				if size, err := torrent.Size.Int64(); err == nil && size >= 0 {
					item.Additional = formatWidgetBytes(size)
				}
			}
			progressItems = append(progressItems, item)
		}
	}
	root := map[string]any{
		"leech":    len(torrents) - complete,
		"download": formatWidgetRate(downloadRate),
		"seed":     seeding,
		"upload":   formatWidgetRate(uploadRate),
		"complete": complete,
	}
	data := widgetDataFromRoot(root, widget.Fields, progressItems)
	if len(progressItems) > 0 {
		data.Layout = "leech-progress"
	}
	return data, nil
}

func formatWidgetRate(rate float64) string {
	units := []string{"B/s", "KiB/s", "MiB/s", "GiB/s", "TiB/s"}
	unit := 0
	for rate >= 1024 && unit < len(units)-1 {
		rate /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%.0f %s", rate, units[unit])
	}
	return fmt.Sprintf("%.1f %s", rate, units[unit])
}

func fetchNextcloudWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	apiRoot.Path = strings.TrimRight(apiRoot.Path, "/") + "/ocs/v2.php/apps/serverinfo/api/v1/info"
	query := apiRoot.Query()
	query.Set("format", "json")
	apiRoot.RawQuery = query.Encode()
	body, err := fetchWidgetResponse(ctx, widget, apiRoot.String())
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&response); err != nil {
		return WidgetData{}, errors.New("Nextcloud server info response must be JSON")
	}
	root := make(map[string]any, 4)
	for output, source := range map[string]string{
		"freespace":   "nextcloud.system.freespace",
		"activeUsers": "activeUsers.last24hours",
		"files":       "nextcloud.storage.num_files",
		"shares":      "nextcloud.shares.num_shares",
	} {
		if value, ok := jsonPathValue(response, "ocs.data."+source); ok {
			root[output] = value
		}
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func fetchVikunjaWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	fetch := func(path string) (any, error) {
		requestURL := *apiRoot
		apiPath, err := url.Parse("/api/v1/" + path)
		if err != nil {
			return nil, errors.New("Widget API endpoint is invalid")
		}
		requestURL.Path = strings.TrimRight(requestURL.Path, "/") + apiPath.Path
		requestURL.RawQuery = apiPath.RawQuery
		body, err := fetchWidgetResponse(ctx, widget, requestURL.String())
		if err != nil {
			return nil, err
		}
		var value any
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			return nil, errors.New("Vikunja response must be JSON")
		}
		return value, nil
	}
	projectsValue, err := fetch("projects")
	if err != nil {
		return WidgetData{}, err
	}
	projects, ok := projectsValue.([]any)
	if !ok {
		return WidgetData{}, errors.New("Vikunja projects response must be a JSON array")
	}
	projectCount := 0
	for _, project := range projects {
		object, ok := project.(map[string]any)
		if !ok {
			continue
		}
		id, ok := object["id"].(json.Number)
		if ok {
			value, parseErr := id.Int64()
			if parseErr == nil && value > 0 {
				projectCount++
			}
		}
	}
	taskRoute := "tasks"
	if optionString(widget, "api_version", "1") == "1" {
		taskRoute = "tasks/all"
	}
	tasksValue, err := fetch(taskRoute + "?filter=done%3Dfalse&sort_by=due_date")
	if err != nil {
		return WidgetData{}, err
	}
	tasks, ok := tasksValue.([]any)
	if !ok {
		return WidgetData{}, errors.New("Vikunja tasks response must be a JSON array")
	}
	now := time.Now()
	dueSoon, overdue, inProgress := 0, 0, 0
	items := make([]WidgetValue, 0, 5)
	for _, task := range tasks {
		object, ok := task.(map[string]any)
		if !ok {
			continue
		}
		title, _ := object["title"].(string)
		dueDate, _ := object["due_date"].(string)
		dueDateIsDefault := dueDate == "" || strings.HasPrefix(dueDate, "0001-01-01")
		if !dueDateIsDefault {
			due, parseErr := time.Parse(time.RFC3339, dueDate)
			if parseErr == nil {
				if due.Before(now) || due.Equal(now) {
					overdue++
				}
				if due.Before(now.Add(7*24*time.Hour)) || due.Equal(now.Add(7*24*time.Hour)) {
					dueSoon++
				}
			}
		}
		if percent, ok := object["percent_done"].(json.Number); ok {
			if value, parseErr := percent.Float64(); parseErr == nil && value > 0 && value < 1 {
				inProgress++
			}
		}
		if optionBool(widget, "enable_task_list", false) && title != "" && len(items) < 5 {
			label := ""
			if !dueDateIsDefault {
				if due, parseErr := time.Parse(time.RFC3339, dueDate); parseErr == nil {
					label = due.Format("2006-01-02")
				}
			}
			items = append(items, WidgetValue{Label: label, Value: title})
		}
	}
	root := map[string]any{
		"projects": map[string]any{"total": projectCount},
		"tasks":    map[string]any{"due7d": dueSoon, "overdue": overdue, "inProgress": inProgress},
	}
	return widgetDataFromRoot(root, widget.Fields, items), nil
}

func fetchNativeMediaCollectionWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
	if err != nil || apiRoot.Host == "" {
		return WidgetData{}, errors.New("Widget API endpoint is invalid")
	}
	fetch := func(path string) (map[string]any, error) {
		requestURL := *apiRoot
		requestURL.Path = strings.TrimRight(requestURL.Path, "/") + "/api/" + path
		body, err := fetchWidgetResponse(ctx, widget, requestURL.String())
		if err != nil {
			return nil, err
		}
		var value map[string]any
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			return nil, errors.New("Service response must be JSON")
		}
		return value, nil
	}
	if widget.Type == "karakeep" {
		root, err := fetch("v1/users/me/stats")
		if err != nil {
			return WidgetData{}, err
		}
		return widgetDataFromRoot(root, widget.Fields, nil), nil
	}
	libraryResponse, err := fetch("libraries")
	if err != nil {
		return WidgetData{}, err
	}
	libraries, ok := libraryResponse["libraries"].([]any)
	if !ok {
		return WidgetData{}, errors.New("Audiobookshelf libraries response is invalid")
	}
	if len(libraries) > 32 {
		return WidgetData{}, errors.New("Audiobookshelf returned too many libraries")
	}
	type mediaStats struct {
		total    int64
		duration float64
	}
	stats := map[string]mediaStats{"book": {}, "podcast": {}}
	for _, library := range libraries {
		object, ok := library.(map[string]any)
		if !ok {
			continue
		}
		mediaType, _ := object["mediaType"].(string)
		if mediaType != "book" && mediaType != "podcast" {
			continue
		}
		id, _ := object["id"].(string)
		if id == "" {
			continue
		}
		libraryStats, err := fetch("libraries/" + url.PathEscape(id) + "/stats")
		if err != nil {
			return WidgetData{}, err
		}
		total, err := numericFloat(libraryStats["totalItems"])
		if err != nil {
			return WidgetData{}, errors.New("Audiobookshelf library stats are missing totalItems")
		}
		duration, err := numericFloat(libraryStats["totalDuration"])
		if err != nil {
			return WidgetData{}, errors.New("Audiobookshelf library stats are missing totalDuration")
		}
		entry := stats[mediaType]
		entry.total += int64(total)
		entry.duration += duration
		stats[mediaType] = entry
	}
	root := map[string]any{
		"books": map[string]any{
			"total": stats["book"].total, "duration": formatWidgetDuration(stats["book"].duration),
		},
		"podcasts": map[string]any{
			"total": stats["podcast"].total, "duration": formatWidgetDuration(stats["podcast"].duration),
		},
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func numericFloat(value any) (float64, error) {
	switch typed := value.(type) {
	case float64:
		return typed, nil
	case int:
		return float64(typed), nil
	case int64:
		return float64(typed), nil
	case json.Number:
		return typed.Float64()
	case string:
		return strconv.ParseFloat(typed, 64)
	default:
		return 0, errors.New("value is not numeric")
	}
}

func formatWidgetDuration(seconds float64) string {
	duration := time.Duration(seconds * float64(time.Second))
	hours := int64(duration / time.Hour)
	minutes := int64(duration % time.Hour / time.Minute)
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", minutes)
}

func formatMediaTicks(ticks float64) string {
	if ticks <= 0 {
		return ""
	}
	seconds := int64(ticks / 10_000_000)
	hours := seconds / 3600
	minutes := seconds % 3600 / 60
	remaining := seconds % 60
	if hours > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, remaining)
	}
	return fmt.Sprintf("%02d:%02d", minutes, remaining)
}

func formatWidgetBytes(value int64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	size := float64(value)
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	for _, name := range units {
		size /= unit
		if size < unit || name == units[len(units)-1] {
			return fmt.Sprintf("%.1f %s", size, name)
		}
	}
	return fmt.Sprintf("%d B", value)
}

func formatWidgetLatency(milliseconds float64) string {
	if milliseconds < 1 {
		return "<1 ms"
	}
	return fmt.Sprintf("%.0f ms", milliseconds)
}

func fetchPlexWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	type plexDirectory struct {
		Key  string `xml:"key,attr"`
		Type string `xml:"type,attr"`
	}
	type plexContainer struct {
		XMLName   xml.Name        `xml:"MediaContainer"`
		Size      int             `xml:"size,attr"`
		TotalSize int             `xml:"totalSize,attr"`
		Directory []plexDirectory `xml:"Directory"`
	}
	fetch := func(path string) (plexContainer, error) {
		apiRoot, err := url.Parse(strings.TrimRight(widget.Options["endpoint"], "/"))
		if err != nil || apiRoot.Host == "" {
			return plexContainer{}, errors.New("Widget API endpoint is invalid")
		}
		apiRoot.Path = strings.TrimRight(apiRoot.Path, "/") + path
		body, err := fetchWidgetResponseWithAccept(ctx, widget, apiRoot.String(), "application/xml")
		if err != nil {
			return plexContainer{}, err
		}
		var response plexContainer
		if err := xml.Unmarshal(body, &response); err != nil {
			return plexContainer{}, errors.New("Plex response must be valid XML")
		}
		return response, nil
	}

	sessions, err := fetch("/status/sessions")
	if err != nil {
		return WidgetData{}, err
	}
	libraries, err := fetch("/library/sections")
	if err != nil {
		return WidgetData{}, err
	}
	counts := map[string]int{"albums": 0, "movies": 0, "tv": 0}
	for _, library := range libraries.Directory {
		var path, key string
		switch library.Type {
		case "movie":
			key, path = "movies", "/all"
		case "show":
			key, path = "tv", "/all"
		case "artist":
			key, path = "albums", "/albums"
		default:
			continue
		}
		if library.Key == "" {
			continue
		}
		section, err := fetch("/library/sections/" + url.PathEscape(library.Key) + path)
		if err != nil {
			return WidgetData{}, err
		}
		count := section.TotalSize
		if count == 0 {
			count = section.Size
		}
		counts[key] += count
	}
	root := map[string]any{
		"streams": sessions.Size,
		"albums":  counts["albums"],
		"movies":  counts["movies"],
		"tv":      counts["tv"],
	}
	return widgetDataFromRoot(root, widget.Fields, nil), nil
}

func nativeWidgetCount(value any) (int, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return 0, errors.New("Service count response must be a JSON object")
	}
	count, ok := object["total"].(json.Number)
	if !ok {
		return 0, errors.New("Service count response is missing its total")
	}
	total, err := count.Int64()
	if err != nil || total < 0 {
		return 0, errors.New("Service count response has an invalid total")
	}
	return int(total), nil
}

func widgetRequestURL(widget WidgetConfig) (string, error) {
	raw := widget.Options["endpoint"]
	if widget.Type != "seerr" {
		return raw, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(strings.TrimRight(parsed.Path, "/"), "/api/v1/request/count") {
		parsed.Path = strings.TrimRight(parsed.Path, "/") + "/api/v1/request/count"
	}
	return parsed.String(), nil
}

func parseWidgetFeed(body []byte) (WidgetData, error) {
	var feed struct {
		Channel struct {
			Items []struct {
				Title       string `xml:"title"`
				PubDate     string `xml:"pubDate"`
				Description string `xml:"description"`
				Content     string `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
				Enclosure   struct {
					URL string `xml:"url,attr"`
				} `xml:"enclosure"`
				MediaContent struct {
					URL string `xml:"url,attr"`
				} `xml:"http://search.yahoo.com/mrss/ content"`
				MediaThumbnail struct {
					URL string `xml:"url,attr"`
				} `xml:"http://search.yahoo.com/mrss/ thumbnail"`
			} `xml:"item"`
		} `xml:"channel"`
		Entries []struct {
			Title   string `xml:"title"`
			Updated string `xml:"updated"`
			Content string `xml:"content"`
			Links   []struct {
				Href string `xml:"href,attr"`
			} `xml:"link"`
			MediaContent struct {
				URL string `xml:"url,attr"`
			} `xml:"http://search.yahoo.com/mrss/ content"`
			MediaThumbnail struct {
				URL string `xml:"url,attr"`
			} `xml:"http://search.yahoo.com/mrss/ thumbnail"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(body, &feed); err != nil {
		return WidgetData{}, errors.New("Feed must be valid RSS or Atom XML")
	}
	items := make([]WidgetValue, 0, 16)
	for _, entry := range feed.Channel.Items {
		if len(items) == 100 {
			break
		}
		image := firstNonEmpty(entry.MediaThumbnail.URL, entry.MediaContent.URL, entry.Enclosure.URL)
		if image == "" {
			image = extractFeedImage(firstNonEmpty(entry.Content, entry.Description))
		}
		if !validBookmarkURL(image) {
			image = ""
		}
		items = append(items, WidgetValue{Label: entry.PubDate, Value: strings.TrimSpace(entry.Title), ImageURL: image})
	}
	for _, entry := range feed.Entries {
		if len(items) == 100 {
			break
		}
		image := firstNonEmpty(entry.MediaThumbnail.URL, entry.MediaContent.URL)
		if image == "" {
			image = extractFeedImage(entry.Content)
		}
		if image == "" {
			for _, link := range entry.Links {
				if strings.EqualFold(link.Href, "image") || strings.Contains(strings.ToLower(link.Href), "image") {
					image = link.Href
					break
				}
			}
		}
		if !validBookmarkURL(image) {
			image = ""
		}
		items = append(items, WidgetValue{Label: entry.Updated, Value: strings.TrimSpace(entry.Title), ImageURL: image})
	}
	return WidgetData{Items: items}, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func extractFeedImage(content string) string {
	match := feedImagePattern.FindStringSubmatch(content)
	if len(match) == 2 && validBookmarkURL(match[1]) {
		return match[1]
	}
	return ""
}

func parseWidgetCalendar(body []byte) (WidgetData, error) {
	return parseCalendarFeed(body, time.Time{})
}

func parseCalendarFeed(body []byte, from time.Time) (WidgetData, error) {
	timezone := from.Location().String()
	firstDay := from.Format("20060102")
	lines := strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
	events := make([]WidgetValue, 0, 16)
	inEvent := false
	summary, start, startTimezone := "", "", ""
	for _, line := range lines {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		switch {
		case line == "BEGIN:VEVENT":
			inEvent, summary, start, startTimezone = true, "", "", ""
		case line == "END:VEVENT":
			if inEvent && summary != "" && (!from.IsZero() || len(events) < 100) {
				label, eventTime := parseICalendarStart(start, startTimezone, timezone)
				if instant, err := time.Parse(time.RFC3339, eventTime); err == nil {
					label = instant.In(from.Location()).Format("20060102")
				}
				if label >= firstDay {
					events = append(events, WidgetValue{Label: label, Value: summary, Time: eventTime})
				}
			}
			inEvent = false
		case inEvent && strings.HasPrefix(line, "SUMMARY:"):
			summary = strings.TrimSpace(strings.TrimPrefix(line, "SUMMARY:"))
		case inEvent && strings.HasPrefix(line, "DTSTART"):
			if separator := strings.IndexByte(line, ':'); separator >= 0 {
				start = strings.TrimSpace(line[separator+1:])
				for _, parameter := range strings.Split(line[:separator], ";")[1:] {
					if key, value, ok := strings.Cut(parameter, "="); ok && strings.EqualFold(key, "TZID") {
						startTimezone = strings.Trim(value, `"`)
					}
				}
			}
		}
	}
	if !strings.Contains(string(body), "BEGIN:VCALENDAR") {
		return WidgetData{}, errors.New("Calendar endpoint must return an iCalendar feed")
	}
	return WidgetData{Items: events}, nil
}

func parseICalendarStart(value, eventTimezone, fallbackTimezone string) (string, string) {
	value = strings.TrimSpace(value)
	if len(value) == 8 {
		return value, ""
	}
	for _, layout := range []string{"20060102T150405Z", "20060102T1504Z", "20060102T150405", "20060102T1504"} {
		var parsed time.Time
		var err error
		switch {
		case strings.HasSuffix(value, "Z"):
			parsed, err = time.Parse(layout, value)
		case eventTimezone != "" || fallbackTimezone != "":
			location, loadErr := time.LoadLocation(firstNonEmpty(eventTimezone, fallbackTimezone))
			if loadErr == nil {
				parsed, err = time.ParseInLocation(layout, value, location)
			} else {
				err = loadErr
			}
		default:
			parsed, err = time.Parse(layout, value)
		}
		if err == nil {
			return parsed.Format("20060102"), parsed.UTC().Format(time.RFC3339)
		}
	}
	return value, ""
}

func widgetAPIKeyHeader(widgetType string) string {
	switch widgetType {
	case "radarr", "sonarr", "lidarr", "readarr", "prowlarr", "bazarr":
		return "X-Api-Key"
	case "seerr", "portainer", "jellystat":
		return "X-Api-Key"
	case "jellyfin", "emby":
		return "X-Emby-Token"
	case "immich":
		return "X-API-Key"
	case "plex":
		return "X-Plex-Token"
	case "miniflux":
		return "X-Auth-Token"
	case "gitlab":
		return "PRIVATE-TOKEN"
	default:
		return "Authorization"
	}
}

func widgetAPIKeyPrefix(widgetType string) string {
	if widgetType == "paperlessngx" {
		return "Token "
	}
	if widgetType == "gitea" {
		return "token "
	}
	return "Bearer "
}

func jsonPathValue(value any, path string) (any, bool) {
	path = strings.TrimPrefix(strings.TrimSpace(path), "$.")
	if path == "$" {
		return value, true
	}
	if path == "" {
		return nil, false
	}
	for _, part := range strings.Split(path, ".") {
		if open := strings.Index(part, "["); open >= 0 {
			key := part[:open]
			if key != "" {
				object, ok := value.(map[string]any)
				if !ok {
					return nil, false
				}
				value, ok = object[key]
				if !ok {
					return nil, false
				}
			}
			close := strings.Index(part[open:], "]")
			if close < 0 || close != len(part[open:])-1 {
				return nil, false
			}
			index, err := strconv.Atoi(part[open+1 : open+close])
			if err != nil {
				return nil, false
			}
			array, ok := value.([]any)
			if !ok || index < 0 || index >= len(array) {
				return nil, false
			}
			value = array[index]
			continue
		}
		if array, ok := value.([]any); ok {
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(array) {
				return nil, false
			}
			value = array[index]
			continue
		}
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return value, true
}
