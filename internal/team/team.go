// Package team connects a managed Chaski to what its user shares with others through Chaski Enterprise: wiki spaces,
// MCP servers, and the group chat. The enterprise relay decides what the user may see and change.
package team

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"chaski/internal/config"
)

const syncEvery = time.Minute

type Space struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type UsageLimit struct {
	Enabled      bool  `json:"enabled"`
	DailyLimit   int64 `json:"daily_limit"`
	MonthlyLimit int64 `json:"monthly_limit"`
	DailyUsed    int64 `json:"daily_used"`
	MonthlyUsed  int64 `json:"monthly_used"`
}

// Info is what Chaski Enterprise shares with this user at the moment.
type Info struct {
	Username        string     `json:"username"`
	DisplayName     string     `json:"display_name,omitempty"`
	IsAdmin         bool       `json:"is_admin,omitempty"`
	Roles           []string   `json:"roles,omitempty"`
	ConsoleURL      string     `json:"console_url,omitempty"`
	BYOKAllowed     bool       `json:"byok_allowed,omitempty"`
	UsageLimit      UsageLimit `json:"usage_limit,omitempty"`
	UpdateAvailable bool       `json:"update_available,omitempty"`
	Spaces          []Space    `json:"spaces"`
	MCPServers      []string   `json:"mcp_servers"`
	// Plugins are the official plugins the organization installs for this user.
	Plugins []string `json:"plugins,omitempty"`
	ChatURL string   `json:"chat_url"`
}

type Page struct {
	Space     string    `json:"space"`
	Slug      string    `json:"slug"`
	Content   string    `json:"content,omitempty"`
	Version   int       `json:"version"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
	Snippet   string    `json:"snippet,omitempty"`
}

// Ref is how people and the agent name a shared page.
func (p Page) Ref() string { return p.Space + "/" + p.Slug }

type Revision struct {
	ID        int64     `json:"id"`
	Version   int       `json:"version"`
	Deleted   bool      `json:"deleted"`
	Author    string    `json:"author"`
	ByAgent   bool      `json:"by_agent"`
	CreatedAt time.Time `json:"created_at"`
	Content   string    `json:"content"`
	Previous  string    `json:"previous"`
}

// Actor tells the relay who made a change, for the page history.
type Actor string

const (
	Agent  Actor = "agent"
	Person Actor = "person"
)

// Error is an answer of the relay that is not a success.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Status returns the HTTP status for an error of this package.
func Status(err error) int {
	var e *Error
	// The browser takes 401 to mean that its own sign-in ended.
	if errors.As(err, &e) && e.Status != http.StatusUnauthorized {
		return e.Status
	}
	return http.StatusBadGateway
}

type Client struct {
	base  string
	token string
	http  *http.Client

	mu   sync.RWMutex
	info Info
}

// New returns nil when this Chaski is not managed by a relay. A nil Client shares nothing.
func New(cfg *config.Config) *Client {
	// The relay knows a container by the token it also uses for models.
	token := cfg.LiteLLM.APIKey
	if !cfg.Server.Managed || token == "" {
		return nil
	}
	base := config.Getenv("CHASKI_TEAM_URL")
	if base == "" {
		// Containers made before CHASKI_TEAM_URL existed only know the relay's address for models.
		var ok bool
		if base, ok = strings.CutSuffix(strings.TrimRight(config.Getenv("LITELLM_BASE_URL"), "/"), "/internal/llm"); !ok {
			return nil
		}
	}
	return &Client{base: strings.TrimRight(base, "/"), token: token, http: &http.Client{Timeout: 15 * time.Second}}
}

// Info returns what the last sync found.
func (c *Client) Info() Info {
	if c == nil {
		return Info{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.info
}

// Start syncs now and then every minute, in the background, and passes on what it finds.
func (c *Client) Start(ctx context.Context, apply func(Info)) {
	if c == nil {
		return
	}
	go func() {
		failed := false
		for {
			var info Info
			if err := c.do(ctx, http.MethodGet, "/internal/team", nil, "", &info); err != nil {
				if !failed && ctx.Err() == nil {
					log.Printf("shared team content: %v", err)
				}
				failed = true
			} else {
				failed = false
				c.mu.Lock()
				c.info = info
				c.mu.Unlock()
				apply(info)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(syncEvery):
			}
		}
	}()
}

// ContextLine tells the model about shared wiki spaces. It does not list their pages, of which there can be many.
func (c *Client) ContextLine() string {
	spaces := c.Info().Spaces
	if len(spaces) == 0 {
		return ""
	}
	names := make([]string, len(spaces))
	for i, s := range spaces {
		names[i] = s.Slug
	}
	return fmt.Sprintf("[Shared wiki spaces: %s | their pages are named space/page; find them with wiki_list and a query]", strings.Join(names, ","))
}

// MCPServer returns the address of a shared MCP server and the headers for it. The relay adds the real credentials.
func (c *Client) MCPServer(name string) (address string, headers map[string]string) {
	return c.base + "/internal/mcp/" + url.PathEscape(name), map[string]string{"Authorization": "Bearer " + c.token}
}

// ChatInvite returns a link to join the organization's chat server once.
func (c *Client) ChatInvite(ctx context.Context) (string, error) {
	var out struct {
		InviteURL string `json:"invite_url"`
	}
	err := c.do(ctx, http.MethodPost, "/internal/team/chat/invite", nil, "", &out)
	return out.InviteURL, err
}

// IsRef reports whether a wiki page name means a shared page. Names of personal pages have no slash.
func IsRef(name string) bool { return strings.Contains(name, "/") }

func pagePath(ref string) (string, error) {
	space, slug, _ := strings.Cut(strings.TrimSuffix(strings.TrimSpace(ref), ".md"), "/")
	if space == "" || slug == "" || strings.ContainsAny(slug, "/\\") || strings.Contains(ref, "..") {
		return "", &Error{http.StatusBadRequest, fmt.Sprintf("invalid shared wiki page %q; use space/page", ref)}
	}
	return "/internal/team/wiki/" + url.PathEscape(space) + "/" + url.PathEscape(slug), nil
}

// Pages lists all shared pages, or those that match a query, best first and with excerpts.
func (c *Client) Pages(ctx context.Context, query string) ([]Page, error) {
	if c == nil {
		return nil, nil
	}
	path := "/internal/team/wiki"
	if query != "" {
		path += "?q=" + url.QueryEscape(query)
	}
	var out struct {
		Pages []Page `json:"pages"`
	}
	err := c.do(ctx, http.MethodGet, path, nil, "", &out)
	return out.Pages, err
}

func (c *Client) Read(ctx context.Context, ref string) (Page, error) {
	return c.page(ctx, http.MethodGet, ref, nil, "")
}

// Write saves a page. version is the one the change is based on, or 0 for a new page. If someone else saved the page
// meanwhile, nothing is written and the error has status 409.
func (c *Client) Write(ctx context.Context, ref, content string, version int, by Actor) (Page, error) {
	return c.page(ctx, http.MethodPut, ref, map[string]any{"content": content, "version": version}, by)
}

// Edit replaces the only occurrence of old in a page, also when others change the page at the same time.
func (c *Client) Edit(ctx context.Context, ref, old, updated string, by Actor) (Page, error) {
	for attempt := 0; ; attempt++ {
		p, err := c.Read(ctx, ref)
		if err != nil {
			return p, err
		}
		if n := strings.Count(p.Content, old); old == "" || n == 0 {
			return p, fmt.Errorf("old_string not found in shared wiki page %q", ref)
		} else if n > 1 {
			return p, fmt.Errorf("old_string matched %d times in shared wiki page %q; provide more context", n, ref)
		}
		p, err = c.Write(ctx, ref, strings.Replace(p.Content, old, updated, 1), p.Version, by)
		if err == nil || Status(err) != http.StatusConflict || attempt == 4 {
			return p, err
		}
	}
}

func (c *Client) Delete(ctx context.Context, ref string, by Actor) error {
	_, err := c.page(ctx, http.MethodDelete, ref, nil, by)
	return err
}

func (c *Client) History(ctx context.Context, ref string) ([]Revision, error) {
	path, err := c.checkedPath(ref)
	if err != nil {
		return nil, err
	}
	var out struct {
		Revisions []Revision `json:"revisions"`
	}
	err = c.do(ctx, http.MethodGet, path+"/history", nil, "", &out)
	return out.Revisions, err
}

func (c *Client) Revision(ctx context.Context, id int64) (Revision, error) {
	var out Revision
	if c == nil {
		return out, errNotShared
	}
	err := c.do(ctx, http.MethodGet, "/internal/team/revisions/"+strconv.FormatInt(id, 10), nil, "", &out)
	return out, err
}

var errNotShared = &Error{http.StatusNotFound, "this Chaski has no shared wiki; page names cannot contain a slash"}

func (c *Client) checkedPath(ref string) (string, error) {
	if c == nil {
		return "", errNotShared
	}
	return pagePath(ref)
}

func (c *Client) page(ctx context.Context, method, ref string, body any, by Actor) (Page, error) {
	var out Page
	path, err := c.checkedPath(ref)
	if err != nil {
		return out, err
	}
	err = c.do(ctx, method, path, body, by, &out)
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusNotFound {
		err = &Error{e.Status, fmt.Sprintf("there is no shared wiki page %q; find pages with wiki_list and a query", ref)}
	}
	return out, err
}

func (c *Client) do(ctx context.Context, method, path string, body any, by Actor, out any) error {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	if by != "" {
		req.Header.Set("X-Chaski-Actor", string(by))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("the enterprise relay cannot be reached: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&e)
		if e.Error == "" {
			e.Error = "the enterprise relay answered " + resp.Status
		}
		return &Error{resp.StatusCode, e.Error}
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
}
