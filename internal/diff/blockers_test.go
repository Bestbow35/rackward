package diff

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// The blocklists' count stays until they are read again, and a source that
// failed keeps everything (decision 0211).
func TestBlockersCarry(t *testing.T) {
	prev := State{Blockers: []model.Blocker{{Source: "cs", Total: 2, Lists: &model.BlockLists{Total: 9}}, {Source: "old", Total: 1}}}
	run := func(res *correlate.Result, failed map[string]bool) []model.Blocker {
		d := &differ{prev: &prev, res: res, o: Options{Failed: failed}, next: map[string]*Device{}}
		var next State
		d.blockers(&next)
		return next.Blockers
	}
	got := run(&correlate.Result{Blockers: []model.Blocker{{Source: "cs", Total: 5}}}, nil)
	if len(got) != 1 || got[0].Total != 5 || got[0].Lists == nil || got[0].Lists.Total != 9 {
		t.Errorf("read without the lists: %+v", got)
	}
	if got = run(&correlate.Result{}, map[string]bool{"cs": true}); len(got) != 1 || got[0].Total != 2 {
		t.Errorf("failed: %+v", got)
	}
}
