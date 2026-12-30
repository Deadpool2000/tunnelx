package forward

import (
	"context"
	"io"
	"sync"
	"time"
)

const copyBufferSize = 32 * 1024

type closeWriter interface {
	CloseWrite() error
}

// BidirectionalCopy pipes bytes between a and b using bounded 32 KiB buffers,
// supporting half-close propagation, idle timeout, and context cancellation.
func BidirectionalCopy(ctx context.Context, a io.ReadWriteCloser, b io.ReadWriteCloser, idleTimeout time.Duration) error {
	defer a.Close()
	defer b.Close()

	copyCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Unblock blocked Reads/Writes when copyCtx is cancelled.
	doneWatch := make(chan struct{})
	defer close(doneWatch)
	go func() {
		select {
		case <-copyCtx.Done():
			_ = a.Close()
			_ = b.Close()
		case <-doneWatch:
		}
	}()

	var activityCh chan struct{}
	if idleTimeout > 0 {
		activityCh = make(chan struct{}, 1)
		go func() {
			timer := time.NewTimer(idleTimeout)
			defer timer.Stop()
			for {
				select {
				case <-copyCtx.Done():
					return
				case <-activityCh:
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					timer.Reset(idleTimeout)
				case <-timer.C:
					cancel()
					return
				}
			}
		}()
	}

	errCh := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)

	pipe := func(dst io.ReadWriteCloser, src io.ReadWriteCloser) {
		defer wg.Done()
		buf := make([]byte, copyBufferSize)
		for {
			n, rerr := src.Read(buf)
			if n > 0 {
				if activityCh != nil {
					select {
					case activityCh <- struct{}{}:
					default:
					}
				}
				written := 0
				for written < n {
					w, werr := dst.Write(buf[written:n])
					written += w
					if werr != nil {
						errCh <- werr
						return
					}
				}
			}
			if rerr != nil {
				if rerr == io.EOF {
					if cw, ok := dst.(closeWriter); ok {
						_ = cw.CloseWrite()
					}
					errCh <- nil
					return
				}
				errCh <- rerr
				return
			}
		}
	}

	go pipe(b, a)
	go pipe(a, b)

	wg.Wait()
	cancel()

	var firstErr error
	for i := 0; i < 2; i++ {
		if err := <-errCh; err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
