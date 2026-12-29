# Porchlight

It watches your servers and websites, and tells you in plain words when something is wrong.

![The overview when one server is down, on a computer and on a phone](docs/overview.png)

I used two apps for this: one said what was down, the other said why. Porchlight is both in one, for our home.

## Install

You need Docker, on a normal computer or a 64-bit Raspberry Pi.

**1.** Run this on it:

```
docker run --rm --pull always -v /var/run/docker.sock:/var/run/docker.sock ghcr.io/dhanmina/porchlight install
```

**2.** Open `http://your-server:8060` and choose a password.

**3.** Wait a few seconds. Porchlight finds your server, its containers and the apps on it by itself.

Then open Settings, "Where they go", and choose where it should tell you: Telegram, Discord, ntfy or email.

Is port 8060 in use already? Then it takes the next free one, and tells you.

## What it does for you

**It tells you**

- When a server, website, container or drive has a problem, with a clue like "memory was at 97%".
- Once. When a server goes down, you hear about the server, and not about every app on it.
- At the right time. Nothing makes a sound at night, and in the morning you hear what is still wrong.
- Before it is too late: a disk that is almost full, a drive that gets worse, an old backup, a domain that ends.

[When do I get a message?](docs/messages.md)

**It shows you**

- Everything on one page, on your computer and your phone.
- Graphs that say what changed, like "Fell from 38% to 17% at 3:50 AM".
- What you changed yourself, with "Undo".
- A page for your family, if you want: only names and whether they work.

![The graphs of every server, and the temperatures of one server on a phone](docs/graphs.png)

**It takes care of itself**

- It updates with one button, or at night. When a new version does not work, the old one comes back.
- It can send you a backup every week.
- It uses very little, about 15 MB of memory in our home.

## What it can watch

Press **Add** and choose. The page shows you each step.

|                       |                                                                     |
| --------------------- | ------------------------------------------------------------------- |
| **An app or website** | Type an address. It finds Jellyfin, Home Assistant, Plex and others |
| **A Linux server**    | CPU, memory, disk, temperature and drives, with one command         |
| **Proxmox**           | All containers and VMs at once, with the last month of graphs       |
| **Docker containers** | On the server where Porchlight runs                                 |
| **A device**          | A router, camera, printer, Windows computer or NAS                  |
| **A DNS server**      | Like Pi-hole or AdGuard Home                                        |
| **A port**            | A database, SSH or a game server                                    |

What if Porchlight itself stops? Another device that is always on can watch it. Settings, "Where they go" shows how, after you connected a way for messages.

## Update

When there is a new version, the settings icon says "Update ready". Press it, then "Update now". Your settings and history stay.

No button there? Run the install command once more.

## On the internet

Porchlight is made for your home or a VPN. If everybody can reach your server, read [how to do that safely](docs/setup.md#on-the-internet) first.

You can also [let only the page for others out](docs/setup.md#show-others-if-things-work), and keep the rest at home.

## Your data

Everything stays on your server. Nobody else gets it, and there is no account.

It is in the folder `data`, or in the Docker volume `porchlight`. The bot token and other keys are in there too, and they are not encrypted, because Porchlight has to start by itself after a power cut. So keep that folder private.

**A backup** is one file with everything in it, locked with your password: Settings, "Password and backup". On a new server, press "I have a backup" on the first page. Without the password nobody can open it, and we cannot either.

**Forgot your password?** Run this on the server:

```
docker exec -it porchlight /porchlight password
```

## More

- [Something does not work](docs/help.md)
- [When you get a message](docs/messages.md)
- [Docker Compose, the internet, and what the install command does](docs/setup.md)
- [Work on the code](docs/develop.md)

This is a personal project. You are welcome to clone it or fork it, but I don't offer support or take requests.

## License

[Apache 2.0](LICENSE). The font is [Figtree](web/figtree-license.txt), under the SIL Open Font License.
