package app

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
)

// deviceName guesses a name from what the browser says about itself. It is only for the owner,
// to know which one to sign out.
func deviceName(agent string) string {
	find := func(names ...string) string {
		for i := 0; i < len(names); i += 2 {
			if strings.Contains(agent, names[i]) {
				return names[i+1]
			}
		}
		return ""
	}
	// Many browsers also say the name of another one, so the order matters.
	what := find("iPhone", "iPhone", "iPad", "iPad", "Android", "Android", "CrOS", "Chromebook", "Macintosh", "Mac", "Windows", "Windows", "Linux", "Linux")
	browser := find("Edg", "Edge", "OPR", "Opera", "SamsungBrowser", "Samsung Internet", "Firefox", "Firefox", "FxiOS", "Firefox", "CriOS", "Chrome", "Chrome", "Chrome", "Safari", "Safari")
	switch {
	case what == "" && browser == "":
		return "Another device"
	case what == "" || browser == "":
		return what + browser
	}
	return what + ", " + browser
}

// DeviceView is one line in the list of signed-in devices.
type DeviceView struct {
	ID   string `json:"id"`
	Name string `json:"name"` // empty when it signed in before Porchlight knew names
	Last int64  `json:"last"`
	Here bool   `json:"here"`
}

const idLength = 16 // of the hash, the page never needs all of it

func (a *App) listDevices(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	mine, list := a.session(r), []DeviceView{}
	for hash := range a.secrets.Sessions {
		d := a.secrets.Devices[hash]
		list = append(list, DeviceView{ID: hash[:min(idLength, len(hash))], Name: d.Name, Last: d.Last, Here: hash == mine})
	}
	slices.SortFunc(list, func(x, y DeviceView) int {
		if x.Here != y.Here {
			if x.Here {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(y.Last, x.Last), cmp.Compare(x.ID, y.ID))
	})
	return list, nil
}

// signOutDevice signs out one device, or all others. A lost phone also stops being a known one.
func (a *App) signOutDevice(w http.ResponseWriter, r *http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id, found := r.PathValue("id"), false
	mine := a.session(r)
	for hash := range a.secrets.Sessions {
		if hash == mine || id != "others" && !strings.HasPrefix(hash, id) {
			continue
		}
		found = true
		delete(a.secrets.Known, a.secrets.Devices[hash].Known)
		delete(a.secrets.Sessions, hash)
		delete(a.secrets.Devices, hash)
	}
	if !found && id != "others" || len(id) < 6 {
		return nil, problemFor{404, "That device is not signed in any more."}
	}
	return done, a.files.SaveSecrets(a.secrets)
}
