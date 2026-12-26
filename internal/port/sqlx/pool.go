// Copyright (c) 2020 LaunchBadge, LLC
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from sqlx-core 0.8.6, src/pool/connection.rs, src/pool/inner.rs and src/pool/options.rs, and from sqlx-sqlite
// 0.8.6, src/migrate.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"os"
	"sync"
	"time"
)

// The settings of a pool that nobody has changed.
const (
	maxConnections = 10
	acquireTimeout = 30 * time.Second
	idleTimeout    = 10 * time.Minute
	maxLifetime    = 30 * time.Minute
)

// Pool is Pool<Sqlite>. Each call takes the connection that has been idle for the longest time, or opens one if there are
// fewer than ten.
type Pool struct {
	options *options
	timeout time.Duration // of acquire
	permits chan struct{}

	closing   sync.Mutex // while close waits
	mu        sync.Mutex
	idle      []*pooled
	closed    chan struct{}
	closeOnce sync.Once
}

type pooled struct {
	*connection
	created, idleSince time.Time
}

func newPool(o *options) *Pool {
	p := &Pool{options: o, timeout: acquireTimeout, permits: make(chan struct{}, maxConnections), closed: make(chan struct{})}
	for range maxConnections {
		p.permits <- struct{}{}
	}
	return p
}

// Connect opens a database: an address that begins with "sqlite:". It opens a first connection to see whether that works.
// library is the path of SQLite, or empty for that of the system.
func Connect(address, library string) (*Pool, error) {
	o, err := parseOptions(address)
	if err != nil {
		return nil, err
	}
	o.library = library
	p := newPool(o)
	c, err := p.acquire()
	if err != nil {
		p.Close()
		return nil, err
	}
	p.release(c)
	go p.maintain()
	return p, nil
}

// IsClosed reports whether Close was called.
func (p *Pool) IsClosed() bool {
	select {
	case <-p.closed:
		return true
	default:
		return false
	}
}

func (p *Pool) acquire() (*pooled, error) {
	if p.IsClosed() {
		return nil, ErrPoolClosed
	}
	timer := time.NewTimer(p.timeout)
	defer timer.Stop()
	select {
	case <-p.permits:
	case <-p.closed:
		return nil, ErrPoolClosed
	case <-timer.C:
		return nil, ErrPoolTimedOut
	}
	if p.IsClosed() {
		p.permits <- struct{}{}
		return nil, ErrPoolClosed
	}
	p.mu.Lock()
	var c *pooled
	if len(p.idle) > 0 {
		c, p.idle = p.idle[0], p.idle[1:]
	}
	p.mu.Unlock()
	if c != nil {
		return c, nil
	}
	opened, err := p.options.connect()
	if err != nil {
		p.permits <- struct{}{}
		return nil, err
	}
	return &pooled{connection: opened, created: time.Now()}, nil
}

func (p *Pool) release(c *pooled) {
	defer func() { p.permits <- struct{}{} }()
	if p.IsClosed() || time.Since(c.created) > maxLifetime {
		c.close()
		return
	}
	c.idleSince = time.Now()
	p.mu.Lock()
	p.idle = append(p.idle, c)
	p.mu.Unlock()
}

// maintain closes the connections that nobody has used for a while.
func (p *Pool) maintain() {
	ticker := time.NewTicker(idleTimeout)
	defer ticker.Stop()
	for {
		select {
		case <-p.closed:
			return
		case now := <-ticker.C:
			p.closeOld(now)
		}
	}
}

func (p *Pool) closeOld(now time.Time) {
	p.mu.Lock()
	var old, fresh []*pooled
	for _, c := range p.idle {
		if now.Sub(c.idleSince) > idleTimeout || now.Sub(c.created) > maxLifetime {
			old = append(old, c)
		} else {
			fresh = append(fresh, c)
		}
	}
	p.idle = fresh
	p.mu.Unlock()
	for _, c := range old {
		c.close()
	}
}

// Close waits until the running queries are done, and closes the connections. The pool cannot be used after it.
func (p *Pool) Close() {
	p.closeOnce.Do(func() { close(p.closed) })
	p.closing.Lock()
	defer p.closing.Unlock()
	for range maxConnections {
		<-p.permits
	}
	p.mu.Lock()
	idle := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, c := range idle {
		c.close()
	}
	for range maxConnections {
		p.permits <- struct{}{}
	}
}

// Execute runs a query, which may have several statements. The arguments are nil, int64, float64, string or []byte.
func (p *Pool) Execute(query string, args ...any) (Result, error) { return p.run(query, args, nil) }

// Select calls row for each row of the results of a query. The row is only valid until row returns.
func (p *Pool) Select(query string, args []any, row func(*Row) error) error {
	_, err := p.run(query, args, row)
	return err
}

func (p *Pool) run(query string, args []any, row func(*Row) error) (Result, error) {
	c, err := p.acquire()
	if err != nil {
		return Result{}, err
	}
	defer p.release(c)
	if args == nil {
		args = []any{}
	}
	return c.run(query, args, true, row)
}

// DatabaseExists is Sqlite::database_exists.
func DatabaseExists(address string) (bool, error) {
	o, err := parseOptions(address)
	if err != nil {
		return false, err
	}
	if o.inMemory {
		return true, nil
	}
	_, err = os.Stat(o.filename)
	return err == nil, nil
}

// CreateDatabase is Sqlite::create_database.
func CreateDatabase(address, library string) error {
	o, err := parseOptions(address)
	if err != nil {
		return err
	}
	o.library, o.createIfMissing, o.wal = library, true, true
	c, err := o.connect()
	if err != nil {
		return err
	}
	c.close()
	return nil
}
