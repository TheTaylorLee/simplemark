package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"reflect"
	"testing"
	"time"
)

func TestGameDigWidgetAdapterQueriesSourceServer(t *testing.T) {
	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if err := server.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	serverResult := make(chan error, 1)
	go func() {
		buffer := make([]byte, 256)
		n, client, err := server.ReadFrom(buffer)
		if err != nil {
			serverResult <- err
			return
		}
		if n < 6 || string(buffer[5:n]) != "Source Engine Query\x00" {
			serverResult <- fmt.Errorf("unexpected initial query packet %v", buffer[:n])
			return
		}
		challenge := []byte{0xff, 0xff, 0xff, 0xff, 0x41, 1, 2, 3, 4}
		if _, err := server.WriteTo(challenge, client); err != nil {
			serverResult <- err
			return
		}
		n, client, err = server.ReadFrom(buffer)
		if err != nil {
			serverResult <- err
			return
		}
		if n < 10 || string(buffer[n-4:n]) != string(challenge[5:]) {
			serverResult <- fmt.Errorf("challenge was not repeated in query packet %v", buffer[:n])
			return
		}
		packet := []byte{0xff, 0xff, 0xff, 0xff, 0x49, 0x11}
		packet = append(packet, []byte("Example Server\x00de_dust2\x00cstrike\x00Counter-Strike\x00")...)
		var appID [2]byte
		binary.LittleEndian.PutUint16(appID[:], 10)
		packet = append(packet, appID[:]...)
		packet = append(packet, 8, 24, 2)
		if _, err := server.WriteTo(packet, client); err != nil {
			serverResult <- err
			return
		}
		serverResult <- nil
	}()

	endpoint := "http://" + server.LocalAddr().String()
	data, err := fetchGameDigWidgetData(context.Background(), WidgetConfig{
		Name:   "GameDig",
		Fields: widgetDefinitionByType["gamedig"].DefaultFields,
		Options: map[string]string{
			"endpoint": endpoint,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-serverResult; err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "Game", Value: "Counter-Strike"},
		{Label: "Map", Value: "de_dust2"},
		{Label: "Players", Value: "8"},
		{Label: "Maximum players", Value: "24"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected GameDig fields: %#v", data.Fields)
	}
}

func TestGameDigRejectsNonInfoPackets(t *testing.T) {
	if _, err := parseGameDigA2SInfo([]byte("invalid")); err == nil {
		t.Fatal("expected invalid Source packet to be rejected")
	}
}
