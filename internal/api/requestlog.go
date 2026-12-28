package api

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"chaski/internal/logs"

	"github.com/google/uuid"
)

const maxRequestIDLength = 64

type requestIDKey struct{}

// requestIDFromContext returns the request's correlation ID, if the logging middleware set one.
func requestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// validRequestID accepts short IDs of letters, digits and a few separators, so a client value cannot break a log line.
func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == ':' {
			continue
		}
		return false
	}
	return true
}

// requestClientIP returns the peer address only; forwarding headers are not trusted on a local server.
func requestClientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// requestLogWriter records the response status and body size while preserving hijacking and flushing.
type requestLogWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *requestLogWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *requestLogWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += int64(n)
	return n, err
}

func (w *requestLogWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *requestLogWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("response writer does not support hijacking")
	}
	conn, brw, err := h.Hijack()
	if err == nil {
		w.status = http.StatusSwitchingProtocols
	}
	return conn, brw, err
}

func (w *requestLogWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func requestLogFields(r *http.Request, requestID string, status int, bytes int64, elapsed time.Duration) string {
	return fmt.Sprintf("request_id=%s method=%s path=%q status=%d duration_ms=%d bytes=%d remote=%s",
		requestID, r.Method, r.URL.Path, status, elapsed.Milliseconds(), bytes, requestClientIP(r))
}

// withRequestLogging attaches a request ID, echoes it, and records API access after the response.
func (s *Server) withRequestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if !validRequestID(id) {
			id = uuid.NewString()
		}
		r.Header.Set("X-Request-ID", id)
		w.Header().Set("X-Request-ID", id)
		r = r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id))

		writer := &requestLogWriter{ResponseWriter: w}
		start := time.Now()
		next.ServeHTTP(writer, r)
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			return
		}
		status := writer.status
		if status == 0 {
			status = http.StatusOK
		}
		fields := requestLogFields(r, id, status, writer.bytes, time.Since(start))
		if status >= http.StatusInternalServerError {
			log.Printf("%s", fields)
			return
		}
		logs.Info("%s", fields)
	})
}
