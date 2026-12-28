# More about the setup

Most people do not need this page. [The normal way](../README.md#install) is one command.

## What the command does

It starts two small containers. `porchlight` is the app. `porchlight-updater` is its helper: it is the only one that can talk to Docker, and it has no network. It puts a newer official version in place of the old one, and it tells the app how your containers are: their names, if they run, if they are healthy, and which ports they open. Never their settings or passwords. The app itself has no access to your Docker, and it cannot start or stop a container.

If you don't want the second one, install it like this. Then you update it by hand, and it cannot watch containers:

```
docker run -d --name porchlight --restart unless-stopped -p 8060:8060 -v porchlight:/data ghcr.io/dhanmina/porchlight
```

## With Docker Compose

```
mkdir porchlight && cd porchlight
curl -O https://raw.githubusercontent.com/dhanmina/porchlight/main/compose.yml
docker compose up -d
```

The button for updates is in it too.

## On the internet

Porchlight is made for a home network or a VPN. On a server that everybody can reach, use Docker Compose, and choose the password before the last command, so nobody else can be first:

```
docker compose run --rm porchlight password
```

Then do these three things:

- Put it behind something that adds https. With http, someone on the same network can read your password while you sign in.
- Turn on the code at sign-in, in Settings, Password and backup. After your password, Porchlight then also asks for a code from your phone.
- Let your proxy write the address of the visitor into `X-Forwarded-For`, like Caddy, nginx and most tunnels do. Then a stranger who guesses passwords cannot lock you out.

## Show others if things work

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

## The health of drives

The small script of a Linux server also asks each drive once a day how it is, with `smartctl` from the package smartmontools. It only reads, and it leaves a sleeping drive alone. It is made for Linux servers and Proxmox. Synology, TrueNAS, Unraid and QNAP should work too, but they are not tried yet.
