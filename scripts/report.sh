#!/bin/sh
# Sends this server's numbers to Porchlight every minute.
#   sh porchlight-report install   start sending
#   sh porchlight-report remove    stop, and delete itself
#   sh porchlight-report           send once
#   sh porchlight-report health    ask every drive how it is, without waking one up
address="PORCHLIGHT_ADDRESS"
key="PORCHLIGHT_KEY"
timer=/etc/systemd/system/porchlight-report

# Where this file can stay, and what runs it every minute. Some systems forget everything
# outside their own places after a restart or an update. A new one needs only a line here.
here=/usr/local/bin/porchlight-report
runs=cron
[ -d /run/systemd/system ] && runs=systemd
if [ -f /etc/unraid-version ]; then
  here=/boot/config/plugins/porchlight/porchlight-report runs=unraid
elif command -v midclt >/dev/null; then # TrueNAS
  runs=truenas
  pool=$(awk '$3 == "zfs" && $2 ~ "^/mnt/[^/]+$" { print $2; exit }' /proc/mounts)
  here=$pool/.porchlight/porchlight-report
elif [ -f /etc/config/qpkg.conf ]; then
  here=$(readlink -f /share/Public/.. 2>/dev/null)/.porchlight/porchlight-report runs=qnap
fi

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

# real_drives gives the names of the drives in this server, like sda. A VM has only pretend ones.
real_drives() {
  in_container && return
  for path in /sys/block/*; do
    name=${path##*/}
    case "$name" in loop* | ram* | zram* | dm-* | md* | sr* | zd* | nbd* | fd*) continue ;; esac
    [ "$(cat "$path/removable" 2>/dev/null)" = 0 ] && [ "$(cat "$path/size")" -gt 0 ] && echo "$name"
  done
}

model_of() { cat "/sys/block/$1/device/model" 2>/dev/null | tr -cd 'A-Za-z0-9 ._-' | sed 's/  */ /g; s/^ //; s/ $//'; }

id_of() {
  serial=$(cat "/sys/block/$1/device/serial" "/sys/block/$1/device/wwid" "/sys/block/$1/wwid" 2>/dev/null | head -1)
  if command -v cksum >/dev/null; then
    echo "$(model_of "$1") ${serial:-$1}" | cksum | cut -d' ' -f1
  else
    echo "$(model_of "$1") ${serial:-$1}" | md5sum | cut -c 1-10
  fi
}

drives() {
  in_container && return
  all=$(spaces)
  root=$(df -Pk / | awk 'NR == 2 { print $1 }')
  case "$root" in /dev/*) root=$(drive_of "$root") ;; *) root="" ;; esac
  comma=""
  for name in $(real_drives); do
    path=/sys/block/$name
    model=$(model_of "$name")
    id=$(id_of "$name")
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

# post sends what comes in to this address, and prints the answer. The rest are headers.
post() {
  to=$1 drive=$2
  if command -v curl >/dev/null; then
    # The key goes in this way so it is not in the list of running programs.
    body=$(cat)
    printf 'header = "Authorization: Bearer %s"\nheader = "X-Drive: %s"\n' "$key" "$drive" >"$work/how"
    printf '%s' "$body" | curl -fsS -m 10 -K "$work/how" -H "Content-Type: application/json" --data-binary @- "$address$to"
  else
    wget -q -T 10 -O - --header "Authorization: Bearer $key" --header "X-Drive: $drive" --header "Content-Type: application/json" --post-data "$(cat)" "$address$to"
  fi
}

# A folder that only root can open, for the key and for what goes out.
make_work() {
  work=$(mktemp -d) || exit 1
  trap 'rm -rf "$work"' EXIT
  trap 'exit 1' HUP INT TERM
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
  answer=$(printf '%s' "{\"script\":3,\"cpu\":$cpu,$memory,$disk,\"heat\":${hot:-null},\"uptime\":$up,\"drives\":[$(drives)]}" | post /api/report) || exit 1
  # A drive can be slow, so this goes on by itself and never stops the numbers.
  case "$answer" in
    *'"health":true'*)
      if [ "$runs" = systemd ]; then
        systemctl start --no-block porchlight-health 2>/dev/null
      else
        sh "$0" health >/dev/null 2>&1 </dev/null &
      fi
      ;;
  esac
}

find_smartctl() {
  for tool in "$(command -v smartctl)" /usr/sbin/smartctl /sbin/smartctl /usr/local/sbin/smartctl /opt/sbin/smartctl; do
    [ -x "$tool" ] && echo "$tool" && return
  done
}

# ask runs smartctl. It only reads, and it leaves a sleeping drive alone.
ask() {
  dev=$1
  shift
  if command -v timeout >/dev/null; then
    timeout 20 "$smartctl" -n standby -i -H -A "$@" "$dev" 2>&1
  else
    "$smartctl" -n standby -i -H -A "$@" "$dev" 2>&1
  fi
}

told() {
  case "$1" in
    *'"passed"'* | *'self-assessment test result'* | *'SMART Health Status'* | *'Device is in '*) return 0 ;;
  esac
  return 1
}

# Old versions have no JSON, and behind some cases and on many NAS a drive needs "sat".
health_of() {
  first=""
  for how in "-j" "-j -d sat" "" "-d sat"; do
    # shellcheck disable=SC2086
    out=$(ask "/dev/$1" $how)
    case $? in 124 | 137 | 143) break ;; esac # it took too long, so do not ask it again
    told "$out" && break
    [ -n "$first" ] || case "$out" in *[Uu][Nn][Rr][Ee][Cc]*) ;; *) first=$out ;; esac
    out=$first
  done
  # The serial number stays here.
  printf '%s\n' "$out" | grep -vi 'serial.number'
}

health() {
  lock=/tmp/porchlight-health.lock
  [ -d /run ] && lock=/run/porchlight-health.lock
  # Another one may still wait for a slow drive. After an hour it is stuck.
  find "$lock" -maxdepth 0 -mmin +60 -exec rmdir {} \; 2>/dev/null
  mkdir "$lock" 2>/dev/null || exit 0
  trap 'rm -rf "$work"; rmdir "$lock"' EXIT
  smartctl=$(find_smartctl)
  for name in $(real_drives); do
    case "$name" in mmcblk*) continue ;; esac
    if [ -n "$smartctl" ]; then health_of "$name"; else echo "no smartctl"; fi | post /api/health "$(id_of "$name")" >/dev/null
  done
}

install() {
  [ "$(id -u)" = 0 ] || {
    echo "Run this as root."
    exit 1
  }
  case "$here" in
    /.porchlight/*)
      echo "Porchlight found no place for its script that stays. Make a storage pool first."
      exit 1
      ;;
  esac
  mkdir -p "$(dirname "$here")" || exit 1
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
  start || exit 1
  sh "$here" && echo "Done. Look at Porchlight now."
}

other_jobs() { crontab -l 2>/dev/null | grep -v porchlight-report; }

# start makes the system run this every minute.
start() {
  if [ "$runs" = systemd ]; then
    printf '[Unit]\nDescription=Send numbers to Porchlight\n[Service]\nType=oneshot\nExecStart=%s\n' "$here" >$timer.service
    printf '[Unit]\nDescription=Send numbers to Porchlight every minute\n[Timer]\nOnBootSec=20\nOnUnitActiveSec=60\nAccuracySec=5\n[Install]\nWantedBy=timers.target\n' >$timer.timer
    printf '[Unit]\nDescription=Ask the drives how they are, for Porchlight\n[Service]\nType=oneshot\nTimeoutStartSec=3600\nNice=10\nExecStart=%s health\n' "$here" >/etc/systemd/system/porchlight-health.service
    systemctl daemon-reload && systemctl enable -q --now porchlight-report.timer
  elif [ "$runs" = truenas ]; then
    remove_job
    midclt call cronjob.create "{\"command\": \"sh $here\", \"description\": \"Porchlight\", \"user\": \"root\", \"enabled\": true, \"schedule\": {\"minute\": \"*\", \"hour\": \"*\", \"dom\": \"*\", \"month\": \"*\", \"dow\": \"*\"}}" >/dev/null
  elif [ "$runs" = unraid ]; then
    echo "* * * * * sh $here >/dev/null 2>&1" >/boot/config/plugins/dynamix/porchlight.cron
    update_cron
  elif [ "$runs" = qnap ]; then
    sed -i '/porchlight-report/d' /etc/config/crontab
    echo "* * * * * sh $here" >>/etc/config/crontab
    crontab /etc/config/crontab && /etc/init.d/crond.sh restart >/dev/null
  elif command -v crontab >/dev/null; then
    others=$(other_jobs)
    printf '%s\n' "${others:+$others
}* * * * * $here" | crontab -
  else
    echo "This server has no systemd and no cron, so Porchlight cannot send every minute."
    return 1
  fi
}

remove_job() {
  for job in $(midclt call cronjob.query '[["description", "=", "Porchlight"]]' '{"select": ["id"]}' | tr -cd '0-9 ,' | tr ',' ' '); do
    midclt call cronjob.delete "$job" >/dev/null
  done
}

remove() {
  case "$runs" in
    truenas) remove_job ;;
    unraid)
      rm -f /boot/config/plugins/dynamix/porchlight.cron
      update_cron
      ;;
    qnap)
      sed -i '/porchlight-report/d' /etc/config/crontab
      crontab /etc/config/crontab && /etc/init.d/crond.sh restart >/dev/null
      ;;
    *)
      if [ -f $timer.timer ]; then
        systemctl disable -q --now porchlight-report.timer
        rm -f $timer.timer $timer.service /etc/systemd/system/porchlight-health.service
        systemctl daemon-reload
      fi
      if command -v crontab >/dev/null && crontab -l 2>/dev/null | grep -q porchlight-report; then
        others=$(other_jobs)
        printf '%s' "${others:+$others
}" | crontab -
      fi
      ;;
  esac
  rm -f "$here" /etc/modules-load.d/porchlight.conf
  echo "Removed."
}

case "$1" in
  install) install ;;
  remove) remove ;;
  health)
    make_work
    health
    ;;
  *)
    make_work
    send
    ;;
esac
