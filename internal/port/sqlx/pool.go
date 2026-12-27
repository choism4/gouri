// Copyright (c) 2020 LaunchBadge, LLC
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from sqlx-core 0.8.6, src/pool/connection.rs, src/pool/inner.rs and src/pool/options.rs, and from sqlx-sqlite
// 0.8.6, src/migrate.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"context"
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
type Pool struct{ *queue[*pooled] }

// queue keeps checked-out and idle connections in the same order as
// PoolInner. Holding the connection between queries preserves temporary
// tables, open transactions and prepared statements on that session.
type queue[T resource] struct {
	open      func(context.Context) (T, error)
	timeout   time.Duration
	permits   chan struct{}
	closing   sync.Mutex
	mu        sync.Mutex
	idle      []T
	closed    chan struct{}
	closeOnce sync.Once
}

type resource interface {
	times() *lifetime
	ping(context.Context) bool
	close()
}

type lifetime struct{ created, idleSince time.Time }

func (t *lifetime) times() *lifetime { return t }

type pooled struct {
	*connection
	lifetime
}

func (c *pooled) ping(context.Context) bool { return true }

func newQueue[T resource](open func(context.Context) (T, error)) *queue[T] {
	q := &queue[T]{open: open, timeout: acquireTimeout, permits: make(chan struct{}, maxConnections), closed: make(chan struct{})}
	for range maxConnections {
		q.permits <- struct{}{}
	}
	return q
}

func newPool(o *options) *Pool {
	return &Pool{newQueue(func(context.Context) (*pooled, error) {
		c, err := o.connect()
		if err != nil {
			return nil, err
		}
		return &pooled{connection: c}, nil
	})}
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
func (p *queue[T]) IsClosed() bool {
	select {
	case <-p.closed:
		return true
	default:
		return false
	}
}

func (p *queue[T]) acquire() (T, error) {
	var zero T
	if p.IsClosed() {
		return zero, ErrPoolClosed
	}
	ctx, cancel := context.WithTimeout(context.Background(), p.timeout)
	defer cancel()
	select {
	case <-p.permits:
	case <-p.closed:
		return zero, ErrPoolClosed
	case <-ctx.Done():
		return zero, ErrPoolTimedOut
	}
	for {
		if p.IsClosed() {
			p.permits <- struct{}{}
			return zero, ErrPoolClosed
		}
		p.mu.Lock()
		if len(p.idle) == 0 {
			p.mu.Unlock()
			break
		}
		c := p.idle[0]
		p.idle[0] = zero
		p.idle = p.idle[1:]
		p.mu.Unlock()
		if time.Since(c.times().created) <= maxLifetime && c.ping(ctx) {
			return c, nil
		}
		c.close()
		if ctx.Err() != nil {
			p.permits <- struct{}{}
			return zero, ErrPoolTimedOut
		}
	}
	c, err := p.open(ctx)
	if err != nil {
		p.permits <- struct{}{}
		return zero, err
	}
	c.times().created = time.Now()
	return c, nil
}

func (p *queue[T]) release(c T) {
	defer func() { p.permits <- struct{}{} }()
	if p.IsClosed() || time.Since(c.times().created) > maxLifetime {
		c.close()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), p.timeout)
	defer cancel()
	if !c.ping(ctx) {
		c.close()
		return
	}
	c.times().idleSince = time.Now()
	p.mu.Lock()
	p.idle = append(p.idle, c)
	p.mu.Unlock()
}

// maintain closes the connections that nobody has used for a while.
func (p *queue[T]) maintain() {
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

func (p *queue[T]) closeOld(now time.Time) {
	p.mu.Lock()
	var old, fresh []T
	for _, c := range p.idle {
		if now.Sub(c.times().idleSince) > idleTimeout || now.Sub(c.times().created) > maxLifetime {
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
func (p *queue[T]) Close() {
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
func (p *Pool) Execute(query string, args ...any) (Result, error) {
	return p.Run(Query{SQL: query, Args: args})
}

// Select calls row for each row of the results of a query. The row is only valid until row returns.
func (p *Pool) Select(query string, args []any, row func(*Row) error) error {
	_, err := p.Run(Query{SQL: query, Args: args, Row: row})
	return err
}

func (p *Pool) Run(q Query) (Result, error) {
	c, err := p.acquire()
	if err != nil {
		return Result{}, err
	}
	defer q.Return(func() { p.release(c) })
	if q.Args == nil {
		q.Args = []any{}
	}
	return c.run(q.SQL, q.Args, true, q.Row)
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
