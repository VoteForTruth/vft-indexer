#!/usr/bin/env python3
"""New questions to the private service Telegram channel.

Run by vft-indexer-news.timer every minute. Reads the newest topics from the
indexer API (GET /statements?sort=new, all languages) and posts each one not
seen before: text, source link, author, a link to open it in the Mini App and
the command to hide it. Arguments are not posted, only questions (depth 0).

The first run only remembers what is already there, so a fresh install or a
lost state file doesn't flood the channel with old questions.

Installed as /opt/vft-indexer/new-questions.py by deploy.sh; runs as root (reads
the token in /etc/vft-indexer/alert.env); state in /var/lib/vft-indexer-news.
If the API doesn't answer, it exits quietly: watch.sh reports that.
"""

import json
import os
import sys
import urllib.parse
import urllib.request

API = os.environ.get("API_URL", "http://127.0.0.1:8090")
STATE = os.path.join(
    os.environ.get("STATE_DIRECTORY", "/var/lib/vft-indexer-news"), "seen.json"
)
ALERT_ENV = "/etc/vft-indexer/alert.env"
BOT_LINK = "https://t.me/VoteForTruthBot?startapp="
KEEP = 500  # remembered addresses; far more than one page of the feed


def read_env(path):
    env = {}
    try:
        with open(path) as f:
            for line in f:
                line = line.strip()
                if line and not line.startswith("#") and "=" in line:
                    k, v = line.split("=", 1)
                    env[k.strip()] = v.strip().strip("\"'")
    except OSError:
        pass
    return env


def send(env, text):
    token, chat = env.get("TELEGRAM_TOKEN"), env.get("TELEGRAM_CHAT_ID")
    print(text, file=sys.stderr)
    if not token or not chat:
        return
    data = urllib.parse.urlencode(
        {
            "chat_id": chat,
            "text": text,
            "link_preview_options": json.dumps({"is_disabled": True}),
        }
    ).encode()
    url = f"https://api.telegram.org/bot{token}/sendMessage"
    try:
        urllib.request.urlopen(url, data, timeout=15).read()
    except Exception as e:  # never print the URL: it holds the token
        print(f"telegram: {type(e).__name__}", file=sys.stderr)


def short(addr):
    return f"{addr[:4]}…{addr[-4:]}"


def message(s):
    lines = [f"❓ Новый вопрос ({s.get('lang') or '?'})", "", s["text"]]
    if s.get("url"):
        lines += ["", f"Источник: {s['url']}"]
    lines += [
        "",
        f"Автор: {short(s['author'])}",
        f"Открыть: {BOT_LINK}{s['address']}",
        "",
        "Скрыть:",
        "sudo -u vft-indexer /opt/vft-indexer/vft-indexer -db "
        f"/var/lib/vft-indexer/vft-indexer.db hide {s['address']} \"<причина>\"",
    ]
    return "\n".join(lines)


def main():
    try:
        with urllib.request.urlopen(
            f"{API}/statements?sort=new&limit=50", timeout=10
        ) as r:
            feed = json.load(r)["statements"]
    except Exception as e:
        print(f"api: {type(e).__name__}: {e}", file=sys.stderr)
        return

    try:
        with open(STATE) as f:
            seen = json.load(f)
        first = False
    except (OSError, ValueError):
        seen, first = [], True

    known = set(seen)
    # the feed is newest first; post the oldest unseen first
    fresh = [s for s in reversed(feed) if s["address"] not in known]
    if fresh and not first:
        env = read_env(ALERT_ENV)
        for s in fresh:
            send(env, message(s))
    seen = (seen + [s["address"] for s in fresh])[-KEEP:]

    tmp = STATE + ".tmp"
    with open(tmp, "w") as f:
        json.dump(seen, f)
    os.replace(tmp, STATE)


if __name__ == "__main__":
    main()
