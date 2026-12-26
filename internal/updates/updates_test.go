package updates

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStableSelection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("Link", `<next>; rel="next"`)
			fmt.Fprint(w, `[{"tag_name":"v1.10.0"},{"tag_name":"v2.0.0","prerelease":true},{"tag_name":"v1.9.13","draft":true}]`)
			return
		}
		fmt.Fprint(w, `[{"tag_name":"v1.9.10"},{"tag_name":"v1.9.9"},{"tag_name":"v1.9.12-rc.1"},{"tag_name":"v1.8.99"}]`)
	}))
	defer server.Close()
	s, err := check(context.Background(), server.URL, "v1.9.8")
	if err != nil || s.Available != "v1.10.0" || s.Patch != "v1.9.10" {
		t.Fatal(s, err)
	}
}

func TestGit(t *testing.T) {
	for _, state := range []string{"behind", "identical", "diverged", "ahead"} {
		t.Run(state, func(t *testing.T) {
			sha := strings.Repeat("a", 40)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"status":%q,"base_commit":{"sha":%q}}`, state, sha)
			}))
			defer server.Close()
			s, err := check(context.Background(), server.URL, strings.Repeat("b", 40))
			want := map[string]string{"behind": "available", "identical": "current", "diverged": "unknown", "ahead": "unknown"}[state]
			if err != nil || s.State != want || s.Patch != "" {
				t.Fatal(s, err)
			}
		})
	}
}

func TestPolicy(t *testing.T) {
	t.Setenv("CHASKI_AUTO_PATCH", "yes")
	t.Setenv("CHASKI_CHANNEL", "")
	t.Setenv("CHASKI_UPDATE_CHECKS", "no")
	s := New(t.Context(), t.TempDir(), "v1.2.0").Status()
	if s.Automatic || s.State != "disabled" {
		t.Fatal(s)
	}
	t.Setenv("CHASKI_UPDATE_CHECKS", "yes")
	if New(t.Context(), t.TempDir(), "dev").Status().State != "unknown" {
		t.Fatal("dev build")
	}
	t.Setenv("CHASKI_PIN", "v1.2.0")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if New(ctx, t.TempDir(), "v1.2.0").Status().Automatic {
		t.Fatal("pinned build")
	}
}
