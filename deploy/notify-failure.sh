#!/usr/bin/env bash
# ExecStopPost of vft-indexer: an alert to the private service Telegram channel when
# the unit stopped abnormally (crash, OOM kill). systemd restarts the indexer by
# itself (Restart=on-failure), so without the alert a crash would pass silently.
# The same scheme as Ether and Aida (ether-server/scripts/notify-failure.sh).
#
# Installed as /opt/vft-indexer/notify-failure.sh by deploy.sh. The unit runs it
# with "+" (as root): the token in /etc/vft-indexer/alert.env is readable only by
# root, and so is the journal. The unit name comes as the first argument (%n).
#
# systemd passes the reason in the environment: SERVICE_RESULT (success,
# exit-code, signal, oom-kill, ...), EXIT_CODE and EXIT_STATUS. A normal
# stop/restart on deploy is "success".
#
# Test only with: sudo kill -9 $(systemctl show -p MainPID --value vft-indexer)
# (`systemctl kill` kills this script too).

set -u

[[ "${SERVICE_RESULT:-success}" == "success" ]] && exit 0

unit="${1:-vft-indexer}"
unit="${unit%.service}"

# TELEGRAM_TOKEN and TELEGRAM_CHAT_ID; no file or empty values: alerts are off
# shellcheck disable=SC1091
[[ -r /etc/vft-indexer/alert.env ]] && . /etc/vft-indexer/alert.env

tail=$(journalctl -u "$unit" -n 4 -o cat --no-pager 2>/dev/null | grep -v '^$' || true)

text="⚠️ ${unit} на $(hostname) завершился аварийно: ${SERVICE_RESULT} (${EXIT_CODE:-?} ${EXIT_STATUS:-?})"
[[ -n "$tail" ]] && text+=$'\n'"$tail"
text+=$'\n'"Подробности: journalctl -u ${unit}; OOM: journalctl -k | grep -i oom"
echo "$text" >&2

if [[ -n "${TELEGRAM_TOKEN:-}" && -n "${TELEGRAM_CHAT_ID:-}" ]]; then
	curl -sS -m 15 -o /dev/null \
		-X POST "https://api.telegram.org/bot${TELEGRAM_TOKEN}/sendMessage" \
		--data-urlencode "chat_id=${TELEGRAM_CHAT_ID}" \
		--data-urlencode "text=${text}" || true
fi

# never fail: a failed ExecStopPost must not get in the way of the restart
exit 0
