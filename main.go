// Porchlight watches your servers and websites, and tells you what is wrong in plain words.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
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
	syscall.Umask(0o077) // only the owner reads the files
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

	server := &http.Server{Addr: listen, Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10}
	go func() {
		<-ctx.Done()
		wait, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(wait)
	}()
	door, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	log.Println("Porchlight", version, "is on", listen)
	if err := server.Serve(&fairListener{Listener: door, open: map[string]int{}}); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	if err := app.takeNewPassword(); err != nil {
		log.Println("could not take the new password:", err)
	}
	if len(app.secrets.Watchers) > 0 {
		app.files.saveSecrets(app.secrets)
	}
	return app.store.close()
}

// newPassword is for someone who forgot the password. It works while Porchlight runs.
func newPassword(files Files) error {
	fmt.Print("New password (you will not see it): ")
	back := hideTyping(os.Stdin)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	back()
	fmt.Println()
	if err != nil && line == "" {
		return errors.New("Nothing was typed. With Docker, the command needs -it.")
	}
	hash, err := hashPassword(trimLine(line))
	if err != nil {
		return err
	}
	if err := writeFile(files.newPasswordFile(), []byte(hash+"\n")); err != nil {
		return err
	}
	fmt.Println("Done. Sign in with the new password. Every device was signed out.")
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
