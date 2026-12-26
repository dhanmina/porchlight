#!/bin/sh
# Tells you on Telegram when Porchlight itself stops. Runs on another device, like a router.
#   sh watch.sh install CHAT   start watching
#   sh watch.sh remove         stop
address="PORCHLIGHT_ADDRESS"
here=/usr/bin/porchlight-watch
settings=/etc/porchlight-watch.conf
memory=/tmp/porchlight-watch

fetch() { if command -v curl >/dev/null; then curl -fsS -m 10 "$1" >/dev/null 2>&1; else wget -q -T 10 -O /dev/null "$1" 2>/dev/null; fi; }

say() {
  if command -v curl >/dev/null; then
    curl -fsS -m 15 -o /dev/null -d "chat_id=$chat&text=$1" "https://api.telegram.org/bot$token/sendMessage" 2>/dev/null
  else
    wget -q -T 15 -O /dev/null --post-data "chat_id=$chat&text=$1" "https://api.telegram.org/bot$token/sendMessage" 2>/dev/null
  fi
}

# Looks once. Three bad looks in a row is a message, and so is coming back.
look() {
  . "$settings"
  bad=0
  told=no
  [ -f "$memory" ] && . "$memory"
  if fetch "$address/healthz"; then
    bad=0
    [ "$told" = yes ] && say "Porchlight is working again." && told=no
  else
    bad=$((bad + 1))
    [ "$bad" -ge 3 ] && [ "$told" = no ] && say "Porchlight does not answer. Until it is back, nothing else is watched." && told=yes
  fi
  printf 'bad=%s\ntold=%s\n' "$bad" "$told" >"$memory"
}

install() {
  case "$1" in '' | *[!0-9-]*)
    echo "The chat number is missing. Copy the whole command from Porchlight."; exit 1
    ;;
  esac
  chat=$1
  printf 'Bot token (you will not see it): '
  stty -echo 2>/dev/null
  read -r token
  stty echo 2>/dev/null
  echo
  case "$token" in *[!0-9A-Za-z:_-]* | '')
    echo "That is not a bot token."; exit 1
    ;;
  esac
  fetch "$address/healthz" || {
    echo "This device cannot reach $address."; exit 1
  }
  say "This device now watches Porchlight for you." || {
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
