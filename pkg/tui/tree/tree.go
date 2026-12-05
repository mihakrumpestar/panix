// Package tree implements a retained-mode tree renderer with frame-based node
// reuse and per-leaf content caching. Child matches nodes by xpath position
// across frames; leaf content re-renders only when its version, generation,
// depth width, or prefix changes.
package tree

import (
	"strings"
	"sync"

	"github.com/mihakrumpestar/panix/pkg/buffer"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/mihakrumpestar/panix/pkg/xpath"
)

// maxPrefixBytes supports trees up to 32 levels deep with 3-byte connectors.
const maxPrefixBytes = 32 * 32

// nodePool recycles Node allocations across frames to avoid GC pressure.
var nodePool = sync.Pool{
	New: func() any {
		return &Node{}
	},
}

// treeState is shared by every node in a tree; only the root owns it.
type treeState struct {
	renderBuf *buffer.LinesBuf // reusable buffer for Render() output
	root      *Node            // back-pointer to root node (for root-only checks)

	// invalidateGen is incremented on InvalidateCache(). Nodes compare
	// their cacheGen against this to detect stale content lazily.
	invalidateGen uint64
}

// Node is a tree node that holds content, children, and rendering state.
// Non-root nodes share treeStyle and state via pointers (zero per-node overhead).
type Node struct {
	content        *buffer.LinesBuf // this node's content (set by calculate callback)
	children       []*Node          // child nodes (built by Child() calls)
	prevChildren   []*Node          // children from previous frame, available for reuse
	cacheEntry     *CacheEntry      // leaf-only: cached rendered output with prefix
	treeStyle      *treeStyle       // shared connector/indent byte slices
	state          *treeState       // shared tree state (root-only fields)
	xpath          xpath.Xpath      // unique path identifier for this node
	contentVersion uint64           // caller-provided version (triggers recalculate on change)
	cacheGen       uint64           // matches state.invalidateGen when content was last updated
	depth          int              // depth in tree (root=0, flake=1, cfg=2, ...)
	depthWidth     int              // indent width in columns (depth * step), used for cache invalidation
	step           int              // indent width per depth level (propagated from root)
	reuseIdx       int              // cursor into prevChildren for positional reuse in Child()
}

// CacheEntry stores the rendered output of a leaf node (content + prefix +
// connector). The entry is invalidated when any of its key fields change.
type CacheEntry struct {
	version uint64           // contentVersion when this entry was rendered
	fullKey uint64           // (prefixKey << 1) | isLastChild, encodes full path
	content *buffer.LinesBuf // rendered output: prefix + connector + node content
}

// treeStyle holds the pre-rendered byte slices for tree connectors and indents.
// Shared by all nodes in the tree (allocated once in NewTree).
type treeStyle struct {
	connMid  []byte // branch + horizontal run, styled
	connLast []byte // branch_last + horizontal run, styled
	indMid   []byte // vertical + spaces (continuation line indent), styled
	indLast  []byte // spaces (continuation line indent after last child), styled
}

// renderPrefix is stack scratch for accumulated indents and per-depth end offsets.
type renderPrefix struct {
	buf [maxPrefixBytes]byte
	end [32]int
}

// Glyphs carries the single-cell connector glyphs a theme supplies. Prefixes
// are composed from them so rendered width always equals the indent step.
type Glyphs struct {
	Branch     []byte // connector before a non-last child
	BranchLast []byte // connector before the last child
	Vertical   []byte // continuation glyph for a non-last parent
	Horizontal []byte // horizontal run inside the connectors
}

// DefaultGlyphs returns the default connectors (├ ╰ │ ─); with step 3 they
// compose to "├──", "╰──", "│  ", "   ".
func DefaultGlyphs() Glyphs {
	return Glyphs{
		Branch:     []byte("├"),
		BranchLast: []byte("╰"),
		Vertical:   []byte("│"),
		Horizontal: []byte("─"),
	}
}

// NewTree creates a tree root with the given style, indent step and glyphs.
// The root is the only node that owns treeState.renderBuf.
func NewTree(sty style.Style, step int, glyphs Glyphs) *Node {
	state := &treeState{
		renderBuf: buffer.NewLinesBuf(),
	}

	node := nodePool.Get().(*Node) //nolint:forcetypeassert // pool always returns *Node
	node.resetForReuse()
	node.treeStyle = &treeStyle{}
	node.step = step
	node.state = state
	state.root = node

	node.ApplyTheme(sty, glyphs)

	return node
}

// ApplyTheme re-renders the shared connector/indent bytes from sty, glyphs and
// the indent step, then invalidates all cached content. It is nil-safe and only
// meaningful on the root, which owns the shared treeStyle.
func (n *Node) ApplyTheme(sty style.Style, glyphs Glyphs) {
	if n == nil || n.treeStyle == nil {
		return
	}

	// The layout math uses n.step; guard the composed run against a
	// non-positive step so strings.Repeat never panics.
	step := max(n.step, 1)

	horizontal := strings.Repeat(string(glyphs.Horizontal), step-1)

	n.treeStyle.connMid = renderOneLine(sty, string(glyphs.Branch)+horizontal)
	n.treeStyle.connLast = renderOneLine(sty, string(glyphs.BranchLast)+horizontal)
	n.treeStyle.indMid = renderOneLine(sty, string(glyphs.Vertical)+strings.Repeat(" ", step-1))
	n.treeStyle.indLast = renderOneLine(sty, strings.Repeat(" ", step))

	n.InvalidateCache()
}

// BeginFrame saves each node's children to prevChildren and clears them for the
// next depth-first rebuild, where Child matches them by xpath position.
func (n *Node) BeginFrame() {
	n.beginFrameRecursive()
}

// Child finds or creates a child by xpath, reusing the node at the same
// previous-frame position when possible, and appends it in call order.
// calculate runs only on cache miss with the parent's depth width and the
// node's previous buffer (nil for new nodes); it should Reset and refill old to
// preserve capacity across frames.
func (n *Node) Child(childXp xpath.Xpath, version uint64, calculate func(depthWidth int, old *buffer.LinesBuf) *buffer.LinesBuf) *Node {
	state := n.state
	childDepth := n.depth + 1
	depthWidth := n.depth * n.step

	child := n.takePreviousChild(childXp)
	fresh := child == nil

	if fresh {
		child = nodePool.Get().(*Node) //nolint:forcetypeassert // pool always returns *Node
		child.resetForReuse()
		child.xpath = childXp
		child.step = n.step
		child.treeStyle = n.treeStyle
		child.state = state
	}

	child.depth = childDepth
	if fresh || child.contentVersion != version || child.cacheGen != state.invalidateGen || child.depthWidth != depthWidth {
		child.content = calculate(depthWidth, child.content)
		child.contentVersion = version
		child.cacheGen = state.invalidateGen
		child.depthWidth = depthWidth
	}

	n.children = append(n.children, child)

	return child
}

// Render renders this node's subtree into the shared tree render buffer and
// returns it. A node without children returns the buffer unchanged (nil when it
// has no tree state). Unreused nodes stay cached in prevChildren until Reset.
func (n *Node) Render() *buffer.LinesBuf {
	state := n.state
	if state == nil || len(n.children) == 0 {
		if state != nil {
			return state.renderBuf
		}

		return nil
	}

	state.renderBuf.Reset()
	n.WriteRenderTo(state.renderBuf)

	return state.renderBuf
}

// WriteRenderTo renders directly into target, avoiding an extra copy. Unreused
// nodes stay cached in prevChildren; call DrainFreeList to release them.
func (n *Node) WriteRenderTo(target *buffer.LinesBuf) {
	if len(n.children) == 0 {
		return
	}

	treeSty := n.treeStyle

	var prefix renderPrefix

	// Root children ("flakes") render without prefix; tree starts at their children.
	for _, flake := range n.children {
		if flake.content.Len() == 0 {
			target.EmptyLine()
		} else {
			target.AppendFrom(flake.content)
		}

		treeSty.renderChildren(flake.children, target, &prefix, 0, 0)
	}
}

// DrainFreeList releases all unreused nodes from prevChildren. Normally not
// needed: they stay cached for reuse across frames.
func (n *Node) DrainFreeList() {
	drainRoot(n.state)
}

// Reset releases all children and cached state. For root nodes, also resets
// the renderBuf. Safe to call on nil nodes.
func (n *Node) Reset() {
	if n == nil {
		return
	}

	releaseNodes(n.children)

	n.children = n.children[:0]
	if state := n.state; state != nil {
		drainRoot(state)

		if state.root == n {
			state.renderBuf.Reset()
		}
	}
}

// InvalidateCache bumps the generation and releases cached leaf content in both
// the active tree and dormant prevChildren, forcing a re-render next frame.
func (n *Node) InvalidateCache() {
	if n == nil || n.state == nil {
		return
	}

	state := n.state
	state.invalidateGen++

	releaseCacheEntries(n.children, false)
	releaseCacheEntries(n.prevChildren, true)
}

// releaseCacheEntries follows children as active and descends into prevChildren
// only from dormant nodes, whose slice can contain holes.
func releaseCacheEntries(nodes []*Node, dormant bool) {
	for _, node := range nodes {
		if dormant && node == nil {
			continue
		}

		releaseCacheEntry(node)
		releaseCacheEntries(node.children, false)

		if dormant {
			releaseCacheEntries(node.prevChildren, true)
		}
	}
}

// releaseCacheEntry releases a single node's cache entry.
func releaseCacheEntry(node *Node) {
	if node.cacheEntry != nil {
		if node.cacheEntry.content != nil {
			node.cacheEntry.content.Release()
			node.cacheEntry.content = nil
		}

		node.cacheEntry = nil
	}
}

// Len returns the number of children.
func (n *Node) Len() int { return len(n.children) }

func (n *Node) beginFrameRecursive() {
	// Swap in O(1): prevChildren keeps the old children for reuse and
	// children reuses the old prevChildren buffer, cleared for the rebuild.
	n.prevChildren, n.children = n.children, n.prevChildren
	n.children = n.children[:0]
	n.reuseIdx = 0

	for _, child := range n.prevChildren {
		child.beginFrameRecursive()
	}
}

func (n *Node) takePreviousChild(childXp xpath.Xpath) *Node {
	prev := n.prevChildren
	reuseIdx := n.reuseIdx

	// Fast path: stable structure matches positionally in O(1).
	if reuseIdx < len(prev) && prev[reuseIdx] != nil && prev[reuseIdx].xpath == childXp {
		child := prev[reuseIdx]
		prev[reuseIdx] = nil
		n.reuseIdx = reuseIdx + 1

		return child
	}

	for reuseIdx < len(prev) && prev[reuseIdx] == nil {
		reuseIdx++
	}

	n.reuseIdx = reuseIdx

	// Slow path: linear scan after a structural change.
	for i := reuseIdx; i < len(prev); i++ {
		if prev[i] != nil && prev[i].xpath == childXp {
			child := prev[i]
			prev[i] = nil

			return child
		}
	}

	return nil
}

// renderChildren extends the prefix for each child and its continuation lines.
func (s *treeStyle) renderChildren(
	children []*Node,
	buf *buffer.LinesBuf,
	prefix *renderPrefix,
	depth int,
	prefixKey uint64,
) {
	off := prefix.end[depth]

	for idx, child := range children {
		conn, indent := s.connMid, s.indMid
		fullKey := prefixKey << 1

		if idx == len(children)-1 {
			conn, indent = s.connLast, s.indLast
			fullKey |= 1
		}

		copy(prefix.buf[off:], indent)
		prefix.end[depth+1] = off + len(indent)
		child.renderNode(buf, prefix, depth+1, conn, fullKey)
	}
}

// renderNode renders this node and its subtree, applying the indent and
// connector prefix at each level. Leaves with state cache by content version
// and fullKey, the path's bitmask of last-child flags.
func (n *Node) renderNode(buf *buffer.LinesBuf, prefix *renderPrefix, depth int, conn []byte, fullKey uint64) {
	if len(n.children) == 0 && n.state != nil {
		n.renderLeaf(buf, prefix, depth, conn, fullKey)

		return
	}

	writeLines(n.content, buf, prefix, depth, conn)
	n.treeStyle.renderChildren(n.children, buf, prefix, depth, fullKey)
}

// renderLeaf renders a leaf through its cache, keyed by contentVersion and
// fullKey. A hit appends the pre-rendered content; a miss re-renders and caches it.
func (n *Node) renderLeaf(buf *buffer.LinesBuf, prefix *renderPrefix, depth int, conn []byte, fullKey uint64) {
	entry := n.cacheEntry

	if entry != nil && entry.version == n.contentVersion && entry.fullKey == fullKey {
		buf.AppendFrom(entry.content)

		return
	}

	if entry == nil {
		entry = &CacheEntry{}
		n.cacheEntry = entry
	} else {
		entry.content.Release()
	}

	entry.content = buffer.NewLinesBuf()
	writeLines(n.content, entry.content, prefix, depth, conn)
	entry.version = n.contentVersion
	entry.fullKey = fullKey
	buf.AppendFrom(entry.content)
}

// writeLines writes prefixed content into buf. The first line gets a connector;
// continuation lines get only the indent.
func writeLines(src, buf *buffer.LinesBuf, prefix *renderPrefix, depth int, conn []byte) {
	nLines := src.Len()
	pfx := prefix.buf[:prefix.end[depth-1]]

	if nLines == 0 {
		buf.WriteLine2(pfx, conn)

		return
	}

	buf.WriteLine3(pfx, conn, src.Line(0))

	if nLines > 1 {
		contPfx := prefix.buf[:prefix.end[depth]]
		for idx := 1; idx < nLines; idx++ {
			buf.WriteLine2(contPfx, src.Line(idx))
		}
	}
}

// releaseNodes recursively releases content and cache entries in the subtree.
func releaseNodes(children []*Node) {
	for _, child := range children {
		releaseNodes(child.children)
		child.releaseContent()
	}
}

// drainRoot releases unreused nodes from prevChildren at every level.
func drainRoot(state *treeState) {
	drainNodePrevChildren(state.root)
}

// drainNodePrevChildren recursively releases unreused nodes from prevChildren.
func drainNodePrevChildren(node *Node) {
	for _, child := range node.prevChildren {
		if child != nil {
			drainNodePrevChildren(child)
			child.releaseContent()
			nodePool.Put(child)
		}
	}

	node.prevChildren = node.prevChildren[:0]
}

func (n *Node) releaseContent() {
	if n.content != nil {
		n.content.Release()
		n.content = nil
	}

	releaseCacheEntry(n)
}

// resetForReuse zeros a pooled node while preserving its child slice capacities.
func (n *Node) resetForReuse() {
	*n = Node{children: n.children[:0], prevChildren: n.prevChildren[:0]}
}

// renderOneLine renders a single-line style and returns the first line as []byte.
func renderOneLine(s style.Style, content string) []byte {
	return s.RenderLine([]byte(content))
}
