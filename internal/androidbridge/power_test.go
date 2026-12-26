package androidbridge

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// TestActiveOverlap checks that a second stream extends the first stream's deadline.
func TestActiveOverlap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []bool
		l := activeLease{apply: func(gen int64, on bool) (activeReceipt, error) {
			calls = append(calls, on)
			return activeReceipt{gen, on, on}, nil
		}}
		l.touch()
		synctest.Wait()
		for range 3 {
			time.Sleep(20 * time.Second)
			l.touch()
			synctest.Wait()
			if !l.held() {
				t.Fatal("overlapping activity lost its lease")
			}
		}
		time.Sleep(activeIdle)
		synctest.Wait()
		if l.held() || len(calls) != 3 || !calls[0] || !calls[1] || calls[2] {
			t.Fatalf("unexpected transitions %v", calls)
		}
	})
}

// TestActiveLateAcquire checks that a reply after idle cannot confirm the next generation.
func TestActiveLateAcquire(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		resume := make(chan struct{})
		var generations []int64
		l := activeLease{apply: func(gen int64, on bool) (activeReceipt, error) {
			if on {
				generations = append(generations, gen)
				<-resume
			}
			return activeReceipt{gen, on, on}, nil
		}}
		l.touch()
		synctest.Wait()
		time.Sleep(activeIdle)
		l.touch()
		resume <- struct{}{}
		synctest.Wait()
		if l.held() || len(generations) != 2 || generations[1] <= generations[0] {
			t.Fatal("expired acquisition confirmed a new lease")
		}
		close(resume)
		synctest.Wait()
		if !l.held() {
			t.Fatal("fresh acquisition was discarded")
		}
		l.release()
		synctest.Wait()
	})
}

// TestActiveRecovery rejects partial, missing and stale receipts and retries failed cleanup.
func TestActiveRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		attempts, releases := 0, 0
		l := activeLease{apply: func(gen int64, on bool) (activeReceipt, error) {
			if !on {
				releases++
				if releases == 1 {
					return activeReceipt{}, context.DeadlineExceeded
				}
				return activeReceipt{Generation: gen}, nil
			}
			attempts++
			switch attempts {
			case 1:
				return activeReceipt{Generation: gen}, nil
			case 2:
				return activeReceipt{gen, true, false}, nil
			case 3:
				return activeReceipt{gen - 1, true, true}, nil
			case 4:
				return activeReceipt{}, context.DeadlineExceeded
			}
			return activeReceipt{gen, true, true}, nil
		}}
		l.touch()
		for range 4 {
			synctest.Wait()
			if l.held() {
				t.Fatal("unconfirmed acquisition reported as held")
			}
			time.Sleep(activeRetry)
		}
		synctest.Wait()
		if !l.held() {
			t.Fatal("no recovery after permission or timeout failure")
		}
		l.release()
		synctest.Wait()
		time.Sleep(activeRetry)
		synctest.Wait()
		if l.held() || releases != 2 {
			t.Fatal("failed release was not retried")
		}
	})
}

// TestActiveStopDuringRenewal blocks a plugin reply across shutdown and a new stream.
func TestActiveStopDuringRenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		resume := make(chan struct{})
		var calls []bool
		l := activeLease{apply: func(gen int64, on bool) (activeReceipt, error) {
			calls = append(calls, on)
			if len(calls) == 2 || len(calls) == 3 {
				<-resume
			}
			return activeReceipt{gen, on, on}, nil
		}}
		l.touch()
		for range 3 {
			time.Sleep(20 * time.Second)
			l.touch()
		}
		synctest.Wait()
		l.release()
		if l.held() {
			t.Fatal("stop left a confirmed lease")
		}
		resume <- struct{}{}
		synctest.Wait()
		if l.held() || len(calls) != 3 || calls[2] {
			t.Fatal("late renewal survived stop")
		}
		l.touch()
		close(resume)
		synctest.Wait()
		if !l.held() || len(calls) != 4 || !calls[3] {
			t.Fatal("delayed release lost new activity")
		}
		l.release()
		synctest.Wait()
	})
}
