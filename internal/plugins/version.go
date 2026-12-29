package plugins

import (
	"cmp"
	"context"
	"regexp"
	"strconv"
	"time"
)

// updateCheckTTL is how old the catalog may be when Chaski looks for updates by itself. Each fetch downloads the repository.
const updateCheckTTL = 6 * time.Hour

var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func parseVersion(v string) (parts [3]int, ok bool) {
	m := versionPattern.FindStringSubmatch(v)
	if m == nil {
		return parts, false
	}
	for i := range parts {
		parts[i], _ = strconv.Atoi(m[i+1]) // the pattern only lets short numbers through
	}
	return parts, true
}

// updateAvailable reports whether the published version is newer than the installed one. An installed plugin without a
// usable version is from before plugins had them, so any published version is newer.
func updateAvailable(installed, published string) bool {
	to, ok := parseVersion(published)
	if !ok {
		return false
	}
	from, ok := parseVersion(installed)
	if !ok {
		return true
	}
	for i := range to {
		if c := cmp.Compare(to[i], from[i]); c != 0 {
			return c > 0
		}
	}
	return false
}

// Updates maps the installed official plugins that have a newer version to that version.
func (m *Manager) Updates(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	m.mu.RLock()
	none := len(m.plugins) == 0
	m.mu.RUnlock()
	if none {
		return out, nil
	}
	res, err := m.catalogWithin(ctx, updateCheckTTL)
	if err != nil {
		return nil, err
	}
	for _, e := range res.Plugins {
		if e.UpdateAvailable {
			out[e.ID] = e.Version
		}
	}
	return out, nil
}
