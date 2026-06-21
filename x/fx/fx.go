// Package fx (3rd): functional-style data processing pipeline (inspired by go-zero's core/fx).
// Pure stdlib + generics, NO engine dependency.
//
// Stream is channel-based (lazy): each intermediate operator spawns a goroutine that reads
// from the upstream channel and writes to a downstream one. A terminal operator
// (ForEach/Reduce/Count/ToSlice/Done) MUST be called to drain the stream, otherwise upstream
// goroutines will block forever.
package fx

import "sync"

// Stream is a stream of elements of type T.
type Stream[T any] struct {
	source <-chan T
}

// From creates a stream from a generator function: the function writes elements into `source`.
func From[T any](generate func(source chan<- T)) Stream[T] {
	out := make(chan T)
	go func() {
		defer close(out)
		generate(out)
	}()
	return Stream[T]{source: out}
}

// Just creates a stream from the given values.
func Just[T any](items ...T) Stream[T] {
	out := make(chan T, len(items))
	for _, it := range items {
		out <- it
	}
	close(out)
	return Stream[T]{source: out}
}

// Filter keeps elements that satisfy pred.
func (s Stream[T]) Filter(pred func(T) bool) Stream[T] {
	out := make(chan T)
	go func() {
		defer close(out)
		for v := range s.source {
			if pred(v) {
				out <- v
			}
		}
	}()
	return Stream[T]{source: out}
}

// Map transforms elements of type T to type R (generic so it's a package-level function).
func Map[T any, R any](s Stream[T], fn func(T) R) Stream[R] {
	out := make(chan R)
	go func() {
		defer close(out)
		for v := range s.source {
			out <- fn(v)
		}
	}()
	return Stream[R]{source: out}
}

// MapParallel transforms elements in parallel (up to workers goroutines), ORDER IS NOT GUARANTEED.
func MapParallel[T any, R any](s Stream[T], fn func(T) R, workers int) Stream[R] {
	if workers <= 0 {
		workers = 16
	}
	out := make(chan R)
	go func() {
		defer close(out)
		sem := make(chan struct{}, workers)
		var wg sync.WaitGroup
		for v := range s.source {
			v := v
			sem <- struct{}{}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				out <- fn(v)
			}()
		}
		wg.Wait()
	}()
	return Stream[R]{source: out}
}

// ForEach (terminal) runs fn for each element, draining the stream.
func (s Stream[T]) ForEach(fn func(T)) {
	for v := range s.source {
		fn(v)
	}
}

// Reduce (terminal) folds elements starting from an initial value.
func (s Stream[T]) Reduce(init T, acc func(sum, item T) T) T {
	result := init
	for v := range s.source {
		result = acc(result, v)
	}
	return result
}

// Count (terminal) counts the number of elements.
func (s Stream[T]) Count() int {
	n := 0
	for range s.source {
		n++
	}
	return n
}

// ToSlice (terminal) collects all elements into a slice.
func (s Stream[T]) ToSlice() []T {
	var out []T
	for v := range s.source {
		out = append(out, v)
	}
	return out
}

// Done (terminal) drains the stream without doing anything (releases upstream goroutines).
func (s Stream[T]) Done() {
	for range s.source { //nolint:S108
	}
}
