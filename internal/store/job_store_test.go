package store

import (
	"image"
	"testing"
	"time"

	"otzi-tattoo-api/internal/stencil"
)

func makeDummyPrepared(w, h int) *stencil.PreparedImage {
	return &stencil.PreparedImage{
		Source: image.NewNRGBA(image.Rect(0, 0, w, h)), // w*h*4 bytes
		Gray:   &stencil.GrayBuffer{Width: 10, Height: 10, Data: make([]uint8, 100)},
	}
}

func TestJobStoreEvictsOldestWhenMaxBytesExceeded(t *testing.T) {
	st := NewJobStore(10*time.Minute, 100)
	p1 := makeDummyPrepared(100, 100) // ~40,100 bytes
	p2 := makeDummyPrepared(100, 100)
	p3 := makeDummyPrepared(100, 100)

	budget := p1.ApproxBytes()*2 + 512
	st.SetMaxBytes(budget)

	id1 := st.Save(p1)
	time.Sleep(2 * time.Millisecond)
	id2 := st.Save(p2)
	time.Sleep(2 * time.Millisecond)
	id3 := st.Save(p3)

	if _, ok := st.Get(id1); ok {
		t.Fatal("expected oldest job (id1) to be evicted once memory budget exceeded")
	}
	if _, ok := st.Get(id2); !ok {
		t.Fatal("expected second job (id2) to remain cached")
	}
	if _, ok := st.Get(id3); !ok {
		t.Fatal("expected newest job (id3) to remain cached")
	}

	count, totalBytes := st.Stats()
	if count != 2 {
		t.Fatalf("expected 2 cached jobs, got %d", count)
	}
	if totalBytes > budget {
		t.Fatalf("expected retained bytes %d <= budget %d", totalBytes, budget)
	}
}

func TestJobStoreExpiresByTTL(t *testing.T) {
	st := NewJobStore(15*time.Millisecond, 10)
	id := st.Save(makeDummyPrepared(32, 32))

	if _, ok := st.Get(id); !ok {
		t.Fatal("expected job to be available before TTL expires")
	}

	time.Sleep(25 * time.Millisecond)
	if _, ok := st.Get(id); ok {
		t.Fatal("expected job to expire after TTL")
	}
}

func TestJobStoreOwnerIsolationAndPurge(t *testing.T) {
	st := NewJobStore(10*time.Minute, 10)
	id := st.SaveForOwner("user:usr_alice", makeDummyPrepared(32, 32))
	if len(id) < 20 {
		t.Fatalf("expected 128-bit job id, got %q", id)
	}

	if _, ok := st.GetForOwner(id, "user:usr_alice"); !ok {
		t.Fatal("expected owner alice to access her job")
	}
	if _, ok := st.GetForOwner(id, "user:usr_bob"); ok {
		t.Fatal("expected cross-user access by bob to be denied")
	}
	if _, ok := st.GetForOwner(id, ""); ok {
		t.Fatal("expected empty owner not to bypass owner-scoped job")
	}

	st.DeleteByOwner("user:usr_alice")
	if _, ok := st.GetForOwner(id, "user:usr_alice"); ok {
		t.Fatal("expected job to be purged after DeleteByOwner")
	}
}
