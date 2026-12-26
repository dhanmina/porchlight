#!/bin/sh
# Tells you on Telegram when Porchlight itself stops. Runs on any other Linux device that is always on.
#   sh watch.sh install CHAT   start watching
#   sh watch.sh remove         stop
address="PORCHLIGHT_ADDRESS"
here=/usr/bin/porchlight-watch
settings=/etc/porchlight-watch.conf
memory=/tmp/porchlight-watch

fetch() { if command -v curl >/dev/null; then curl -fsS -m 10 "$1" >/dev/null 2>&1; else wget -q -T 10 -O /dev/null "$1" 2>/dev/null; fi; }

# Sends a message: a title, then one line under it. %0A is a new line.
say() {
  text="<b>$1</b>%0A$2"
  if command -v curl >/dev/null; then
    curl -fsS -m 15 -o /dev/null -d "chat_id=$chat&parse_mode=HTML&text=$text" "https://api.telegram.org/bot$token/sendMessage" 2>/dev/null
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
  [ -f "$memory" ] && . "$memory"
  if fetch "$address/healthz"; then
    [ "$told" = yes ] && say "Porchlight is working again" "It was off for $(long "$bad")." && told=no
    [ "$told" = no ] && bad=0
  else
    bad=$((bad + 1))
    [ "$bad" -ge 3 ] && [ "$told" = no ] &&
      say "Porchlight is off" "$(uname -n) could not reach it for $(long "$bad"). You get no other messages until it is back." && told=yes
  fi
  printf 'bad=%s\ntold=%s\n' "$bad" "$told" >"$memory"
}

install() {
  case "$1" in '' | *[!0-9-]*)
    echo "The chat number is missing. Copy the whole command from Porchlight."; exit 1
    ;;
  esac
  chat=$1
  old=
  [ -f "$settings" ] && old=$(. "$settings" && echo "$token")
  if [ -n "$old" ]; then
    printf 'Bot token (press Enter to keep the one it has): '
  else
    printf 'Bot token (you will not see it): '
  fi
  stty -echo 2>/dev/null
  read -r token
  stty echo 2>/dev/null
  echo
  token=${token:-$old}
  case "$token" in *[!0-9A-Za-z:_-]* | '')
    echo "That is not a bot token."; exit 1
    ;;
  esac
  fetch "$address/healthz" || {
    echo "This device cannot reach $address."; exit 1
  }
  say "$(uname -n) now watches Porchlight" "If Porchlight stops, you get a message from here in about 3 minutes." || {
    echo "Telegram did not accept that token."; exit 1
  }
  (
    umask 077
    printf 'token=%s\nchat=%s\n' "$token" "$chat" >"$settings"
  )
  cat "$0" >"$here" && chmod 755 "$here"
  {
    crontab -l 2>/dev/null | grep -v porchlight-watch
    echo "* * * * * $here"
  } | crontab -
  [ -x /etc/init.d/cron ] && {
    /etc/init.d/cron enable
    /etc/init.d/cron restart
  } >/dev/null 2>&1
  echo "Done. It looks every minute."
}

case "$1" in
  install) install "$2" ;;
  remove)
    crontab -l 2>/dev/null | grep -v porchlight-watch | crontab -
    rm -f "$here" "$settings" "$memory"
    echo "Removed."
    ;;
  *) look ;;
esac
