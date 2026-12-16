package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func init() {
	for _, entry := range widgetTypeNames {
		var help string
		switch entry.Type {
		case "cpu":
			help = "The bar shows overall CPU activity. Fields show equivalent logical cores."
		case "memory":
			help = "Free includes memory the operating system can reclaim."
		default:
			continue
		}
		registerWidgetAdapter(WidgetDefinition{Type: entry.Type, Name: entry.Name, Category: "System", Options: []WidgetOption{}, FieldHelp: help,
			OptionalFields: []WidgetField{{Label: "Total", Path: "total"}, {Label: "Used", Path: "used"}, {Label: "Free", Path: "free"}}}, fetchUsageWidgetData)
	}
}

type usageSample struct {
	percent     float64
	total, used int64
}

func fetchUsageWidgetData(ctx context.Context, w WidgetConfig) (WidgetData, error) {
	var sample usageSample
	var err error
	switch w.Type {
	case "cpu":
		sample, err = cpuUsage(ctx)
	case "memory":
		sample, err = memoryUsage()
	}
	if err != nil {
		return WidgetData{}, err
	}
	data := WidgetData{UsagePercent: &sample.percent}
	values := map[string]int64{"total": sample.total, "used": sample.used, "free": sample.total - sample.used}
	for _, field := range w.Fields {
		value := "—"
		if sample.total > 0 {
			if w.Type == "cpu" {
				value = fmt.Sprintf("%.2f", float64(values[field.Path])/1000)
			} else {
				value = formatWidgetBytes(values[field.Path])
			}
		}
		data.Fields = append(data.Fields, WidgetValue{Label: field.Label, Value: value})
	}
	return data, nil
}

type cpuCounters struct{ total, idle, cores int64 }

func readCPU() (cpuCounters, error) {
	body, err := os.ReadFile("/proc/stat")
	if err != nil {
		return cpuCounters{}, errors.New("CPU statistics unavailable")
	}
	return parseCPU(string(body))
}

func parseCPU(body string) (cpuCounters, error) {
	var c cpuCounters
	line, _, _ := strings.Cut(body, "\n")
	fields := strings.Fields(line)
	if len(fields) < 9 || fields[0] != "cpu" {
		return c, errors.New("Incomplete CPU statistics")
	}
	// Guest time is already included in user and nice time.
	for i, raw := range fields[1:9] {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return c, errors.New("Invalid CPU statistics")
		}
		c.total += n
		if i == 3 || i == 4 {
			c.idle += n
		}
	}
	c.cores = int64(strings.Count(body, "\ncpu"))
	return c, nil
}

func cpuUsage(ctx context.Context) (usageSample, error) {
	before, err := readCPU()
	if err != nil {
		return usageSample{}, err
	}
	select {
	case <-ctx.Done():
		return usageSample{}, ctx.Err()
	case <-time.After(250 * time.Millisecond):
	}
	after, err := readCPU()
	if err != nil {
		return usageSample{}, err
	}
	elapsed, idle := after.total-before.total, after.idle-before.idle
	if elapsed <= 0 || idle < 0 || idle > elapsed || before.cores != after.cores {
		return usageSample{}, errors.New("CPU sample unavailable")
	}
	fraction := float64(elapsed-idle) / float64(elapsed)
	// Thousandths of a logical core preserve fractional activity.
	total := after.cores * 1000
	return usageSample{100 * fraction, total, int64(fraction*float64(total) + 0.5)}, nil
}

func memoryUsage() (usageSample, error) {
	body, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return usageSample{}, errors.New("Memory statistics unavailable")
	}
	var total, available int64 = -1, -1
	for _, line := range strings.Split(string(body), "\n") {
		switch {
		case strings.HasPrefix(line, "MemTotal:"):
			fmt.Sscanf(line, "MemTotal: %d", &total)
		case strings.HasPrefix(line, "MemAvailable:"):
			fmt.Sscanf(line, "MemAvailable: %d", &available)
		}
	}
	if total <= 0 || available < 0 || available > total {
		return usageSample{}, errors.New("Incomplete memory statistics")
	}
	used := total - available
	return usageSample{100 * float64(used) / float64(total), total * 1024, used * 1024}, nil
}
