package main

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/websocket"
)

var dockerShellPattern = regexp.MustCompile(`^/?([a-zA-Z0-9_.][a-zA-Z0-9_.-]*/)*[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
var dockerTerminalSlots = make(chan struct{}, 8)

func validDockerShell(shell string) bool {
	return len(shell) <= 256 && dockerShellPattern.MatchString(shell)
}

func withDockerTerminal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, terminal := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/api/docker/containers/"), "/terminal")
		if !strings.HasPrefix(r.URL.Path, "/api/docker/containers/") || !terminal || !dockerIDPattern.MatchString(id) || r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}

		// Release the backup and authentication locks before the upgraded connection starts.
		var config dockerDeployment
		ready := false
		backupMiddleware(authenticationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if appStore.Snapshot().Settings["docker_enabled"] != "true" {
				http.NotFound(w, r)
				return
			}
			deployment, err := loadDockerDeployment()
			if err != nil || !deployment.hasSocket() {
				http.Error(w, "Local Docker Engine is unavailable", http.StatusServiceUnavailable)
				return
			}
			config, ready = deployment, true
		}))).ServeHTTP(w, r)
		if !ready {
			return
		}
		origin, err := url.Parse(r.Header.Get("Origin"))
		scheme := "http"
		if requestIsSecure(r) {
			scheme = "https"
		}
		if err != nil || origin.Scheme != scheme || !strings.EqualFold(origin.Host, r.Host) {
			http.Error(w, "Cross-origin request rejected", http.StatusForbidden)
			return
		}
		shell := r.URL.Query().Get("shell")
		if !validDockerShell(shell) {
			http.Error(w, "Invalid shell executable", http.StatusBadRequest)
			return
		}
		select {
		case dockerTerminalSlots <- struct{}{}:
			defer func() { <-dockerTerminalSlots }()
		default:
			http.Error(w, "Too many open terminals", http.StatusServiceUnavailable)
			return
		}

		if _, ok := w.(http.Hijacker); !ok {
			http.Error(w, "WebSocket upgrade is unavailable", http.StatusUpgradeRequired)
			return
		}
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.Error(w, "WebSocket upgrade required", http.StatusUpgradeRequired)
			return
		}

		websocket.Handler(func(conn *websocket.Conn) {
			config.serveTerminal(conn, r, id, shell)
		}).ServeHTTP(w, r)
	})
}

type dockerTerminalOutput struct {
	conn   *websocket.Conn
	cancel context.CancelFunc
}

func (output dockerTerminalOutput) Write(p []byte) (int, error) {
	if err := output.conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return 0, err
	}
	n, err := output.conn.Write(p)
	if err != nil {
		output.cancel()
	}
	return n, err
}

func dockerTerminalAllowed(r *http.Request) bool {
	backupMu.RLock()
	defer backupMu.RUnlock()
	return authSessions.valid(r) && appStore.Snapshot().Settings["docker_enabled"] == "true"
}

func (config dockerDeployment) serveTerminal(conn *websocket.Conn, r *http.Request, id, shell string) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Hour)
	defer cancel()

	conn.PayloadType = websocket.BinaryFrame
	conn.MaxPayloadBytes = 16 << 10
	output := &dockerTerminalOutput{conn: conn, cancel: cancel}
	if !dockerTerminalAllowed(r) {
		return
	}
	command := config.command(ctx, "", "exec", "-i", "--", id, shell, "-i")
	command.Stdout, command.Stderr = output, output
	stdin, err := command.StdinPipe()
	if err != nil {
		_, _ = output.Write([]byte("Could not open shell input.\n"))
		return
	}
	defer stdin.Close()
	if err := command.Start(); err != nil {
		_, _ = output.Write([]byte("Could not start Docker.\n"))
		return
	}
	go func() {
		defer cancel()
		defer stdin.Close()
		for {
			var line string
			if err := websocket.Message.Receive(conn, &line); err != nil || !dockerTerminalAllowed(r) {
				return
			}
			if _, err := stdin.Write([]byte(line)); err != nil {
				return
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !dockerTerminalAllowed(r) {
					cancel()
					return
				}
			}
		}
	}()
	if err := command.Wait(); err != nil && ctx.Err() == nil {
		_, _ = output.Write([]byte("\nShell exited with an error. Check that the container is running and the shell is installed.\n"))
	}
}
