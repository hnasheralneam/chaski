package api

import (
	"compress/gzip"
	"net"
	"net/http"
	"strings"
	"sync"
)

const minCompress = 1024

var gzipWriters = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return w
}}

// compress shrinks text sent to other machines. On this one, it would only cost time.
func compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Header.Get("Range") != "" || r.Header.Get("Upgrade") != "" || isLocal(r) {
			next.ServeHTTP(w, r)
			return
		}
		c := &compressor{ResponseWriter: w}
		defer c.close()
		next.ServeHTTP(c, r)
	})
}

// isLocal reports whether the browser runs on this machine. A proxy on this machine does not count.
func isLocal(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() && r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("Forwarded") == ""
}

type compressor struct {
	http.ResponseWriter
	gz      *gzip.Writer
	status  int
	decided bool
}

func (c *compressor) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
}

// Write decides at the first bytes, since only then the type of the answer is known.
func (c *compressor) Write(p []byte) (int, error) {
	if !c.decided {
		c.decide(len(p))
	}
	if c.gz != nil {
		return c.gz.Write(p)
	}
	return c.ResponseWriter.Write(p)
}

func (c *compressor) decide(size int) {
	c.decided = true
	h := c.Header()
	kind, _, _ := strings.Cut(h.Get("Content-Type"), ";")
	switch kind {
	case "application/json", "text/javascript", "application/javascript", "text/css", "text/html", "image/svg+xml", "text/markdown":
		h.Add("Vary", "Accept-Encoding")
		if size >= minCompress && h.Get("Content-Encoding") == "" && (c.status == 0 || c.status == http.StatusOK) {
			h.Set("Content-Encoding", "gzip")
			h.Del("Content-Length")
			c.gz = gzipWriters.Get().(*gzip.Writer)
			c.gz.Reset(c.ResponseWriter)
		}
	}
	if c.status != 0 {
		c.ResponseWriter.WriteHeader(c.status)
	}
}

// Unwrap exposes the underlying ResponseWriter so http.ResponseController (e.g. Hijack) can reach it.
func (c *compressor) Unwrap() http.ResponseWriter {
	return c.ResponseWriter
}

// Flush flushes the gzip stream (if active) and the underlying ResponseWriter.
func (c *compressor) Flush() {
	if !c.decided {
		c.decide(0)
	}
	if c.gz != nil {
		_ = c.gz.Flush()
	}
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (c *compressor) close() {
	if !c.decided {
		c.decide(0)
	}
	if c.gz != nil {
		_ = c.gz.Close()
		c.gz.Reset(nil)
		gzipWriters.Put(c.gz)
	}
}
