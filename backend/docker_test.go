package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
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

func TestDockerStacksAcceptsMultipleMountedRoots(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	firstFile := filepath.Join(first, "compose.yml")
	secondFile := filepath.Join(second, "compose.yml")
	for _, file := range []string{firstFile, secondFile} {
		if err := os.WriteFile(file, []byte("services: {}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DOCKER_STACKS", strings.Join([]string{first, second}, string(os.PathListSeparator)))
	t.Setenv("SIMPLEMARK_DOCKER_PROJECTS", "")
	config, err := loadDockerDeployment()
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{firstFile, secondFile} {
		target := dockerContainer{Project: "test", WorkingDirectory: filepath.Dir(file), ConfigFiles: file}
		project, ok := config.composeProject(target)
		if !ok || project.Directory != target.WorkingDirectory || !slices.Equal(project.Files, []string{file}) {
			t.Fatalf("did not preserve labeled path %s: %+v, %v", file, project, ok)
		}
	}
	target := dockerContainer{Project: "test", WorkingDirectory: second, ConfigFiles: secondFile + "," + firstFile}
	if _, ok := config.composeProject(target); ok {
		t.Fatal("accepted files split between different allowed roots")
	}
	t.Setenv("DOCKER_STACKS", first+string(os.PathListSeparator)+"relative")
	if _, err := loadDockerDeployment(); err == nil {
		t.Fatal("accepted a relative Compose root")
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

func TestComposeStackRedeployMembers(t *testing.T) {
	target := dockerContainer{
		ID: strings.Repeat("a", 64), Project: "media", Service: "app", Redeploy: true,
		WorkingDirectory: "/stacks/media", ConfigFiles: "/stacks/media/compose.yml",
	}
	replica := target
	replica.ID = strings.Repeat("b", 64)
	database := target
	database.ID, database.Service = strings.Repeat("c", 64), "db"
	oneOff := database
	oneOff.OneOff, oneOff.Redeploy = true, false
	containers := []dockerContainer{replica, database, oneOff, target}
	markDockerStackRedeploys(containers)
	if !containers[0].StackRedeploy {
		t.Fatal("stack with matching sources should be redeployable")
	}
	for _, stack := range []bool{false, true} {
		got, err := composeRedeployMembers(containers, target, stack)
		if err != nil || len(got["app"]) != 2 || got["app"][0] != target.ID ||
			(len(got["db"]) == 1) != stack {
			t.Fatalf("stack=%v, members=%v, error=%v", stack, got, err)
		}
	}
	containers[1].ConfigFiles = "/stacks/other/compose.yml"
	if _, err := composeRedeployMembers(containers, target, true); err == nil {
		t.Fatal("stack redeploy accepted a service from a different source")
	}
}

func TestComposeStackRedeployPreparesEveryImageBeforeRecreating(t *testing.T) {
	directory := t.TempDir()
	file := filepath.Join(directory, "compose.yml")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	target := dockerContainer{ID: strings.Repeat("a", 64), Project: "demo", Service: "web"}
	target.WorkingDirectory, target.ConfigFiles = directory, file
	database := target
	database.ID, database.Service = strings.Repeat("b", 64), "db"
	replica := target
	replica.ID = strings.Repeat("c", 64)
	inventoryPath := filepath.Join(directory, "inventory")
	inventory, err := os.Create(inventoryPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, container := range []dockerContainer{target, replica, database} {
		row := map[string]string{
			"id": container.ID, "name": container.ID, "project": container.Project,
			"service": container.Service, "directory": directory, "files": file,
		}
		if err := json.NewEncoder(inventory).Encode(row); err != nil {
			inventory.Close()
			t.Fatal(err)
		}
	}
	if err := inventory.Close(); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(directory, "commands")
	t.Setenv("SIMPLEMARK_TEST_DOCKER_INVENTORY", inventoryPath)
	t.Setenv("SIMPLEMARK_TEST_DOCKER_LOG", log)
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$SIMPLEMARK_TEST_DOCKER_LOG"
case " $* " in
  *" container ls "*) cat "$SIMPLEMARK_TEST_DOCKER_INVENTORY";;
  *" container inspect "*)
    shift 5
    printf '['
    separator=''
    for id do
      printf '%s{}' "$separator"
      separator=','
    done
    printf ']';;
  *" config --format json "*) printf '%s' '{"services":{"db":{"image":"demo-db"},"web":{"image":"demo-web"}}}';;
  *" image inspect "*) printf 'null';;
  *" pull --policy always -- web "*) [ "$SIMPLEMARK_TEST_DOCKER_FAIL_PULL" != true ];;
  *" pull --policy always -- db "*|*" up -d "*) ;;
  *) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(directory, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	config := dockerDeployment{
		socket: "/unused/docker.sock",
		projects: map[string]dockerProject{
			"demo": {Directory: directory, Files: []string{file}},
		},
	}
	var progress []string
	report := func(message string) { progress = append(progress, message) }
	t.Setenv("SIMPLEMARK_TEST_DOCKER_FAIL_PULL", "true")
	if err := config.redeploy(context.Background(), target, true, report); err == nil || !strings.Contains(err.Error(), "Image preparation failed") {
		t.Fatalf("expected an image preparation failure, got %v", err)
	}
	failed, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(failed), " up -d ") {
		t.Fatal("Compose up ran despite a failed image pull")
	}
	if !strings.Contains(strings.Join(progress, "\n"), "Pulling image for web") || strings.Contains(strings.Join(progress, "\n"), "Recreating") {
		t.Fatalf("unexpected progress after image failure: %v", progress)
	}
	progress = nil
	t.Setenv("SIMPLEMARK_TEST_DOCKER_FAIL_PULL", "false")
	if err := config.redeploy(context.Background(), target, true, report); err != nil {
		t.Fatal(err)
	}
	commands, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	wantProgress := []string{
		"Reading the Compose configuration…",
		"Checking existing containers and mounts…",
		"Pulling image for db…",
		"Pulling image for web…",
		"Checking volumes on the prepared images…",
		"Rechecking the Compose configuration, containers, and mounts…",
		"Recreating containers and starting services…",
	}
	if !slices.Equal(progress, wantProgress) {
		t.Fatalf("progress = %v, want %v", progress, wantProgress)
	}
	const up = "up -d --no-deps --force-recreate --no-build --pull never --scale db=1 --scale web=2 -- db web"
	if !strings.Contains(string(commands), up) {
		t.Fatalf("expected one Compose up with both services and existing scales, got:\n%s", commands)
	}
}

func TestDockerStackActionTargetsExistingServiceContainers(t *testing.T) {
	makeContainer := func(digit, project, state string, oneOff bool) dockerContainer {
		return dockerContainer{ID: strings.Repeat(digit, 64), Project: project, State: state, OneOff: oneOff}
	}
	containers := []dockerContainer{
		makeContainer("a", "demo", "created", false),
		makeContainer("b", "demo", "exited", false),
		makeContainer("c", "demo", "running", false),
		makeContainer("d", "demo", "restarting", false),
		makeContainer("e", "demo", "exited", true),
		makeContainer("f", "other", "running", false),
		makeContainer("1", "demo", "paused", false),
		{ID: "invalid", Project: "demo", State: "running"},
	}
	for _, check := range []struct {
		action string
		want   []string
	}{
		{"start", []string{containers[0].ID, containers[1].ID}},
		{"stop", []string{containers[2].ID, containers[3].ID}},
		{"restart", nil},
	} {
		if got := dockerStackActionTargets(containers, "demo", check.action); !slices.Equal(got, check.want) {
			t.Errorf("%s targets = %v, want %v", check.action, got, check.want)
		}
	}
}

func TestMonitoringInputs(t *testing.T) {
	for _, input := range []Settings{
		{"docker_log_keywords": `[{"text":"hello","color":"red"}]`},
		{"docker_log_keywords": `[{"text":" ","color":"#abc123"}]`},
		{"docker_high_usage": "yes"}, {"widget_health": "yes"},
	} {
		if validateDockerSettings(input) == nil {
			t.Fatalf("allowed invalid settings %v", input)
		}
	}
	if err := validateDockerSettings(Settings{"widget_health": "true", "docker_stack_totals": "false", "docker_log_keywords": `[{"text":"a+b","color":"#abc123"}]`}); err != nil {
		t.Fatal(err)
	}
	for raw, want := range map[string]float64{"1.5GiB": 1.5 * (1 << 30), "128 MiB": 128 << 20, "0B": 0} {
		if got := dockerBytes(raw); got == nil || *got != want {
			t.Errorf("bad size %q", raw)
		}
	}
	if dockerBytes("--") != nil || dockerPercent("NaN%") != nil || dockerPercent("--") != nil {
		t.Fatal("invalid samples must be missing")
	}
	if n := dockerPercent("105.22%"); n == nil || *n != 105.22 {
		t.Fatal("multicore percentage lost")
	}
}

func TestReportedWidgetHealth(t *testing.T) {
	for raw, want := range map[string]string{`{"health":"healthy"}`: "Healthy", `{"healthy":false}`: "Unhealthy", `{"status":"running"}`: "Running", `{"status":"ok"}`: "", `{"status":"secret"}`: "", `{"items":[{"healthy":false}]}`: ""} {
		var root any
		if err := json.Unmarshal([]byte(raw), &root); err != nil {
			t.Fatal(err)
		}
		if got := widgetDataFromRoot(root, nil, nil).Health; got != want {
			t.Errorf("%s got %q want %q", raw, got, want)
		}
	}
}

func TestDockerStatsIncludeHostCapacity(t *testing.T) {
	dir := t.TempDir()
	id := strings.Repeat("a", 64)
	script := `#!/bin/sh
case "$3" in
info) echo 16 ;;
stats) echo '{"ID":"` + id + `","CPUPerc":"240.00%","MemUsage":"1GiB / 8GiB","MemPerc":"12.5%"}' ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	config := dockerDeployment{socket: filepath.Join(dir, "docker.sock")}
	containers := []dockerContainer{{ID: id, State: "running"}}
	config.stats(context.Background(), containers)
	sample := containers[0]
	if sample.HostCPUs != 16 || sample.CPUPercent == nil || *sample.CPUPercent != 240 {
		t.Fatalf("unexpected sample %+v", sample)
	}
}
