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
	IsDomain = "domain"
	IsHealth = "health" // of a drive
	IsMany   = "many"   // things that broke in the same moment, only for the messages
	IsLost   = "lost"   // nobody can tell how something is
	IsWatch  = "watch"  // a device stopped watching Porchlight
)

// Of what is lost: which part we cannot see.
const (
	LostGone    = "gone"    // containers that Docker does not have any more
	LostDocker  = "docker"  // all containers, because the helper is silent
	LostProxmox = "proxmox" // all containers and VMs
)

// Part is one of many things that broke together.
type Part struct {
	ID   int64  `json:"id"` // of its own problem
	Name string `json:"name"`
	Over bool   `json:"over,omitempty"`
}

// Apart tells if this problem is not about one thing on the list.
func (p *Problem) Apart() bool {
	switch p.Kind {
	case IsBlind, IsSpace, IsGraph, IsBackup, IsMany, IsLost, IsWatch:
		return true
	}
	return false
}

// Finished tells if it is really over, and worth a message that says so.
func (p *Problem) Finished() bool {
	return p.End != 0 && !p.Paused && !p.Removed && !p.Allowed && !p.CanWait() && p.Kind != IsHealth && !(p.Flaps && p.Side == Stays) && p.Kind != IsCert && p.Kind != IsDomain
}

// CanWait is for what nobody has to fix today. It never makes a sound, and it comes by day.
func (p *Problem) CanWait() bool {
	switch p.Kind {
	case IsSlow, IsCPU, IsBackup, IsWatch:
		return true
	case IsCert, IsDomain:
		return p.Value > 1
	case IsHealth:
		return p.Side == Worn || p.Side == Used
	}
	return false
}

// Problem is one thing to fix. One problem is always one message.
type Problem struct {
	ID      int64    `json:"id"`
	Thing   string   `json:"thing"`
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Graph   string   `json:"graph,omitempty"` // which graph or drive
	Start   int64    `json:"start"`
	End     int64    `json:"end,omitempty"`
	Members []string `json:"members,omitempty"` // names of what stopped with it
	Why     string   `json:"why,omitempty"`
	Details []string `json:"details,omitempty"` // one line for each backup or drive
	Drives  []string `json:"drives,omitempty"`
	Clue    string   `json:"clue,omitempty"`
	Fix     string   `json:"fix,omitempty"`
	Value   float64  `json:"value,omitempty"`
	Limit   float64  `json:"limit,omitempty"`
	Side    string   `json:"side,omitempty"` // of a graph. Of a container: how it is down
	Known   bool     `json:"known"`
	By      string   `json:"by,omitempty"`  // who knows it, when a group gets the messages
	Tag     string   `json:"tag,omitempty"` // its buttons have this word in them
	Removed bool     `json:"removed,omitempty"`
	Paused  bool     `json:"paused,omitempty"`  // the owner is working on it
	Allowed bool     `json:"allowed,omitempty"` // the owner said it may be off
	Told    bool     `json:"told"`              // the last word was said

	Batch  int64  `json:"batch,omitempty"`  // the problem that tells about this one too
	Parts  []Part `json:"parts,omitempty"`  // of many
	Flaps  bool   `json:"flaps,omitempty"`  // it goes up and down
	Times  int    `json:"times,omitempty"`  // how often it went down since Start
	Steady int64  `json:"steady,omitempty"` // it works since then, but nobody trusts it yet
	Worse  bool   `json:"worse,omitempty"`  // the owner heard that it got worse

	RemindAt int64 `json:"remindAt,omitempty"` // somebody asked for one more message then
	Asked    int64 `json:"asked,omitempty"`    // when somebody pressed a button

	Messages map[string]Sent `json:"messages,omitempty"` // what each way said last
	Done     map[string]bool `json:"done,omitempty"`     // who knows that it is over
}

// How a container is down.
const (
	Stopped = "stopped"
	Loops   = "loops"
	Sick    = "sick"
	Stays   = "stays" // it went up and down, and then it stayed down
)

// Why a problem with the health of a drive is over.
const (
	EndGone  = "gone"
	EndReads = "reads"
	EndCalm  = "calm"
	EndFine  = "fine" // the drive says so itself
	EndOff   = "off"  // the owner does not want to know
)

// Ways to send a message.
const (
	Telegram = "telegram"
	Discord  = "discord"
	Ntfy     = "ntfy"
	Email    = "email"
)

var Ways = []string{Telegram, Discord, Ntfy, Email}

// Sent is what one way said last about a problem.
type Sent struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	At       int64  `json:"at"`
	Reminded int64  `json:"reminded,omitempty"`
	Back     bool   `json:"back,omitempty"` // it said that everything is fine again

	// Only for Telegram. The buttons are always under the newest message.
	Plain      string       `json:"plain,omitempty"` // the text without what a button added
	Again      string       `json:"again,omitempty"` // the last reminder
	AgainPlain string       `json:"againPlain,omitempty"`
	AgainText  string       `json:"againText,omitempty"`
	Old        []OldMessage `json:"old,omitempty"` // these still have buttons
}

// OldMessage gets its first words back, because a newer one has the buttons now.
type OldMessage struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

func (p *Problem) SetSent(way string, s Sent) {
	if p.Messages == nil {
		p.Messages = map[string]Sent{}
	}
	p.Messages[way] = s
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
