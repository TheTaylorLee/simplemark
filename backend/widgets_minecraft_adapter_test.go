package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"reflect"
	"strconv"
	"testing"
)

func TestMinecraftWidgetAdapterReadsPlayerAndVersionData(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serverErr := make(chan error, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			serverErr <- err
			return
		}
		defer connection.Close()
		handshakeLength, err := readMinecraftVarInt(connection)
		if err != nil {
			serverErr <- err
			return
		}
		handshake := make([]byte, handshakeLength)
		if _, err := io.ReadFull(connection, handshake); err != nil {
			serverErr <- err
			return
		}
		statusLength, err := readMinecraftVarInt(connection)
		if err != nil {
			serverErr <- err
			return
		}
		statusRequest := make([]byte, statusLength)
		if _, err := io.ReadFull(connection, statusRequest); err != nil {
			serverErr <- err
			return
		}
		if len(handshake) == 0 || handshake[0] != 0 || len(statusRequest) != 1 || statusRequest[0] != 0 {
			serverErr <- io.ErrUnexpectedEOF
			return
		}
		statusBody, err := json.Marshal(map[string]any{
			"version": map[string]string{"name": "1.21.1"},
			"players": map[string]int{"online": 3, "max": 20},
		})
		if err != nil {
			serverErr <- err
			return
		}
		responsePayload := appendMinecraftString([]byte{0}, string(statusBody))
		responsePacket := appendMinecraftVarInt(nil, len(responsePayload))
		responsePacket = append(responsePacket, responsePayload...)
		_, err = connection.Write(responsePacket)
		serverErr <- err
	}()

	port := listener.Addr().(*net.TCPAddr).Port
	data, err := fetchMinecraftWidgetData(context.Background(), WidgetConfig{
		Name: "Minecraft", Fields: widgetDefinitionByType["minecraft"].DefaultFields,
		Options: map[string]string{"endpoint": "tcp://127.0.0.1:" + strconv.Itoa(port)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Players", Value: "3 / 20"},
		{Label: "Version", Value: "1.21.1"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected Minecraft fields: %#v", data.Fields)
	}
}
