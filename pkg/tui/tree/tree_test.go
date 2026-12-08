package tree

import (
	"testing"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/xpath"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testStep = 3

func newTestTree() *Node {
	return NewTree(style.NewStyle(), testStep, DefaultGlyphs())
}

func testLines(buf *buffer.LinesBuf, lines ...string) *buffer.LinesBuf {
	if len(lines) == 0 {
		return nil
	}

	if buf == nil {
		buf = buffer.NewLinesBuf()
	} else {
		buf.Reset()
	}

	for _, line := range lines {
		buf.WriteLine1([]byte(line))
	}

	return buf
}

func addChild(parent *Node, path string, lines ...string) *Node {
	return parent.Child(xpath.New(path), 1, func(_ int, old *buffer.LinesBuf) *buffer.LinesBuf {
		return testLines(old, lines...)
	})
}

func viewString(n *Node) string {
	return buffer.LinesBufToStringForTests(n.Render())
}

func TestChild(t *testing.T) {
	t.Parallel()

	root := newTestTree()
	assert.Nil(t, root.content)
	assert.Empty(t, root.children)

	flake := addChild(root, "a", "a")
	branch := addChild(flake, "a/b", "b")
	leaf := addChild(branch, "a/b/c", "c")

	assert.Equal(t, xpath.New("a"), flake.xpath)
	assert.Equal(t, uint64(1), flake.contentVersion)
	assert.Len(t, root.children, 1)

	require.NotNil(t, root.state)

	for depth, node := range []*Node{root, flake, branch, leaf} {
		assert.Equal(t, depth, node.depth)
		assert.Same(t, root.state, node.state)
	}
}

func TestRenderFlakes(t *testing.T) {
	t.Parallel()

	root := newTestTree()
	empty := root.Render()
	require.NotNil(t, empty)
	assert.Zero(t, empty.Len())

	addChild(root, "a", "leaf-content")
	assert.Equal(t, "leaf-content", viewString(root))

	root.BeginFrame()
	addChild(root, "a", "ignored")
	assert.Equal(t, 1, root.Len())

	addChild(root, "b")
	addChild(root, "c", "c")

	assert.Equal(t, 3, root.Len())
	assert.Equal(t, "leaf-content\n\nc", viewString(root))
}

func assertFrameRows(t *testing.T, root *Node, expected, frame string) {
	t.Helper()

	assert.Equal(t, expected, viewString(root), frame)

	target := buffer.NewLinesBuf()
	target.WriteLine1([]byte("before"))
	root.WriteRenderTo(target)
	assert.Equal(t, "before\n"+expected, buffer.LinesBufToStringForTests(target), frame)
}

func TestRenderFrames(t *testing.T) {
	t.Parallel()

	const (
		midRows    = "flake\n├──branch\n│  more\n│  ╰──leaf\n│     detail\n╰──"
		lastPrefix = "flake\n╰──branch\n   more\n   ╰──"
	)

	root := newTestTree()
	calls := 0

	var firstLeaf *Node

	for _, tt := range []struct {
		name, text, rows    string
		version             uint64
		calls               int
		sibling, invalidate bool
	}{
		{name: "cold", text: "leaf", rows: midRows, version: 1, calls: 1, sibling: true},
		{name: "warm", text: "ignored", rows: midRows, version: 1, calls: 1, sibling: true},
		{name: "prefix change", rows: lastPrefix + "leaf\n      detail\n      edited", version: 1, calls: 1},
		{name: "version change", text: "updated", rows: lastPrefix + "updated\n      detail", version: 2, calls: 2},
		{name: "invalidation", text: "fresh", rows: lastPrefix + "fresh\n      detail", version: 2, calls: 3, invalidate: true},
	} {
		if tt.invalidate {
			root.InvalidateCache()
		}

		root.BeginFrame()
		flake := addChild(root, "f", "flake")
		branch := addChild(flake, "f/a", "branch", "more")

		leaf := branch.Child(xpath.New("f/a/leaf"), tt.version, func(depthWidth int, old *buffer.LinesBuf) *buffer.LinesBuf {
			calls++

			assert.Equal(t, 2*testStep, depthWidth)

			return testLines(old, tt.text, "detail")
		})
		if tt.sibling {
			addChild(flake, "f/b")
		}

		other := addChild(root, "g", "second")
		addChild(other, "g/a", "other")

		assertFrameRows(t, root, tt.rows+"\nsecond\n╰──other", tt.name)
		assert.Equal(t, tt.calls, calls, tt.name)
		assert.Equal(t, tt.version, leaf.contentVersion, tt.name)
		assert.Nil(t, branch.cacheEntry, tt.name)

		if firstLeaf == nil {
			firstLeaf = leaf

			// An unchanged key hides this edit; a prefix miss picks it up.
			require.NotNil(t, leaf.content)
			leaf.content.WriteLine1([]byte("edited"))
		}

		assert.Same(t, firstLeaf, leaf, tt.name)
	}
}

func TestReset(t *testing.T) {
	t.Parallel()

	root := newTestTree()
	flake := addChild(root, "a", "a")
	leaf := addChild(flake, "a/b", "b")
	addChild(root, "c", "c")

	rendered := root.Render()

	require.NotNil(t, leaf.cacheEntry)

	root.Reset()

	assert.Empty(t, root.children)
	assert.Same(t, rendered, root.Render())
	assert.Zero(t, rendered.Len())
	assert.Nil(t, leaf.content)
	assert.Nil(t, leaf.cacheEntry)
}

func TestInvalidateCache(t *testing.T) {
	t.Parallel()

	cachedNode := func() *Node { return &Node{cacheEntry: &CacheEntry{}} }
	active, activeChild, activePrev := cachedNode(), cachedNode(), cachedNode()
	dormant, dormantChild, dormantPrev := cachedNode(), cachedNode(), cachedNode()
	active.children, active.prevChildren = []*Node{activeChild}, []*Node{activePrev}
	dormant.children, dormant.prevChildren = []*Node{dormantChild}, []*Node{nil, dormantPrev}

	// A dormant node's current children are still walked as active.
	dormantChildPrev := cachedNode()
	dormantChild.prevChildren = []*Node{dormantChildPrev}

	root := newTestTree()
	root.children, root.prevChildren = []*Node{active}, []*Node{nil, dormant}
	gen := root.state.invalidateGen
	root.InvalidateCache()

	assert.Equal(t, gen+1, root.state.invalidateGen)
	assert.NotNil(t, activePrev.cacheEntry)
	assert.NotNil(t, dormantChildPrev.cacheEntry)

	for _, node := range []*Node{active, activeChild, dormant, dormantChild, dormantPrev} {
		assert.Nil(t, node.cacheEntry)
	}
}

func TestReset_NilSafe(t *testing.T) {
	t.Parallel()

	var n *Node

	assert.NotPanics(t, func() { n.Reset() })
}

func TestInvalidateCache_NilSafe(t *testing.T) {
	t.Parallel()

	var n *Node

	assert.NotPanics(t, func() { n.InvalidateCache() })
}

// TestApplyTheme_NonPositiveStepTreatedAsOne pins the step guard that keeps
// connector composition from panicking.
func TestApplyTheme_NonPositiveStepTreatedAsOne(t *testing.T) {
	t.Parallel()

	root := NewTree(style.NewStyle(), 0, DefaultGlyphs())

	assert.Equal(t, "├", string(root.treeStyle.connMid))
	assert.Equal(t, "│", string(root.treeStyle.indMid))
	assert.Equal(t, " ", string(root.treeStyle.indLast))
}

// TestDrainFreeList_ReleasesUnreusedNodes pins release of leftover prevChildren.
func TestDrainFreeList_ReleasesUnreusedNodes(t *testing.T) {
	t.Parallel()

	root := newTestTree()
	addChild(root, "a", "a")
	dropped := addChild(root, "b", "b")
	leaf := addChild(dropped, "b/c", "c")

	root.Render()

	entry := leaf.cacheEntry
	require.NotNil(t, entry)

	// Rebuild only one child: the other becomes an unreused prevChild.
	root.BeginFrame()
	addChild(root, "a", "a")

	root.DrainFreeList()

	assert.Empty(t, root.prevChildren, "DrainFreeList must release unreused nodes")
	assert.Nil(t, entry.content)
	assert.Equal(t, "a", viewString(root))
}

// TestNewTreeResetsPooledNodeState pins that a root node taken from nodePool
// never inherits state from its previous life. Without the reset, a node that
// was a child before (non-zero depth) makes a new root start at depth 1, which
// shifted every child depth by one depending on shuffled test order.
//
//nolint:paralleltest // seeds the shared node pool; t.Parallel() would let another test consume the seed
func TestNewTreeResetsPooledNodeState(t *testing.T) {
	stale := nodePool.Get().(*Node) //nolint:forcetypeassert // pool always returns *Node
	stale.depth = 7
	stale.depthWidth = 21
	stale.step = 3
	stale.contentVersion = 9
	stale.reuseIdx = 4
	stale.xpath = xpath.New("stale", "child")
	stale.children = append(stale.children, &Node{depth: 3})
	stale.prevChildren = append(stale.prevChildren, &Node{depth: 4})
	nodePool.Put(stale)

	root := newTestTree()

	assert.Equal(t, 0, root.depth)
	assert.Equal(t, 0, root.depthWidth)
	assert.Equal(t, 0, root.reuseIdx)
	assert.Equal(t, uint64(0), root.contentVersion)
	assert.Nil(t, root.content)
	assert.Nil(t, root.cacheEntry)
	assert.Empty(t, root.children)
	assert.Empty(t, root.prevChildren)
	assert.Equal(t, xpath.New(""), root.xpath)

	child := addChild(root, "a", "a")

	assert.Equal(t, 1, child.depth)
}

func TestResetForReuseKeepsSliceCapacity(t *testing.T) {
	t.Parallel()

	node := &Node{children: []*Node{{}}, prevChildren: []*Node{{}, {}}}
	node.resetForReuse()

	assert.Empty(t, node.children)
	assert.Empty(t, node.prevChildren)
	assert.Equal(t, 1, cap(node.children))
	assert.Equal(t, 2, cap(node.prevChildren))
}
