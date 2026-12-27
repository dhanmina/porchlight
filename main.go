package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/dhanmina/porchlight/app"
	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/model"
)

func main() {
	log.SetFlags(log.LstdFlags)
	syscall.Umask(0o077) // only the owner reads the files
	dir := flag.String("data", env("PORCHLIGHT_DATA", "data"), "folder for the settings and the history")
	listen := flag.String("listen", env("PORCHLIGHT_LISTEN", ":8060"), "address and port of the page")
	flag.Parse()
	check.TelegramAPI = env("PORCHLIGHT_TELEGRAM", check.TelegramAPI)
	check.DiscordAPI = env("PORCHLIGHT_DISCORD", check.DiscordAPI)
	check.Registry = env("PORCHLIGHT_REGISTRY", check.Registry)
	check.NewsPage = env("PORCHLIGHT_NEWS", check.NewsPage)
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		log.Fatal(err)
	}
	var err error
	switch flag.Arg(0) {
	case "":
		err = app.Serve(*dir, *listen)
	case "password":
		err = app.NewPassword(model.Files{Dir: *dir})
	case "health":
		err = health(*listen)
	case "version":
		fmt.Println(app.Version)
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
