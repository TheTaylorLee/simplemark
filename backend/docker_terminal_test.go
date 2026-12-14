package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestDockerTerminalSession(t *testing.T) {
	setupAuthTestStore(t)
	setupCredentials(t, "admin", "test-password")
	directory := t.TempDir()
	socketPath := filepath.Join(directory, "docker.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	t.Setenv("SIMPLEMARK_DOCKER_SOCKET", socketPath)
	t.Setenv("SIMPLEMARK_DOCKER_PROJECTS", "")
	t.Setenv("DOCKER_STACKS", "")
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	id := strings.Repeat("a", 64)
	script := "#!/bin/sh\n" +
		"[ \"$3 $4 $5 $6 $7 $8\" = 'exec -i -- " + id + " /usr/bin/fish -i' ] || exit 1\n" +
		"exec cat\n"
	if err := os.WriteFile(filepath.Join(directory, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["docker_enabled"] = "true"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRecorder()
	if err := authSessions.create(login, httptest.NewRequest(http.MethodPost, "http://localhost/login", nil)); err != nil {
		t.Fatal(err)
	}
	cookie := login.Result().Cookies()[0]
	server := httptest.NewServer(withDockerTerminal(http.NotFoundHandler()))
	defer server.Close()
	path := "/api/docker/containers/" + id + "/terminal"
	for _, check := range []struct {
		origin, query string
		authenticate  bool
		status        int
	}{
		{server.URL, "?shell=sh", false, http.StatusUnauthorized},
		{"https://other.example", "?shell=sh", true, http.StatusForbidden},
		{server.URL, "?shell=sh+-c", true, http.StatusBadRequest},
	} {
		request, err := http.NewRequest(http.MethodGet, server.URL+path+check.query, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", check.origin)
		if check.authenticate {
			request.AddCookie(cookie)
		}
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != check.status {
			t.Fatalf("terminal status = %d, want %d", response.StatusCode, check.status)
		}
	}

	config, err := websocket.NewConfig("ws"+strings.TrimPrefix(server.URL, "http")+path+"?shell=/usr/bin/fish", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	config.Header.Set("Cookie", cookie.Name+"="+cookie.Value)
	conn, err := websocket.DialConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"first line\n", "second line\n"} {
		var output []byte
		if err := websocket.Message.Send(conn, line); err != nil {
			t.Fatal(err)
		}
		if err := websocket.Message.Receive(conn, &output); err != nil || string(output) != line {
			t.Fatalf("terminal output = %q, error = %v", output, err)
		}
	}
}
