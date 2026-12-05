package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"reflect"
	"testing"
)

func TestAPCUPSWidgetAdapterReadsIdentityWithoutMonitoringMetrics(t *testing.T) {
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
		command, err := bufio.NewReader(connection).ReadString('\n')
		if err != nil {
			serverErr <- err
			return
		}
		if command != "status\n" {
			serverErr <- fmt.Errorf("unexpected APC UPS command %q", command)
			return
		}
		_, err = fmt.Fprint(connection, "UPSNAME  : back-ups\nMODEL    : Smart-UPS\nSTATUS   : ONLINE\nLOADPCT  : 18.0 Percent\nEND APC  : status\n")
		serverErr <- err
	}()

	data, err := fetchAPCUPSWidgetData(context.Background(), WidgetConfig{
		Name: "APC UPS", Fields: widgetDefinitionByType["apcups"].DefaultFields,
		Options: map[string]string{"endpoint": "tcp://" + listener.Addr().String()},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
	want := []WidgetValue{
		{Label: "UPS name", Value: "back-ups"},
		{Label: "Model", Value: "Smart-UPS"},
	}
	if !reflect.DeepEqual(data.Fields, want) {
		t.Fatalf("unexpected APC UPS fields: %#v", data.Fields)
	}
}
