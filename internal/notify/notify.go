// Package notify tells the user about sessions: in the app's list of notices and by browser push.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"

	"chaski/internal/agent"
	"chaski/internal/store"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/google/uuid"
)

type keys struct {
	Private string `json:"private"`
	Public  string `json:"public"`
}

type Service struct {
	store *store.Store
	keys  keys
	http  *http.Client
	slots chan struct{}
}

// New loads the key pair that identifies this server to push services, creating it on first use.
func New(ctx context.Context, st *store.Store) (*Service, error) {
	k, err := store.InitState(ctx, st, "vapid", func() (keys, error) {
		private, public, err := webpush.GenerateVAPIDKeys()
		return keys{Private: private, Public: public}, err
	})
	return &Service{
		store: st,
		keys:  k,
		http:  &http.Client{Timeout: 15 * time.Second},
		slots: make(chan struct{}, 64),
	}, err
}

func (s *Service) PublicKey() string { return s.keys.Public }

func (s *Service) Subscribe(ctx context.Context, sub store.PushSubscription) error {
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || sub.P256dh == "" || sub.Auth == "" {
		return errors.New("invalid push subscription")
	}
	return s.store.SavePushSubscription(ctx, sub)
}

type payload struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	URL    string `json:"url"`
	Tag    string `json:"tag"`
	Urgent bool   `json:"urgent"`
}

// Send saves a notice for the app and delivers it to every subscribed browser, in the background. One without a session
// is a test, which is not saved. The payload is encrypted for the browser.
func (s *Service) Send(n agent.Notice) {
	select {
	case s.slots <- struct{}{}:
	default:
		log.Printf("notify: push queue full; dropping push for %s", n.SessionID)
		if n.SessionID != uuid.Nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := s.store.AddNotice(ctx, n.SessionID, store.Truncate(n.Body, 1000), n.Urgent); err != nil {
				log.Printf("notify: %v", err)
			}
		}
		return
	}
	go func() {
		defer func() { <-s.slots }()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if n.SessionID != uuid.Nil {
			if err := s.store.AddNotice(ctx, n.SessionID, store.Truncate(n.Body, 1000), n.Urgent); err != nil {
				log.Printf("notify: %v", err)
			}
		}
		subs, err := s.store.PushSubscriptions(ctx)
		if err != nil {
			log.Printf("notify: %v", err)
			return
		}
		link, tag := "/#/chat/"+n.SessionID.String(), n.SessionID.String()
		if n.SessionID == uuid.Nil {
			link, tag = "/", "test"
		}
		body, _ := json.Marshal(payload{
			Title: store.Truncate(n.Title, 100), Body: store.Truncate(n.Body, 1000), URL: link, Tag: tag, Urgent: n.Urgent,
		})
		for _, sub := range subs {
			if err := s.push(ctx, sub, body, n.Urgent); err != nil {
				log.Printf("notify: %v", err)
			}
		}
	}()
}

func (s *Service) push(ctx context.Context, sub store.PushSubscription, body []byte, urgent bool) error {
	urgency := webpush.UrgencyNormal
	if urgent {
		urgency = webpush.UrgencyHigh
	}
	resp, err := webpush.SendNotificationWithContext(ctx, body,
		&webpush.Subscription{Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth}},
		&webpush.Options{
			HTTPClient: s.http, TTL: 24 * 3600, Urgency: urgency, Subscriber: "https://example.com",
			VAPIDPublicKey: s.keys.Public, VAPIDPrivateKey: s.keys.Private,
		})
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return s.store.DeletePushSubscription(ctx, sub.Endpoint)
	case resp.StatusCode >= 400:
		return errors.New("push service answered " + resp.Status)
	}
	return nil
}
