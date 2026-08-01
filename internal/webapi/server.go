package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"media-backup/internal/config"
	"media-backup/internal/runmanager"
)

const requestBodyLimit = 1 << 20

type Runs interface {
	Start(runmanager.StartRequest) error
	Stop(context.Context) error
	StopJob(context.Context, string, string) error
	Snapshot() runmanager.Snapshot
	Log(string, string) ([]byte, error)
	Changes() <-chan struct{}
	Running() bool
}

type Settings interface {
	Get() config.Settings
	Update(config.Settings) error
}

type Config struct {
	Socket   string
	Runs     Runs
	Settings Settings
	Logger   *slog.Logger
}

type Server struct {
	config Config
}

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func New(serverConfig Config) (*Server, error) {
	if !filepath.IsAbs(serverConfig.Socket) {
		return nil, errors.New("socket must be absolute")
	}
	if serverConfig.Runs == nil || serverConfig.Settings == nil {
		return nil, errors.New("runs and settings are required")
	}
	if serverConfig.Logger == nil {
		serverConfig.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Server{config: serverConfig}, nil
}

func (server *Server) Serve(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Dir(server.config.Socket), 0o700); err != nil {
		return fmt.Errorf("create socket directory: %w", err)
	}
	if err := os.Remove(server.config.Socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale socket: %w", err)
	}
	listener, err := net.Listen("unix", server.config.Socket)
	if err != nil {
		return fmt.Errorf("listen on Unix socket: %w", err)
	}
	defer listener.Close()
	defer os.Remove(server.config.Socket)
	if err := os.Chmod(server.config.Socket, 0o600); err != nil {
		return fmt.Errorf("protect Unix socket: %w", err)
	}

	httpServer := &http.Server{
		Handler:           server.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return ctx
		},
	}
	served := make(chan error, 1)
	go func() { served <- httpServer.Serve(listener) }()
	select {
	case err := <-served:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownContext)
	}
}

func (server *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", server.status)
	mux.HandleFunc("GET /api/events", server.events)
	mux.HandleFunc("POST /api/runs", server.start)
	mux.HandleFunc("POST /api/runs/stop", server.stop)
	mux.HandleFunc("POST /api/runs/{run}/jobs/{job}/stop", server.stopJob)
	mux.HandleFunc("GET /api/runs/{run}/jobs/{job}/log", server.log)
	mux.HandleFunc("GET /api/settings", server.getSettings)
	mux.HandleFunc("PUT /api/settings", server.putSettings)
	return recoverPanics(server.config.Logger, mux)
}

func (server *Server) status(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, server.config.Runs.Snapshot())
}

func (server *Server) start(writer http.ResponseWriter, request *http.Request) {
	var body runmanager.StartRequest
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", err)
		return
	}
	if err := server.config.Runs.Start(body); err != nil {
		status := http.StatusUnprocessableEntity
		if server.config.Runs.Running() {
			status = http.StatusConflict
		}
		writeError(writer, status, "start_failed", err)
		return
	}
	writeJSON(writer, http.StatusAccepted, server.config.Runs.Snapshot())
}

func (server *Server) stop(writer http.ResponseWriter, _ *http.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := server.config.Runs.Stop(ctx); err != nil {
		status := http.StatusConflict
		if errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		writeError(writer, status, "stop_failed", err)
		return
	}
	writeJSON(writer, http.StatusOK, server.config.Runs.Snapshot())
}

func (server *Server) stopJob(writer http.ResponseWriter, request *http.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := server.config.Runs.StopJob(ctx, request.PathValue("run"), request.PathValue("job")); err != nil {
		status := http.StatusConflict
		if errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		writeError(writer, status, "stop_job_failed", err)
		return
	}
	writeJSON(writer, http.StatusOK, server.config.Runs.Snapshot())
}

func (server *Server) log(writer http.ResponseWriter, request *http.Request) {
	contents, err := server.config.Runs.Log(request.PathValue("run"), request.PathValue("job"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(writer, http.StatusNotFound, "log_not_found", err)
			return
		}
		writeError(writer, http.StatusInternalServerError, "log_failed", err)
		return
	}
	writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	_, _ = writer.Write(contents)
}

func (server *Server) getSettings(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, server.config.Settings.Get())
}

func (server *Server) putSettings(writer http.ResponseWriter, request *http.Request) {
	var settings config.Settings
	if err := decodeJSON(writer, request, &settings); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", err)
		return
	}
	if err := server.config.Settings.Update(settings); err != nil {
		status := http.StatusUnprocessableEntity
		if server.config.Runs.Running() {
			status = http.StatusConflict
		}
		writeError(writer, status, "settings_failed", err)
		return
	}
	writeJSON(writer, http.StatusOK, server.config.Settings.Get())
}

func (server *Server) events(writer http.ResponseWriter, request *http.Request) {
	flusher, ok := writer.(http.Flusher)
	if !ok {
		writeError(writer, http.StatusInternalServerError, "streaming_unsupported", errors.New("streaming is unsupported"))
		return
	}
	writer.Header().Set("Content-Type", "text/event-stream")
	writer.Header().Set("Cache-Control", "no-cache")
	writer.Header().Set("Connection", "keep-alive")
	send := func() bool {
		if !writeSSE(writer, "snapshot", server.config.Runs.Snapshot()) {
			return false
		}
		flusher.Flush()
		return true
	}
	if !send() {
		return
	}
	ticker := time.NewTicker(time.Second)
	heartbeat := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	defer heartbeat.Stop()
	for {
		changed := server.config.Runs.Changes()
		select {
		case <-request.Context().Done():
			return
		case <-changed:
			if !send() {
				return
			}
		case <-ticker.C:
			if server.config.Runs.Running() && !send() {
				return
			}
		case <-heartbeat.C:
			if _, err := io.WriteString(writer, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func decodeJSON(writer http.ResponseWriter, request *http.Request, destination any) error {
	request.Body = http.MaxBytesReader(writer, request.Body, requestBodyLimit)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request body contains multiple JSON values")
		}
		return err
	}
	return nil
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func writeError(writer http.ResponseWriter, status int, code string, err error) {
	writeJSON(writer, status, map[string]APIError{"error": {Code: code, Message: err.Error()}})
}

func writeSSE(writer io.Writer, event string, value any) bool {
	data, err := json.Marshal(value)
	if err != nil {
		return false
	}
	_, err = fmt.Fprintf(writer, "event: %s\ndata: %s\n\n", event, data)
	return err == nil
}

func recoverPanics(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Error("API panic", "path", request.URL.Path, "panic", recovered)
				writeError(writer, http.StatusInternalServerError, "internal_error", errors.New("internal server error"))
			}
		}()
		next.ServeHTTP(writer, request)
	})
}
