#!/bin/sh
# Updates Porchlight when its owner presses the button. Runs on the server that has its container.
#   ... update.sh | sh -s install KEY   start, with the command from Porchlight
#   porchlight-update remove           stop
address="PORCHLIGHT_ADDRESS"
here=/usr/local/bin/porchlight-update
settings=/etc/porchlight-update.conf
unit=/etc/systemd/system/porchlight-update.service
lock=/var/run/porchlight-update.lock
image=ghcr.io/dhanmina/porchlight
socket=/var/run/docker.sock
name=$(uname -n | tr -dc 'A-Za-z0-9._-' | cut -c 1-64)

# Asks Porchlight what to do, or tells how it went. It answers when there is something, or after a while.
talk() {
  if command -v curl >/dev/null; then
    # This way the key is not in the list of running programs.
    printf 'header = "Authorization: Bearer %s"\n' "$key" | curl -fsS -m 70 -K - --data-urlencode "say=$1" "$address/updater?name=$name" 2>/dev/null
  else
    wget -q -T 70 -O - --header "Authorization: Bearer $key" --post-data "say=$1" "$address/updater?name=$name" 2>/dev/null
  fi
}

# The container of Porchlight, whatever its name is.
find_it() {
  for id in $(docker ps -q --no-trunc); do
    [ "$(docker inspect -f '{{.Path}}' "$id")" = /porchlight ] || continue
    case "$(docker inspect -f '{{.Name}}' "$id")" in */porchlight-swap*) continue ;; esac
    echo "$id"
  done
}

# Runs the swap from the image $1, with the data of the container $2. Only here, and only
# for a moment, a program of Porchlight can talk to Docker.
swap() {
  from=$1 data=$2
  shift 2
  docker run --rm --name porchlight-swap --pull never --network none --volumes-from "$data" \
    -v "$socket:/var/run/docker.sock" --entrypoint /porchlight "$from" swap "$@" 2>&1 | tail -n 1
}

# After a power cut in the middle of an update, the old container waits under another name.
repair() {
  half=$(docker ps -aq --no-trunc --filter name=-before-update | head -n 1)
  [ -n "$half" ] || return 0
  docker rm -f porchlight-swap >/dev/null 2>&1
  swap "$(docker inspect -f '{{.Image}}' "$half")" "$half" recover
}

update() {
  version=$1
  id=$(find_it)
  case "$id" in
    '')
      echo "Porchlight is not in Docker on $name."; return
      ;;
    *"
"*)
      echo "There is more than one Porchlight on $name."; return
      ;;
  esac
  docker pull -q "$image:$version" >/dev/null 2>&1 || {
    echo "$name could not download $version. Is its internet working?"; return
  }
  swap "$image:$version" "$id" "$id"
}

once() {
  . "$settings"
  answer=$(talk "") || return 1
  case "$answer" in
    'update v'*) ;;
    *) return 0 ;;
  esac
  version=${answer#update }
  # Only a version number may go into a command.
  case "${version#v}" in '' | *[!0-9.]*) return 0 ;; esac
  why=$(update "$version")
  [ "$why" = done ] && result="ok $version" || result="failed $version ${why:-It stopped without a reason.}"
  # Porchlight needs a moment to start.
  for _ in 1 2 3 4 5 6 7 8 9 10 11 12; do
    talk "$result" >/dev/null && return 0
    sleep 5
  done
}

# Only one may run.
loop() {
  mkdir "$lock" 2>/dev/null || {
    [ -f "$lock/pid" ] && kill -0 "$(cat "$lock/pid")" 2>/dev/null && return 0
  }
  echo $$ >"$lock/pid"
  trap '[ "$(cat "$lock/pid" 2>/dev/null)" != $$ ] || rm -rf "$lock"' EXIT
  trap 'exit 0' INT TERM
  while :; do
    # Docker may not be there yet right after a start, so this is not only once.
    repair >/dev/null
    once || sleep 15
  done
}

install() {
  case "$1" in '' | *[!0-9a-f]*)
    echo "The command is not complete. Copy the whole command from Porchlight."; exit 1
    ;;
  esac
  [ "$(id -u)" = 0 ] || {
    echo "Run this as root."; exit 1
  }
  command -v docker >/dev/null && docker ps >/dev/null 2>&1 || {
    echo "Docker is not on $name. Run this on the server where Porchlight's container is."; exit 1
  }
  [ -S "$socket" ] || {
    echo "$name has Docker in an unusual place, so this cannot work here. Nothing was changed."; exit 1
  }
  case "$(find_it | wc -l | tr -d ' ')" in
    1) ;;
    0)
      echo "Porchlight's container is not on $name. Run this on the server that has it."; exit 1
      ;;
    *)
      echo "There is more than one Porchlight on $name, so this cannot work here. Nothing was changed."; exit 1
      ;;
  esac
  key=$1
  talk hello >/dev/null || {
    echo "$name cannot reach Porchlight at $address, or the command is too old. Nothing was changed."; exit 1
  }
  # This script itself came through a pipe, so it gets a copy to keep.
  if command -v curl >/dev/null; then
    (umask 022 && curl -fsS -m 10 "$address/update.sh" >"$here.new")
  else
    (umask 022 && wget -q -O "$here.new" "$address/update.sh")
  fi || {
    rm -f "$here.new"
    echo "$name cannot save the script in $here. Nothing was changed."; exit 1
  }
  chmod 755 "$here.new"
  mv "$here.new" "$here"
  (umask 077 && printf 'key=%s\n' "$key" >"$settings")
  halt
  if [ -d /run/systemd/system ]; then
    cat >"$unit" <<END
[Unit]
Description=Updates Porchlight when its owner presses the button
After=docker.service network-online.target
Wants=network-online.target

[Service]
ExecStart=$here loop
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
END
    systemctl daemon-reload
    systemctl enable -q --now porchlight-update
  else
    command -v crontab >/dev/null || {
      echo "$name has no systemd and no cron, so this cannot work here."
      rm -f "$here" "$settings"; exit 1
    }
    {
      crontab -l 2>/dev/null | grep -v porchlight-update
      echo "* * * * * $here loop >/dev/null 2>&1"
    } | crontab -
  fi
  echo "Done. From now on, you can update Porchlight from its page."
  echo "To stop it later, run: porchlight-update remove"
}

# Stops what runs now, but not the lines after it.
halt() {
  [ -f "$unit" ] && systemctl disable -q --now porchlight-update 2>/dev/null
  command -v crontab >/dev/null && crontab -l 2>/dev/null | grep -q porchlight-update && crontab -l | grep -v porchlight-update | crontab -
  [ -f "$lock/pid" ] && kill "$(cat "$lock/pid")" 2>/dev/null
  rm -rf "$lock"
}

case "$1" in
  install) install "$2" ;;
  remove)
    [ -f "$settings" ] && . "$settings" && talk bye >/dev/null
    halt
    rm -f "$unit" "$settings" "$here"
    [ -d /run/systemd/system ] && systemctl daemon-reload
    echo "Removed. Porchlight cannot update itself any more."
    ;;
  loop) loop ;;
  *) echo "Use: porchlight-update remove" ;;
esac
