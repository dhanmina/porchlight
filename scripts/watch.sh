#!/bin/sh
# Tells you when Porchlight itself stops. Runs on any other Linux device that is always on.
#   ... watch.sh | sh -s install ...     start watching, with the command from Porchlight
#   porchlight-watch remove            stop
address="PORCHLIGHT_ADDRESS"
here=/usr/bin/porchlight-watch
settings=/etc/porchlight-watch.conf
memory=/var/run/porchlight-watch # only root can write there, and it is no flash memory
typing=/dev/tty                  # the script comes through a pipe, so the token is typed here
name=$(uname -n | tr -dc 'A-Za-z0-9._-' | cut -c 1-64)

fetch() { if command -v curl >/dev/null; then curl -fsS -m 10 "$1" >/dev/null 2>&1; else wget -q -T 10 -O /dev/null "$1" 2>/dev/null; fi; }

# Posts a text to an address. The address can be secret, and with curl it is not in the list of running programs.
post() {
  if command -v curl >/dev/null; then
    {
      printf 'url = "%s"\n' "$1"
      [ -z "$access" ] || printf 'header = "Authorization: Bearer %s"\n' "$access"
    } | curl -fsS -m 15 -o /dev/null -d "$2" -K - 2>/dev/null
  elif [ -n "$access" ]; then
    wget -q -T 15 -O /dev/null --header "Authorization: Bearer $access" --post-data "$2" "$1" 2>/dev/null
  else
    wget -q -T 15 -O /dev/null --post-data "$2" "$1" 2>/dev/null
  fi
}

# Sends a message: a title, then one line under it. %0A is a new line, and %20 a space.
say() {
  case "$way" in
    discord) post "https://discord.com/api/v10/webhooks/$token" "content=**$1**%0A$2" ;;
    ntfy) post "$server/$token?title=$(echo "$1" | sed 's/ /%20/g')" "$2" ;;
    *) post "https://api.telegram.org/bot$token/sendMessage" "chat_id=$chat&parse_mode=HTML&text=<b>$1</b>%0A$2" ;;
  esac
}

# What Porchlight needs to know who asks.
who() { if [ -n "$key" ]; then echo "watch=$name&key=$key"; else echo "watch=$name&chat=$chat"; fi; }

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
  way='' key='' server='' access='' # older versions did not save these
  . "$settings"
  bad=0
  told=no
  # Only a number and a word are taken from it. It is never run.
  [ -f "$memory" ] && read -r bad told <"$memory"
  case "$bad" in '' | *[!0-9]*) bad=0 ;; esac
  [ "$told" = yes ] || told=no
  if fetch "$address/healthz?$(who)"; then
    [ "$told" = yes ] && say "Porchlight is working again" "It was off for $(long "$bad")." && told=no
    [ "$told" = no ] && bad=0
  else
    bad=$((bad + 1))
    [ "$bad" -ge 3 ] && [ "$told" = no ] &&
      say "Porchlight is off" "$name could not reach it for $(long "$bad"). You get no other messages until it is back." && told=yes
  fi
  echo "$bad $told" >"$memory"
}

# Asks for something secret, without showing it.
ask() {
  printf '%s: ' "$1"
  # Many routers have no stty, but their shell can hide it by itself.
  if stty -echo <"$typing" 2>/dev/null; then
    read -r typed
    stty echo <"$typing"
  else
    read -rs typed 2>/dev/null || read -r typed
  fi <"$typing"
  echo
}

install() {
  way=telegram key='' server='' chat='' access=''
  case "$1" in
    discord | ntfy) way=$1 key=$2 server=$3 ;;
    *) chat=$1 ;;
  esac
  case "$chat$key" in '' | *[!0-9a-f-]*)
    echo "The command is not complete. Copy the whole command from Porchlight."; exit 1
    ;;
  esac
  case "$way$server" in ntfy | *[!0-9A-Za-z:/._-]*)
    echo "The command is not complete. Copy the whole command from Porchlight."; exit 1
    ;;
  esac
  [ "$(id -u)" = 0 ] || {
    echo "Run this as root."; exit 1
  }
  (: <"$typing") 2>/dev/null || {
    echo "Run this in a terminal, because it asks you something."; exit 1
  }
  case "$way" in
    discord)
      what="the webhook address" short=Address where=Discord
      who_says=Discord it="the address" another="another one, paste its address"
      wrong="That is not a webhook address. It starts with https://discord.com/api/webhooks/."
      ;;
    ntfy)
      what="the name from the ntfy app" short=Name where="the ntfy app"
      who_says=ntfy it="the name" another="another one, paste its name"
      wrong="That is not the name. It has only letters, numbers and lines, like porchlight-abcde-fghij."
      ;;
    *)
      what="your bot token" short=Token where=Telegram
      who_says=Telegram it="the token" another="another bot, paste its token"
      wrong="That is not a bot token. It has numbers, then \":\", then letters. Copy it again from BotFather."
      ;;
  esac
  mine=$way
  old=
  oldaccess=
  [ -f "$settings" ] && old=$(way=telegram && . "$settings" && [ "$way" = "$mine" ] && echo "$token")
  [ -f "$settings" ] && oldaccess=$(access='' && . "$settings" && echo "$access")
  if [ -n "$old" ]; then
    echo "$name already has $what. Just press Enter to keep it."
    echo "To use $another. You will not see it while you paste."
  else
    echo "Paste $what, then press Enter. You will not see it while you paste."
  fi
  ask "$short"
  token=${typed:-$old}
  [ "$way" = discord ] && token=$(echo "$token" | sed 's#^https://.*/webhooks/##')
  case "$way:$token" in
    *: | discord:*[!0-9A-Za-z/_-]* | ntfy:*[!0-9A-Za-z_-]* | telegram:*[!0-9A-Za-z:_-]*)
      echo "$wrong"; exit 1
      ;;
  esac
  if [ "$4" = token ]; then
    echo "Your ntfy server needs an access token too. Paste it, or press Enter to keep the old one."
    ask "Access token"
    access=${typed:-$oldaccess}
    case "$access" in *[!0-9A-Za-z._=-]* | '')
      echo "That is not an access token."; exit 1
      ;;
    esac
  fi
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
    echo "$who_says did not accept $it, or $name has no internet. Nothing was changed."; exit 1
  }
  (
    umask 077
    printf 'way=%s\ntoken=%s\nchat=%s\nkey=%s\nserver=%s\naccess=%s\n' "$way" "$token" "$chat" "$key" "$server" "$access" >"$settings"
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
  fetch "$address/healthz?$(who)"
  echo "Done. $name now checks Porchlight every minute."
  echo "Look in $where, a message should be there now."
  echo "To stop it later, run: porchlight-watch remove"
}

case "$1" in
  install)
    shift
    install "$@"
    ;;
  remove)
    crontab -l 2>/dev/null | grep -v porchlight-watch | crontab -
    key=''
    [ -f "$settings" ] && . "$settings" && fetch "$address/healthz?$(who)&gone=1"
    rm -f "$here" "$settings" "$memory" /tmp/porchlight-watch /tmp/watch.sh
    echo "Removed. $name does not check Porchlight any more."
    ;;
  *) look ;;
esac
