package model

const BlindID = "porchlight"

// Kinds of problems.
const (
	IsDown   = "down"
	IsBlind  = "blind"
	IsSpace  = "space" // the disk of Porchlight itself
	IsDisk   = "disk"
	IsMemory = "memory"
	IsHeat   = "heat"
	IsCPU    = "cpu"
	IsSlow   = "slow"
	IsCert   = "cert"
	IsGraph  = "graph"
	IsGone   = "gone"
	IsBackup = "backup"
)

// Problem is one thing to fix. One problem is always one message.
type Problem struct {
	ID       int64    `json:"id"`
	Thing    string   `json:"thing"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Graph    string   `json:"graph,omitempty"` // which graph or drive
	Start    int64    `json:"start"`
	End      int64    `json:"end,omitempty"`
	Members  []string `json:"members,omitempty"` // names of what stopped with it
	Why      string   `json:"why,omitempty"`
	Details  []string `json:"details,omitempty"` // one line for each backup or drive
	Drives   []string `json:"drives,omitempty"`
	Clue     string   `json:"clue,omitempty"`
	Fix      string   `json:"fix,omitempty"`
	Value    float64  `json:"value,omitempty"`
	Limit    float64  `json:"limit,omitempty"`
	Side     string   `json:"side,omitempty"`
	Known    bool     `json:"known"`
	Removed  bool     `json:"removed,omitempty"`
	Paused   bool     `json:"paused,omitempty"`  // the owner is working on it
	Allowed  bool     `json:"allowed,omitempty"` // the owner said it may be off
	Message  int64    `json:"message,omitempty"` // the message in Telegram
	Sent     string   `json:"sent,omitempty"`    // what that message says now
	SentAt   int64    `json:"sentAt,omitempty"`
	Told     bool     `json:"told"` // the last word was said
	Reminded int64    `json:"reminded,omitempty"`
}

func (d Drive) Number(what string) *float64 {
	switch what {
	case "disk":
		return d.Disk
	case "heat":
		return d.Heat
	}
	return nil
}
