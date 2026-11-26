package managedproxy

// Community fork: a built-in "direct" exit node.
//
// The node is added to every store when it is read and removed again before
// the store is written, so sources.json never contains it and the official
// build can still read a profile used by this build. Selecting it routes the
// cage through the core's native direct outbound, which still follows the
// physical-interface binding, the egress gate and every network check. It is
// pinned to IPv4 like the exit checks.
//
// Upstream tests index into Sources and count nodes, so the node is left out
// of test binaries; this package's direct tests switch it back on.

import (
	"errors"
	"testing"
	"time"
)

const (
	DirectSourceID = "0000000000000000"
	DirectNodeID   = "000000000000000000000000"
	directName     = "直连（不使用代理）"
)

var directNodeEnabled = !testing.Testing()

var errDirectReadOnly = errors.New("内置的直连来源不能编辑或更新")

func directSource() Source {
	// Updated only gives the source list a sensible "updated" time.
	return Source{ID: DirectSourceID, Name: directName, Updated: time.Now(), Nodes: []Node{{
		ID: DirectNodeID, Name: directName, Type: "direct",
		Config: map[string]any{"name": DirectNodeID, "type": "direct", "udp": false, "ip-version": "ipv4"},
	}}}
}

// withDirect returns the sources with the built-in source first.
func withDirect(sources []Source) []Source {
	if !directNodeEnabled {
		return sources
	}
	out := make([]Source, 0, len(sources)+1)
	out = append(out, directSource())
	for _, src := range sources {
		if src.ID != DirectSourceID {
			out = append(out, src)
		}
	}
	return out
}

// withoutDirect returns the sources that are written to disk.
func withoutDirect(sources []Source) []Source {
	out := make([]Source, 0, len(sources))
	for _, src := range sources {
		if src.ID != DirectSourceID {
			out = append(out, src)
		}
	}
	return out
}
