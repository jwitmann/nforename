package parallel

import (
	"sync/atomic"
	"testing"
)

func TestWorkersClampsConfiguredCount(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		configured int64
		jobs       int
		want       int
	}{
		{configured: 4, jobs: 10, want: 4},
		{configured: 10, jobs: 3, want: 3},
		{configured: 0, jobs: 3, want: 1},
		{configured: 4, jobs: 0, want: 0},
	} {
		if got := Workers(test.configured, test.jobs); got != test.want {
			t.Errorf("Workers(%d, %d) = %d, want %d", test.configured, test.jobs, got, test.want)
		}
	}
}

func TestForEachRunsEveryIndexOnce(t *testing.T) {
	t.Parallel()

	const jobs = 64
	var counts [jobs]atomic.Int64
	ForEach(jobs, Workers(4, jobs), func(index int) {
		counts[index].Add(1)
	})
	for index := range counts {
		if got := counts[index].Load(); got != 1 {
			t.Errorf("index %d ran %d times, want 1", index, got)
		}
	}
}
