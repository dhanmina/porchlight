package store

import (
	"encoding/json"

	"github.com/dhanmina/porchlight/model"
)

// Health gives what we know about every drive: the thing, the drive, its record.
func (s *Store) Health() (map[string]map[string]*model.Record, error) {
	rows, err := s.DB.Query("SELECT thing, id, data FROM health")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]*model.Record{}
	for rows.Next() {
		var thing, id, data string
		if err := rows.Scan(&thing, &id, &data); err != nil {
			return nil, err
		}
		r := &model.Record{}
		if json.Unmarshal([]byte(data), r) != nil {
			continue
		}
		if out[thing] == nil {
			out[thing] = map[string]*model.Record{}
		}
		out[thing][id] = r
	}
	return out, rows.Err()
}

func (s *Store) SaveHealth(thing, id string, r *model.Record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec("INSERT OR REPLACE INTO health VALUES (?, ?, ?)", thing, id, data)
	return err
}
