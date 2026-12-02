// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package yamlwalk bounds recursive walks over a yaml.v3 node graph. Aliases
// may point back at their own ancestor (yaml.v3 registers an anchor before
// its children, and decoding into a yaml.Node skips the "contains itself"
// check) or share subtrees exponentially, so a walk that follows aliases
// must neither recurse forever nor visit an unbounded number of nodes.
package yamlwalk

import "gopkg.in/yaml.v3"

// MaxNodes is the visit budget of one walk: a node a walk enters, and the
// children it lists, each count as one visit.
const MaxNodes = 100000

// Guard is the state of one walk: the nodes on the current recursion path,
// after alias resolution (every node entered so far, for a walk that visits
// each node once), and the visits left. The zero value is not usable; use
// New or NewOnce.
type Guard struct {
	path   map[*yaml.Node]struct{}
	budget int
	once   bool
}

// New returns the guard of one walk, with a budget of MaxNodes visits.
func New() *Guard {
	return &Guard{path: map[*yaml.Node]struct{}{}, budget: MaxNodes}
}

// NewOnce returns the guard of one walk that enters each node at most once,
// for a walk whose findings do not depend on how a node is reached: shared
// subtrees are walked once, so the walk stays linear in the document and
// does not spend its MaxNodes budget on aliases before reaching later nodes.
func NewOnce() *Guard {
	return &Guard{path: map[*yaml.Node]struct{}{}, budget: MaxNodes, once: true}
}

// Enter reports whether the walk may visit node: false when node is nil,
// already on the recursion path (an alias cycle, skipped silently), already
// entered by a NewOnce walk, or the budget is spent, after which every Enter
// is false and the walk unwinds. A true Enter puts node on the path and must
// be followed by Leave once its children are done.
func (g *Guard) Enter(node *yaml.Node) bool {
	if node == nil || g.budget <= 0 {
		return false
	}
	if _, seen := g.path[node]; seen {
		return false
	}
	g.budget -= 1 + len(node.Content)
	g.path[node] = struct{}{}
	return true
}

// Leave takes node off the recursion path; a NewOnce walk keeps it, so it is
// never entered again.
func (g *Guard) Leave(node *yaml.Node) {
	if !g.once {
		delete(g.path, node)
	}
}
