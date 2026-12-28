package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// A preview runs sandboxed, in an origin of its own, so its requests for styles and scripts carry no cookie and count
// as cross-origin. Its address therefore holds a ticket, /s/{id}/~{ticket}/, that opens this one site for a while.
// Relative addresses keep the ticket, and other web pages cannot guess it.
const siteTicketLife = 12 * time.Hour

// siteTicketKey is new with every start, which ends all earlier tickets.
var siteTicketKey = func() []byte {
	key := make([]byte, 32)
	_, _ = rand.Read(key) // never fails
	return key
}()

func signSiteTicket(id, expires string) string {
	mac := hmac.New(sha256.New, siteTicketKey)
	fmt.Fprintf(mac, "%s\n%s", id, expires)
	return hex.EncodeToString(mac.Sum(nil))
}

func newSiteTicket(id string, now time.Time) string {
	expires := strconv.FormatInt(now.Add(siteTicketLife).Unix(), 16)
	return expires + "." + signSiteTicket(id, expires)
}

func validSiteTicket(id, ticket string, now time.Time) bool {
	expires, sig, ok := strings.Cut(ticket, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(signSiteTicket(id, expires))) {
		return false
	}
	unix, err := strconv.ParseInt(expires, 16, 64)
	return err == nil && now.Unix() < unix
}

// cutSiteTicket splits the path below /s/{id}/ into its ticket, if it has one, and the path within the site.
func cutSiteTicket(rest string) (ticket, path string) {
	if after, ok := strings.CutPrefix(rest, "~"); ok {
		ticket, path, _ = strings.Cut(after, "/")
		return ticket, path
	}
	return "", rest
}

// hasSiteTicket reports whether a request path is a preview address with a valid ticket.
func hasSiteTicket(path string) bool {
	after, ok := strings.CutPrefix(path, "/s/")
	if !ok {
		return false
	}
	id, rest, _ := strings.Cut(after, "/")
	ticket, _ := cutSiteTicket(rest)
	return ticket != "" && validSiteTicket(id, ticket, time.Now())
}
