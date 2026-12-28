package app

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/scripts"
	"github.com/dhanmina/porchlight/store"
	"github.com/dhanmina/porchlight/web"
)

// problemFor is an error the page can show as it is.
type problemFor struct {
	code int
	text string
}

func (p problemFor) Error() string { return p.text }

func bad(text string) error { return problemFor{400, text} }

var (
	errTries = problemFor{429, "Too many tries. Wait a minute."}
	errTaken = problemFor{403, "A password cannot be chosen here."}
)

var errGone = problemFor{404, "This is not in Porchlight any more."}

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	wrong := &guesses{}

	limited := func(most int64, h handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, most)
			data, err := h(w, r)
			w.Header().Set("Cache-Control", "no-store")
			if err != nil {
				code := 500
				var known problemFor
				if errors.As(err, &known) {
					code = known.code
				} else {
					// The words of the system can tell where files are, so they stay in the log.
					log.Println(r.Method, r.URL.Path+":", err)
					if store.IsFull(err) {
						code, err = 507, errors.New("The disk of Porchlight is full, so this was not saved.")
					} else {
						err = errors.New("That did not work. The log of Porchlight says why.")
					}
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(code)
				json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			if data != nil {
				w.Header().Set("Content-Type", "application/json")
				sendJSON(w, r, data)
			}
		}
	}
	answer := func(h handler) http.HandlerFunc { return limited(2<<20, h) }
	open := func(path string, h handler) { mux.HandleFunc(path, answer(h)) }
	// Everything else needs the password.
	private := func(path string, h handler) {
		mux.HandleFunc(path, answer(func(w http.ResponseWriter, r *http.Request) (any, error) {
			if !a.signedIn(r) {
				return nil, problemFor{401, "Sign in first."}
			}
			return h(w, r)
		}))
	}

	open("GET /api/hello", func(w http.ResponseWriter, r *http.Request) (any, error) {
		a.mu.Lock()
		isNew, closed := a.secrets.Password == "", a.doorClosed()
		theme := a.settings.Look.Theme
		a.mu.Unlock()
		return map[string]any{"new": isNew, "closed": closed, "signedIn": a.signedIn(r), "theme": theme}, nil
	})
	open("POST /api/start", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Password, Zone string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		a.mu.Lock()
		taken, closed := a.secrets.Password != "", a.doorClosed()
		a.mu.Unlock()
		if taken || closed != "" {
			return nil, errTaken
		}
		if !wrong.allow(r.RemoteAddr, time.Now()) {
			return nil, errTries
		}
		free, ok := hashSlot()
		if !ok {
			return nil, errTries
		}
		hash, err := hashPassword(in.Password)
		free()
		if err != nil {
			return nil, bad(err.Error())
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.secrets.Password != "" {
			return nil, errTaken
		}
		a.secrets.Password = hash
		if _, err := time.LoadLocation(in.Zone); err == nil && in.Zone != "" {
			a.settings.Zone = in.Zone
		}
		// A new Porchlight looks around by itself, so its first page is full.
		a.settings.Docker = model.Docker{Watch: true, New: true, First: true}
		a.learnHost(r)
		nudge(a.order)
		nudge(a.around)
		// The file also shows later that this Porchlight belongs to someone.
		if err := a.files.SaveSettings(a.settings); err != nil {
			return nil, err
		}
		return done, a.signIn(w, r)
	})
	open("POST /api/login", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Password string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		if !wrong.allow(r.RemoteAddr, time.Now()) {
			return nil, errTries
		}
		a.mu.Lock()
		err := a.takeNewPassword()
		hash := a.secrets.Password
		a.mu.Unlock()
		if err != nil {
			return nil, err
		}
		free, ok := hashSlot()
		if !ok {
			return nil, errTries
		}
		right := rightPassword(in.Password, hash)
		free()
		if !right {
			return nil, problemFor{401, "That is not the password."}
		}
		wrong.forget(r.RemoteAddr)
		a.typedPassword(in.Password, false)
		a.mu.Lock()
		defer a.mu.Unlock()
		return done, a.signIn(w, r)
	})
	private("POST /api/logout", func(w http.ResponseWriter, r *http.Request) (any, error) {
		c, _ := r.Cookie(cookieName)
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.secrets.Sessions, cookieHash(c.Value))
		http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1})
		return done, a.files.SaveSecrets(a.secrets)
	})
	private("POST /api/password", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Old, New string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		if !wrong.allow(r.RemoteAddr, time.Now()) {
			return nil, errTries
		}
		a.mu.Lock()
		old := a.secrets.Password
		a.mu.Unlock()
		free, ok := hashSlot()
		if !ok {
			return nil, errTries
		}
		defer free()
		if !rightPassword(in.Old, old) {
			return nil, bad("The old password is not right.")
		}
		wrong.forget(r.RemoteAddr)
		hash, err := hashPassword(in.New)
		if err != nil {
			return nil, bad(err.Error())
		}
		a.mu.Lock()
		a.secrets.Password, a.secrets.Sessions = hash, map[string]int64{}
		a.secrets.BackupKey = nil // it belongs to the old one
		err = a.signIn(w, r)
		a.mu.Unlock()
		if err == nil {
			a.typedPassword(in.New, true)
		}
		return done, err
	})

	private("GET /api/state", func(w http.ResponseWriter, r *http.Request) (any, error) { return a.view() })
	private("GET /api/things/{id}", a.oneThing)
	private("GET /api/history", a.historyFor)
	private("POST /api/things", a.addThings)
	private("PATCH /api/things/{id}", a.changeThing)
	private("DELETE /api/things/{id}", a.removeThing)
	private("POST /api/things/{id}/script", a.scriptFor)
	private("POST /api/things/{id}/clear", a.clearHistory)
	private("DELETE /api/things/{id}/drives/{drive}", a.forgetDrive)
	private("GET /api/containers", a.listContainers)
	private("POST /api/containers", a.chooseContainers)
	private("POST /api/here", a.watchHere)
	private("POST /api/order", a.reorder)
	private("POST /api/pause", a.pause)
	private("POST /api/problems/{id}/{do}", a.choose)
	private("POST /api/health/okay", a.seeHealth)
	private("POST /api/things/{id}/health", a.checkHealth)
	private("PATCH /api/settings", a.changeSettings)
	private("POST /api/backup", a.askBackup(wrong))
	private("GET /api/backup/size", a.backupSize)
	private("GET /api/backup/{id}", a.sendBackup)
	private("PUT /api/backup/auto", a.setAutoBackup(wrong))
	private("DELETE /api/backup/auto", a.stopAutoBackup)
	private("POST /api/backup/auto/now", a.sendBackupNow)
	private("POST /api/backup/auto/okay", a.knowsSize)
	private("POST /api/move", a.goOn)
	open("POST /api/restore/use", a.useBackup) // these two ask who you are by themselves
	private("POST /api/restore/undo", a.undoRestore)
	mux.HandleFunc("POST /api/restore", limited(mostUpload, a.restore(wrong)))
	private("POST /api/try", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var t model.Thing
		if err := read(r, &t); err != nil {
			return nil, err
		}
		t.Name = cmp.Or(t.Name, "try")
		if err := t.Check(); err != nil {
			return nil, bad(err.Error())
		}
		res := check.Thing(r.Context(), t)
		out := map[string]any{"ok": res.OK, "why": res.Why, "ms": res.MS, "address": t.Address}
		if t.Kind == model.KindWebsite && res.OK {
			out["title"] = check.PageTitle(r.Context(), t.Address)
		}
		a.mu.Lock()
		out["server"] = a.serverAt(check.HostOf(t))
		a.mu.Unlock()
		return out, nil
	})
	private("POST /api/look", a.look)
	private("POST /api/no", a.noThanks)
	private("POST /api/proxmox", a.connectProxmox)
	private("GET /api/proxmox", a.listProxmox)
	private("DELETE /api/proxmox", func(w http.ResponseWriter, r *http.Request) (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.secrets.Proxmox = ""
		if err := a.files.SaveSecrets(a.secrets); err != nil {
			return nil, err
		}
		return done, a.change(func(s *model.Settings) error {
			s.Proxmox = model.ProxmoxLink{}
			s.Things = slices.DeleteFunc(s.Things, func(t model.Thing) bool { return t.Kind == model.KindProxmox })
			return nil
		})
	})
	private("POST /api/telegram", a.connectTelegram)
	private("POST /api/telegram/code", a.telegramCode)
	private("POST /api/ways/{way}", a.connectWay)
	private("POST /api/ways/{way}/test", a.testWay)
	private("DELETE /api/ways/{way}", a.disconnectWay)
	private("GET /api/ways/ntfy/name", func(w http.ResponseWriter, r *http.Request) (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		return map[string]string{"name": a.secrets.Ntfy.Topic}, nil
	})

	private("POST /api/update", a.lookNow)
	private("POST /api/update/look", a.lookAgain)
	private("POST /api/update/now", a.updateNow)
	private("POST /api/update/seen", a.updateSeen)
	mux.HandleFunc("POST /updater", a.updaterTalks)
	private("DELETE /api/watchers/{name}", a.forgetWatcher)

	open("POST /api/report", a.takeReport)
	open("POST /api/health", a.takeHealth)
	mux.HandleFunc("GET /script/{key}", a.script)
	mux.HandleFunc("GET /watch.sh", func(w http.ResponseWriter, r *http.Request) { giveScript(w, r, scripts.Watch, "") })
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		checked, often := a.checked, time.Duration(a.settings.Often)*time.Second
		a.mu.Unlock()
		if !checked.IsZero() && time.Since(checked) > often+2*time.Minute {
			http.Error(w, "the checks stopped", 503)
			return
		}
		if err := a.noteWatcher(r, time.Now()); err != nil {
			log.Println("Could not save who watches:", err)
		}
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("/api/", http.NotFound)
	mux.HandleFunc("/", webPages())

	safe := http.NewCrossOriginProtection()
	return safe.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		mux.ServeHTTP(w, r)
	}))
}

var done = map[string]bool{"done": true}

func read(r *http.Request, into any) error {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		return bad("Porchlight did not understand that.")
	}
	return nil
}

// sendJSON packs what is big, because a page asks for it every few seconds.
func sendJSON(w http.ResponseWriter, r *http.Request, data any) {
	text, err := json.Marshal(data)
	if err != nil {
		log.Println("could not write an answer:", err)
		return
	}
	if len(text) < 1400 || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Write(text)
		return
	}
	w.Header().Set("Content-Encoding", "gzip")
	zip := packers.Get().(*gzip.Writer)
	defer packers.Put(zip)
	zip.Reset(w)
	zip.Write(text)
	zip.Close()
}

var packers = sync.Pool{New: func() any {
	zip, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return zip
}}

// webPages gives the files of the page. Every address without a file is the page itself.
func webPages() http.HandlerFunc {
	files := web.Files
	pages := map[string][]byte{} // text files, ready and packed
	links := ""
	names, _ := fs.Glob(files, "*")
	for _, name := range names {
		if !slices.Contains([]string{".js", ".css", ".svg", ".webmanifest"}, path.Ext(name)) {
			continue
		}
		text, _ := fs.ReadFile(files, name)
		pages[name] = pack(text)
		if path.Ext(name) == ".js" && name != "theme.js" {
			links += `<link rel="modulepreload" href="/` + Version + "/" + name + `" />`
		}
	}
	index, _ := fs.ReadFile(files, "index.html")
	index = bytes.ReplaceAll(index, []byte("VERSION"), []byte(Version))
	// The page asks for all its parts at once, not one after the other.
	index = pack(bytes.Replace(index, []byte("</head>"), []byte(links+"</head>"), 1))

	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		// Files are asked with the version in front, so an update never mixes old and new ones.
		name, exact := strings.CutPrefix(name, Version+"/")
		cache := "no-cache"
		if exact {
			cache = "public, max-age=31536000, immutable"
		}
		if text, ok := pages[name]; ok {
			w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
			w.Header().Set("Cache-Control", cache)
			sendPacked(w, r, text)
			return
		}
		_, err := fs.Stat(files, name)
		switch {
		case err != nil && slices.Contains([]string{".js", ".css"}, path.Ext(name)):
			http.NotFound(w, r) // a file of an older version
		case err != nil || name == "" || name == "index.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			sendPacked(w, r, index)
		default:
			w.Header().Set("Cache-Control", cache)
			http.ServeFileFS(w, r, files, name)
		}
	}
}

func pack(text []byte) []byte {
	var out bytes.Buffer
	zip, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
	zip.Write(text)
	zip.Close()
	return out.Bytes()
}

// sendPacked sends packed text, and unpacks it first for the few that cannot do that.
func sendPacked(w http.ResponseWriter, r *http.Request, text []byte) {
	w.Header().Set("Vary", "Accept-Encoding")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(text)))
		w.Write(text)
		return
	}
	if zip, err := gzip.NewReader(bytes.NewReader(text)); err == nil {
		io.Copy(w, zip)
	}
}
