#!/bin/sh
# Tells you on Telegram when Porchlight itself stops. Runs on any other Linux device that is always on.
#   ... watch.sh | sh -s install CHAT   start watching
#   porchlight-watch remove            stop
address="PORCHLIGHT_ADDRESS"
here=/usr/bin/porchlight-watch
settings=/etc/porchlight-watch.conf
memory=/var/run/porchlight-watch # only root can write there, and it is no flash memory
typing=/dev/tty                  # the script comes through a pipe, so the token is typed here
name=$(uname -n | tr -dc 'A-Za-z0-9._-' | cut -c 1-64)

fetch() { if command -v curl >/dev/null; then curl -fsS -m 10 "$1" >/dev/null 2>&1; else wget -q -T 10 -O /dev/null "$1" 2>/dev/null; fi; }

# Sends a message: a title, then one line under it. %0A is a new line.
say() {
  text="<b>$1</b>%0A$2"
  if command -v curl >/dev/null; then
    # The address has the token in it. This way it is not in the list of running programs.
    printf 'url = "https://api.telegram.org/bot%s/sendMessage"\n' "$token" |
      curl -fsS -m 15 -o /dev/null -d "chat_id=$chat&parse_mode=HTML&text=$text" -K - 2>/dev/null
  else
    wget -q -T 15 -O /dev/null --post-data "chat_id=$chat&parse_mode=HTML&text=$text" "https://api.telegram.org/bot$token/sendMessage" 2>/dev/null
  fi
}

one() { if [ "$1" -eq 1 ]; then echo "1 $2"; else echo "$1 $2s"; fi; }

# It looks every minute, so the bad looks are also the minutes.
long() {
  if [ "$1" -lt 60 ]; then
    one "$1" minute
  elif [ "$1" -lt 2880 ]; then
    one $(($1 / 60)) hour
  else
    one $(($1 / 1440)) day
  fi
}

# Looks once. Three bad looks in a row is a message, and so is coming back.
# A message that could not be sent is tried again at the next look.
look() {
  . "$settings"
  bad=0
  told=no
  # Only a number and a word are taken from it. It is never run.
  [ -f "$memory" ] && read -r bad told <"$memory"
  case "$bad" in '' | *[!0-9]*) bad=0 ;; esac
  [ "$told" = yes ] || told=no
  if fetch "$address/healthz?watch=$name&chat=$chat"; then
    [ "$told" = yes ] && say "Porchlight is working again" "It was off for $(long "$bad")." && told=no
    [ "$told" = no ] && bad=0
  else
    bad=$((bad + 1))
    [ "$bad" -ge 3 ] && [ "$told" = no ] &&
      say "Porchlight is off" "$name could not reach it for $(long "$bad"). You get no other messages until it is back." && told=yes
  fi
  echo "$bad $told" >"$memory"
}

install() {
  case "$1" in '' | *[!0-9-]*)
    echo "The chat number is missing. Copy the whole command from Porchlight."; exit 1
    ;;
  esac
  [ "$(id -u)" = 0 ] || {
    echo "Run this as root."; exit 1
  }
  (: <"$typing") 2>/dev/null || {
    echo "Run this in a terminal, because it asks for your bot token."; exit 1
  }
  chat=$1
  old=
  [ -f "$settings" ] && old=$(. "$settings" && echo "$token")
  if [ -n "$old" ]; then
    echo "$name already has your bot token. Just press Enter to keep it."
    echo "To use another bot, paste its token. You will not see it while you paste."
  else
    echo "Paste your bot token, then press Enter. You will not see it while you paste."
  fi
  printf 'Token: '
  # Many routers have no stty, but their shell can hide it by itself.
  if stty -echo <"$typing" 2>/dev/null; then
    read -r token
    stty echo <"$typing"
  else
    read -rs token 2>/dev/null || read -r token
  fi <"$typing"
  echo
  token=${token:-$old}
  case "$token" in *[!0-9A-Za-z:_-]* | '')
    echo "That is not a bot token. It has numbers, then \":\", then letters. Copy it again from BotFather."; exit 1
    ;;
  esac
  fetch "$address/healthz" || {
    echo "$name cannot reach Porchlight at $address. Nothing was changed."; exit 1
  }
  # This script itself came through a pipe, so it gets a copy to keep.
  if command -v curl >/dev/null; then
    (umask 022 && curl -fsS -m 10 "$address/watch.sh" >"$here.new")
  else
    (umask 022 && wget -q -O "$here.new" "$address/watch.sh")
  fi || {
    rm -f "$here.new"
    echo "$name cannot save the script in $here. Nothing was changed."; exit 1
  }
  chmod 755 "$here.new"
  say "$name now watches Porchlight" "If Porchlight stops, you get a message from here in about 3 minutes." || {
    rm -f "$here.new"
    echo "Telegram did not accept the token, or $name has no internet. Nothing was changed."; exit 1
  }
  (
    umask 077
    printf 'token=%s\nchat=%s\n' "$token" "$chat" >"$settings"
  )
  mv "$here.new" "$here"
  rm -f /tmp/porchlight-watch # older versions kept their numbers there
  {
    crontab -l 2>/dev/null | grep -v porchlight-watch
    echo "* * * * * $here"
  } | crontab -
  [ -x /etc/init.d/cron ] && {
    /etc/init.d/cron enable
    /etc/init.d/cron restart
  } >/dev/null 2>&1
  fetch "$address/healthz?watch=$name&chat=$chat"
  echo "Done. $name now checks Porchlight every minute."
  echo "Look in Telegram, a message should be there now."
  echo "To stop it later, run: porchlight-watch remove"
}

case "$1" in
  install) install "$2" ;;
  remove)
    crontab -l 2>/dev/null | grep -v porchlight-watch | crontab -
    [ -f "$settings" ] && . "$settings" && fetch "$address/healthz?watch=$name&chat=$chat&gone=1"
    rm -f "$here" "$settings" "$memory" /tmp/porchlight-watch /tmp/watch.sh
    echo "Removed. $name does not check Porchlight any more."
    ;;
  *) look ;;
esac
