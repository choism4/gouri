// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"cmp"
	"sync"
	"time"
)

// Not part of Tauri. The key script sends a call again as a message when its request to the custom scheme fails, and it
// cannot know whether the request was stopped before it came here or only its answer was lost. In the second case the
// command must not run again. So a document remembers which calls its requests have started.
//
// Each document has these limits. The answer of a finished call is kept for answerGrace, up to twice as
// long, and all of them together have at most maxKeptAnswers bytes. Beyond that a repeat is rejected, because the command has run. The names of maxStartedCalls
// calls are kept until the document ends. One more pushes out the call that finished first, and its repeat would run the
// command again: that takes a page which hears of a failure only after so many later calls. While so many calls run at
// the same time that none has finished, a further one is not remembered. The first two limits are those of
// ipc.DirectInflightTracker, which does the same for the requests of Gouri's own bridge. That one knows a call by another
// name and forgets it with its answer.
const (
	maxKeptAnswers  = 64 << 20
	maxStartedCalls = 1 << 12
	answerGrace     = 500 * time.Millisecond
)

type callName struct {
	callback uint32
	command  string
}

// startedCalls are the calls that the requests of one document have started. The zero value is ready.
type startedCalls struct {
	mu       sync.Mutex
	ended    bool
	calls    map[callName]*startedCall
	finished []*startedCall // the first one finished first
	stale    int            // how many of finished have lost their answer
	old      int            // how many of finished lose it when the timer fires, stale or more
	bytes    int            // of the answers in finished
	timer    *time.Timer    // nil if there are no answers
	grace    time.Duration  // answerGrace if it is 0, for tests
}

type startedCall struct {
	of       *startedCalls
	name     callName
	finished bool
	kept     bool
	answer   ProtocolReply
	repeat   func(ProtocolReply) // waits for the answer
}

// begin notes that a request starts a command. The result can be nil, which finish and forget accept.
func (s *startedCalls) begin(callback uint32, command string) *startedCall {
	c := &startedCall{of: s, name: callName{callback, command}}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return nil
	}
	for len(s.calls) >= maxStartedCalls {
		if len(s.finished) == 0 {
			return nil
		}
		s.dropFirst()
	}
	if s.calls == nil {
		s.calls = map[callName]*startedCall{}
	}
	s.calls[c.name] = c
	return c
}

// again answers a repeated message, now or when the command has finished. It is false if no request of the document has
// started this call.
func (s *startedCalls) again(callback uint32, command string, respond func(ProtocolReply)) bool {
	s.mu.Lock()
	c := s.calls[callName{callback, command}]
	if c == nil {
		s.mu.Unlock()
		return false
	}
	var answer ProtocolReply
	switch {
	case c.kept:
		answer = c.answer
	case c.finished:
		answer = refusedRepeat("the command ran, but its answer was lost and is no longer kept")
	case c.repeat != nil:
		answer = refusedRepeat("the command is still running, and another repeat of this call waits for its answer")
	default:
		c.repeat = respond
		s.mu.Unlock()
		return true
	}
	s.mu.Unlock()
	respond(answer)
	return true
}

func refusedRepeat(message string) ProtocolReply {
	return ProtocolReply{IsErr: true, Body: ProtocolBody{Data: jsonString(message)}}
}

// finish keeps the answer, without a copy, and gives it to the repeat that waits.
func (c *startedCall) finish(answer ProtocolReply) {
	if c == nil {
		return
	}
	s := c.of
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return
	}
	repeat := c.repeat
	c.repeat, c.finished = nil, true
	if len(s.finished) >= maxStartedCalls {
		s.dropFirst()
	}
	if s.bytes+len(answer.Body.Data) <= maxKeptAnswers {
		c.answer, c.kept = answer, true
		s.bytes += len(answer.Body.Data)
	}
	s.finished = append(s.finished, c)
	if s.timer == nil {
		s.timer = time.AfterFunc(cmp.Or(s.grace, answerGrace), s.expire)
	}
	s.mu.Unlock()
	if repeat != nil {
		repeat(answer)
	}
}

// forget takes back begin: the command has not run after all.
func (c *startedCall) forget() {
	if c == nil {
		return
	}
	s := c.of
	s.mu.Lock()
	repeat := c.repeat
	c.repeat = nil
	if s.calls[c.name] == c {
		delete(s.calls, c.name)
	}
	s.mu.Unlock()
	if repeat != nil {
		repeat(refusedRepeat("the command did not run, because the page moved to another window"))
	}
}

func (s *startedCalls) expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	for ; s.stale < s.old; s.stale++ {
		s.dropAnswer(s.finished[s.stale])
	}
	s.old, s.timer = len(s.finished), nil
	if s.stale < s.old {
		s.timer = time.AfterFunc(cmp.Or(s.grace, answerGrace), s.expire)
	}
}

// dropAnswer and dropFirst need the lock.
func (s *startedCalls) dropAnswer(c *startedCall) {
	s.bytes -= len(c.answer.Body.Data)
	c.answer, c.kept = ProtocolReply{}, false
}

func (s *startedCalls) dropFirst() {
	c := s.finished[0]
	s.finished[0] = nil
	s.finished = s.finished[1:]
	s.stale, s.old = max(0, s.stale-1), max(0, s.old-1)
	s.dropAnswer(c)
	if s.calls[c.name] == c { // a page can use a callback again
		delete(s.calls, c.name)
	}
}

// end drops everything, also a repeat that waits: nobody is left to hear the answer.
func (s *startedCalls) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
	for _, c := range s.calls {
		c.repeat, c.answer = nil, ProtocolReply{}
	}
	s.calls, s.finished, s.stale, s.old, s.bytes = nil, nil, 0, 0, 0
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}
