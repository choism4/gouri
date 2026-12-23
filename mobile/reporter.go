//go:build mobilecheck && (ios || android)

// Original test fixture. Never link this signal interceptor into a shipping app.
package main

/*
#include <signal.h>
#ifdef __ANDROID__
#cgo android LDFLAGS: -llog
#include <android/log.h>
#endif

static void report_result(int ok) {
#ifdef __ANDROID__
    __android_log_write(ANDROID_LOG_INFO, "SignalProbe", ok ? "signal-ok" : "signal-failed");
#endif
}

// Test only one installation per process. After publication the saved actions
// are immutable, even if another thread is still returning from the handler.
static struct sigaction prior_segv, prior_bus;
static volatile sig_atomic_t observed;

static void report(int sig, siginfo_t *info, void *ctx) {
    const struct sigaction *old = sig == SIGBUS ? &prior_bus : &prior_segv;
    observed = sig;
    old->sa_sigaction(sig, info, ctx);
}

static int intercept(int sig, struct sigaction *prior) {
    if (sigaction(sig, NULL, prior) || prior->sa_handler == SIG_DFL ||
        prior->sa_handler == SIG_IGN || !(prior->sa_flags & SA_SIGINFO)) return 0;
    struct sigaction action = *prior;
    action.sa_flags |= SA_ONSTACK;
    action.sa_sigaction = report;
    return sigaction(sig, &action, NULL) == 0;
}

static int begin_reporter(void) {
    if (!intercept(SIGSEGV, &prior_segv)) return 0;
    if (intercept(SIGBUS, &prior_bus)) return 1;
    sigaction(SIGSEGV, &prior_segv, NULL);
    return 0;
}

static int restore(int sig, const struct sigaction *prior) {
    struct sigaction after;
    return !sigaction(sig, prior, NULL) && !sigaction(sig, NULL, &after) &&
           after.sa_sigaction == prior->sa_sigaction;
}

static int end_reporter(void) {
    int bus = restore(SIGBUS, &prior_bus);
    int segv = restore(SIGSEGV, &prior_segv);
    return bus && segv && (observed == SIGSEGV || observed == SIGBUS);
}
*/
import "C"

import (
	"runtime"
	"sync"
)

//go:noinline
func readForReporter(p *int) int { return *p }

func checkReporter() (ok bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if C.begin_reporter() == 0 {
		return false
	}
	defer func() {
		_, fault := recover().(runtime.Error)
		ok = C.end_reporter() != 0 && fault
		if ok {
			C.report_result(1)
		} else {
			C.report_result(0)
		}
	}()
	_ = readForReporter(nil)
	return false
}

func init() { reporterTest = sync.OnceValue(checkReporter) }
