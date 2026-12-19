// Package parallel provides bounded worker execution for read-only planning.
package parallel

import (
	"sync"
	"sync/atomic"
)

// Workers returns the effective worker count, clamped to jobs.
func Workers(configured int64, jobs int) int {
	if jobs <= 0 {
		return 0
	}
	if configured <= 0 {
		return 1
	}
	if configured >= int64(jobs) {
		return jobs
	}
	return int(configured)
}

// ForEach runs fn(index) for every index in [0, jobs) up to workers at a time.
// The caller is responsible for deterministic result collection by index.
func ForEach(jobs, workers int, fn func(int)) {
	if jobs <= 0 {
		return
	}
	if workers > jobs {
		workers = jobs
	}
	if workers <= 1 {
		for index := 0; index < jobs; index++ {
			fn(index)
		}
		return
	}
	var next atomic.Int64
	var wait sync.WaitGroup
	wait.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func() {
			defer wait.Done()
			for {
				index := int(next.Add(1) - 1)
				if index >= jobs {
					return
				}
				fn(index)
			}
		}()
	}
	wait.Wait()
}
