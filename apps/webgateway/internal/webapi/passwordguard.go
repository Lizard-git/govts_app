package webapi

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Every server password typed on the login page costs a Sonoryx handshake
// from the gateway's own address, and Sonoryx limits handshakes per address
// (60 a minute). The guard keeps password guessing well under that limit, so
// one visitor guessing cannot close the server to every web user.
const (
	passwordFreeFailures = 3                // refused passwords before an address waits
	passwordLockStart    = 30 * time.Second // the first wait, doubled on each further failure
	passwordLockMax      = 15 * time.Minute
	passwordBusyWait     = time.Second // an address already waiting for Sonoryx's answer
	passwordForget       = time.Hour   // an address with no failure for this long starts afresh
	passwordHosts        = 4096
)

type passwordOutcome int

const (
	passwordUnknown  passwordOutcome = iota // no answer from Sonoryx about the password
	passwordRefused                         // Sonoryx refused or required the password
	passwordAccepted                        // Sonoryx admitted the session
)

type passwordFailures struct {
	count       int
	until, last time.Time
	// checking is set while one password of this address awaits Sonoryx's
	// answer: parallel requests would otherwise all pass before the first
	// refusal is counted.
	checking bool
}

type passwordGuard struct {
	mu        sync.Mutex
	hosts     map[string]passwordFailures
	nextPrune time.Time
	// budget is the gateway-wide allowance of refused passwords, about ten a
	// minute. Once it is spent, addresses that already failed wait.
	budget *rate.Limiter
}

func newPasswordGuard() *passwordGuard {
	return &passwordGuard{hosts: make(map[string]passwordFailures), budget: rate.NewLimiter(rate.Every(6*time.Second), 20)}
}

// begin admits one password attempt of the address, or reports how long the
// address must wait. Each admitted attempt must be closed with finish.
func (g *passwordGuard) begin(host string, now time.Time) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneLocked(now)
	failures, known := g.hosts[host]
	switch {
	case known && failures.checking:
		return passwordBusyWait
	case known && failures.until.After(now):
		return failures.until.Sub(now)
	case g.budget.TokensAt(now) < 1 && (known || len(g.hosts) >= passwordHosts):
		return passwordLockStart
	case !known && len(g.hosts) >= passwordHosts:
		// A full table cannot follow this address; the budget still counts its refusals.
		return 0
	}
	failures.checking = true
	failures.last = now
	g.hosts[host] = failures
	return 0
}

// finish records Sonoryx's answer to a password admitted by begin.
func (g *passwordGuard) finish(host string, now time.Time, outcome passwordOutcome) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if outcome == passwordRefused {
		g.budget.AllowN(now, 1)
	}
	failures, known := g.hosts[host]
	if !known {
		return
	}
	failures.checking = false
	switch outcome {
	case passwordAccepted:
		delete(g.hosts, host)
		return
	case passwordRefused:
		failures.count++
		failures.last = now
		if extra := failures.count - passwordFreeFailures; extra > 0 {
			lock := passwordLockStart << min(extra-1, 5)
			failures.until = now.Add(min(lock, passwordLockMax))
		}
	}
	if failures.count == 0 {
		delete(g.hosts, host)
		return
	}
	g.hosts[host] = failures
}

func (g *passwordGuard) pruneLocked(now time.Time) {
	if now.Before(g.nextPrune) {
		return
	}
	for host, failures := range g.hosts {
		if !failures.checking && now.Sub(failures.last) > passwordForget && !failures.until.After(now) {
			delete(g.hosts, host)
		}
	}
	g.nextPrune = now.Add(time.Minute)
}
