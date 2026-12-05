package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"time"
)

func init() {
	registerWidgetAdapter(WidgetDefinition{
		Type:     "minecraft",
		Name:     "Minecraft",
		Category: "Gaming",
		Options: []WidgetOption{
			{Name: "endpoint", Label: "Minecraft server URL", Type: "url", Required: true},
		},
		DefaultFields: []WidgetField{
			{Label: "Players", Path: "players"},
			{Label: "Version", Path: "version"},
		},
		FieldHelp: "Shows Java Edition player count and version. Server availability monitoring is omitted.",
	}, fetchMinecraftWidgetData)
}

func fetchMinecraftWidgetData(ctx context.Context, widget WidgetConfig) (WidgetData, error) {
	endpoint, err := url.Parse(widget.Options["endpoint"])
	if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "tcp" && endpoint.Scheme != "udp") {
		return WidgetData{}, errors.New("Minecraft endpoint must be a tcp:// or udp:// URL")
	}
	port := endpoint.Port()
	if port == "" {
		port = "25565"
	}
	portNumber, err := strconv.ParseUint(port, 10, 16)
	if err != nil || portNumber == 0 {
		return WidgetData{}, errors.New("Minecraft server port is invalid")
	}
	players, version, err := queryMinecraftStatus(ctx, endpoint.Hostname(), uint16(portNumber))
	if err != nil {
		players, version = "—", "—"
	}
	values := map[string]any{"players": players, "version": version}
	return widgetDataFromRoot(values, widget.Fields, nil), nil
}

func queryMinecraftStatus(ctx context.Context, host string, port uint16) (string, string, error) {
	if len(host) > 255 {
		return "", "", errors.New("Minecraft hostname is too long")
	}
	address := net.JoinHostPort(host, strconv.Itoa(int(port)))
	connection, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return "", "", err
	}
	defer connection.Close()
	if err := connection.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		return "", "", err
	}
	handshake := []byte{0}
	handshake = appendMinecraftVarInt(handshake, 47)
	handshake = appendMinecraftString(handshake, host)
	handshake = append(handshake, byte(port>>8), byte(port))
	handshake = appendMinecraftVarInt(handshake, 1)
	packet := appendMinecraftVarInt(nil, len(handshake))
	packet = append(packet, handshake...)
	if _, err := connection.Write(packet); err != nil {
		return "", "", err
	}
	if _, err := connection.Write([]byte{1, 0}); err != nil {
		return "", "", err
	}
	packetLength, err := readMinecraftVarInt(connection)
	if err != nil || packetLength <= 0 || packetLength > maxWidgetResponseBytes {
		return "", "", errors.New("Minecraft status packet length is invalid")
	}
	response := make([]byte, packetLength)
	if _, err := io.ReadFull(connection, response); err != nil {
		return "", "", errors.New("Could not read Minecraft status response")
	}
	packetID, consumed := decodeMinecraftVarInt(response)
	if packetID != 0 || consumed < 0 || consumed >= len(response) {
		return "", "", errors.New("Minecraft status packet is invalid")
	}
	jsonLength, lengthBytes := decodeMinecraftVarInt(response[consumed:])
	jsonStart := consumed + lengthBytes
	if jsonLength < 0 || lengthBytes < 0 || jsonStart+jsonLength != len(response) {
		return "", "", errors.New("Minecraft status JSON length is invalid")
	}
	var status struct {
		Version struct {
			Name string `json:"name"`
		} `json:"version"`
		Players struct {
			Online int `json:"online"`
			Max    int `json:"max"`
		} `json:"players"`
	}
	if err := json.Unmarshal(response[jsonStart:], &status); err != nil || status.Version.Name == "" {
		return "", "", errors.New("Minecraft status response must contain version data")
	}
	return fmt.Sprintf("%d / %d", status.Players.Online, status.Players.Max), status.Version.Name, nil
}

func appendMinecraftVarInt(buffer []byte, value int) []byte {
	for value&^0x7f != 0 {
		buffer = append(buffer, byte(value&0x7f)|0x80)
		value >>= 7
	}
	return append(buffer, byte(value))
}

func appendMinecraftString(buffer []byte, value string) []byte {
	buffer = appendMinecraftVarInt(buffer, len(value))
	return append(buffer, value...)
}

func readMinecraftVarInt(reader io.Reader) (int, error) {
	value, consumed := 0, 0
	for {
		var current [1]byte
		if _, err := io.ReadFull(reader, current[:]); err != nil {
			return 0, err
		}
		value |= int(current[0]&0x7f) << (7 * consumed)
		consumed++
		if consumed > 5 {
			return 0, errors.New("Minecraft VarInt is too long")
		}
		if current[0]&0x80 == 0 {
			return value, nil
		}
	}
}

func decodeMinecraftVarInt(buffer []byte) (int, int) {
	value, consumed := 0, 0
	for _, current := range buffer {
		value |= int(current&0x7f) << (7 * consumed)
		consumed++
		if consumed > 5 {
			return 0, -1
		}
		if current&0x80 == 0 {
			return value, consumed
		}
	}
	return 0, -1
}
