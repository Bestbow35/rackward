package api

import (
	"context"
	"net"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/safe"
)

// nameResolver says whether domain names resolve from the Rackward host, so
// a start page tile only opens on a name that leads somewhere (M11). Answers
// are cached for 10 minutes; each lookup has 1 s.
type nameResolver struct {
	mu     sync.Mutex
	cache  map[string]resolved
	lookup func(ctx context.Context, host string) ([]string, error)
}

type resolved struct {
	ok bool
	at time.Time
}

const resolveTTL = 10 * time.Minute

func newResolver() *nameResolver {
	return &nameResolver{cache: map[string]resolved{}, lookup: net.DefaultResolver.LookupHost}
}

func (r *nameResolver) check(ctx context.Context, names []string) map[string]bool {
	out := map[string]bool{}
	var todo []string
	now := time.Now()
	r.mu.Lock()
	for _, n := range names {
		if c, ok := r.cache[n]; ok && now.Sub(c.at) < resolveTTL {
			out[n] = c.ok
		} else if _, dup := out[n]; !dup {
			out[n] = false
			todo = append(todo, n)
		}
	}
	r.mu.Unlock()
	var wg safe.Group
	var mu sync.Mutex
	for _, n := range todo {
		wg.Go(func() {
			lctx, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			addrs, err := r.lookup(lctx, n)
			ok := err == nil && len(addrs) > 0
			mu.Lock()
			out[n] = ok
			mu.Unlock()
			r.mu.Lock()
			r.cache[n] = resolved{ok: ok, at: time.Now()}
			r.mu.Unlock()
		})
	}
	wg.Wait()
	return out
}
