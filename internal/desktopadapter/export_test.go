package desktopadapter

import (
	"time"

	"github.com/choism4/gouri/pkg/ipc"
)

// AnswerFirstWay has a direct request run until somebody has had the time to ask for its answer.
func (b *Bindings) AnswerFirstWay(window, id, command, origin string, answer ipc.ResponseEntry) {
	call := b.inflight.Begin(window, id, command, origin, func() {})
	time.AfterFunc(100*time.Millisecond, func() { b.inflight.Complete(call, answer) })
}

// AnsweredForTest and BesideForTest are parts of the way that a command takes.
var AnsweredForTest = answered

var TwiceForTest = twice

func (b *Bindings) BesideForTest(command string) bool { return b.beside(command) }

// HandoffsForTest says whether a direct request runs, or can still give its answer to a repeat.
func (b *Bindings) HandoffsForTest() bool { return b.inflight.HasActive() }
