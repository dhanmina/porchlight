package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/dhanmina/porchlight/app"
	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
	"github.com/dhanmina/porchlight/swap"
)

//go:embed NEWS.md
var notes string

func main() {
	app.Notes = notes
	log.SetFlags(log.LstdFlags)
	syscall.Umask(0o077) // only the owner reads the files
	dir := flag.String("data", env("PORCHLIGHT_DATA", "data"), "folder for the settings and the history")
	listen := flag.String("listen", env("PORCHLIGHT_LISTEN", ":8060"), "address and port of the page")
	flag.Parse()
	check.TelegramAPI = env("PORCHLIGHT_TELEGRAM", check.TelegramAPI)
	check.DiscordAPI = env("PORCHLIGHT_DISCORD", check.DiscordAPI)
	check.Registry = env("PORCHLIGHT_REGISTRY", check.Registry)
	check.NewsPage = env("PORCHLIGHT_NEWS", check.NewsPage)
	check.DomainList = env("PORCHLIGHT_DOMAINS", check.DomainList)
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		log.Fatal(err)
	}
	var err error
	switch flag.Arg(0) {
	case "":
		if err = app.Serve(*dir, *listen); errors.Is(err, app.ErrRestart) {
			err = syscall.Exec("/proc/self/exe", os.Args, os.Environ()) // the same program, with the restored data
		}
	case "password":
		err = app.NewPassword(model.Files{Dir: *dir})
	case "health":
		err = health(*listen)
	case "install":
		err = install(flag.Arg(1))
	case "updater":
		err = help()
	case "ask":
		err = askSelf(*dir, *listen, flag.Arg(1))
	case "swap":
		err = swapVersions(flag.Arg(1))
	case "version":
		fmt.Println(app.Version)
	default:
		err = fmt.Errorf("Porchlight does not know %q. Try: install, password, health, version", flag.Arg(0))
	}
	if err != nil {
		log.Fatal(err)
	}
}

// swapVersions runs in the image of a new version, for the helper on the server.
func swapVersions(id string) error {
	s := swap.Swapper{Socket: "/var/run/docker.sock", Data: "/data", Version: app.Version}
	var err error
	if id == "recover" {
		err = s.Recover(context.Background())
	} else {
		err = s.Swap(context.Background(), id)
	}
	if err != nil {
		// The helper reads one line.
		fmt.Println(strings.Join(strings.Fields(err.Error()), " "))
		os.Exit(1)
	}
	fmt.Println("done")
	return nil
}

// install runs once, in its own container, and starts Porchlight and its helper.
func install(port string) error {
	s := swap.Swapper{Socket: "/var/run/docker.sock", Version: app.Version}
	said, err := s.Install(context.Background(), port)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println(said)
	return nil
}

// help is the second container, which updates the first one.
func help() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := swap.Swapper{Socket: "/var/run/docker.sock", Version: app.Version}
	return s.Help(ctx)
}

// askSelf is how the helper talks to Porchlight, from inside Porchlight's container.
func askSelf(dir, listen, say string) error {
	data, err := os.ReadFile(filepath.Join(dir, "secrets.json"))
	if err != nil {
		return err
	}
	var secrets model.Secrets
	if err := json.Unmarshal(data, &secrets); err != nil {
		return err
	}
	answer, err := swap.Ask(listen, secrets.UpdateKey, say)
	fmt.Print(answer)
	return err
}

func env(name, normal string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return normal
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
