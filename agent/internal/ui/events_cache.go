package ui

import (
	"context"
	"sync"
	"time"
)

const (
	// eventsReviewCacheTTL matches Frigate's own five second JSON cache. A
	// thumbnail request for a day a page has just listed therefore joins the
	// list's review read instead of asking again per image.
	eventsReviewCacheTTL = 5 * time.Second
	// eventsReviewCacheMaxEntries keeps the process cache small when an owner
	// walks back through many days.
	eventsReviewCacheMaxEntries = 8
)

// eventsReviewKey is the bounded appliance-zone day, not the moment the page
// was loaded or the optional upper bound clipped to now.
type eventsReviewKey struct {
	after  int64
	before int64
}

type eventsReviewEntry struct {
	rows    []reviewItem
	fetched time.Time
}

type eventsReviewCall struct {
	done chan struct{}
	rows []reviewItem
	err  error
}

// eventsReviewCache stores review row metadata only. Thumbnail bytes are
// fetched per request and keep their own private cache policy. A concurrent
// miss for one day is one upstream read, not one per waiting request.
type eventsReviewCache struct {
	mu       sync.Mutex
	entries  map[eventsReviewKey]eventsReviewEntry
	inflight map[eventsReviewKey]*eventsReviewCall
}

func newEventsReviewCache() *eventsReviewCache {
	return &eventsReviewCache{
		entries:  make(map[eventsReviewKey]eventsReviewEntry),
		inflight: make(map[eventsReviewKey]*eventsReviewCall),
	}
}

func (c *eventsReviewCache) getOrLoad(ctx context.Context, key eventsReviewKey, now time.Time, load func(context.Context) ([]reviewItem, error)) ([]reviewItem, error) {
	c.mu.Lock()
	if entry, ok := c.entries[key]; ok {
		if now.Sub(entry.fetched) < eventsReviewCacheTTL && !now.Before(entry.fetched) {
			rows := entry.rows
			c.mu.Unlock()
			return rows, nil
		}
		delete(c.entries, key)
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.rows, call.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &eventsReviewCall{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	rows, err := load(ctx)

	c.mu.Lock()
	if err == nil {
		c.putLocked(key, rows, now)
	}
	call.rows = rows
	call.err = err
	delete(c.inflight, key)
	close(call.done)
	c.mu.Unlock()
	return rows, err
}

func (c *eventsReviewCache) putLocked(key eventsReviewKey, rows []reviewItem, now time.Time) {
	for existing, entry := range c.entries {
		if now.Sub(entry.fetched) >= eventsReviewCacheTTL || now.Before(entry.fetched) {
			delete(c.entries, existing)
		}
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= eventsReviewCacheMaxEntries {
		oldestKey := eventsReviewKey{}
		oldest := time.Time{}
		first := true
		for existing, entry := range c.entries {
			if first || entry.fetched.Before(oldest) {
				oldestKey = existing
				oldest = entry.fetched
				first = false
			}
		}
		delete(c.entries, oldestKey)
	}
	c.entries[key] = eventsReviewEntry{rows: rows, fetched: now}
}
