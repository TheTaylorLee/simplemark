package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDockerRoutesUseAppSessionAndDeploymentOptIn(t *testing.T) {
	setupAuthTestStore(t)
	t.Setenv("SIMPLEMARK_DOCKER_SOCKET", filepath.Join(t.TempDir(), "docker.sock"))
	t.Setenv("SIMPLEMARK_DOCKER_PROJECTS", "")
	handler := authenticationMiddleware(http.HandlerFunc(dockerHandler))
	request := func(method, path string, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://example.com/api/docker/"+path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	if response := request("GET", "containers", nil, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("Docker before setup: %d", response.Code)
	}
	setupCredentials(t, "admin", "test-password")
	login := httptest.NewRequest("POST", "http://example.com/login", strings.NewReader("username=admin&password=test-password"))
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	loginHandler(response, login)
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("login returned %d cookies", len(cookies))
	}
	cookie := cookies[0]
	if response := request("GET", "containers", nil, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("Docker without session: %d", response.Code)
	}
	if response := request("GET", "containers", cookie, ""); response.Code != http.StatusNotFound {
		t.Fatalf("Docker disabled by default: %d", response.Code)
	}
	if response := request("GET", "configuration", cookie, ""); response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"socketConfigured":false`) {
		t.Fatalf("Docker configuration: %d %s", response.Code, response.Body.String())
	}
	if err := appStore.Update(func(state *AppState) error {
		state.Settings["docker_enabled"] = "true"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if response := request("GET", "containers", cookie, ""); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("Docker enabled without socket: %d", response.Code)
	}
	if response := request("POST", "containers/"+strings.Repeat("a", 64)+"/stop", cookie, "https://cross-origin.example"); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin action: %d", response.Code)
	}
}

func TestDockerLogHistorySettingsAndOutput(t *testing.T) {
	if got := dockerLogLines(Settings{}); got != 1000 {
		t.Fatalf("default log lines = %d", got)
	}
	input := Settings{"docker_log_lines": "0500"}
	if err := validateDockerSettings(input); err != nil || input["docker_log_lines"] != "500" || dockerLogLines(input) != 500 {
		t.Fatalf("invalid normalized setting: %v, %v", input, err)
	}
	for _, invalid := range []string{"0", "10001", "all"} {
		settings := Settings{"docker_log_lines": invalid}
		if validateDockerSettings(settings) == nil || dockerLogLines(settings) != 1000 {
			t.Fatalf("invalid log setting accepted: %s", invalid)
		}
	}

	output := &dockerLogOutput{limit: 8}
	for _, chunk := range []string{"abc", "def", "ghijklmnop"} {
		n, err := output.Write([]byte(chunk))
		if err != nil || n != len(chunk) {
			t.Fatalf("short log write: %d, %v", n, err)
		}
	}
	if !output.truncated || output.buf.String() != "ijklmnop" {
		t.Fatalf("expected the newest bytes, got %q", output.buf.String())
	}
}

func TestDockerStacksRootResolvesComposeLabels(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "nested", "media")
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	files := []string{filepath.Join(directory, "compose.yml"), filepath.Join(directory, "override.yml")}
	for _, file := range files {
		if err := os.WriteFile(file, []byte("services: {}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DOCKER_STACKS", root)
	t.Setenv("SIMPLEMARK_DOCKER_PROJECTS", "")
	config, err := loadDockerDeployment()
	if err != nil {
		t.Fatal(err)
	}
	target := dockerContainer{Project: "project-name", WorkingDirectory: directory, ConfigFiles: strings.Join(files, ",")}
	project, ok := config.composeProject(target)
	if !ok || project.Directory != directory || strings.Join(project.Files, ",") != target.ConfigFiles {
		t.Fatalf("labeled files were not resolved in order: %+v, %v", project, ok)
	}
	outside := filepath.Join(t.TempDir(), "compose.yml")
	if err := os.WriteFile(outside, []byte("services: {}"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(directory, "link.yml")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outside, link, filepath.Join(directory, "missing.yml")} {
		target.ConfigFiles = path
		if _, ok := config.composeProject(target); ok {
			t.Errorf("accepted Compose source outside the root or unavailable: %s", path)
		}
	}
}

func TestComposeMountPreflight(t *testing.T) {
	var model composeModel
	var container dockerInspection
	if err := json.Unmarshal([]byte(`{
		"services":{"app":{"volumes":[
			{"type":"bind","source":"/data","target":"/bind"},
			{"type":"volume","source":"storage","target":"/named"},
			{"type":"volume","target":"/anonymous"}
		]}},
		"volumes":{"storage":{"name":"project_storage"}}
	}`), &model); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"Mounts":[
		{"Type":"bind","Source":"/data","Destination":"/bind","RW":true},
		{"Type":"volume","Name":"project_storage","Destination":"/named","RW":true},
		{"Type":"volume","Name":"`+strings.Repeat("a", 64)+`","Destination":"/anonymous","RW":true}
	]}`), &container); err != nil {
		t.Fatal(err)
	}
	service := model.Services["app"]
	if !composeMountsPreserved(model, service, container, nil) {
		t.Fatal("matching mounts were rejected")
	}
	service.Volumes[0].Source = "/elsewhere"
	if composeMountsPreserved(model, service, container, nil) {
		t.Fatal("changed host directory was accepted")
	}
	service.Volumes[0].Source = "/data"
	container.Mounts[1].Name = "unexpected-volume"
	if composeMountsPreserved(model, service, container, nil) {
		t.Fatal("changed named volume was accepted")
	}
}
