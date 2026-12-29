// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlmysql

import (
	"container/list"

	"github.com/go-mysql-org/go-mysql/client"
)

// SQLx caches statements by text per physical connection. MySQL retains
// parameter types between executions, so this affects query results too.
type statements struct {
	capacity int
	byQuery  map[string]*list.Element
	order    list.List
}

type statement struct {
	*client.Stmt
	query string
}

func (c *connection) prepare(query string) (*client.Stmt, error) {
	if c.capacity == 0 {
		return c.Conn.Prepare(query)
	}
	if e := c.byQuery[query]; e != nil {
		c.order.MoveToFront(e)
		return e.Value.(statement).Stmt, nil
	}
	s, err := c.Conn.Prepare(query)
	if err != nil {
		return nil, err
	}
	if c.byQuery == nil {
		c.byQuery = make(map[string]*list.Element)
	}
	c.byQuery[query] = c.order.PushFront(statement{s, query})
	if c.order.Len() > c.capacity {
		old := c.order.Remove(c.order.Back()).(statement)
		delete(c.byQuery, old.query)
		if err := old.Close(); err != nil {
			return nil, err
		}
	}
	return s, nil
}
