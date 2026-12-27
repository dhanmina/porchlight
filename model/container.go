package model

// Container is what the helper tells about one container. Its settings and passwords stay in Docker.
type Container struct {
	Name   string `json:"name"`
	State  string `json:"state"`            // running, restarting, exited and others
	Health string `json:"health,omitempty"` // healthy, unhealthy or starting
	Exit   int    `json:"exit,omitempty"`   // how it ended
	Ends   int    `json:"ends,omitempty"`   // how often it ended in the last ten minutes
	Ports  []int  `json:"ports,omitempty"`  // open to the network
}

func (c Container) Runs() bool { return c.State == "running" || c.State == "restarting" }

// DockerNews is one look at Docker.
type DockerNews struct {
	Host   string      `json:"host"`
	Memory int64       `json:"memory"` // what Docker's server has, in bytes
	CPUs   int         `json:"cpus"`
	List   []Container `json:"list"`
}

// Docker is what the owner wants to hear about containers.
type Docker struct {
	Watch bool     `json:"watch"`
	New   bool     `json:"new"`             // also the ones that come later
	Left  []string `json:"left,omitempty"`  // not these
	Host  string   `json:"host,omitempty"`  // the address that people use for this server
	First bool     `json:"first,omitempty"` // a new install that has not looked around yet
	// Missing came back from a backup, and Docker did not have them so far.
	Missing []string `json:"missing,omitempty"`
}

// Restored is what came back from a backup. The page says it once.
type Restored struct {
	At         int64 `json:"at"` // when the backup was saved
	Things     int   `json:"things"`
	Containers int   `json:"containers"`
	Undone     bool  `json:"undone,omitempty"` // it is what was here before, from an undo
	New        bool  `json:"new,omitempty"`    // on a new Porchlight, so maybe the owner only tries it
}

// Found is what a new install found by itself. The page says it once.
type Found struct {
	At         int64 `json:"at"`
	Server     bool  `json:"server,omitempty"`
	Containers int   `json:"containers"`
	Apps       int   `json:"apps"`
}
