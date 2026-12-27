package blobs

import (
	"container/list"
	"sync"
)

// maxDataURLs is how many encoded images are kept in memory, each as large as its image in base64.
const maxDataURLs = 32

// dataURLs keeps the data URLs of the images used most recently. Blob contents are immutable under their hash, so an
// entry stays right, and a model request does not read and encode its images again.
type dataURLs struct {
	mu     sync.Mutex
	recent list.List // most recently used first
	items  map[urlKey]*list.Element
}

// urlKey is what a data URL is built from: the image's bytes and its MIME type.
type urlKey struct {
	sha, mime string
}

type dataURL struct {
	key urlKey
	url string
}

func (c *dataURLs) get(k urlKey) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.items[k]; e != nil {
		c.recent.MoveToFront(e)
		return e.Value.(*dataURL).url, true
	}
	return "", false
}

// put keeps url, dropping the entry used longest ago when there is no room.
func (c *dataURLs) put(k urlKey, url string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.items[k]; e != nil {
		e.Value.(*dataURL).url = url
		c.recent.MoveToFront(e)
		return
	}
	if c.items == nil {
		c.items = make(map[urlKey]*list.Element, maxDataURLs)
	}
	c.items[k] = c.recent.PushFront(&dataURL{k, url})
	if e := c.recent.Back(); c.recent.Len() > maxDataURLs {
		c.recent.Remove(e)
		delete(c.items, e.Value.(*dataURL).key)
	}
}
