# Porchlight

It watches your servers and websites, and tells you what is wrong in plain words.

![The overview when one server is down, with two graphs above the servers, on a computer and on a phone](docs/overview-graphs-with-numbers.png)

I used two apps for this: one said what was down, the other said why. Porchlight is both in one, for our home.

- **One problem, one message.** When a server goes down, you hear about the server, not about every app on it. The same message changes when it is back.
- **A clue.** The message says what was unusual just before, like "memory was at 97%".
- **Messages your way.** Telegram, Discord, ntfy or email, and more than one if you want.
- **Your own note.** Write how to fix it once, and it comes with the message.
- **Graphs that say what changed.** "Fell from 38% to 17% at 3:50 AM" comes first, and the others are "As usual". Compare up to 3 in one graph, choose the colors, get a message with your own number, and put your favorites on the Overview.
- **It starts by itself.** Right after the install, it watches your server, its Docker containers and the apps on it. You only choose a password.
- **Docker containers.** You hear about it when one stops, restarts again and again, or is not healthy. A container and its website are one message, not two.
- **Domains that end.** It tells you 21 days before somebody has to renew the name of your website.
- **It finds your apps.** Choose a server or type an address, and it looks for Jellyfin, Home Assistant, Plex and others.
- **It starts with a past.** Proxmox already remembers the last month, so the graphs are full on the first day.
- **It works when your DNS does not.** If Pi-hole is down, you still get the message.
- **Every drive has its own row.** How full it is, how hot it is, and a message when it is gone.
- **It looks after your backups.** If you have backup jobs in Proxmox, it tells you when one failed or when a container is in no job.
- **It can update itself.** With one button, or at night. When a new version does not work, the old one comes back with everything in it.
- **Quiet when you want.** Quiet hours at night, a pause while you work on something, or "okay to be off".

![The graphs of every server, and one server opened on a phone](docs/graphs-soft-lines.png)

It can watch Docker containers beside it, Proxmox containers and VMs, any Linux server, websites, ports, devices that answer a ping, and DNS servers like Pi-hole.

> This is a personal project. You are welcome to clone it or fork it, but I don't offer support or take requests.

## Install

You need Docker, on a normal computer or on a 64-bit Raspberry Pi. Run this on it:

```
docker run --rm --pull always -v /var/run/docker.sock:/var/run/docker.sock ghcr.io/dhanmina/porchlight install
```

Open `http://your-server:8060` and choose a password. That's all. Porchlight then looks for what runs on that server and watches it. You can take away what you don't need.

If port 8060 is already used, it takes the next free one and tells you. You can also choose one yourself, like `install 9000`.

### Update it

When there is a new version, the settings icon says "Update ready". Press it, then "Update now", and the page shows each step. Or let it update itself at night. When a new version does not work, the old one comes back with everything in it.

No button there? Then Porchlight was installed without its helper. Run the install command once. It keeps your settings and history.

### What the command does

It starts two small containers. `porchlight` is the app. `porchlight-updater` is its helper: it is the only one that can talk to Docker, and it has no network. It puts a newer official version in place of the old one, and it tells the app how your containers are: their names, if they run, if they are healthy, and which ports they open. Never their settings or passwords. The app itself has no access to your Docker, and it cannot start or stop a container.

If you don't want the second one, install it like this. Then you update it by hand, and it cannot watch containers:

```
docker run -d --name porchlight --restart unless-stopped -p 8060:8060 -v porchlight:/data ghcr.io/dhanmina/porchlight
```

### With Docker Compose

```
mkdir porchlight && cd porchlight
curl -O https://raw.githubusercontent.com/dhanmina/porchlight/main/compose.yml
docker compose up -d
```

The button for updates is in it too.

### On the internet

Porchlight is made for a home network or a VPN. On a server that everybody can reach, use Docker Compose, and choose the password before the last command, so nobody else can be first:

```
docker compose run --rm porchlight password
```

Then do these three things:

- Put it behind something that adds https. With http, someone on the same network can read your password while you sign in.
- Turn on the code at sign-in, in Settings, Password and backup. After your password, Porchlight then also asks for a code from your phone.
- Let your proxy write the address of the visitor into `X-Forwarded-For`, like Caddy, nginx and most tunnels do. Then a stranger who guesses passwords cannot lock you out.

### Show others if things work

In Settings, "A page to share" makes a page for family, friends or users. They see names and whether they work, and nothing else. It has its own link and needs no password.

You can keep Porchlight itself at home, and let only this page out. Everything it needs is under `/status/`. With Caddy:

```
status.example.com {
	handle /status/* {
		reverse_proxy 192.168.1.5:8060
	}
	respond 404
}
```

With nginx it is `location /status/ { proxy_pass http://192.168.1.5:8060; }`, and with a Cloudflare tunnel the path `^/status/`. Then put your own name in front of the last part of the link, like `https://status.example.com/status/...`.

## Connect things

Everything is on the page, with the commands to copy:

- **Proxmox:** Add, then "Containers and VMs from Proxmox". The key can only look, not change anything.
- **Docker containers:** Add, then "Docker containers". Only on the server where Porchlight runs.
- **A Linux server:** Add, then "A Linux server". A small script sends its numbers every minute.
- **The health of drives:** the same script asks each drive once a day, with `smartctl` from the package smartmontools. It only reads, and leaves a sleeping drive alone. It is made for Linux servers and Proxmox. Synology, TrueNAS, Unraid and QNAP should work too, but they are not tried yet.
- **Messages:** Settings, then Messages. It shows the steps for Telegram, Discord, ntfy and email. In Telegram, each message has buttons like "I know" and "Remind me tomorrow".
- **If Porchlight itself stops:** Settings, then "Checks and history". Any other Linux device that is always on can watch it: a server, a Raspberry Pi, a NAS or a router.

## Your data

**Backup:** Settings, then "Password and backup". It is one file with everything: settings, history and connections, locked with your Porchlight password. On a new server, install Porchlight, open its page and press "I have a backup". Without the password, nobody can open the file, and we cannot either. It can also send one by itself every week or month, to your Telegram, email or Discord.

Everything is in the `data` folder, or in the volume `porchlight` without Compose: `settings.json`, `history.db`, three nightly copies, and `secrets.json` with the password hash, the Proxmox key, and what it needs to send messages, like a bot token or an email password. Only root can open them. They are not encrypted, because Porchlight needs them to work by itself after a power cut. So whoever is root on your server can read them, and so can anyone who has a copy of that folder.

Something does not work? Look in [help](docs/help.md).

Forgot the password?

```
docker exec -it porchlight /porchlight password
```

It works while Porchlight runs, and signs out every device.

## Work on it

Porchlight is Go and plain JavaScript, with SQLite as its only package. You need Go 1.25 or newer and a C compiler.

```
go test ./...
sh build.sh
./porchlight
```

- `app` decides what is wrong and tells you about it. It also answers the page.
- `check` asks: websites, ports, DNS servers, devices and Proxmox. It also sends the messages.
- `store` remembers the numbers and the problems.
- `model` has the things, the settings and the words.
- `web` is the page, and `scripts` runs on your other devices.
- `backup` puts everything into one locked file, and takes it back.
- `logs` writes what happens, without secrets, and the same line only once.
- `swap` is the helper: it puts a new version in the place of the old one, and back when it does not work. It also listens to Docker.

`tools/try` has a whole pretend home, so you need no server to try something. You need Python, and Playwright for `pages.py`, `press.py` and `refuse.py`:

```
python3 tools/try/home.py ./porchlight              # a home with a year of history, to look at
python3 tools/try/pages.py ./porchlight pictures    # every page, on a Mac and an iPhone
python3 tools/try/press.py ./porchlight             # presses random buttons
python3 tools/try/refuse.py ./porchlight            # a press that did not work must say so
python3 tools/try/attack.py ./porchlight            # what a stranger could do
python3 tools/try/old.py ./porchlight               # data from every old version
```

The page has no build step. `sh tools/check.sh` looks for typing mistakes in it with TypeScript.

## License

[Apache 2.0](LICENSE). The font is [Figtree](web/figtree-license.txt), under the SIL Open Font License.
