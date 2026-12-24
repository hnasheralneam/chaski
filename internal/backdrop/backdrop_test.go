package backdrop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const jpeg = "\xff\xd8\xff\xe0rest"

func newTest(t *testing.T) (*Service, *int) {
	t.Helper()
	searches := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/HPImageArchive.aspx":
			fmt.Fprint(w, `{"images":[{"urlbase":"/th?id=A","copyright":"A lake, Austria (© Someone/Getty Images)","copyrightlink":"javascript:alert(1)"},{"urlbase":"/th?id=B","copyright":"Plain","copyrightlink":"https://www.bing.com/x"}]}`)
		case r.URL.Path == "/search":
			searches++
			item := func(title, href string, width int) string {
				return fmt.Sprintf(`{"data":[{"nasa_id":"X 1","title":%q,"center":"JPL"}],"links":[{"href":%q,"width":6000,"height":4000,"size":9000000},{"href":%q,"width":%d,"height":1000,"size":1000}]}`, title, srv.URL+"/huge.jpg", href, width)
			}
			fmt.Fprintf(w, `{"collection":{"items":[%s,%s]}}`, item("Soul Nebula", srv.URL+"/a b.jpg", 1600), item("Astronaut in a suit", srv.URL+"/c.jpg", 1600))
		case r.URL.Path == "/a b.jpg", r.URL.RawQuery == "id=A_1920x1080.jpg":
			fmt.Fprint(w, jpeg)
		case r.URL.RawQuery == "id=B_1920x1080.jpg":
			http.Redirect(w, r, "http://elsewhere.invalid/", http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)
	s := New()
	s.bing, s.nasa = srv.URL, srv.URL
	return s, &searches
}

func TestBing(t *testing.T) {
	s, _ := newTest(t)
	seen := map[string]Picture{}
	last := ""
	for range 6 {
		p, err := s.Random(context.Background(), "bing", last)
		if err != nil || p.ID == last {
			t.Fatalf("picked %+v after %q: %v", p, last, err)
		}
		last = p.ID
		seen[p.Title] = p
	}
	lake, plain := seen["A lake, Austria"], seen["Plain"]
	if lake.Credit != "© Someone/Getty Images" || lake.Link != "" || plain.Credit != "Bing" || plain.Link == "" {
		t.Fatalf("pictures: %+v", seen)
	}
	if data, kind, err := s.Image(context.Background(), lake.ID); err != nil || kind != "image/jpeg" || string(data) != jpeg {
		t.Fatalf("image: %q %q %v", data, kind, err)
	}
	if _, _, err := s.Image(context.Background(), plain.ID); err == nil || !strings.Contains(err.Error(), "unexpected redirect") {
		t.Fatalf("a redirect to another host must fail: %v", err)
	}
}

func TestNASA(t *testing.T) {
	s, searches := newTest(t)
	for range 40 {
		p, err := s.Random(context.Background(), "nasa", "")
		if err != nil || p.Title != "Soul Nebula" || p.Credit != "NASA/JPL" || p.Link != "https://images.nasa.gov/details/X%201" {
			t.Fatalf("%+v, %v", p, err)
		}
		// The smaller file is chosen, and its address may contain a space.
		if _, _, err := s.Image(context.Background(), p.ID); err != nil {
			t.Fatal(err)
		}
	}
	if *searches > len(nasaSearches) {
		t.Fatalf("%d searches: lists are not cached", *searches)
	}
}

func TestOnlyKnownPicturesAndHosts(t *testing.T) {
	s, _ := newTest(t)
	if _, _, err := s.Image(context.Background(), "nope"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("unknown id: %v", err)
	}
	if _, err := s.get(context.Background(), "http://169.254.169.254/latest"); err == nil {
		t.Fatal("fetched an address outside the picture services")
	}
	if _, err := s.Random(context.Background(), "other", ""); err == nil {
		t.Fatal("accepted an unknown source")
	}
}
