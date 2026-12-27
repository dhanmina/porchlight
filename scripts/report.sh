#!/bin/sh
# Sends this server's numbers to Porchlight every minute.
#   sh porchlight-report install   start sending
#   sh porchlight-report remove    stop, and delete itself
#   sh porchlight-report           send once
address="PORCHLIGHT_ADDRESS"
key="PORCHLIGHT_KEY"
here=/usr/local/bin/porchlight-report

# A container sees the drives and the heat of its host, so those are not its own.
in_container() { [ -f /run/systemd/container ] || [ -f /.dockerenv ] || grep -qa 'container=' /proc/1/environ 2>/dev/null; }

cpu_times() { awk '/^cpu /{ for (i = 2; i <= 9; i++) all += $i; print all, $5 + $6 }' /proc/stat; }

celsius() { sort -n | tail -1 | awk '{ if ($1 > 1000) printf "%.1f", $1 / 1000; else if ($1 > 0) print $1 }'; }

heat() {
  for chip in /sys/class/hwmon/hwmon*; do
    case "$(cat "$chip/name" 2>/dev/null)" in
      coretemp | k10temp | zenpower | cpu_thermal)
        cat "$chip"/temp*_input 2>/dev/null
        return
        ;;
    esac
  done
  cat /sys/class/thermal/thermal_zone*/temp 2>/dev/null
}

# drive_of finds the real drive under a partition or a volume, like sda for /dev/mapper/data.
drive_of() {
  name=$(basename "$(readlink -f "$1")")
  while :; do
    below=$(ls "/sys/class/block/$name/slaves" 2>/dev/null | head -1)
    [ -n "$below" ] || break
    name=$below
  done
  [ -f "/sys/class/block/$name/partition" ] && name=$(basename "$(dirname "$(readlink -f "/sys/class/block/$name")")")
  echo "$name"
}

# spaces gives "drive used total" for every place where files are, in kilobytes.
# What can only be read is always full, so it does not count.
spaces() {
  awk '$1 ~ "^/dev/" && $4 !~ /(^|,)ro(,|$)/ && !seen[$1]++ { print $2 }' /proc/mounts | while read -r place; do
    df -Pk "$place" 2>/dev/null | awk 'NR == 2 && $2 > 0 { print $1, $3, $3 + $4 }'
  done | while read -r dev used total; do
    echo "$(drive_of "$dev") $used $total"
  done
}

drives() {
  in_container && return
  all=$(spaces)
  root=$(df -Pk / | awk 'NR == 2 { print $1 }')
  case "$root" in /dev/*) root=$(drive_of "$root") ;; *) root="" ;; esac
  comma=""
  for path in /sys/block/*; do
    name=${path##*/}
    case "$name" in loop* | ram* | zram* | dm-* | md* | sr* | zd* | nbd* | fd*) continue ;; esac
    [ "$(cat "$path/removable" 2>/dev/null)" = 0 ] && [ "$(cat "$path/size")" -gt 0 ] || continue
    model=$(cat "$path/device/model" 2>/dev/null | tr -cd 'A-Za-z0-9 ._-' | sed 's/  */ /g; s/^ //; s/ $//')
    serial=$(cat "$path/device/serial" "$path/device/wwid" "$path/wwid" 2>/dev/null | head -1)
    id=$(echo "$model ${serial:-$name}" | cksum | cut -d' ' -f1)
    kind=ssd
    [ "$(cat "$path/queue/rotational" 2>/dev/null)" = 1 ] && kind=hdd
    case "$name" in nvme*) kind=nvme ;; esac
    hot=$(cat "$path"/device/hwmon*/temp1_input "$path"/device/hwmon/hwmon*/temp1_input 2>/dev/null | celsius)
    # Of all its parts, the fullest one counts.
    space=$(echo "$all" | awk -v n="$name" '$1 == n && $2 / $3 >= most { most = $2 / $3; u = $2; t = $3 } END { printf "\"used\":%.0f,\"total\":%.0f", u * 1024, t * 1024 }')
    main=false
    [ "$name" = "$root" ] && main=true
    printf '%s{"id":"%s","dev":"%s","name":"%s","kind":"%s",%s,"heat":%s,"main":%s}' "$comma" "$id" "$name" "${model:-$name}" "$kind" "$space" "${hot:-null}" "$main"
    comma=,
  done
}

post() {
  if command -v curl >/dev/null; then
    # The key goes in this way so it is not in the list of running programs.
    printf 'header = "Authorization: Bearer %s"\n' "$key" |
      curl -fsS -m 10 -K - -H "Content-Type: application/json" -d "$1" "$address/api/report" >/dev/null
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
  disk=$(df -Pk / | awk 'NR == 2 && $2 > 0 { printf "\"disk\":%.1f,\"diskUsed\":%.0f,\"diskTotal\":%.0f", $3 * 100 / ($3 + $4), $3 * 1024, ($3 + $4) * 1024 }')
  hot=""
  in_container || hot=$(heat | celsius)
  up=$(awk '{ printf "%.0f", $1 }' /proc/uptime)
  post "{\"script\":2,\"cpu\":$cpu,$memory,$disk,\"heat\":${hot:-null},\"uptime\":$up,\"drives\":[$(drives)]}"
}

install() {
  [ "$(id -u)" = 0 ] || {
    echo "Run this as root."
    exit 1
  }
  mkdir -p "$(dirname "$here")"
  if command -v curl >/dev/null; then
    printf 'url = "%s/script/%s"\n' "$address" "$key" | curl -fsS -K - >"$here.new" || exit 1
  else
    wget -q -O "$here.new" "$address/script/$key" || exit 1
  fi
  chmod 700 "$here.new" && mv "$here.new" "$here"
  # Linux knows the temperature of SATA drives only with this part turned on.
  if ! in_container && modprobe drivetemp 2>/dev/null && [ -d /etc/modules-load.d ]; then
    echo drivetemp >/etc/modules-load.d/porchlight.conf
  fi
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
    echo "This server has no systemd and no cron, so Porchlight cannot send every minute."
    exit 1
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
  rm -f "$here" /etc/modules-load.d/porchlight.conf
  echo "Removed."
}

case "$1" in
  install) install ;;
  remove) remove ;;
  *) send ;;
esac
