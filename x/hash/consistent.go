// Package hash (3rd): consistent hashing ring (inspired by go-zero's core/hash) — distributes
// keys to nodes stably as nodes are added or removed. Pure stdlib (crc32), NO engine dependency.
package hash

import (
	"hash/crc32"
	"sort"
	"strconv"
	"sync"
)

const defaultReplicas = 100

// ConsistentHash is a consistent hash ring with virtual nodes for even distribution.
type ConsistentHash struct {
	mu       sync.RWMutex
	replicas int
	ring     []uint32          // virtual node hashes, sorted
	nodes    map[uint32]string // vnode hash -> real node name
	count    map[string]int    // vnode count per node (used by Remove)
}

// New creates a ring; replicas<=0 defaults to 100 vnodes/node.
func New(replicas int) *ConsistentHash {
	if replicas <= 0 {
		replicas = defaultReplicas
	}
	return &ConsistentHash{
		replicas: replicas,
		nodes:    make(map[uint32]string),
		count:    make(map[string]int),
	}
}

func hashKey(s string) uint32 { return crc32.ChecksumIEEE([]byte(s)) }

// Add adds a node (with `replicas` virtual nodes).
func (c *ConsistentHash) Add(node string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.count[node]; ok {
		return // already present
	}
	for i := 0; i < c.replicas; i++ {
		h := hashKey(node + "#" + strconv.Itoa(i))
		c.nodes[h] = node
		c.ring = append(c.ring, h)
	}
	c.count[node] = c.replicas
	sort.Slice(c.ring, func(i, j int) bool { return c.ring[i] < c.ring[j] })
}

// Remove removes a node and all its virtual nodes.
func (c *ConsistentHash) Remove(node string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.count[node]; !ok {
		return
	}
	kept := c.ring[:0]
	for _, h := range c.ring {
		if c.nodes[h] == node {
			delete(c.nodes, h)
			continue
		}
		kept = append(kept, h)
	}
	c.ring = kept
	delete(c.count, node)
}

// Get returns the node responsible for key (nearest vnode clockwise). ok=false if the ring is empty.
func (c *ConsistentHash) Get(key string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.ring) == 0 {
		return "", false
	}
	h := hashKey(key)
	idx := sort.Search(len(c.ring), func(i int) bool { return c.ring[i] >= h })
	if idx == len(c.ring) {
		idx = 0 // wrap around to the beginning
	}
	return c.nodes[c.ring[idx]], true
}
