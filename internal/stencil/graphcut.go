package stencil

import "math"

// solveGridMinCut solves an exact binary s-t Minimum Cut on a 4-connected 2D grid
// using Dinic's max-flow algorithm. Nodes with index in [0..w*h-1] reachable from
// the source after saturation belong to foreground (true).
func solveGridMinCut(w, h int, uFg, uBg, wH, wV []float64) []bool {
	n := w * h
	if w <= 0 || h <= 0 || len(uFg) != n || len(uBg) != n || len(wH) != n || len(wV) != n {
		return make([]bool, max(0, n))
	}

	src := n
	sink := n + 1
	numNodes := n + 2
	maxEdges := max(16, 6*n)

	head := make([]int32, numNodes)
	for i := range head {
		head[i] = -1
	}
	to := make([]int32, 0, maxEdges)
	edgeCap := make([]int32, 0, maxEdges)
	next := make([]int32, 0, maxEdges)

	addEdge := func(u, v int, cFwd, cRev int32) {
		e := int32(len(to))
		to = append(to, int32(v))
		edgeCap = append(edgeCap, cFwd)
		next = append(next, head[u])
		head[u] = e

		re := int32(len(to))
		to = append(to, int32(u))
		edgeCap = append(edgeCap, cRev)
		next = append(next, head[v])
		head[v] = re
	}

	const capScale = 256.0
	const maxCap = int32(1 << 28)

	// Shared terminal flow between uFg and uBg adds a constant to every cut and can be cancelled.
	for i := 0; i < n; i++ {
		diff := uFg[i] - uBg[i]
		if diff > 0 {
			c := min(maxCap, int32(math.Round(diff*capScale)))
			if c > 0 {
				addEdge(src, i, c, 0)
			}
		} else if diff < 0 {
			c := min(maxCap, int32(math.Round(-diff*capScale)))
			if c > 0 {
				addEdge(i, sink, c, 0)
			}
		}
	}

	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			u := row + x
			if x+1 < w {
				c := min(maxCap, max(int32(1), int32(math.Round(wH[u]*capScale))))
				addEdge(u, u+1, c, c)
			}
			if y+1 < h {
				c := min(maxCap, max(int32(1), int32(math.Round(wV[u]*capScale))))
				addEdge(u, u+w, c, c)
			}
		}
	}

	level := make([]int32, numNodes)
	queue := make([]int32, numNodes)
	iter := make([]int32, numNodes)

	bfs := func() bool {
		for i := range level {
			level[i] = -1
		}
		level[src] = 0
		qHead, qTail := 0, 0
		queue[qTail] = int32(src)
		qTail++
		for qHead < qTail {
			u := queue[qHead]
			qHead++
			nextLvl := level[u] + 1
			for e := head[u]; e != -1; e = next[e] {
				if edgeCap[e] <= 0 {
					continue
				}
				v := to[e]
				if level[v] == -1 {
					level[v] = nextLvl
					queue[qTail] = v
					qTail++
				}
			}
		}
		return level[sink] != -1
	}

	var dfs func(u, pushed int32) int32
	dfs = func(u, pushed int32) int32 {
		if pushed == 0 || u == int32(sink) {
			return pushed
		}
		for e := iter[u]; e != -1; e = next[e] {
			iter[u] = e
			v := to[e]
			if level[v] != level[u]+1 || edgeCap[e] <= 0 {
				continue
			}
			tr := dfs(v, min(pushed, edgeCap[e]))
			if tr == 0 {
				continue
			}
			edgeCap[e] -= tr
			edgeCap[e^1] += tr
			return tr
		}
		iter[u] = -1
		return 0
	}

	for phase := 0; phase < 512 && bfs(); phase++ {
		copy(iter, head)
		for dfs(int32(src), math.MaxInt32) > 0 {
		}
	}

	visited := make([]bool, numNodes)
	visited[src] = true
	qHead, qTail := 0, 0
	queue[qTail] = int32(src)
	qTail++
	for qHead < qTail {
		u := queue[qHead]
		qHead++
		for e := head[u]; e != -1; e = next[e] {
			if edgeCap[e] <= 0 {
				continue
			}
			v := to[e]
			if !visited[v] {
				visited[v] = true
				queue[qTail] = v
				qTail++
			}
		}
	}

	fg := make([]bool, n)
	for i := 0; i < n; i++ {
		fg[i] = visited[i]
	}
	return fg
}
