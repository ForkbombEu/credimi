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
// children it lists, each count as one visit, and so does every node Pay
// charges.
const MaxNodes = 100000

// PayDepth is how many levels below a node Pay charges: enough for a command
// item, its argument, a `when` or selector inside it, and the selector's
// text.
const PayDepth = 4

// payBytes is how many bytes of a scalar's value Pay charges as one visit
// more, for helpers that read or compare the text.
const payBytes = 64

// Guard is the state of one walk: the nodes on the current recursion path,
// after alias resolution (every node entered so far, for a walk that visits
// each node once), the visits left, and whether the walk ran out of them.
// The zero value is not usable; use New or NewOnce.
type Guard struct {
	path    map[*yaml.Node]struct{}
	budget  int
	once    bool
	stopped bool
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
	if node == nil {
		return false
	}
	if g.budget <= 0 {
		g.stopped = true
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

// Pay charges the work of reading node with helpers that scan it without
// entering it (a command item's argument, the mappings and texts inside it),
// however often the walk reads it: node and every node up to PayDepth levels
// below it, aliases resolved, count one visit each plus one per payBytes
// bytes of their value. It reports false, and the walk must stop, when the
// budget is spent; every later Enter and Pay is false too.
func (g *Guard) Pay(node *yaml.Node) bool {
	g.pay(node, PayDepth)
	if g.budget <= 0 {
		g.stopped = true
	}
	return !g.stopped
}

func (g *Guard) pay(node *yaml.Node, depth int) {
	for node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	if node == nil || g.budget <= 0 {
		return
	}
	g.budget -= 1 + len(node.Value)/payBytes
	if depth == 0 {
		return
	}
	for _, child := range node.Content {
		if g.budget <= 0 {
			return
		}
		g.pay(child, depth-1)
	}
}

// Stopped reports whether the walk ran out of budget: an Enter or Pay was
// refused, so the walk did not see every node.
func (g *Guard) Stopped() bool {
	return g.stopped
}
