// Package mr (3rd): bounded-concurrency processing (inspired by go-zero's core/mr).
// Pure stdlib + generics, NO engine dependency. Slice-based API for safety
// (no goroutine leaks); preserves result order matching the input.
package mr

import "sync"

const defaultWorkers = 16

type options struct{ workers int }

// Option configures the number of workers.
type Option func(*options)

// WithWorkers sets the maximum number of goroutines.
func WithWorkers(n int) Option {
	return func(o *options) {
		if n > 0 {
			o.workers = n
		}
	}
}

func build(opts []Option) options {
	o := options{workers: defaultWorkers}
	for _, op := range opts {
		op(&o)
	}
	return o
}

// Finish runs all fns concurrently and returns the FIRST ERROR encountered (all fns run to completion).
func Finish(fns ...func() error) error {
	var wg sync.WaitGroup
	var once sync.Once
	var retErr error
	wg.Add(len(fns))
	for _, fn := range fns {
		fn := fn
		go func() {
			defer wg.Done()
			if err := fn(); err != nil {
				once.Do(func() { retErr = err })
			}
		}()
	}
	wg.Wait()
	return retErr
}

// ForEach processes each element with at most `workers` concurrent goroutines.
func ForEach[T any](items []T, each func(T), opts ...Option) {
	o := build(opts)
	sem := make(chan struct{}, o.workers)
	var wg sync.WaitGroup
	for _, it := range items {
		it := it
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			each(it)
		}()
	}
	wg.Wait()
}

// Map transforms each element in parallel, PRESERVING INPUT ORDER in the result.
func Map[T any, R any](items []T, mapper func(T) R, opts ...Option) []R {
	o := build(opts)
	out := make([]R, len(items))
	sem := make(chan struct{}, o.workers)
	var wg sync.WaitGroup
	for i := range items {
		i := i
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			out[i] = mapper(items[i]) // each goroutine writes its own index -> no lock needed
		}()
	}
	wg.Wait()
	return out
}

// MapError is like Map but with errors: returns the first error in input order.
func MapError[T any, R any](items []T, mapper func(T) (R, error), opts ...Option) ([]R, error) {
	o := build(opts)
	out := make([]R, len(items))
	errs := make([]error, len(items))
	sem := make(chan struct{}, o.workers)
	var wg sync.WaitGroup
	for i := range items {
		i := i
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			out[i], errs[i] = mapper(items[i])
		}()
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return out, e
		}
	}
	return out, nil
}

// MapReduce maps in parallel (preserving order) then reduces sequentially over the results.
func MapReduce[T any, U any, R any](items []T, mapper func(T) U, reducer func([]U) R, opts ...Option) R {
	return reducer(Map(items, mapper, opts...))
}
