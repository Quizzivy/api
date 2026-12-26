// Package crash brings a panic from a goroutine back to the one that waits for
// it. A panic that no deferred call on its own goroutine recovers ends the
// process, whatever recovers further up.
package crash

import (
	"fmt"
	"runtime/debug"
	"sync"
)

// Relay carries the first panic of a group of goroutines to the one that waits
// for them. Its zero value is ready to use.
type Relay struct {
	mu    sync.Mutex
	first *Panic
}

// Panic is what a goroutine panicked with, and its stack at that moment.
type Panic struct {
	Value any
	Stack []byte
}

func (p *Panic) Error() string { return fmt.Sprintf("%v\n%s", p.Value, p.Stack) }

// Catch is deferred by each goroutine itself. When that goroutine panics, it
// keeps the panic for Raise and calls stop, if one is given, which ends the
// work beside it.
func (r *Relay) Catch(stop func()) {
	fault := recover()
	if fault == nil {
		return
	}
	r.keep(&Panic{Value: fault, Stack: debug.Stack()})
	if stop != nil {
		stop()
	}
}

func (r *Relay) keep(p *Panic) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first == nil {
		r.first = p
	}
}

// Raise panics with what Catch kept, if anything. It is called once every
// goroutine has ended.
func (r *Relay) Raise() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first != nil {
		panic(r.first)
	}
}
