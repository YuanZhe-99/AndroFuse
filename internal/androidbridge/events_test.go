package androidbridge

import (
	"slices"
	"testing"
	"testing/synctest"
)

// TestLatestEvent models a blocked native request while Android delivers stop and resume.
func TestLatestEvent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wait := make(chan struct{})
		var seen []int
		post := latestEvent(func(state int) { seen = append(seen, state); <-wait })
		post(1)
		synctest.Wait()
		for n := 2; n <= 1000; n++ {
			post(n)
		}
		synctest.Wait()
		if !slices.Equal(seen, []int{1}) {
			t.Fatal("overlapping lifecycle workers")
		}
		close(wait)
		synctest.Wait()
		post(1001)
		synctest.Wait()
		if !slices.Equal(seen, []int{1, 1000, 1001}) {
			t.Fatal("lost the newest lifecycle state", seen)
		}
	})
}
