package store

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	"sync"
	"time"
)

const DefaultAICacheMaxBytes = 128 << 20 // 128 MB

type aiCacheEntry struct {
	ownerKey  string
	img       image.Image
	provider  string
	bytes     int
	createdAt time.Time
	expiresAt time.Time
}

type inFlightCall struct {
	done     chan struct{}
	img      image.Image
	provider string
	err      error
}

// AICache caches extracted tattoo images by SHA-256(pixels + hd flag) with TTL,
// bounded memory/entry count, and in-flight singleflight deduplication.
type AICache struct {
	mu         sync.Mutex
	items      map[string]aiCacheEntry
	inFlight   map[string]*inFlightCall
	ttl        time.Duration
	maxSize    int
	maxBytes   int
	totalBytes int
	nowFn      func() time.Time
}

// NewAICache creates a bounded content-addressed AI extraction cache.
func NewAICache(ttl time.Duration, maxSize int) *AICache {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	if maxSize <= 0 {
		maxSize = 100
	}
	return &AICache{
		items:    make(map[string]aiCacheEntry),
		inFlight: make(map[string]*inFlightCall),
		ttl:      ttl,
		maxSize:  maxSize,
		maxBytes: DefaultAICacheMaxBytes,
		nowFn:    time.Now,
	}
}

// HashImageKey produces a deterministic SHA-256 hex digest over hd mode,
// dimensions, and pixel data of img.
func HashImageKey(img image.Image, hd bool) string {
	return HashScopedImageKey("", img, hd)
}

// HashScopedImageKey isolates cached AI results strictly per ownerKey (tenant).
func HashScopedImageKey(ownerKey string, img image.Image, hd bool) string {
	return HashScopedTaskImageKey(ownerKey, "", img, hd)
}

// HashScopedTaskImageKey isolates cached AI results per ownerKey, AI task, and HD mode.
func HashScopedTaskImageKey(ownerKey, task string, img image.Image, hd bool) string {
	h := sha256.New()
	_, _ = h.Write([]byte(ownerKey))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(task))
	_, _ = h.Write([]byte{0})
	if hd {
		_, _ = h.Write([]byte{1})
	} else {
		_, _ = h.Write([]byte{0})
	}
	if img == nil {
		return hex.EncodeToString(h.Sum(nil))
	}

	b := img.Bounds()
	w, height := b.Dx(), b.Dy()
	var dim [8]byte
	binary.BigEndian.PutUint32(dim[0:4], uint32(w))
	binary.BigEndian.PutUint32(dim[4:8], uint32(height))
	_, _ = h.Write(dim[:])

	switch src := img.(type) {
	case *image.NRGBA:
		rowLen := w * 4
		for y := 0; y < height; y++ {
			off := src.PixOffset(b.Min.X, b.Min.Y+y)
			_, _ = h.Write(src.Pix[off : off+rowLen])
		}
	case *image.RGBA:
		rowLen := w * 4
		for y := 0; y < height; y++ {
			off := src.PixOffset(b.Min.X, b.Min.Y+y)
			_, _ = h.Write(src.Pix[off : off+rowLen])
		}
	case *image.Gray:
		for y := 0; y < height; y++ {
			off := src.PixOffset(b.Min.X, b.Min.Y+y)
			_, _ = h.Write(src.Pix[off : off+w])
		}
	default:
		rowBuf := make([]byte, w*4)
		for y := 0; y < height; y++ {
			for x := 0; x < w; x++ {
				r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				rowBuf[4*x] = uint8(r >> 8)
				rowBuf[4*x+1] = uint8(g >> 8)
				rowBuf[4*x+2] = uint8(bl >> 8)
				rowBuf[4*x+3] = uint8(a >> 8)
			}
			_, _ = h.Write(rowBuf)
		}
	}

	return hex.EncodeToString(h.Sum(nil))
}

func estimateImageBytes(img image.Image) int {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	return max(1, b.Dx()*b.Dy()*4)
}

// Get looks up a cached AI extraction result for key if present and unexpired.
func (c *AICache) Get(key string) (image.Image, string, bool) {
	if c == nil || key == "" {
		return nil, "", false
	}
	now := c.nowFn()
	c.mu.Lock()
	defer c.mu.Unlock()

	item, ok := c.items[key]
	if !ok {
		return nil, "", false
	}
	if now.After(item.expiresAt) {
		c.totalBytes -= item.bytes
		delete(c.items, key)
		return nil, "", false
	}
	return item.img, item.provider, true
}

// Do returns a cached extraction if present, coalesces concurrent identical calls,
// or executes fn once and caches successful results.
func (c *AICache) Do(
	ctx context.Context,
	key string,
	fn func(context.Context) (image.Image, string, error),
) (img image.Image, provider string, hit bool, err error) {
	return c.DoForOwner(ctx, "", key, fn)
}

// DoForOwner caches successful AI results scoped to ownerKey so they can be purged on logout/delete.
func (c *AICache) DoForOwner(
	ctx context.Context,
	ownerKey, key string,
	fn func(context.Context) (image.Image, string, error),
) (img image.Image, provider string, hit bool, err error) {
	if c == nil || key == "" {
		resImg, resProv, resErr := fn(ctx)
		return resImg, resProv, false, resErr
	}

	c.mu.Lock()
	now := c.nowFn()
	if item, ok := c.items[key]; ok {
		if !now.After(item.expiresAt) {
			c.mu.Unlock()
			return item.img, item.provider, true, nil
		}
		c.totalBytes -= item.bytes
		delete(c.items, key)
	}

	if call, waiting := c.inFlight[key]; waiting {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.img, call.provider, true, call.err
		case <-ctx.Done():
			return nil, "", false, ctx.Err()
		}
	}

	call := &inFlightCall{done: make(chan struct{})}
	c.inFlight[key] = call
	c.mu.Unlock()

	resImg, resProv, resErr := fn(ctx)

	c.mu.Lock()
	call.img = resImg
	call.provider = resProv
	call.err = resErr
	delete(c.inFlight, key)
	close(call.done)

	if resErr == nil && resImg != nil {
		c.setLocked(ownerKey, key, resImg, resProv, c.nowFn())
	}
	c.mu.Unlock()

	return resImg, resProv, false, resErr
}

// DeleteByOwner purges all cached AI extractions belonging to ownerKey from memory.
func (c *AICache) DeleteByOwner(ownerKey string) {
	if c == nil || ownerKey == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, v := range c.items {
		if v.ownerKey == ownerKey {
			c.totalBytes -= v.bytes
			delete(c.items, k)
		}
	}
}

func (c *AICache) setLocked(ownerKey, key string, img image.Image, provider string, now time.Time) {
	size := estimateImageBytes(img)
	if old, ok := c.items[key]; ok {
		c.totalBytes -= old.bytes
		delete(c.items, key)
	}
	c.evictExpiredLocked(now)
	for len(c.items) > 0 && (len(c.items) >= c.maxSize || c.totalBytes+size > c.maxBytes) {
		c.evictOldestLocked()
	}
	c.items[key] = aiCacheEntry{
		ownerKey:  ownerKey,
		img:       img,
		provider:  provider,
		bytes:     size,
		createdAt: now,
		expiresAt: now.Add(c.ttl),
	}
	c.totalBytes += size
}

func (c *AICache) evictExpiredLocked(now time.Time) {
	for k, v := range c.items {
		if now.After(v.expiresAt) {
			c.totalBytes -= v.bytes
			delete(c.items, k)
		}
	}
}

func (c *AICache) evictOldestLocked() {
	var oldestKey string
	var oldest time.Time
	for k, v := range c.items {
		if oldestKey == "" || v.createdAt.Before(oldest) {
			oldestKey, oldest = k, v.createdAt
		}
	}
	if oldestKey != "" {
		c.totalBytes -= c.items[oldestKey].bytes
		delete(c.items, oldestKey)
	}
}
