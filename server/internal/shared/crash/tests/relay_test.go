package crash_test

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"quizzivy/internal/shared/crash"
)

func breakDown() { panic("a page's answer broke the decoder") }

// Fails when a panic of a goroutine ends the process, is lost, or does not say where it happened.
func TestAPanicComesBackToTheOneThatWaits(t *testing.T) {
	var relay crash.Relay
	var group sync.WaitGroup
	stopped := make(chan struct{})
	for i := range 3 {
		group.Go(func() {
			defer relay.Catch(func() { close(stopped) })
			if i == 1 {
				breakDown()
			}
			<-stopped
		})
	}
	group.Wait()
	defer func() {
		err, _ := recover().(error)
		var fault *crash.Panic
		if !errors.As(err, &fault) || fault.Value != "a page's answer broke the decoder" || !strings.Contains(err.Error(), "breakDown") {
			t.Errorf("the waiter was handed %v, want the panic with its own stack", err)
		}
	}()
	relay.Raise()
	t.Error("Raise returned")
}

func TestARelayThatCaughtNothingRaisesNothing(t *testing.T) {
	var relay crash.Relay
	func() { defer relay.Catch(func() { t.Error("work was stopped without a panic") }) }()
	relay.Raise()
}
