package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var diskSpaceDefaultFields = []WidgetField{
	{Label: "Used", Path: "used"},
	{Label: "Free", Path: "free"},
}

var diskSpaceTotalField = WidgetField{Label: "Total", Path: "total"}

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type: "disk-space", Name: "Disk Space", Category: "System",
		Options: []WidgetOption{
			{
				Name: "mount_path", Label: "Mount path", Type: "text", Required: true,
				Tooltip: "Mount the disk on the host and bind-mount it into Simplemark, for example /mnt/storage:/mnt/storage:ro. Enter the path inside the container, such as /mnt/storage.",
			},
		},
		DefaultFields:  diskSpaceDefaultFields,
		OptionalFields: []WidgetField{diskSpaceTotalField},
	}, fetchDiskSpaceWidgetData)
}

type diskSpaceOptions struct {
	mountPath string
}

func diskSpaceOptionsFromWidget(widget WidgetConfig) (diskSpaceOptions, error) {
	path := strings.TrimSpace(widget.Options["mount_path"])
	if !filepath.IsAbs(path) || filepath.Clean(path) == "/" || strings.ContainsRune(path, 0) {
		return diskSpaceOptions{}, errors.New("Enter one absolute disk mount path inside the container")
	}
	return diskSpaceOptions{mountPath: filepath.Clean(path)}, nil
}

var mountInfoPathUnescaper = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

func diskMountPresent(mountInfo io.Reader, path string) (bool, error) {
	scanner := bufio.NewScanner(mountInfo)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 5 && mountInfoPathUnescaper.Replace(fields[4]) == path {
			return true, nil
		}
	}
	return false, scanner.Err()
}

func legacyDiskSpaceVisibilityOption(name string) bool {
	return name == "show_used" || name == "show_free" || name == "show_total"
}

func diskSpaceFields(widget WidgetConfig) []WidgetField {
	if len(widget.Fields) > 0 {
		return widget.Fields
	}

	// Earlier versions stored visibility as options and always used this order.
	fields := make([]WidgetField, 0, 3)
	for _, field := range diskSpaceDefaultFields {
		if optionBool(widget, "show_"+field.Path, true) {
			fields = append(fields, field)
		}
	}
	if optionBool(widget, "show_total", false) {
		fields = append(fields, diskSpaceTotalField)
	}
	return fields
}

func fetchDiskSpaceWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	options, err := diskSpaceOptionsFromWidget(widget)
	if err != nil {
		return WidgetData{}, err
	}
	mountInfo, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return WidgetData{}, errors.New("Unable to read container mounts")
	}
	defer mountInfo.Close()

	mounted, err := diskMountPresent(mountInfo, options.mountPath)
	if err != nil {
		return WidgetData{}, errors.New("Unable to read container mounts")
	}
	if !mounted {
		return WidgetData{}, errors.New("Disk mount not found inside the container")
	}
	if err := ctx.Err(); err != nil {
		return WidgetData{}, err
	}
	var stats syscall.Statfs_t
	if err := syscall.Statfs(options.mountPath, &stats); err != nil {
		return WidgetData{}, errors.New("Unable to read disk space for this mount")
	}
	blockSize := stats.Frsize
	if blockSize == 0 {
		blockSize = stats.Bsize
	}
	usedBlocks := stats.Blocks - stats.Bfree
	usedPercent := 0.0
	if stats.Blocks > 0 {
		usedPercent = 100 * float64(usedBlocks) / float64(stats.Blocks)
	}
	blocks := map[string]uint64{"used": usedBlocks, "free": stats.Bavail, "total": stats.Blocks}
	fields := diskSpaceFields(widget)
	data := WidgetData{Fields: make([]WidgetValue, 0, len(fields)), DiskUsedPercent: &usedPercent}
	for _, field := range fields {
		if count, exists := blocks[field.Path]; exists {
			data.Fields = append(data.Fields, WidgetValue{Label: field.Label, Value: formatWidgetBytes(int64(count) * int64(blockSize))})
		}
	}
	return data, nil
}
