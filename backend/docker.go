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
	"slices"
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

var monitoringFlags = []string{
	"widget_health", "widget_unhealthy_only",
	"docker_stack_totals", "docker_running_count", "docker_high_usage", "docker_grand_totals",
	"docker_log_highlight", "docker_log_whole", "docker_log_ansi", "docker_log_json",
}

type logKeyword struct {
	Text  string `json:"text"`
	Color string `json:"color"`
}

func validateDockerSettings(input Settings) error {
	for _, key := range monitoringFlags {
		if v, ok := input[key]; ok && v != "true" && v != "false" {
			return fmt.Errorf("Invalid %s setting", key)
		}
	}
	if raw, ok := input["docker_log_keywords"]; ok {
		var rules []logKeyword
		if json.Unmarshal([]byte(raw), &rules) != nil || rules == nil || len(rules) > 32 {
			return errors.New("Provide up to 32 log keywords")
		}
		color := regexp.MustCompile("^#[0-9a-fA-F]{6}$")
		for _, rule := range rules {
			if strings.TrimSpace(rule.Text) == "" || len(rule.Text) > 256 || !color.MatchString(rule.Color) {
				return errors.New("Invalid log keyword or color")
			}
		}
	}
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
	socket       string
	projects     map[string]dockerProject
	projectRoots []string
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
	roots := strings.TrimSpace(os.Getenv("DOCKER_STACKS"))
	raw := strings.TrimSpace(os.Getenv("SIMPLEMARK_DOCKER_PROJECTS"))
	config.projectRoots = filepath.SplitList(roots)
	if roots == "" && filepath.IsAbs(raw) {
		config.projectRoots, raw = []string{raw}, ""
	}
	for index, root := range config.projectRoots {
		if !filepath.IsAbs(root) {
			return config, errors.New("DOCKER_STACKS requires absolute directory paths")
		}
		config.projectRoots[index] = filepath.Clean(root)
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
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Image            string   `json:"image"`
	State            string   `json:"state"`
	Status           string   `json:"status"`
	Project          string   `json:"project,omitempty"`
	Service          string   `json:"service,omitempty"`
	HostCPUs         int      `json:"hostCPUs,omitempty"`
	CPUPercent       *float64 `json:"cpuPercent,omitempty"`
	MemoryBytes      *float64 `json:"memoryBytes,omitempty"`
	MemoryPercent    *float64 `json:"memoryPercent,omitempty"`
	CPU              string   `json:"cpu,omitempty"`
	Memory           string   `json:"memory,omitempty"`
	StackRedeploy    bool     `json:"stackRedeploy,omitempty"`
	Redeploy         bool     `json:"redeploy"`
	WorkingDirectory string   `json:"-"`
	ConfigFiles      string   `json:"-"`
	OneOff           bool     `json:"oneOff,omitempty"`
}

func (config dockerDeployment) containers(ctx context.Context) ([]dockerContainer, error) {
	raw, _, err := config.run(ctx, "", "container", "ls", "-a", "--no-trunc", "--format",
		`{"id":{{json .ID}},"name":{{json .Names}},"image":{{json .Image}},"state":{{json .State}},"status":{{json .Status}},"project":{{json (.Label "com.docker.compose.project")}},"service":{{json (.Label "com.docker.compose.service")}},"oneOffLabel":{{json (.Label "com.docker.compose.oneoff")}},"directory":{{json (.Label "com.docker.compose.project.working_dir")}},"files":{{json (.Label "com.docker.compose.project.config_files")}}}`)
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
			OneOffLabel string `json:"oneOffLabel"`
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

func markDockerStackRedeploys(containers []dockerContainer) {
	projects := make(map[string][]int)
	for index, container := range containers {
		if container.Project != "" && !container.OneOff {
			projects[container.Project] = append(projects[container.Project], index)
		}
	}
	for _, indices := range projects {
		target := containers[indices[0]]
		members := make([]dockerContainer, 0, len(indices))
		for _, index := range indices {
			members = append(members, containers[index])
		}
		if _, err := composeRedeployMembers(members, target, true); err == nil {
			containers[indices[0]].StackRedeploy = true
		}
	}
}

// The daemon may see more CPUs than the Simplemark container is allowed to use.
var dockerHostCapacity struct {
	sync.Mutex
	socket  string
	cpus    int
	expires time.Time
}

func (config dockerDeployment) hostCPUs(ctx context.Context) int {
	cache := &dockerHostCapacity
	cache.Lock()
	defer cache.Unlock()
	if cache.socket == config.socket && time.Now().Before(cache.expires) {
		return cache.cpus
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, _, err := config.run(ctx, "", "info", "--format", "{{.NCPU}}")
	count, parseErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || parseErr != nil || count < 1 {
		return 0
	}
	cache.socket, cache.cpus, cache.expires = config.socket, count, time.Now().Add(5*time.Minute)
	return count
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
	hostCPUs := config.hostCPUs(ctx)
	type sample struct{ ID, CPUPerc, MemUsage, MemPerc string }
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
		c := &containers[index]
		c.CPU, c.Memory = stat.CPUPerc, stat.MemUsage
		c.HostCPUs = hostCPUs
		c.CPUPercent = dockerPercent(stat.CPUPerc)
		c.MemoryPercent = dockerPercent(stat.MemPerc)
		used, _, _ := strings.Cut(stat.MemUsage, "/")
		c.MemoryBytes = dockerBytes(strings.TrimSpace(used))
	}
}

func dockerPercent(raw string) *float64 {
	value, ok := strings.CutSuffix(raw, "%")
	if !ok {
		return nil
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || !(n >= 0 && n <= 1e9) {
		return nil
	}
	return &n
}

var dockerSizePattern = regexp.MustCompile(`^([0-9]+[.]?[0-9]*) *([KMGTPE]?)i?B$`)

func dockerBytes(raw string) *float64 {
	parts := dockerSizePattern.FindStringSubmatch(raw)
	if parts == nil {
		return nil
	}
	n, err := strconv.ParseFloat(parts[1], 64)
	if err != nil {
		return nil
	}
	if parts[2] != "" {
		for i := 0; i <= strings.Index("KMGTPE", parts[2]); i++ {
			n *= 1024
		}
	}
	if n > 1e24 {
		return nil
	}
	return &n
}

type dockerJob struct {
	ID       string   `json:"id"`
	State    string   `json:"state"`
	Error    string   `json:"error,omitempty"`
	Progress []string `json:"progress,omitempty"`
}

const maxDockerProgressEntries = 200

func appendDockerJobProgress(id, message string) {
	dockerOperations.Lock()
	defer dockerOperations.Unlock()
	job := dockerOperations.jobs[id]
	if len(job.Progress) == maxDockerProgressEntries {
		copy(job.Progress, job.Progress[1:])
		job.Progress = job.Progress[:maxDockerProgressEntries-1]
	}
	job.Progress = append(job.Progress, message)
	dockerOperations.jobs[id] = job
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

func (config dockerDeployment) changeDockerStackState(ctx context.Context, project, action string) error {
	containers, err := config.containers(ctx)
	if err != nil {
		return errors.New("Could not list stack containers")
	}
	ids := dockerStackActionTargets(containers, project, action)
	if len(ids) == 0 {
		return errors.New("No stack containers are available to " + action)
	}
	if _, _, err := config.run(ctx, "", append([]string{"container", action, "--"}, ids...)...); err != nil {
		return errors.New("Docker could not " + action + " every selected container. Check the refreshed stack state.")
	}
	return nil
}

func dockerStackActionTargets(containers []dockerContainer, project, action string) []string {
	var ids []string
	for _, container := range containers {
		if container.Project != project || container.OneOff || !dockerIDPattern.MatchString(container.ID) {
			continue
		}
		switch {
		case action == "start" && (container.State == "created" || container.State == "exited"):
			ids = append(ids, container.ID)
		case action == "stop" && (container.State == "running" || container.State == "restarting"):
			ids = append(ids, container.ID)
		}
	}
	return ids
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
	id := strconv.FormatUint(dockerOperations.sequence, 10)
	job := dockerJob{ID: id, State: "running"}
	dockerOperations.jobs[id] = job
	go func() {
		timeout := time.Minute
		if action == "redeploy" || action == "redeploy-stack" {
			timeout = 15 * time.Minute
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		var err error
		if action == "redeploy" || action == "redeploy-stack" {
			err = config.redeploy(ctx, target, action == "redeploy-stack", func(message string) {
				appendDockerJobProgress(id, message)
			})
		} else if action == "start-stack" || action == "stop-stack" {
			err = config.changeDockerStackState(ctx, target.Project, strings.TrimSuffix(action, "-stack"))
		} else if _, _, commandErr := config.run(ctx, "", "container", action, "--", target.ID); commandErr != nil {
			err = errors.New("Docker could not " + action + " the container. Refresh its state and try again.")
		}
		dockerOperations.Lock()
		defer dockerOperations.Unlock()
		finished := dockerOperations.jobs[id]
		finished.State = "completed"
		if err != nil {
			finished.State, finished.Error = "failed", err.Error()
		}
		delete(dockerOperations.active, key)
		dockerOperations.jobs[id] = finished
		dockerOperations.order = append(dockerOperations.order, id)
		if len(dockerOperations.order) > 100 {
			delete(dockerOperations.jobs, dockerOperations.order[0])
			dockerOperations.order = dockerOperations.order[1:]
		}
	}()
	return job, true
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
		markDockerStackRedeploys(containers)
		config.stats(ctx, containers)
		jsonOut(w, http.StatusOK, containers)
	case r.Method == http.MethodGet && len(parts) == 2 && parts[0] == "jobs":
		dockerOperations.Lock()
		job, ok := dockerOperations.jobs[parts[1]]
		job.Progress = slices.Clone(job.Progress)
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
		if r.Method != http.MethodPost {
			break
		}
		switch action {
		case "start", "stop", "restart", "redeploy", "redeploy-stack":
		case "start-stack", "stop-stack":
			if target.OneOff || !dockerNamePattern.MatchString(target.Project) {
				http.Error(w, "This operation requires a Compose stack", http.StatusConflict)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		if (action == "redeploy" || action == "redeploy-stack") && !target.Redeploy {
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
