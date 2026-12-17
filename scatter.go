package sop

import (
	"context"

	"golang.org/x/sync/errgroup"
)

// ScatterGather runs fn once per input, at most workers at a time, and returns
// the results in input order. workers <= 0 means one goroutine per input.
//
// The first error cancels the context passed to the remaining calls and is
// returned. Calls that have not started yet are skipped.
//
// fn is the unit of work, so it can be a local function, a call to a GPU, or a
// request to a worker on another machine. The caller decides where it runs.
func ScatterGather[In, Out any](ctx context.Context, workers int, inputs []In, fn func(context.Context, In) (Out, error)) ([]Out, error) {
	out := make([]Out, len(inputs))
	if len(inputs) == 0 {
		return out, nil
	}
	parent := ctx
	eg, ctx := errgroup.WithContext(ctx)
	if workers > 0 {
		eg.SetLimit(workers)
	}
	for i, in := range inputs {
		if ctx.Err() != nil {
			break
		}
		eg.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			r, err := fn(ctx, in)
			if err != nil {
				return err
			}
			out[i] = r
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
