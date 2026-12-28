package model

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// SharePage is the page that other people can open without the password.
type SharePage struct {
	On     bool     `json:"on"`
	Title  string   `json:"title"`
	Link   string   `json:"link"` // the last part of its address, which nobody can guess
	Things []Shared `json:"things"`
	Note   string   `json:"note,omitempty"`
	Until  int64    `json:"until,omitempty"` // when the note goes away
	Seen   bool     `json:"seen,omitempty"`  // something was wrong since the note is there
}

// Shared is one thing on that page, with the name that others see.
type Shared struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"` // empty is the name that it has here
}

// NoteWorks is a note that goes away when everything works again.
const NoteWorks = -1

// NewShare has everything filled in, so one press is enough.
func NewShare(things []Thing) *SharePage {
	s := &SharePage{Title: "Our home", Link: NewLink(), Things: []Shared{}}
	for _, t := range things {
		if !t.IsServer() && t.Kind != KindContainer && t.Kind != KindInternet && !t.Hidden && !t.OkayOff {
			s.Things = append(s.Things, Shared{ID: t.ID})
		}
	}
	return s
}

// NewLink has 80 bits, so nobody finds it by trying.
func NewLink() string { return NewID(10) }

// check drops what is gone, and says what does not fit.
func (s *SharePage) check(things []Thing) error {
	seen := map[string]bool{}
	s.Things = slices.DeleteFunc(s.Things, func(x Shared) bool {
		known := slices.ContainsFunc(things, func(t Thing) bool { return t.ID == x.ID })
		double := seen[x.ID]
		seen[x.ID] = true
		return !known || double
	})
	if s.Things == nil {
		s.Things = []Shared{}
	}
	s.Title, s.Note = strings.TrimSpace(s.Title), strings.TrimSpace(s.Note)
	if n := utf8.RuneCountInString(s.Title); n < 1 || n > 40 {
		return errors.New("Give the page a title, up to 40 letters.")
	}
	if utf8.RuneCountInString(s.Note) > 200 {
		return errors.New("The note can have up to 200 letters.")
	}
	for i := range s.Things {
		s.Things[i].Name = strings.TrimSpace(s.Things[i].Name)
		if utf8.RuneCountInString(s.Things[i].Name) > 80 {
			return errors.New("A name can have up to 80 letters.")
		}
	}
	if s.Note == "" {
		s.Until, s.Seen = 0, false
	}
	return nil
}
