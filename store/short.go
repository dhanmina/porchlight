package store

import (
	"database/sql"
	"math"
	"strings"
)

// Every row of the history had the long name of its thing, and five numbers with 15 digits
// that nobody sees. Now a thing has a short number, and a value is a whole number: 41.7% is 417.

// parts says how many steps are in one.
var parts = map[string]float64{"ms": 10, "cpu": 10, "memory": 10, "disk": 100, "heat": 10}

// Columns are what a graph can show.
var Columns = map[string]string{"time": "ms", "cpu": "cpu", "memory": "memory", "disk": "disk", "heat": "heat"}

// short finds the number of a thing inside another question.
const (
	findNumber = "SELECT id FROM name WHERE thing = ?"
	short      = "(" + findNumber + ")"
)

const namesOfShort = "CREATE TABLE IF NOT EXISTS name (id INTEGER PRIMARY KEY, thing TEXT UNIQUE);"

// namesOfFirst is for a history in the first format. There a thing is its own number, so the
// same questions work for both.
const namesOfFirst = "CREATE TABLE IF NOT EXISTS name (id TEXT PRIMARY KEY, thing TEXT UNIQUE); INSERT OR IGNORE INTO name SELECT thing, thing FROM (SELECT DISTINCT thing FROM history);"

func (s *Store) small(column string, v *float64) any {
	switch {
	case v == nil || math.IsNaN(*v) || math.IsInf(*v, 0):
		return nil
	case s.first:
		return *v
	}
	return int64(math.Round(*v * parts[column]))
}

// column reads what small wrote.
func (s *Store) column(what string) string {
	name := Columns[what]
	switch {
	case s.first:
		return name
	case parts[name] == 100:
		return name + " / 100.0"
	}
	return name + " / 10.0"
}

// averages makes one row out of many.
func (s *Store) averages() string {
	list := []string{"avg(ms)", "avg(cpu)", "avg(memory)", "avg(disk)", "avg(heat)"}
	if !s.first {
		for i, one := range list {
			list[i] = "CAST(round(" + one + ") AS INTEGER)"
		}
	}
	return strings.Join(list, ", ")
}

// numberOf gives the number of a thing, and a new one gets its number here.
func (s *Store) numberOf(tx *sql.Tx, thing string) (any, error) {
	var id any
	add := "INSERT OR IGNORE INTO name (thing) VALUES (?1)"
	if s.first {
		add = "INSERT OR IGNORE INTO name VALUES (?1, ?1)"
	}
	if _, err := tx.Exec(add, thing); err != nil {
		return nil, err
	}
	err := tx.QueryRow(findNumber, thing).Scan(&id)
	if text, ok := id.([]byte); ok {
		id = string(text)
	}
	return id, err
}
