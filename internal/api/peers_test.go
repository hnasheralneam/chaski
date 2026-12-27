package api

import (
	"mime"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPeerAttachmentHeaders(t *testing.T) {
	for _, tc := range []struct {
		name     string
		ct       string
		disp     string
		wantType string
		wantKind string
		wantFile string
	}{
		{"html becomes a download", "text/html", `inline; filename="invoice.html"`, "application/octet-stream", "attachment", "invoice.html"},
		{"svg is not inline", "image/svg+xml", `inline; filename="logo.svg"`, "application/octet-stream", "attachment", "logo.svg"},
		{"raster image stays inline", "image/png", `inline; filename="photo.png"`, "image/png", "inline", "photo.png"},
		{"type parameters are ignored", "image/png; charset=binary", `inline; filename="photo.png"`, "image/png", "inline", "photo.png"},
		{"a hostile filename falls back", "text/html", "inline; filename=\"bad\r\nHeader: x.png\"", "application/octet-stream", "attachment", "download"},
		{"missing name falls back", "text/html", "", "application/octet-stream", "attachment", "download"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			writePeerAttachment(w, tc.ct, tc.disp, []byte("<script>alert(1)</script>"))
			if got := w.Header().Get("Content-Type"); got != tc.wantType {
				t.Fatalf("Content-Type = %q, want %q", got, tc.wantType)
			}
			kind, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
			if err != nil || kind != tc.wantKind {
				t.Fatalf("Content-Disposition = %q (%v), want %s", w.Header().Get("Content-Disposition"), err, tc.wantKind)
			}
			if tc.wantFile != "" && params["filename"] != tc.wantFile {
				t.Fatalf("filename = %q, want %q", params["filename"], tc.wantFile)
			}
			if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Fatalf("X-Content-Type-Options = %q", got)
			}
			if tc.wantKind == "inline" && !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
				t.Fatalf("inline image has no CSP sandbox: %q", w.Header().Get("Content-Security-Policy"))
			}
		})
	}
}
