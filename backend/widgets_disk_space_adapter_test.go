package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDiskSpaceWidgetData(t *testing.T) {
	store := setupAuthTestStore(t)
	widgets := []WidgetConfig{
		{ID: "mounted", Type: "disk-space", Name: "Storage", Width: 4, Height: 1,
			Options: map[string]string{"mount_path": "/dev/shm"}},
		{ID: "total-only", Type: "disk-space", Name: "Total Only", Width: 4, Height: 1,
			Options: map[string]string{"mount_path": "/dev/shm", "show_used": "false", "show_free": "false", "show_total": "true"}},
		{ID: "bar-only", Type: "disk-space", Name: "Bar Only", Width: 4, Height: 1,
			Options: map[string]string{"mount_path": "/dev/shm", "show_used": "false", "show_free": "false"}},
		{ID: "unmounted", Type: "disk-space", Name: "Missing", Width: 4, Height: 1,
			Options: map[string]string{"mount_path": t.TempDir()}},
	}
	if err := store.Update(func(state *AppState) error { return saveWidgetConfigs(state, widgets) }); err != nil {
		t.Fatal(err)
	}
	for _, widget := range widgets {
		t.Run(widget.ID, func(t *testing.T) {
			w := httptest.NewRecorder()
			widgetHandler(w, httptest.NewRequest(http.MethodGet, "/api/widgets/"+widget.ID+"/data", nil))
			var data WidgetData
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &data) != nil {
				t.Fatalf("unexpected response: %d %s", w.Code, w.Body)
			}
			if widget.ID == "unmounted" {
				if data.Error != "Disk mount not found inside the container" {
					t.Fatalf("expected missing mount error, got %+v", data)
				}
				return
			}
			if data.Error != "" || data.DiskUsedPercent == nil || *data.DiskUsedPercent < 0 || *data.DiskUsedPercent > 100 {
				t.Fatalf("unexpected disk usage: %+v", data)
			}
			expected := map[string][]string{"mounted": {"Used", "Free"}, "total-only": {"Total"}}
			labels := expected[widget.ID]
			if len(data.Fields) != len(labels) {
				t.Fatalf("unexpected disk fields: %+v, want %v", data.Fields, labels)
			}
			for index, label := range labels {
				if data.Fields[index].Label != label || data.Fields[index].Value == "" {
					t.Fatalf("unexpected disk field: %+v, want %s", data.Fields[index], label)
				}
			}
		})
	}
}

func TestDiskSpaceWidgetFieldOrder(t *testing.T) {
	store := setupAuthTestStore(t)
	widget := WidgetConfig{ID: "storage", Type: "disk-space", Name: "Storage", Width: 4, Height: 1,
		Options: map[string]string{"mount_path": "/dev/shm", "show_free": "false", "show_total": "true"}}
	if err := store.Update(func(state *AppState) error { return saveWidgetConfigs(state, []WidgetConfig{widget}) }); err != nil {
		t.Fatal(err)
	}
	legacy := sanitizedWidget(widget).Fields
	if len(legacy) != 2 || legacy[0].Path != "used" || legacy[1].Path != "total" {
		t.Fatalf("unexpected legacy field selection: %+v", legacy)
	}
	for _, fields := range [][]WidgetField{{diskSpaceTotalField, diskSpaceDefaultFields[0]}, {}} {
		widget.Options = map[string]string{"mount_path": "/dev/shm"}
		widget.Fields = fields
		body, err := json.Marshal(widget)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		widgetHandler(w, httptest.NewRequest(http.MethodPut, "/api/widgets/storage", strings.NewReader(string(body))))
		if w.Code != http.StatusOK {
			t.Fatalf("saving fields: %d %s", w.Code, w.Body)
		}
		w = httptest.NewRecorder()
		widgetHandler(w, httptest.NewRequest(http.MethodGet, "/api/widgets/storage/data", nil))
		var data WidgetData
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &data) != nil ||
			data.DiskUsedPercent == nil || len(data.Fields) != len(fields) {
			t.Fatalf("unexpected response: %d %s", w.Code, w.Body)
		}
		for index, field := range fields {
			if data.Fields[index].Label != field.Label {
				t.Fatalf("unexpected field order: %+v", data.Fields)
			}
		}
	}
}

func TestDiskSpaceWidgetValidation(t *testing.T) {
	for _, test := range []struct {
		path, href string
		valid      bool
	}{
		{path: "/mnt/my disk", valid: true},
		{path: "relative"},
		{path: "/"},
		{path: "/mnt/disk", href: "https://example.com"},
	} {
		widget := WidgetConfig{Type: "disk-space", Name: "Media", Href: test.href, Width: 4, Height: 1,
			Options: map[string]string{"mount_path": test.path}}
		if err := validateWidgetConfig(widget); (err == nil) != test.valid {
			t.Errorf("path %q, href %q: unexpected validation result %v", test.path, test.href, err)
		}
	}
}

func TestDiskMountPresent(t *testing.T) {
	const mountInfo = `31 20 8:1 / /mnt/my\040disk rw - ext4 /dev/sda1 rw`
	for _, path := range []string{"/mnt/my disk", "/mnt/my disk/subdirectory"} {
		mounted, err := diskMountPresent(strings.NewReader(mountInfo), path)
		if err != nil || mounted != (path == "/mnt/my disk") {
			t.Errorf("path %q: mounted=%v, err=%v", path, mounted, err)
		}
	}
}

func TestDiskSpaceWidgetIconThemes(t *testing.T) {
	for style, color := range map[string]string{"colored": "#7dd3fc", "light": "#fff", "dark": "#111827"} {
		icon, fallback, err := readCachedWidgetIcon("disk-space", style)
		if err != nil || fallback || !strings.Contains(string(icon), `stroke="`+color+`"`) {
			t.Errorf("unexpected %s disk icon: %s, fallback=%v, err=%v", style, icon, fallback, err)
		}
	}
}
