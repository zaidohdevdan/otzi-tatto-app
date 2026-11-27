package store

import (
	"context"
	"image"
	"image/color"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func makeCacheTestImg(w, h int, seed uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: seed, G: uint8(x % 255), B: uint8(y % 255), A: 255})
		}
	}
	return img
}

func TestHashImageKeyStabilityAndSensitivity(t *testing.T) {
	imgA := makeCacheTestImg(64, 64, 100)
	imgA2 := makeCacheTestImg(64, 64, 100)
	imgB := makeCacheTestImg(64, 64, 101)

	k1 := HashImageKey(imgA, false)
	k2 := HashImageKey(imgA2, false)
	kHD := HashImageKey(imgA, true)
	kDiff := HashImageKey(imgB, false)

	if k1 != k2 {
		t.Fatalf("expected identical pixels + hd=false to produce identical keys (%s vs %s)", k1, k2)
	}
	if k1 == kHD {
		t.Fatal("expected hd=true to change cache key")
	}
	if k1 == kDiff {
		t.Fatal("expected modified pixel to change cache key")
	}
}

func TestAICacheHitExpirationEvictionAndSingleflight(t *testing.T) {
	now := time.Date(2026, 11, 26, 20, 0, 0, 0, time.UTC)
	cache := NewAICache(10*time.Minute, 2)
	cache.nowFn = func() time.Time { return now }

	key1 := HashImageKey(makeCacheTestImg(32, 32, 1), false)
	var calls atomic.Int32

	// 5 concurrent identical requests -> singleflight runs fn strictly once.
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			img, prov, _, err := cache.Do(context.Background(), key1, func(_ context.Context) (image.Image, string, error) {
				calls.Add(1)
				time.Sleep(15 * time.Millisecond)
				return makeCacheTestImg(32, 32, 99), "gemini_vision", nil
			})
			if err != nil || prov != "gemini_vision" || img == nil {
				t.Errorf("unexpected Do result: img=%v prov=%q err=%v", img, prov, err)
			}
		}()
	}
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected singleflight fn executed strictly 1 time, got %d", got)
	}

	// Sequential Get hits cache.
	if img, prov, ok := cache.Get(key1); !ok || prov != "gemini_vision" || img == nil {
		t.Fatalf("expected Get cache hit, got ok=%v prov=%q", ok, prov)
	}

	// Eviction when exceeding maxSize=2.
	now = now.Add(time.Second)
	key2 := HashImageKey(makeCacheTestImg(32, 32, 2), false)
	key3 := HashImageKey(makeCacheTestImg(32, 32, 3), false)
	_, _, _, _ = cache.Do(context.Background(), key2, func(_ context.Context) (image.Image, string, error) {
		return makeCacheTestImg(32, 32, 2), "gemini_vision", nil
	})
	now = now.Add(time.Second)
	_, _, _, _ = cache.Do(context.Background(), key3, func(_ context.Context) (image.Image, string, error) {
		return makeCacheTestImg(32, 32, 3), "gemini_vision", nil
	})
	if _, _, ok := cache.Get(key1); ok {
		t.Fatal("expected oldest key1 to be evicted when maxSize=2 exceeded")
	}

	// TTL expiration.
	now = now.Add(15 * time.Minute)
	if _, _, ok := cache.Get(key3); ok {
		t.Fatal("expected key3 to expire after TTL")
	}

	// Tenant isolation & DeleteByOwner purge.
	sample := makeCacheTestImg(16, 16, 42)
	kAlice := HashScopedImageKey("user:alice", sample, false)
	kBob := HashScopedImageKey("user:bob", sample, false)
	if kAlice == kBob {
		t.Fatal("expected scoped SHA-256 keys to isolate tenants")
	}
	_, _, _, _ = cache.DoForOwner(context.Background(), "user:alice", kAlice, func(_ context.Context) (image.Image, string, error) {
		return sample, "gemini", nil
	})
	if _, _, ok := cache.Get(kAlice); !ok {
		t.Fatal("expected alice cache entry present before purge")
	}
	cache.DeleteByOwner("user:alice")
	if _, _, ok := cache.Get(kAlice); ok {
		t.Fatal("expected alice cache entry purged after DeleteByOwner")
	}
}
