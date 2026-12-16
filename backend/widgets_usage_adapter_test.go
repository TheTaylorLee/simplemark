package main

import (
	"context"
	"strings"
	"testing"
)

func TestUsageWidgets(t *testing.T) {
	for _, kind := range []string{"cpu", "memory"} {
		t.Run(kind, func(t *testing.T) {
			def := widgetDefinitionByType[kind]
			w := WidgetConfig{Type: kind, Name: def.Name, Width: 4, Height: 1, Fields: def.OptionalFields}
			if err := validateWidgetConfig(w); err != nil {
				t.Fatal(err)
			}
			data, err := loadAdditionalWidgetAdapter(context.Background(), w)
			if err != nil {
				t.Fatal(err)
			}
			if data.UsagePercent == nil || *data.UsagePercent < 0 || *data.UsagePercent > 100 || len(data.Fields) != 3 || data.Fields[2].Label != "Free" {
				t.Fatalf("unexpected usage: %+v", data)
			}
			for _, style := range []string{"colored", "light", "dark"} {
				icon, fallback, err := readCachedWidgetIcon(kind, style)
				if err != nil || fallback || !strings.Contains(string(icon), "<svg") {
					t.Errorf("missing %s icon", style)
				}
			}
		})
	}
}

func TestCPUCounters(t *testing.T) {
	c, err := parseCPU("cpu 10 5 15 60 5 1 2 2 10 5\ncpu0 0\ncpu1 0\n")
	if err != nil || c.total != 100 || c.idle != 65 || c.cores != 2 {
		t.Fatalf("unexpected counters %+v %v", c, err)
	}
}
