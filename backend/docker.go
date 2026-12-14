package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type dockerProject struct {
	Directory string   `json:"directory"`
	Files     []string `json:"files"`
}

const defaultDockerLogLines = 1000
const maxDockerLogLines = 10000

func validateDockerSettings(input Settings) error {
	if value, ok := input["docker_enabled"]; ok && value != "true" && value != "false" {
		return errors.New("Invalid Docker enabled setting")
	}
	if value, ok := input["docker_log_lines"]; ok {
		lines, err := strconv.Atoi(value)
		if err != nil || lines < 1 || lines > maxDockerLogLines {
			return fmt.Errorf("Docker log lines must be between 1 and %d", maxDockerLogLines)
		}
		input["docker_log_lines"] = strconv.Itoa(lines)
	}
	return nil
}

func dockerLogLines(settings Settings) int {
	lines, err := strconv.Atoi(settings["docker_log_lines"])
	if err != nil || lines < 1 || lines > maxDockerLogLines {
		return defaultDockerLogLines
	}
	return lines
}

type dockerDeployment struct {
	socket      string
	projects    map[string]dockerProject
	projectRoot string
}

var dockerNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
var dockerIDPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func loadDockerDeployment() (dockerDeployment, error) {
	config := dockerDeployment{
		socket: env("SIMPLEMARK_DOCKER_SOCKET", "/var/run/docker.sock"),
	}
	if !filepath.IsAbs(config.socket) {
		return config, errors.New("Configure an absolute Docker socket path")
	}
	config.projectRoot = strings.TrimSpace(os.Getenv("DOCKER_STACKS"))
	raw := strings.TrimSpace(os.Getenv("SIMPLEMARK_DOCKER_PROJECTS"))
	if config.projectRoot == "" && filepath.IsAbs(raw) {
		config.projectRoot, raw = raw, ""
	}
	if config.projectRoot != "" {
		if !filepath.IsAbs(config.projectRoot) {
			return config, errors.New("DOCKER_STACKS requires an absolute host directory")
		}
		config.projectRoot = filepath.Clean(config.projectRoot)
	}
	if raw != "" && !filepath.IsAbs(raw) {
		if err := json.Unmarshal([]byte(raw), &config.projects); err != nil {
			return config, errors.New("Invalid Docker project configuration")
		}
		for name, project := range config.projects {
			if !dockerNamePattern.MatchString(name) || !filepath.IsAbs(project.Directory) || len(project.Files) == 0 {
				return config, errors.New("Invalid Docker project name, directory, or file list")
			}
			for _, file := range project.Files {
				if !filepath.IsAbs(file) {
					return config, errors.New("Docker Compose files require absolute paths")
				}
			}
		}
	}
	return config, nil
}

func (config dockerDeployment) hasSocket() bool {
	info, err := os.Stat(config.socket)
	return err == nil && info.Mode()&os.ModeSocket != 0
}

type limitedDockerOutput struct {
	bytes.Buffer
	limit    int
	overflow bool
}

func (output *limitedDockerOutput) Write(data []byte) (int, error) {
	remaining := output.limit - output.Len()
	if len(data) > remaining {
		output.overflow = true
		data = data[:remaining]
	}
	// Let os/exec close the pipe when the output limit is reached.
	return output.Buffer.Write(data)
}

func (config dockerDeployment) command(ctx context.Context, directory string, args ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, "docker", append([]string{"--host", "unix://" + config.socket}, args...)...)
	command.Dir = directory
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "COMPOSE_") || key == "DOCKER_CONTEXT" || key == "DOCKER_TLS_VERIFY" || key == "DOCKER_HOST" {
			continue
		}
		command.Env = append(command.Env, entry)
	}
	command.Env = append(command.Env, "COMPOSE_REMOVE_ORPHANS=false")
	command.WaitDelay = 2 * time.Second
	return command
}

func (config dockerDeployment) run(ctx context.Context, directory string, args ...string) ([]byte, []byte, error) {
	command := config.command(ctx, directory, args...)
	stdout := &limitedDockerOutput{limit: 2 << 20}
	stderr := &limitedDockerOutput{limit: 256 << 10}
	command.Stdout, command.Stderr = stdout, stderr
	err := command.Run()
	if stdout.overflow || stderr.overflow {
		err = io.ErrShortBuffer
	}
	return stdout.Bytes(), stderr.Bytes(), err
}

type dockerLogOutput struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (output *dockerLogOutput) Write(data []byte) (int, error) {
	length := len(data)
	if overflow := output.buf.Len() + length - output.limit; overflow > 0 {
		output.truncated = true
		discard := min(overflow, output.buf.Len())
		output.buf.Next(discard)
		data = data[overflow-discard:]
	}
	_, err := output.buf.Write(data)
	return length, err
}

func (config dockerDeployment) logs(ctx context.Context, id string, lines int) (string, error) {
	command := config.command(ctx, "", "logs", "--tail", strconv.Itoa(lines), "--timestamps", "--", id)
	output := &dockerLogOutput{limit: 8 << 20}
	command.Stdout, command.Stderr = output, output
	if err := command.Run(); err != nil {
		return "", err
	}
	if output.truncated {
		if end := bytes.IndexByte(output.buf.Bytes(), '\n'); end >= 0 && end+1 < output.buf.Len() {
			output.buf.Next(end + 1)
		}
		return "[Earlier log output truncated]\n" + output.buf.String(), nil
	}
	return output.buf.String(), nil
}

type dockerContainer struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Image            string `json:"image"`
	State            string `json:"state"`
	Status           string `json:"status"`
	Project          string `json:"project,omitempty"`
	Service          string `json:"service,omitempty"`
	CPU              string `json:"cpu,omitempty"`
	Memory           string `json:"memory,omitempty"`
	Redeploy         bool   `json:"redeploy"`
	WorkingDirectory string `json:"-"`
	ConfigFiles      string `json:"-"`
	OneOff           bool   `json:"-"`
}

func (config dockerDeployment) containers(ctx context.Context) ([]dockerContainer, error) {
	raw, _, err := config.run(ctx, "", "container", "ls", "-a", "--no-trunc", "--format",
		`{"id":{{json .ID}},"name":{{json .Names}},"image":{{json .Image}},"state":{{json .State}},"status":{{json .Status}},"project":{{json (.Label "com.docker.compose.project")}},"service":{{json (.Label "com.docker.compose.service")}},"oneOff":{{json (.Label "com.docker.compose.oneoff")}},"directory":{{json (.Label "com.docker.compose.project.working_dir")}},"files":{{json (.Label "com.docker.compose.project.config_files")}}}`)
	if err != nil {
		return nil, err
	}
	containers := make([]dockerContainer, 0)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	for {
		var row struct {
			dockerContainer
			Directory   string
			Files       string
			OneOffLabel string `json:"oneOff"`
		}
		if err := decoder.Decode(&row); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		container := row.dockerContainer
		container.WorkingDirectory, container.ConfigFiles = row.Directory, row.Files
		container.OneOff = strings.EqualFold(row.OneOffLabel, "true")
		if !container.OneOff && dockerNamePattern.MatchString(container.Service) {
			_, container.Redeploy = config.composeProject(container)
		}
		containers = append(containers, container)
	}
	sort.Slice(containers, func(i, j int) bool { return containers[i].Name < containers[j].Name })
	return containers, nil
}

func (config dockerDeployment) stats(ctx context.Context, containers []dockerContainer) {
	var ids []string
	for _, container := range containers {
		if container.State == "running" && dockerIDPattern.MatchString(container.ID) {
			ids = append(ids, container.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	raw, _, err := config.run(ctx, "", append([]string{"stats", "--no-stream", "--no-trunc", "--format", "{{json .}}", "--"}, ids...)...)
	if err != nil {
		return
	}
	type sample struct{ ID, CPUPerc, MemUsage string }
	samples := make(map[string]sample)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	for {
		var stat sample
		if decoder.Decode(&stat) != nil {
			break
		}
		samples[stat.ID] = stat
	}
	for index := range containers {
		stat := samples[containers[index].ID]
		containers[index].CPU, containers[index].Memory = stat.CPUPerc, stat.MemUsage
	}
}

type dockerJob struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Error string `json:"error,omitempty"`
}

var dockerOperations = struct {
	sync.Mutex
	active   map[string]bool
	jobs     map[string]dockerJob
	order    []string
	sequence uint64
}{active: make(map[string]bool), jobs: make(map[string]dockerJob)}

func dockerTargetKey(container dockerContainer) string {
	if container.Project != "" {
		return "project:" + container.Project
	}
	return "container:" + container.ID
}

func runDockerAction(config dockerDeployment, target dockerContainer, action string) (dockerJob, bool) {
	dockerOperations.Lock()
	defer dockerOperations.Unlock()
	key := dockerTargetKey(target)
	if dockerOperations.active[key] || len(dockerOperations.active) >= 8 {
		return dockerJob{}, false
	}
	dockerOperations.active[key] = true
	dockerOperations.sequence++
	job := dockerJob{ID: strconv.FormatUint(dockerOperations.sequence, 10), State: "running"}
	dockerOperations.jobs[job.ID] = job
	go func() {
		timeout := time.Minute
		if action == "redeploy" {
			timeout = 15 * time.Minute
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		job.State = "completed"
		var err error
		if action == "redeploy" {
			err = config.redeploy(ctx, target)
		} else if _, _, commandErr := config.run(ctx, "", "container", action, "--", target.ID); commandErr != nil {
			err = errors.New("Docker could not " + action + " the container. Refresh its state and try again.")
		}
		if err != nil {
			job.State, job.Error = "failed", err.Error()
		}
		dockerOperations.Lock()
		defer dockerOperations.Unlock()
		delete(dockerOperations.active, key)
		dockerOperations.jobs[job.ID] = job
		dockerOperations.order = append(dockerOperations.order, job.ID)
		if len(dockerOperations.order) > 100 {
			delete(dockerOperations.jobs, dockerOperations.order[0])
			dockerOperations.order = dockerOperations.order[1:]
		}
	}()
	return dockerOperations.jobs[job.ID], true
}

func dockerHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	settings := appStore.Snapshot().Settings
	config, err := loadDockerDeployment()
	path := strings.TrimPrefix(r.URL.Path, "/api/docker/")
	if path == "configuration" && r.Method == http.MethodGet {
		message := ""
		if err != nil {
			message = err.Error()
		}
		jsonOut(w, http.StatusOK, map[string]any{"socketConfigured": config.hasSocket(), "error": message})
		return
	}
	if settings["docker_enabled"] != "true" {
		http.Error(w, "Docker management is disabled", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if !config.hasSocket() {
		http.Error(w, "Docker socket is not mounted", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	parts := strings.Split(path, "/")
	switch {
	case r.Method == http.MethodGet && path == "containers":
		containers, err := config.containers(ctx)
		if err != nil {
			http.Error(w, "Local Docker Engine is unavailable", http.StatusServiceUnavailable)
			return
		}
		config.stats(ctx, containers)
		jsonOut(w, http.StatusOK, containers)
	case r.Method == http.MethodGet && len(parts) == 2 && parts[0] == "jobs":
		dockerOperations.Lock()
		job, ok := dockerOperations.jobs[parts[1]]
		dockerOperations.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		jsonOut(w, http.StatusOK, job)
	case len(parts) == 3 && parts[0] == "containers" && dockerIDPattern.MatchString(parts[1]):
		config.containerRequest(ctx, w, r, parts[1], parts[2], dockerLogLines(settings))
	default:
		http.NotFound(w, r)
	}
}

func (config dockerDeployment) containerRequest(ctx context.Context, w http.ResponseWriter, r *http.Request, id, action string, logLines int) {
	containers, err := config.containers(ctx)
	if err != nil {
		http.Error(w, "Local Docker Engine is unavailable", http.StatusServiceUnavailable)
		return
	}
	for _, target := range containers {
		if target.ID != id {
			continue
		}
		if action == "logs" && r.Method == http.MethodGet {
			logs, err := config.logs(ctx, id, logLines)
			if err != nil {
				http.Error(w, "Recent logs are unavailable for this container", http.StatusBadGateway)
				return
			}
			jsonOut(w, http.StatusOK, map[string]string{"logs": logs})
			return
		}
		if r.Method != http.MethodPost || (action != "start" && action != "stop" && action != "restart" && action != "redeploy") {
			break
		}
		if action == "redeploy" && !target.Redeploy {
			http.Error(w, "This operation is unavailable for the selected container", http.StatusConflict)
			return
		}
		job, ok := runDockerAction(config, target, action)
		if !ok {
			http.Error(w, "A Docker operation is already running or the operation limit was reached", http.StatusConflict)
			return
		}
		jsonOut(w, http.StatusAccepted, job)
		return
	}
	http.NotFound(w, r)
}
