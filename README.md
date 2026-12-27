# Porchlight

It watches your servers and websites, and tells you what is wrong in plain words.

![The overview when one server is down, on a computer and on a phone](docs/overview.png)

I used two apps for this: one said what was down, the other said why. Porchlight is both in one, for our home.

- **One problem, one message.** When a server goes down, you hear about the server, not about every app on it. The same Telegram message changes when it is back.
- **A clue.** The message says what was unusual just before, like "memory was at 97%".
- **Your own note.** Write how to fix it once, and it comes with the message.
- **Graphs that say what changed.** "Fell from 38% to 17% at 3:50 AM" comes first, and the others are "As usual". Compare up to 3 in one graph, choose the colors, and get a message with your own number.
- **It finds your apps.** Choose a server or type an address, and it looks for Jellyfin, Home Assistant, Plex and others.
- **It starts with a past.** Proxmox already remembers the last month, so the graphs are full on the first day.
- **It works when your DNS does not.** If Pi-hole is down, you still get the message.
- **Every drive has its own row.** How full it is, how hot it is, and a message when it is gone.
- **It looks after your backups.** If you have backup jobs in Proxmox, it tells you when one failed or when a container is in no job.
- **Quiet when you want.** Quiet hours at night, a pause while you work on something, or "okay to be off".

![The graphs of every server, and one server opened on a phone](docs/graphs.png)

It can watch Proxmox containers and VMs, any Linux server, websites, ports, devices that answer a ping, and DNS servers like Pi-hole.

> This is a personal project. You are welcome to clone it or fork it, but I don't offer support or take requests.

## Install

You need Docker.

```
git clone https://github.com/dhanmina/porchlight.git
cd porchlight
docker compose up -d --build
```

Open `http://your-server:8060` and choose a password. Do it right away, because the first person to open it chooses. After an hour without a password, the page is closed, and only a command on the server can set one.

Keep it inside your home network or behind a VPN. For the outside, put it behind something that adds https. With http, someone on the same network can read your password while you sign in.

## Connect things

Everything is on the page, with the commands to copy:

- **Proxmox:** Add, then "Containers and VMs from Proxmox". The key can only look, not change anything.
- **A Linux server:** Add, then "A Linux server". A small script sends its numbers every minute.
- **Telegram:** Settings, then Telegram. You need your own bot, which is free.
- **If Porchlight itself stops:** Settings, then "Checks and history". Any other Linux device that is always on can watch it: a server, a Raspberry Pi, a NAS or a router.

## Your data

Everything is in the `data` folder: `settings.json`, `history.db`, three nightly copies, and `secrets.json` with the password hash, the Telegram token and the Proxmox key. Only root can open them. The token and the key are not encrypted, because Porchlight needs them to work by itself after a power cut. So whoever is root on your server can read them, and so can anyone who has a backup of that folder.

Forgot the password?

```
docker exec -it porchlight /porchlight password
```

It works while Porchlight runs, and signs out every device.

## Work on it

Porchlight is Go and plain JavaScript, with SQLite as its only package. You need Go 1.25 and a C compiler.

```
go test .
sh build.sh
./porchlight
```

`watch.go` decides what is down, `problem.go` decides what is one problem, `message.go` says it in words, and `telegram.go` keeps the messages right. `safety.go` has the locks: passwords, tries and connections. `store.go` writes the history and `history.go` reads it.

## License

[Apache 2.0](LICENSE). The font is [Figtree](web/figtree-license.txt), under the SIL Open Font License.
