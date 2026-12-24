// Package backdrop finds pictures for the start page. The server fetches them, so the browser never contacts the
// picture services itself.
package backdrop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxImage   = 12 << 20
	listMaxAge = 6 * time.Hour
	maxKnown   = 2000
)

var ErrUnknown = errors.New("picture not found")

// Picture describes one background and who made it.
type Picture struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Credit string `json:"credit"`
	Link   string `json:"link"`

	url string
}

type cachedList struct {
	at       time.Time
	pictures []Picture
}

type Service struct {
	http       *http.Client
	bing, nasa string // base URLs, replaced in tests
	imageHosts []string

	mu    sync.Mutex
	lists map[string]cachedList
	known map[string]Picture
}

func New() *Service {
	s := &Service{
		bing: "https://www.bing.com", nasa: "https://images-api.nasa.gov",
		imageHosts: []string{"www.bing.com", "images-assets.nasa.gov"},
		lists:      map[string]cachedList{}, known: map[string]Picture{},
	}
	s.http = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || !s.trusted(r.URL) {
			return errors.New("unexpected redirect")
		}
		return nil
	}}
	return s
}

// trusted limits downloads to the picture services, whatever address a search result names.
func (s *Service) trusted(u *url.URL) bool {
	api, _ := url.Parse(s.nasa)
	return u.Scheme == api.Scheme && (u.Host == api.Host || slices.Contains(s.imageHosts, u.Host))
}

// nasaSearches lean on sky and planet pictures; the library also holds many portraits and ceremonies.
var nasaSearches = []string{"nebula", "hubble galaxy", "spiral galaxy", "star cluster", "jupiter juno", "mars dunes", "earth observations expedition"}

// Random picks a picture from "bing", "nasa", or "any", avoiding the one with ID not when it can.
func (s *Service) Random(ctx context.Context, source, not string) (Picture, error) {
	switch source {
	case "bing", "nasa":
	case "any":
		source = []string{"bing", "nasa"}[rand.IntN(2)]
	default:
		return Picture{}, fmt.Errorf("unknown picture source %q", source)
	}
	key, load := "bing", s.listBing
	if source == "nasa" {
		query := nasaSearches[rand.IntN(len(nasaSearches))]
		key, load = "nasa "+query, func(ctx context.Context) ([]Picture, error) { return s.listNASA(ctx, query) }
	}
	pictures, err := s.list(ctx, key, load)
	if err != nil {
		return Picture{}, err
	}
	others := slices.DeleteFunc(slices.Clone(pictures), func(p Picture) bool { return p.ID == not })
	if len(others) == 0 {
		others = pictures
	}
	if len(others) == 0 {
		return Picture{}, errors.New("the picture service returned nothing usable")
	}
	return others[rand.IntN(len(others))], nil
}

func (s *Service) list(ctx context.Context, key string, load func(context.Context) ([]Picture, error)) ([]Picture, error) {
	s.mu.Lock()
	old, ok := s.lists[key]
	s.mu.Unlock()
	if ok && time.Since(old.at) < listMaxAge {
		return old.pictures, nil
	}
	pictures, err := load(ctx)
	if err != nil {
		if ok {
			return old.pictures, nil
		}
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.known) > maxKnown {
		clear(s.known)
		clear(s.lists)
	}
	for i := range pictures {
		sum := sha256.Sum256([]byte(pictures[i].url))
		pictures[i].ID = hex.EncodeToString(sum[:12])
		s.known[pictures[i].ID] = pictures[i]
	}
	s.lists[key] = cachedList{time.Now(), pictures}
	return pictures, nil
}

// Image downloads a picture that Random has returned.
func (s *Service) Image(ctx context.Context, id string) (data []byte, contentType string, err error) {
	s.mu.Lock()
	p, ok := s.known[id]
	s.mu.Unlock()
	if !ok {
		return nil, "", ErrUnknown
	}
	data, err = s.get(ctx, p.url)
	if err != nil {
		return nil, "", err
	}
	contentType = http.DetectContentType(data)
	if contentType != "image/jpeg" && contentType != "image/png" {
		return nil, "", fmt.Errorf("the picture service sent %s", contentType)
	}
	return data, contentType, nil
}

func (s *Service) get(ctx context.Context, address string) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || !s.trusted(u) {
		return nil, errors.New("unexpected picture address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the picture service returned %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImage+1))
	if err == nil && len(data) > maxImage {
		err = errors.New("the picture is too large")
	}
	return data, err
}

func (s *Service) getJSON(ctx context.Context, address string, out any) error {
	data, err := s.get(ctx, address)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

var bingCredit = regexp.MustCompile(`^(.*?)\s*\((©.*)\)$`)

func (s *Service) listBing(ctx context.Context) ([]Picture, error) {
	var out []Picture
	// The archive goes back two weeks, in pages of eight.
	for _, from := range []int{0, 8} {
		var page struct {
			Images []struct {
				URLBase   string `json:"urlbase"`
				Copyright string `json:"copyright"`
				Link      string `json:"copyrightlink"`
			} `json:"images"`
		}
		if err := s.getJSON(ctx, fmt.Sprintf("%s/HPImageArchive.aspx?format=js&idx=%d&n=8&mkt=en-US", s.bing, from), &page); err != nil {
			if len(out) > 0 {
				break
			}
			return nil, err
		}
		for _, i := range page.Images {
			p := Picture{Title: i.Copyright, Credit: "Bing", Link: webLink(i.Link), url: s.bing + i.URLBase + "_1920x1080.jpg"}
			if m := bingCredit.FindStringSubmatch(i.Copyright); m != nil {
				p.Title, p.Credit = m[1], m[2]
			}
			if !slices.ContainsFunc(out, func(o Picture) bool { return o.url == p.url }) {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// notScenery matches titles of pictures that show people, hardware, or explanations rather than a view.
var notScenery = regexp.MustCompile(`(?i)illustration|artist|concept|diagram|chart|poster|portrait of|astronaut|cosmonaut|crew ?members?\b.* (in|pose)|launch|payload|revealed|anaglyph|3-d|stereo|animation|telescope|spacecraft|engineer|annotated|labeled|simulat|logo|briefing|patch|spacelab|skylab|mapping|measuring|radio occultation|reference unit`)

// viewCenters publish the views; other centers mostly add archive scans of hardware and drawings.
var viewCenters = []string{"JPL", "GSFC", "JSC"}

func (s *Service) listNASA(ctx context.Context, query string) ([]Picture, error) {
	var page struct {
		Collection struct {
			Items []struct {
				Data []struct {
					ID      string `json:"nasa_id"`
					Title   string `json:"title"`
					Center  string `json:"center"`
					Creator string `json:"secondary_creator"`
				} `json:"data"`
				Links []struct {
					Href   string  `json:"href"`
					Width  float64 `json:"width"`
					Height float64 `json:"height"`
					Size   float64 `json:"size"`
				} `json:"links"`
			} `json:"items"`
		} `json:"collection"`
	}
	q := url.Values{"q": {query}, "media_type": {"image"}, "page_size": {"100"}}
	if err := s.getJSON(ctx, s.nasa+"/search?"+q.Encode(), &page); err != nil {
		return nil, err
	}
	var out []Picture
	for _, item := range page.Collection.Items {
		if len(item.Data) == 0 || !slices.Contains(viewCenters, item.Data[0].Center) || notScenery.MatchString(item.Data[0].Title) {
			continue
		}
		best, width := "", 0.0
		for _, l := range item.Links {
			ext := strings.ToLower(path.Ext(l.Href))
			wide := l.Height > 0 && l.Width/l.Height >= 1.2 && l.Width/l.Height <= 2.4
			// The smallest version that still fills a screen.
			if (ext == ".jpg" || ext == ".jpeg") && wide && l.Width >= 1500 && l.Size < maxImage && (best == "" || l.Width < width) {
				best, width = l.Href, l.Width
			}
		}
		if best == "" {
			continue
		}
		d := item.Data[0]
		credit := d.Creator
		if credit == "" {
			credit = "NASA/" + d.Center
		}
		out = append(out, Picture{
			Title: d.Title, Credit: strings.TrimSuffix(credit, "/"),
			Link: "https://images.nasa.gov/details/" + url.PathEscape(d.ID),
			url:  strings.ReplaceAll(best, " ", "%20"),
		})
	}
	return out, nil
}

// webLink drops anything that is not a plain web address, since the page turns it into a link.
func webLink(link string) string {
	if u, err := url.Parse(link); err != nil || u.Scheme != "https" {
		return ""
	}
	return link
}
