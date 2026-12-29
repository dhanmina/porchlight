# Work on it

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

`tools/try` has a whole pretend home, so you need no server to try something. You need Python, and Playwright for `pages.py`, `press.py`, `live.py`, `refuse.py`, `signin.py` and `undo.py`:

```
python3 tools/try/home.py ./porchlight              # a home with a year of history, to look at
python3 tools/try/pages.py ./porchlight pictures    # every page, on a Mac and an iPhone
python3 tools/try/press.py ./porchlight             # presses random buttons
python3 tools/try/refuse.py ./porchlight            # a press that did not work must say so
python3 tools/try/signin.py ./porchlight            # the code from the phone, and spare codes
python3 tools/try/undo.py ./porchlight              # each change has a card, and Undo works
python3 tools/try/live.py ./porchlight              # what moves by itself: cards, the page to share, lists
python3 tools/try/attack.py ./porchlight            # what a stranger could do
python3 tools/try/old.py ./porchlight               # data from every old version
```

The page has no build step. `sh tools/check.sh` looks for typing mistakes in it with TypeScript.
