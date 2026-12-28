// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-plugin-sql 2.6.0, src/commands.rs, src/error.rs and src/decode/sqlite.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package tauripluginsql

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/sqlx"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// loadOptions is LoadOptions.
type loadOptions struct{ autoCreate bool }

func (o *loadOptions) UnmarshalJSON(data []byte) error {
	o.autoCreate = true
	return plugincommand.DecodeStruct(data, "LoadOptions", plugincommand.Default("autoCreate", &o.autoCreate))
}

// jsonValue is a serde_json::Value that is bound to a query.
type jsonValue struct{ argument any }

func (v *jsonValue) UnmarshalJSON(data []byte) error {
	parsed, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	switch p := parsed.(type) {
	case nil:
		v.argument = nil
	case string:
		v.argument = p
	case int64:
		v.argument = float64(p)
	case uint64:
		v.argument = float64(p)
	case float64:
		v.argument = p
	default: // true, false, lists and objects are bound as JSON
		text, err := serdejson.Marshal(p)
		if err != nil {
			return err
		}
		v.argument = sqlx.JSON(text)
	}
	return nil
}

func (s *Instances) commands() map[string]plugincommand.Command {
	return map[string]plugincommand.Command{
		"load": func(c *plugincommand.Call) (any, error) {
			var db string
			// In 2.0–2.5 load takes only db and always creates a missing
			// database. Extra properties are ignored by the command macro.
			if s.loadWithoutOptions {
				if err := c.Args("db", &db); err != nil {
					return nil, err
				}
				return db, s.Load(db, true)
			}
			var options *loadOptions
			if err := c.Args("db", &db, "options", &options); err != nil {
				return nil, err
			}
			return db, s.Load(db, options == nil || options.autoCreate)
		},
		"close": func(c *plugincommand.Call) (any, error) {
			var db *string
			if err := c.Args("db", &db); err != nil {
				return nil, err
			}
			return true, s.Close(db)
		},
		"execute": func(c *plugincommand.Call) (any, error) {
			db, query, args, err := queryArgs(c)
			if err != nil {
				return nil, err
			}
			result, err := s.Execute(db, query, args...)
			var last any = result.LastInsertID
			switch scheme, _, _ := strings.Cut(db, ":"); scheme {
			case "postgres":
				last = nil
			case "mysql":
				last = uint64(result.LastInsertID)
			}
			return []any{result.RowsAffected, last}, err
		},
		"select": func(c *plugincommand.Call) (any, error) {
			db, query, args, err := queryArgs(c)
			if err != nil {
				return nil, err
			}
			json, err := s.selectJSON(db, query, args)
			return ipc.NewResponse(ipc.NewInvokeResponseBodyJSON(json)), err
		},
	}
}

func queryArgs(c *plugincommand.Call) (db, query string, args []any, err error) {
	var values []jsonValue
	if err := c.Args("db", &db, "query", &query, "values", &values); err != nil {
		return "", "", nil, err
	}
	args = make([]any, len(values))
	for i, v := range values {
		args[i] = v.argument
		if text, ok := v.argument.(sqlx.JSON); ok && strings.HasPrefix(db, "sqlite:") {
			args[i] = string(text)
		}
	}
	return db, query, args, nil
}

// Load is the command load.
func (s *Instances) Load(db string, autoCreate bool) error {
	pool, err := s.connect(db, autoCreate)
	if err != nil {
		return err
	}
	if err := s.migrate(db, pool); err != nil {
		pool.Close()
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if before := s.pools[db]; before != nil {
		before.Close()
	}
	s.pools[db] = pool
	return nil
}

func (s *Instances) migrate(db string, pool sqlx.Database) error {
	s.migrating.Lock()
	defer s.migrating.Unlock()
	migrations, ok := s.migrations[db]
	if !ok {
		return nil
	}
	delete(s.migrations, db)
	return pool.Migrate(migrations)
}

// Close is the command close. nil means all databases.
func (s *Instances) Close(db *string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if db != nil {
		pool, err := s.pool(*db)
		if err != nil {
			return err
		}
		pool.Close()
		return nil
	}
	for _, pool := range s.pools {
		pool.Close()
	}
	return nil
}

// Loaded reports whether a database is loaded and not closed.
func (s *Instances) Loaded(db string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	pool := s.pools[db]
	return pool != nil && !pool.IsClosed()
}

func (s *Instances) pool(db string) (sqlx.Database, error) {
	if pool := s.pools[db]; pool != nil {
		return pool, nil
	}
	return nil, errors.New("database " + db + " not loaded")
}

// Execute is the command execute.
func (s *Instances) Execute(db, query string, args ...any) (sqlx.Result, error) {
	return s.Run(db, sqlx.Query{SQL: query, Args: args})
}

// Select calls row for each row that a query gives.
func (s *Instances) Select(db, query string, args []any, row func(*sqlx.Row) error) error {
	_, err := s.Run(db, sqlx.Query{SQL: query, Args: args, Row: row})
	return err
}

// Run leases a connection from the same pool for pages and Go handlers.
func (s *Instances) Run(db string, q sqlx.Query) (sqlx.Result, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	pool, err := s.pool(db)
	if err != nil {
		return sqlx.Result{}, err
	}
	return pool.Run(q)
}

// selectJSON is the command select. A row is an object with the columns in their order. Of columns with the same name,
// the object has the value of the last one in the place of the first one.
func (s *Instances) selectJSON(db, query string, args []any) (string, error) {
	json := []byte{'['}
	var columns []string // of the names below
	var last []int
	var keys []string
	err := s.Select(db, query, args, func(row *sqlx.Row) error {
		if names := row.Columns(); keys == nil || !slices.Equal(names, columns) {
			columns, last, keys = names, nil, []string{}
			place := map[string]int{}
			for i, name := range names {
				if at, ok := place[name]; ok {
					last[at] = i
					continue
				}
				place[name] = len(last)
				last = append(last, i)
				keys = append(keys, serdejson.Quote(name)+":")
			}
		}
		if len(json) > 1 {
			json = append(json, ',')
		}
		json = append(json, '{')
		for i, key := range keys {
			if i > 0 {
				json = append(json, ',')
			}
			json = appendJSON(append(json, key...), row.Value(last[i]))
		}
		json = append(json, '}')
		return nil
	})
	return string(append(json, ']')), err
}

// appendJSON is to_json. Server drivers also expose unsigned integers, booleans and decoded JSON.
func appendJSON(json []byte, value any) []byte {
	switch v := value.(type) {
	case uint64:
		return strconv.AppendUint(json, v, 10)
	case bool:
		return strconv.AppendBool(json, v)
	case map[string]any, []any:
		if text, err := serdejson.Marshal(v); err == nil {
			return append(json, text...)
		}
	case int64:
		return strconv.AppendInt(json, v, 10)
	case float64:
		return append(json, serdejson.Float64(v)...)
	case string:
		if utf8.ValidString(v) {
			return append(json, serdejson.Quote(v)...)
		}
	case []byte:
		json = append(json, '[')
		for i, b := range v {
			if i > 0 {
				json = append(json, ',')
			}
			json = strconv.AppendUint(json, uint64(b), 10)
		}
		return append(json, ']')
	}
	return append(json, "null"...)
}
