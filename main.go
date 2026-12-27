// Porchlight watches your servers and websites, and tells you what is wrong in plain words.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"
)

var version = "dev"

func main() {
	log.SetFlags(log.LstdFlags)
	dir := flag.String("data", env("PORCHLIGHT_DATA", "data"), "folder for the settings and the history")
	listen := flag.String("listen", env("PORCHLIGHT_LISTEN", ":8060"), "address and port of the page")
	flag.Parse()
	telegramAPI = env("PORCHLIGHT_TELEGRAM", telegramAPI)
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		log.Fatal(err)
	}
	var err error
	switch flag.Arg(0) {
	case "":
		err = serve(*dir, *listen)
	case "password":
		err = newPassword(Files{*dir})
	case "health":
		err = health(*listen)
	case "version":
		fmt.Println(version)
	default:
		err = fmt.Errorf("Porchlight does not know %q. Try: password, health, version", flag.Arg(0))
	}
	if err != nil {
		log.Fatal(err)
	}
}

func env(name, normal string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return normal
}

func serve(dir, listen string) error {
	app, err := newApp(dir)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go app.watch(ctx)
	go app.nightly(ctx)
	go app.messenger(ctx)
	go app.study(ctx)

	server := &http.Server{Addr: listen, Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		wait, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(wait)
	}()
	log.Println("Porchlight", version, "is on", listen)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	if len(app.secrets.Watchers) > 0 {
		app.files.saveSecrets(app.secrets)
	}
	return app.store.close()
}

// newPassword is for someone who forgot the password. It signs out every device.
func newPassword(files Files) error {
	_, secrets, err := files.load()
	if err != nil {
		return err
	}
	fmt.Print("New password: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return err
	}
	hash, err := hashPassword(trimLine(line))
	if err != nil {
		return err
	}
	secrets.Password, secrets.Sessions = hash, map[string]int64{}
	if err := files.saveSecrets(secrets); err != nil {
		return err
	}
	fmt.Println("Done. Restart Porchlight to use it.")
	return nil
}

// health is for Docker: is the page there, and are the checks still running?
func health(listen string) error {
	client := http.Client{Timeout: 5 * time.Second}
	if listen[0] == ':' {
		listen = "127.0.0.1" + listen
	}
	res, err := client.Get("http://" + listen + "/healthz")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("Porchlight stopped checking.")
	}
	return nil
}
