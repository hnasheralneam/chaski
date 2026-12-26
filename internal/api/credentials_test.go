package api

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCredentialRoutes(t *testing.T) {
	s := newSite(t, "")
	if raw := s.do("GET", "/api/credentials", "", 200); !strings.Contains(raw, `"credentials":[]`) {
		t.Fatalf("credentials = %s", raw)
	}
	s.do("DELETE", "/api/credentials/proxmox", "", 400)
	at := "/api/approvals/" + uuid.NewString() + "/credential"
	if raw := s.do("POST", at, `{"values":{"A":"hidden-value"}}`, 409); strings.Contains(raw, "hidden-value") {
		t.Fatalf("the error repeats the value: %s", raw)
	}
	if raw := s.do("POST", at, `{"values":{"A":hidden-value}}`, 400); strings.Contains(raw, "hidden") {
		t.Fatalf("the error repeats the value: %s", raw)
	}
}
