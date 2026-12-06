package main

import (
	"context"
	"errors"
)

type widgetDataLoader func(context.Context, WidgetConfig) (WidgetData, error)

var additionalWidgetAdapters = make(map[string]widgetDataLoader)

func registerWidgetAdapter(definition WidgetDefinition, load widgetDataLoader) {
	if definition.Type == "" || load == nil {
		panic("widget adapter requires a type and data loader")
	}
	if len(definition.DefaultFields) > 4 {
		panic("widget adapter has more than four default fields: " + definition.Type)
	}
	for _, option := range definition.Options {
		if option.Type == "password" && !option.Secret {
			panic("widget adapter password option must be marked secret: " + definition.Type)
		}
	}
	knownType := false
	for _, entry := range widgetTypeNames {
		if entry.Type == definition.Type {
			knownType = true
			break
		}
	}
	if !knownType {
		panic("widget adapter type is missing from the catalog: " + definition.Type)
	}
	if _, exists := additionalWidgetAdapters[definition.Type]; exists {
		panic("duplicate widget adapter: " + definition.Type)
	}
	additionalWidgetAdapters[definition.Type] = load
	widgetDefinitionByType[definition.Type] = definition
}

func loadAdditionalWidgetAdapter(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	load, exists := additionalWidgetAdapters[widget.Type]
	if !exists {
		return WidgetData{}, errors.New("Widget adapter is not available")
	}
	return load(ctx, widget)
}
