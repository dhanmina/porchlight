#!/bin/sh
# Sends this server's numbers to Porchlight every minute.
#   sh porchlight-report.sh install   start sending
#   sh porchlight-report.sh remove    stop, and delete itself
#   sh porchlight-report.sh           send once
address="PORCHLIGHT_ADDRESS"
key="PORCHLIGHT_KEY"
here=/usr/local/bin/porchlight-report

cpu_times() { awk '/^cpu /{ for (i = 2; i <= 9; i++) all += $i; print all, $5 + $6 }' /proc/stat; }

heat() {
  for chip in /sys/class/hwmon/hwmon*; do
    case "$(cat "$chip/name" 2>/dev/null)" in
      coretemp | k10temp | zenpower | cpu_thermal)
        cat "$chip"/temp*_input 2>/dev/null | sort -n | tail -1; return
        ;;
    esac
  done
  cat /sys/class/thermal/thermal_zone*/temp 2>/dev/null | sort -n | tail -1
}

post() {
  if command -v curl >/dev/null; then
    curl -fsS -m 10 -H "Authorization: Bearer $key" -H "Content-Type: application/json" -d "$1" "$address/api/report" >/dev/null
  else
    wget -q -T 10 -O /dev/null --header "Authorization: Bearer $key" --header "Content-Type: application/json" --post-data "$1" "$address/api/report"
  fi
}

send() {
  before=$(cpu_times)
  sleep 2
  after=$(cpu_times)
  cpu=$(echo "$before $after" | awk '{ all = $3 - $1; if (all > 0) printf "%.1f", (all - ($4 - $2)) * 100 / all; else print 0 }')
  memory=$(awk '/^MemTotal/{ t = $2 } /^MemFree/{ f = $2 } /^MemAvailable/{ a = $2 } END { if (a == "") a = f; printf "\"memory\":%.1f,\"memUsed\":%.0f,\"memTotal\":%.0f", (t - a) * 100 / t, (t - a) * 1024, t * 1024 }' /proc/meminfo)
  disk=$(df -Pk / | awk 'NR == 2 && $2 > 0 { printf "\"disk\":%.1f,\"diskUsed\":%.0f,\"diskTotal\":%.0f", $3 * 100 / ($3 + $4), $3 * 1024, $2 * 1024 }')
  hot=$(heat | awk '{ if ($1 > 1000) printf "%.1f", $1 / 1000; else if ($1 > 0) print $1 }')
  up=$(awk '{ printf "%.0f", $1 }' /proc/uptime)
  post "{\"cpu\":$cpu,$memory,$disk,\"heat\":${hot:-null},\"uptime\":$up}"
}

install() {
  [ "$(id -u)" = 0 ] || {
    echo "Run this as root."; exit 1
  }
  mkdir -p "$(dirname "$here")"
  if [ -f "$0" ] && grep -q porchlight-report "$0" 2>/dev/null; then
    cat "$0" >"$here.new"
  elif command -v curl >/dev/null; then
    curl -fsS "$address/script/$key" >"$here.new" || exit 1
  else wget -q -O "$here.new" "$address/script/$key" || exit 1; fi
  chmod 700 "$here.new" && mv "$here.new" "$here"
  if [ -d /run/systemd/system ]; then
    printf '[Unit]\nDescription=Send numbers to Porchlight\n[Service]\nType=oneshot\nExecStart=%s\n' "$here" >/etc/systemd/system/porchlight-report.service
    printf '[Unit]\nDescription=Send numbers to Porchlight every minute\n[Timer]\nOnBootSec=20\nOnUnitActiveSec=60\nAccuracySec=5\n[Install]\nWantedBy=timers.target\n' >/etc/systemd/system/porchlight-report.timer
    systemctl daemon-reload && systemctl enable -q --now porchlight-report.timer
  elif command -v crontab >/dev/null; then
    {
      crontab -l 2>/dev/null | grep -v porchlight-report
      echo "* * * * * $here"
    } | crontab -
  else
    echo "This server has no systemd and no cron, so Porchlight cannot send every minute."; exit 1
  fi
  "$here" && echo "Done. Look at Porchlight now."
}

remove() {
  if [ -f /etc/systemd/system/porchlight-report.timer ]; then
    systemctl disable -q --now porchlight-report.timer
    rm -f /etc/systemd/system/porchlight-report.timer /etc/systemd/system/porchlight-report.service
    systemctl daemon-reload
  fi
  command -v crontab >/dev/null && crontab -l 2>/dev/null | grep -v porchlight-report | crontab -
  rm -f "$here"
  echo "Removed."
}

case "$1" in
  install) install ;;
  remove) remove ;;
  *) send ;;
esac
