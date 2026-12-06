#!/usr/bin/env bash
# Watchdog of the indexer, run by vft-indexer-watch.timer every 5 minutes.
#
# A crash is reported by notify-failure.sh, but the indexer can also get stuck
# while running (e.g. the public lite servers stop answering), and systemd won't
# notice. Masterchain blocks come every few seconds, so if the last indexed block
# (GET /health) hasn't moved for STALL_MINUTES, the indexer is stuck. One alert
# when it gets stuck, one when it moves again — no repeats in between.
#
# Installed as /opt/vft-indexer/watch.sh by deploy.sh; runs as root (reads the
# token in /etc/vft-indexer/alert.env); state in /var/lib/vft-indexer-watch.

set -u

STALL_MINUTES="${STALL_MINUTES:-10}"
HEALTH_URL="${HEALTH_URL:-http://127.0.0.1:8090/health}"
STATE="${STATE_DIRECTORY:-/var/lib/vft-indexer-watch}/state"

# shellcheck disable=SC1091
[[ -r /etc/vft-indexer/alert.env ]] && . /etc/vft-indexer/alert.env

send() {
	echo "$1" >&2
	if [[ -n "${TELEGRAM_TOKEN:-}" && -n "${TELEGRAM_CHAT_ID:-}" ]]; then
		curl -sS -m 15 -o /dev/null \
			-X POST "https://api.telegram.org/bot${TELEGRAM_TOKEN}/sendMessage" \
			--data-urlencode "chat_id=${TELEGRAM_CHAT_ID}" \
			--data-urlencode "text=$1" || true
	fi
}

now=$(date +%s)
seqno=$(curl -fsS -m 10 "$HEALTH_URL" 2>/dev/null | sed -n 's/.*"mc_seqno":\([0-9]*\).*/\1/p')

# previous state: the last seen block, when it last moved, whether we alerted
last_seqno=0 last_change=$now alerted=0
# shellcheck disable=SC1090
[[ -r "$STATE" ]] && . "$STATE"

# any change counts as movement: after a new master the cursor starts lower
if [[ -n "$seqno" && "$seqno" != "$last_seqno" ]]; then
	if [[ "$alerted" == 1 ]]; then
		send "✅ vft-indexer на $(hostname) снова идёт: блок ${seqno}"
	fi
	last_seqno=$seqno last_change=$now alerted=0
elif ((now - last_change >= STALL_MINUTES * 60)) && [[ "$alerted" == 0 ]]; then
	minutes=$(((now - last_change) / 60))
	if [[ -z "$seqno" ]]; then
		reason="API не отвечает (${HEALTH_URL})"
	else
		reason="стоит на блоке ${seqno}"
	fi
	send "⚠️ vft-indexer на $(hostname): ${reason} уже ${minutes} мин"$'\n'"Подробности: journalctl -u vft-indexer -n 50"
	alerted=1
fi

printf 'last_seqno=%s\nlast_change=%s\nalerted=%s\n' "$last_seqno" "$last_change" "$alerted" >"$STATE"
