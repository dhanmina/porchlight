package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/dhanmina/porchlight/backup"
	"github.com/dhanmina/porchlight/check"
	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/model"
)

// Version comes from build.sh.
var Version = "dev"

// Serve runs until someone stops it.
func Serve(dir, listen string) error {
	leave, err := onlyOne(dir)
	if err != nil {
		return err
	}
	defer leave()
	crashed := keepCrash(dir)
	if restored, err := backup.Take(dir); err != nil {
		return err
	} else if restored {
		logs.Info("backup", "everything from the backup is back")
	}
	app, err := newApp(dir)
	if err != nil {
		return err
	}
	logs.In(app.settings.Location())
	app.waking = wakingUntil(check.Uptime(), time.Now())
	if err := app.makeUpdaterKey(); err != nil {
		return err
	}
	app.countUp(time.Now(), true, crashed)
	app.saveLetters()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go app.watch(ctx)
	go app.nightly(ctx)
	go app.sendBackups(ctx)
	go app.messenger(ctx)
	go app.listen(ctx)
	go app.updates(ctx)
	go app.study(ctx)
	go app.watchDomains(ctx)
	go app.lookAround(ctx)
	go lookForLeaks(ctx)

	restarts := false
	server := &http.Server{Addr: listen, Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10, ErrorLog: logs.Old("page")}
	go func() {
		select {
		case <-ctx.Done():
		case <-app.restart:
			restarts = true
			stop()
		}
		close(app.closing) // the helper waits for an answer all the time
		wait, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(wait)
	}()
	door, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	logs.Info("start", "Porchlight "+Version+" is on "+listen)
	if app.secrets.Password == "" && app.doorClosed() == "" {
		logs.Info("start", "it has no password yet, so open the page to choose one")
	}
	if err := server.Serve(&fairListener{Listener: door, open: map[string]int{}}); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	if err := app.takeNewPassword(); err != nil {
		logs.Warn("sign-in", "could not take the new password", err)
	}
	app.countUp(time.Now(), false, false)
	app.files.SaveSecrets(app.secrets)
	if err := app.store.Close(); err != nil || !restarts {
		return err
	}
	return ErrRestart
}

// NewPassword is for the first password, or for someone who forgot it. It works while Porchlight runs.
func NewPassword(files model.Files) error {
	_, secrets, known, err := files.Load()
	isNew := err == nil && !known && secrets.Password == ""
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
	if err := model.WriteFile(files.NewPasswordFile(), []byte(hash+"\n")); err != nil {
		return err
	}
	if isNew {
		fmt.Println("Done. Now start Porchlight and sign in.")
	} else {
		fmt.Println("Done. Sign in with the new password. Every device was signed out.")
		if secrets.Second != nil {
			fmt.Println("The code at sign-in is off now. Turn it on again in Settings, Password and backup.")
		}
	}
	return nil
}
