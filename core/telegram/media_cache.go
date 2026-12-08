package telegram

import (
	"container/list"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/c1r5/tg-monitor/core/model"
	"golang.org/x/sync/singleflight"
)

const (
	defaultMediaTTL   = 15 * time.Minute
	defaultMediaLimit = 10000
)

type mediaEntry struct {
	key       string
	source    imageSource
	expiresAt time.Time
}

// mediaCache keeps the media reference of a message so the image paths do not
// reread the message on every request. It holds no image bytes.
type mediaCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	limit   int
	now     func() time.Time
	entries map[string]*list.Element
	order   *list.List
	group   singleflight.Group
}

func newMediaCache(opts Options, now func() time.Time) *mediaCache {
	ttl := opts.MediaTTL
	if ttl <= 0 {
		ttl = defaultMediaTTL
	}
	limit := opts.MediaCacheSize
	if limit <= 0 {
		limit = defaultMediaLimit
	}
	if now == nil {
		now = time.Now
	}
	return &mediaCache{
		ttl:     ttl,
		limit:   limit,
		now:     now,
		entries: make(map[string]*list.Element),
		order:   list.New(),
	}
}

// mediaKey names one image without collisions between peer types and chat ids.
func mediaKey(chat model.Chat, messageID int64) string {
	var peer int64
	if chat.PeerID != nil {
		peer = *chat.PeerID
	}
	return fmt.Sprintf("%s/%d/%d", chat.PeerType, peer, messageID)
}

// load returns the cached source or reads it once. Concurrent misses for the
// same key share a single read.
func (m *mediaCache) load(ctx context.Context, key string, read func(context.Context) (imageSource, error)) (imageSource, error) {
	if src, ok := m.get(key); ok {
		return src, nil
	}

	result := m.group.DoChan(key, func() (any, error) {
		if src, ok := m.get(key); ok {
			return src, nil
		}
		src, err := read(ctx)
		if err != nil {
			return nil, err
		}
		m.put(key, src)
		return src, nil
	})

	select {
	case <-ctx.Done():
		return imageSource{}, ctx.Err()
	case res := <-result:
		if res.Err != nil {
			return imageSource{}, res.Err
		}
		return res.Val.(imageSource), nil
	}
}

func (m *mediaCache) get(key string) (imageSource, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	el, ok := m.entries[key]
	if !ok {
		return imageSource{}, false
	}
	entry := el.Value.(*mediaEntry)
	if !m.now().Before(entry.expiresAt) {
		m.order.Remove(el)
		delete(m.entries, key)
		return imageSource{}, false
	}
	return entry.source, true
}

// put stores the source and drops the oldest entries above the size limit.
// Insertion order decides the eviction, so a hit does not keep an old entry alive.
func (m *mediaCache) put(key string, src imageSource) {
	m.mu.Lock()
	defer m.mu.Unlock()

	expiresAt := m.now().Add(m.ttl)
	if el, ok := m.entries[key]; ok {
		entry := el.Value.(*mediaEntry)
		entry.source = src
		entry.expiresAt = expiresAt
		return
	}

	el := m.order.PushBack(&mediaEntry{key: key, source: src, expiresAt: expiresAt})
	m.entries[key] = el
	for m.order.Len() > m.limit {
		oldest := m.order.Front()
		m.order.Remove(oldest)
		delete(m.entries, oldest.Value.(*mediaEntry).key)
	}
}

// remove drops one entry, used when Telegram reports an expired file reference.
func (m *mediaCache) remove(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	el, ok := m.entries[key]
	if !ok {
		return
	}
	m.order.Remove(el)
	delete(m.entries, key)
}
