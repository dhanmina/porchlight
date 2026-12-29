package app

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/dhanmina/porchlight/logs"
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
	errWrong = problemFor{400, "That is not the password."}
)

var errGone = problemFor{404, "This is not in Porchlight any more."}

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()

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
					logs.Error("page", r.Method+" "+r.URL.Path+" did not work", err)
					if store.IsFull(err) {
						code, err = 507, errors.New("The disk of Porchlight is full, so this was not saved.")
					} else {
						err = errors.New("That did not work. See why in Settings, Updates.")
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

	open("GET /api/hello", a.hello)
	open("POST /api/start", a.start)
	open("POST /api/login", a.login)
	open("POST /api/login/code", a.loginCode)
	private("POST /api/logout", a.logout)
	private("GET /api/devices", a.listDevices)
	private("DELETE /api/devices/{id}", a.signOutDevice)
	private("POST /api/second", a.startSecond)
	private("POST /api/second/code", a.proveSecond)
	private("POST /api/second/on", a.turnOnSecond)
	private("POST /api/second/spare", a.newSpare)
	private("POST /api/second/off", a.turnOffSecond)
	private("POST /api/password", a.changePassword)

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
	private("POST /api/away/okay", a.okayAway)
	private("GET /api/news", a.newsOf)
	private("POST /api/pause", a.pause)
	private("POST /api/problems/{id}/{do}", a.choose)
	private("POST /api/health/okay", a.seeHealth)
	private("POST /api/things/{id}/health", a.checkHealth)
	private("GET /api/details", a.details)
	private("PATCH /api/settings", a.changeSettings)
	private("POST /api/backup", a.askBackup)
	private("GET /api/backup/size", a.backupSize)
	private("GET /api/backup/{id}", a.sendBackup)
	private("PUT /api/backup/auto", a.setAutoBackup)
	private("DELETE /api/backup/auto", a.stopAutoBackup)
	private("POST /api/backup/auto/now", a.sendBackupNow)
	private("POST /api/backup/auto/okay", a.knowsSize)
	private("POST /api/move", a.goOn)
	open("POST /api/restore/use", a.useBackup) // these two ask who you are by themselves
	private("POST /api/restore/undo", a.undoRestore)
	mux.HandleFunc("POST /api/restore", limited(mostUpload, a.restore))
	private("POST /api/try", a.try)
	private("POST /api/look", a.look)
	private("POST /api/no", a.noThanks)
	private("POST /api/share", a.startShare)
	private("PATCH /api/share", a.changeShare)
	private("POST /api/proxmox", a.connectProxmox)
	private("GET /api/proxmox", a.listProxmox)
	private("DELETE /api/proxmox", a.disconnectProxmox)
	private("POST /api/telegram", a.connectTelegram)
	private("POST /api/telegram/code", a.telegramCode)
	private("POST /api/ways/{way}", a.connectWay)
	private("POST /api/ways/{way}/test", a.testWay)
	private("DELETE /api/ways/{way}", a.disconnectWay)
	private("GET /api/ways/ntfy/name", a.ntfyName)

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
	mux.HandleFunc("GET /healthz", a.healthy)
	mux.HandleFunc("GET /status/{link}", a.sharedPage)
	mux.HandleFunc("GET /status/figtree.woff2", sharedFont)
	mux.HandleFunc("GET /status/{link}/now", a.sharedNow)
	mux.HandleFunc("/status/", noSharedPage)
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
		logs.Warn("page", "could not write an answer", err)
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
		if !slices.Contains([]string{".js", ".svg", ".webmanifest"}, path.Ext(name)) {
			continue
		}
		text, _ := fs.ReadFile(files, name)
		pages[name] = pack(text)
		if path.Ext(name) == ".js" && name != "theme.js" {
			links += `<link rel="modulepreload" href="/` + Version + "/" + name + `" />`
		}
	}
	// The styles are in parts for us, and one file for the browser. A later part wins.
	var styles []byte
	parts, _ := fs.Glob(files, "css/*.css")
	for _, name := range parts {
		text, _ := fs.ReadFile(files, name)
		styles = append(append(styles, text...), '\n')
	}
	pages["style.css"] = pack(styles)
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
