package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "gamedig",
		Name:     "GameDig",
		Category: "Gaming",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Game server URL (include port)", Type: "url", Required: true},
			{Name: "server_type", Label: "Game type", Type: "select", Default: "source", Choices: []string{
				"source", "csgo", "tf2", "garrysmod", "cs16", "hl2dm", "l4d", "l4d2", "terraria",
			}},
			{Name: "gameToken", Label: "Game token (optional)", Type: "password", Secret: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Game", Path: "game"},
			{Label: "Map", Path: "map"},
			{Label: "Players", Path: "players"},
			{Label: "Maximum players", Path: "maxPlayers"},
		},
		FieldHelp: "Queries Source Engine A2S servers and Terraria's status API. Available fields: name, map, currentPlayers, players (count), maxPlayers, and bots. For Terraria, gameToken is sent as the status API token. Health and ping indicators are omitted.",
	}, fetchGameDigWidgetData)
}

func fetchGameDigWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	root, err := widgetAdapterRootURL(widget)
	if err != nil {
		return WidgetData{}, errors.New("GameDig server address is invalid")
	}
	serverType := strings.ToLower(strings.TrimSpace(widget.Options["server_type"]))
	if serverType == "" {
		serverType = "source"
	}
	switch serverType {
	case "terraria":
		return fetchGameDigTerrariaWidgetData(ctx, widget, root)
	case "source", "csgo", "tf2", "garrysmod", "cs16", "hl2dm", "l4d", "l4d2":
	default:
		return WidgetData{}, errors.New("GameDig supports Source Engine and Terraria server types only")
	}
	if root.Port() == "" {
		return WidgetData{}, errors.New("GameDig server address must include its UDP port")
	}
	address := net.JoinHostPort(root.Hostname(), root.Port())
	dialer := net.Dialer{Timeout: 5 * time.Second}
	connection, err := dialer.DialContext(ctx, "udp", address)
	if err != nil {
		return WidgetData{}, errors.New("Could not connect to the GameDig server")
	}
	defer connection.Close()
	if err := connection.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return WidgetData{}, errors.New("Could not set a GameDig request deadline")
	}

	request := []byte{0xff, 0xff, 0xff, 0xff, 0x54}
	request = append(request, []byte("Source Engine Query")...)
	request = append(request, 0)
	if err := writeGameDigPacket(connection, request); err != nil {
		return WidgetData{}, errors.New("Could not query the GameDig server")
	}
	packet, err := readGameDigPacket(connection)
	if err != nil {
		return WidgetData{}, errors.New("GameDig server did not return a valid response")
	}
	if len(packet) >= 9 && bytes.Equal(packet[:4], []byte{0xff, 0xff, 0xff, 0xff}) && packet[4] == 0x41 {
		request = append(request, packet[5:9]...)
		if err := writeGameDigPacket(connection, request); err != nil {
			return WidgetData{}, errors.New("Could not query the GameDig server")
		}
		packet, err = readGameDigPacket(connection)
		if err != nil {
			return WidgetData{}, errors.New("GameDig server did not return a valid response")
		}
	}
	info, err := parseGameDigA2SInfo(packet)
	if err != nil {
		return WidgetData{}, err
	}
	return widgetDataFromRoot(info, widget.Fields, nil), nil
}

func fetchGameDigTerrariaWidgetData(ctx context.Context, widget WidgetConfig, root *url.URL) (WidgetData, error) {
	endpoint, err := widgetMiscURL(root, "/v2/server/status")
	if err != nil {
		return WidgetData{}, errors.New("GameDig Terraria endpoint is invalid")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return WidgetData{}, errors.New("GameDig Terraria endpoint is invalid")
	}
	query := parsed.Query()
	query.Set("players", "true")
	if token := strings.TrimSpace(widget.Options["gameToken"]); token != "" {
		query.Set("token", token)
	}
	parsed.RawQuery = query.Encode()
	body, err := widgetMiscRequest(ctx, widget, http.MethodGet, parsed.String(), nil, nil)
	if err != nil {
		return WidgetData{}, err
	}
	var response map[string]any
	if err := decodeWidgetAdapterJSON(body, &response); err != nil {
		return WidgetData{}, errors.New("GameDig Terraria response must be valid JSON")
	}
	if fmt.Sprint(response["status"]) != "200" {
		return WidgetData{}, errors.New("GameDig Terraria server returned an invalid status")
	}
	if _, err := numericFloat(response["playercount"]); err != nil {
		return WidgetData{}, errors.New("GameDig Terraria player count is invalid")
	}
	if _, err := numericFloat(response["maxplayers"]); err != nil {
		return WidgetData{}, errors.New("GameDig Terraria maximum player count is invalid")
	}
	name, _ := response["name"].(string)
	values := map[string]any{
		"name": name, "game": "Terraria", "map": response["map"],
		"players": response["playercount"], "currentPlayers": response["playercount"],
		"maxPlayers": response["maxplayers"], "bots": 0,
	}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func writeGameDigPacket(connection net.Conn, packet []byte) error {
	_, err := connection.Write(packet)
	return err
}

func readGameDigPacket(connection net.Conn) ([]byte, error) {
	packet := make([]byte, 4096)
	n, err := connection.Read(packet)
	if err != nil {
		return nil, err
	}
	return packet[:n], nil
}

func parseGameDigA2SInfo(packet []byte) (map[string]any, error) {
	if len(packet) < 6 || !bytes.Equal(packet[:4], []byte{0xff, 0xff, 0xff, 0xff}) || packet[4] != 0x49 {
		return nil, errors.New("GameDig response is not a Source server information packet")
	}
	reader := bytes.NewReader(packet[6:])
	buffered := bufio.NewReader(reader)
	readString := func() (string, error) {
		value, err := buffered.ReadString(0)
		if err != nil {
			return "", err
		}
		return strings.TrimSuffix(value, "\x00"), nil
	}
	name, err := readString()
	if err != nil {
		return nil, errors.New("GameDig server response is malformed")
	}
	gameMap, err := readString()
	if err != nil {
		return nil, errors.New("GameDig server response is malformed")
	}
	_, err = readString()
	if err != nil {
		return nil, errors.New("GameDig server response is malformed")
	}
	game, err := readString()
	if err != nil {
		return nil, errors.New("GameDig server response is malformed")
	}
	if _, err := buffered.Discard(2); err != nil {
		return nil, errors.New("GameDig server response is malformed")
	}
	players, err := buffered.ReadByte()
	if err != nil {
		return nil, errors.New("GameDig server response is malformed")
	}
	maxPlayers, err := buffered.ReadByte()
	if err != nil {
		return nil, errors.New("GameDig server response is malformed")
	}
	bots, err := buffered.ReadByte()
	if err != nil {
		return nil, errors.New("GameDig server response is malformed")
	}
	values := map[string]any{
		"name": name, "map": gameMap, "game": game,
		"players": int(players), "currentPlayers": int(players),
		"maxPlayers": int(maxPlayers), "bots": int(bots),
	}
	return values, nil
}
